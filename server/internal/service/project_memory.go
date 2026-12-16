package service

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/dbid"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
)

//go:embed builtin_skills/multica-memory/SKILL.md
var MemoryInstructions string

// EnsureMemoryManager holds a workspace lock, preserving identity across
// runtime changes. The manager is created only when a workspace explicitly
// turns memory on and selects a runtime; it never copies a user agent.
func (s *TaskService) EnsureMemoryManager(ctx context.Context, ws pgtype.UUID) (db.Agent, error) {
	var manager db.Agent
	err := s.runInTx(ctx, func(q *db.Queries) error {
		workspace, err := q.MemoryWorkspaceLock(ctx, ws)
		if err != nil {
			return err
		}
		// The manager exists whenever a runtime is configured, even while
		// automatic extraction is off: manual memory requests still need it.
		// Automatic vs manual dispatch is gated at the job SQL layer instead.
		runtimeID, ok := projectmemory.ManagerRuntimeID(workspace.Settings)
		if !ok {
			return nil
		}
		runtimeUUID, err := util.ParseUUID(runtimeID)
		if err != nil {
			return nil
		}
		existing, err := q.GetMemoryManager(ctx, ws)
		if err == nil {
			if existing.RuntimeID == runtimeUUID && !existing.ArchivedAt.Valid {
				busy, e := q.MemoryManagerBusy(ctx, existing.ID)
				if e != nil {
					return e
				}
				if busy {
					manager = existing
					return nil
				}
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		manager, err = q.ProvisionMemoryManager(ctx, db.ProvisionMemoryManagerParams{
			WorkspaceID:  ws,
			RuntimeID:    runtimeUUID,
			Instructions: MemoryInstructions,
		})
		return err
	})
	return manager, err
}

// TickProjectMemory uses durable jobs; missed scheduler ticks cannot lose requests.
func (s *TaskService) TickProjectMemory(ctx context.Context) error {
	if err := s.Queries.ReconcileMemoryJobs(ctx); err != nil {
		return err
	}
	workspaces, err := s.Queries.ListMemoryWorkspaces(ctx)
	if err != nil {
		return err
	}
	managers := map[pgtype.UUID]db.Agent{}
	for _, ws := range workspaces {
		a, e := s.EnsureMemoryManager(ctx, ws)
		if e != nil {
			slog.Warn("memory manager provisioning failed", "error", e)
			continue
		}
		if a.ID.Valid && !a.ArchivedAt.Valid && a.RuntimeID.Valid {
			managers[ws] = a
		}
	}
	jobs, err := s.Queries.ListPendingMemoryJobs(ctx)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		manager, ok := managers[job.WorkspaceID]
		if !ok {
			continue
		}
		var queued db.AgentTaskQueue
		err = s.runInTx(ctx, func(q *db.Queries) error {
			ws, e := q.MemoryWorkspaceLock(ctx, job.WorkspaceID)
			if e != nil {
				return e
			}
			if job.Request == "" && !projectmemory.AutomaticEnabled(ws.Settings) {
				return nil
			}
			locked, e := q.LockMemoryJob(ctx, job.ID)
			if e != nil {
				return e
			}
			if locked.State != "pending" {
				return nil
			}
			active, e := q.MemoryManagerBusy(ctx, manager.ID)
			if e != nil {
				return e
			}
			if active {
				return nil
			}

			ready, e := prepareIdleMemoryJob(ctx, q, locked, ws.Settings)
			if e != nil || !ready {
				return e
			}

			if job.ProjectID.Valid {
				if _, e := q.LockMemoryProject(ctx, db.LockMemoryProjectParams{WorkspaceID: job.WorkspaceID, ProjectID: job.ProjectID}); e != nil {
					return e
				}
			}
			c, _ := json.Marshal(projectmemory.RunContext{Type: projectmemory.Purpose, WorkspaceID: util.UUIDToString(job.WorkspaceID), ProjectID: util.UUIDToString(job.ProjectID), JobID: util.UUIDToString(job.ID)})
			priority := int32(-10)
			if job.Request != "" {
				priority = 0
			}
			queued, e = q.CreateMemoryTask(ctx, db.CreateMemoryTaskParams{ID: dbid.NewV7(), AgentID: manager.ID, RuntimeID: manager.RuntimeID, Priority: priority, Context: c, UserID: job.RequestedBy})
			if e != nil {
				return e
			}
			return q.AssignMemoryJob(ctx, db.AssignMemoryJobParams{ID: job.ID, TaskID: queued.ID})
		})
		if err != nil {
			slog.Warn("memory job dispatch failed", "job_id", util.UUIDToString(job.ID), "error", err)
			continue
		}
		if queued.ID.Valid {
			s.NotifyTaskEnqueued(ctx, queued)
		}
	}
	return nil
}

func MemoryEntry(row db.ProjectMemory) projectmemory.Entry {
	var sources []projectmemory.Source
	_ = json.Unmarshal(row.Sources, &sources)
	if sources == nil {
		sources = []projectmemory.Source{}
	}
	scope := "project"
	if !row.ProjectID.Valid {
		scope = "workspace"
	}
	return projectmemory.Entry{Scope: scope, ID: util.UUIDToString(row.ID), Key: row.Key, Title: row.Title, Summary: row.Summary, Content: row.Content, Applicability: row.Applicability, Keywords: row.Keywords, State: row.State, Revision: row.Revision, Curated: row.Curated, Sources: sources, UpdatedAt: row.UpdatedAt.Time.Format(time.RFC3339)}
}

// ProjectMemorySnapshot includes a short topic index and task-relevant bodies.
func (s *TaskService) ProjectMemorySnapshot(ctx context.Context, ws, pid pgtype.UUID, query string) (projectmemory.Snapshot, error) {
	var p db.Project
	var workspace db.Workspace
	var rows []db.ProjectMemory
	projectKeys := map[string]bool{}
	err := s.runInTx(ctx, func(q *db.Queries) error {
		var err error
		workspace, err = q.MemoryWorkspaceLock(ctx, ws)
		if err != nil {
			return err
		}
		if pid.Valid {
			p, err = q.LockMemoryProject(ctx, db.LockMemoryProjectParams{WorkspaceID: ws, ProjectID: pid})
			if err != nil {
				return err
			}
			rows, err = q.ListProjectMemories(ctx, db.ListProjectMemoriesParams{WorkspaceID: ws, ProjectID: pid, PageLimit: 200})
			if err != nil {
				return err
			}
		}
		shared, err := q.ListProjectMemories(ctx, db.ListProjectMemoriesParams{WorkspaceID: ws, PageLimit: 200})
		for _, row := range rows {
			if row.State == "active" {
				projectKeys[row.Key] = true
			}
		}
		// Alternate scopes so a full project index cannot crowd out shared knowledge.
		projectRows := rows
		rows = make([]db.ProjectMemory, 0, len(projectRows)+len(shared))
		for i := 0; i < max(len(projectRows), len(shared)); i++ {
			if i < len(projectRows) {
				rows = append(rows, projectRows[i])
			}
			if i < len(shared) && !projectKeys[shared[i].Key] {
				rows = append(rows, shared[i])
			}
		}
		return err
	})
	if err != nil {
		return projectmemory.Snapshot{}, err
	}
	snap := projectmemory.Snapshot{WorkspaceID: util.UUIDToString(ws), WorkspaceRevision: workspace.MemoryRevision, ProjectID: util.UUIDToString(pid), Revision: p.MemoryRevision, Entries: []projectmemory.RecallEntry{}}
	var summary strings.Builder
	remaining := 10000
	terms := strings.Fields(strings.ToLower(query))
	seen := map[string]bool{}
	for _, row := range rows {
		if row.State != "active" || seen[row.Key] {
			continue
		}
		seen[row.Key] = true
		scope := "project"
		if !row.ProjectID.Valid {
			scope = "workspace"
		}
		line := fmt.Sprintf("%s: %s [%s v%d]: %s\n", scope, row.Title, util.UUIDToString(row.ID), row.Revision, row.Summary)
		if summary.Len()+len(line) <= 4000 {
			summary.WriteString(line)
		}
		relevant := row.Curated
		hay := strings.ToLower(row.Title + " " + row.Keywords + " " + row.Applicability)
		for _, term := range terms {
			if len([]rune(term)) >= 2 && strings.Contains(hay, term) {
				relevant = true
			}
		}
		e := projectmemory.RecallEntry{Scope: scope, ID: util.UUIDToString(row.ID), Title: row.Title, Content: row.Content, Applicability: row.Applicability}
		data, _ := json.Marshal(e)
		if relevant && len(data) <= remaining && len(snap.Entries) < 8 {
			snap.Entries = append(snap.Entries, e)
			remaining -= len(data)
		}
	}
	snap.Summary = summary.String()
	return snap, nil
}
