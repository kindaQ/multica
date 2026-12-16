package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
	"github.com/multica-ai/multica/server/pkg/redact"
)

// ScanIdleMemories discovers changes from persisted conversation data, including
// web and channel chats. Task lifecycle writes only need their existing timestamps.
func (s *TaskService) ScanIdleMemories(ctx context.Context) error {
	var cancelled []db.AgentTaskQueue
	if err := s.runInTx(ctx, func(q *db.Queries) error {
		if err := q.CancelDeletedMemoryInteractions(ctx); err != nil {
			return err
		}
		var err error
		cancelled, err = q.CancelOrphanedMemoryTasks(ctx)
		if err != nil {
			return err
		}
		return SettleTerminalTaskState(ctx, q, cancelled...)
	}); err != nil {
		return err
	}
	for _, task := range cancelled {
		agent, e := s.Queries.GetAgent(ctx, task.AgentID)
		if e == nil {
			s.BroadcastCancelledTasks(ctx, util.UUIDToString(agent.WorkspaceID), []db.AgentTaskQueue{task})
		}
	}
	if err := s.Queries.RefreshMemoryInteractions(ctx); err != nil {
		return err
	}
	if err := s.Queries.QueueIdleMemoryInteractions(ctx); err != nil {
		return err
	}
	return s.Queries.RefreshWaitingMemoryJobs(ctx)
}

// prepareIdleMemoryJob rechecks activity immediately before dispatch and freezes
// a bounded chronological batch. Retries reuse the same batch and only a successful
// finish advances its source cursor.
func prepareIdleMemoryJob(ctx context.Context, q *db.Queries, job db.ProjectMemoryJob, settings []byte) (bool, error) {
	if !job.InteractionID.Valid {
		return true, nil
	}
	progress, err := q.GetMemoryInteractionProgress(ctx, job.InteractionID)
	if err != nil {
		return false, err
	}
	activity, err := q.GetMemoryInteractionActivity(ctx, db.GetMemoryInteractionActivityParams{
		WorkspaceID: progress.WorkspaceID, SourceKind: progress.SourceKind, SourceID: progress.SourceID,
	})
	if err != nil {
		return false, err
	}
	due := activity.LastActivityAt.Time.Add(projectmemory.IdleDuration(settings))
	if activity.Busy || due.After(time.Now()) {
		return false, q.DeferMemoryInteractionJob(ctx, db.DeferMemoryInteractionJobParams{ID: job.ID, AvailableAt: pgtype.Timestamptz{Time: due, Valid: true}})
	}
	if job.SourceEndAt.Valid {
		return true, nil
	}
	evidence, err := q.ListMemoryInteractionEvidence(ctx, db.ListMemoryInteractionEvidenceParams{
		WorkspaceID: progress.WorkspaceID, SourceKind: progress.SourceKind, SourceID: progress.SourceID,
		AfterAt: progress.ProcessedAt, AfterID: progress.ProcessedID, UntilAt: activity.LastActivityAt,
	})
	if err != nil {
		return false, err
	}
	if len(evidence) == 0 {
		return false, q.CompleteEmptyMemoryJob(ctx, job.ID)
	}
	batch := make([]projectmemory.Evidence, 0, 100)
	for _, item := range evidence {
		if len(batch) == 100 {
			break
		}
		body := projectmemory.SanitizeEvidence(item.Body)
		row := projectmemory.Evidence{ID: item.EventID.String(), TaskID: item.TaskID.String(), Content: body}
		if !item.TaskID.Valid {
			row.TaskID = ""
		}
		batch = append(batch, row)
	}
	end := evidence[len(batch)-1]
	payload, _ := json.Marshal(projectmemory.SelectEvidence(batch))
	return true, q.PrepareMemoryInteractionJob(ctx, db.PrepareMemoryInteractionJobParams{
		ID: job.ID, SourcePayload: payload, PreviousSummary: redact.Text(progress.ContextSummary),
		SourceEndAt: end.OccurredAt, SourceEndID: end.EventID, HasMore: len(batch) < len(evidence),
	})
}
