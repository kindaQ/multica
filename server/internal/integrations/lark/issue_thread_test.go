package lark

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/integrations/channel"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// stubIssueThreadQueries pins the calls the topic layer makes so the test can
// decide, per case, whether the workspace is opted in and whether the topic
// was freshly claimed or read back from a concurrent winner.
type stubIssueThreadQueries struct {
	settings     []byte
	workspaceErr error
	// workspace, when set, replaces the workspace row the stub returns.
	workspace db.Workspace

	// winnerRoot, when set, makes TryClaimIssueChatThread report a conflict and
	// seeds the root that GetIssueChatThread reads back.
	winnerRoot string
	// winnerChatID is the conversation that holds the topic. It differs from
	// the chat a reply is going into when the topic was opened elsewhere.
	winnerChatID string
	// pendingRoot, when set, makes GetIssueChatThread report a claimed topic
	// whose root is not installed yet.
	pendingRoot bool
	// pendingRootAfterRead, when set, makes the second read return a root.
	pendingRootAfterRead bool
	// readCount counts GetIssueChatThread calls.
	readCount int

	claimParams  db.TryClaimIssueChatThreadParams
	claimErr     error
	deleteParams []db.DeleteIssueChatThreadParams
	deleteErr    error

	// issue is the issue the topic belongs to.
	issue db.Issue
	// issueErr is returned by GetIssue.
	issueErr error
	// issueLookups counts GetIssue calls.
	issueLookups int

	// originIssue is the issue an agent created from this task; nil means the
	// task produced no issue.
	originIssue *db.Issue
	// originParams records the arguments the origin lookup was called with.
	originParams *db.GetEarliestIssueByOriginParams

	// rootUpdates records the installed topic roots.
	rootUpdates []db.UpdateIssueChatThreadRootParams
	// rootUpdateErr is returned by UpdateIssueChatThreadRoot.
	rootUpdateErr error
}

func (s *stubIssueThreadQueries) UpdateIssueChatThreadRoot(_ context.Context, arg db.UpdateIssueChatThreadRootParams) error {
	s.rootUpdates = append(s.rootUpdates, arg)
	return s.rootUpdateErr
}

// The stubs record their arguments so the tests can pin what the code
// actually asked for — an origin lookup that ignores its parameters would
// pass every assertion while looking up the wrong issue.
func (s *stubIssueThreadQueries) GetEarliestIssueByOrigin(_ context.Context, arg db.GetEarliestIssueByOriginParams) (db.Issue, error) {
	s.originParams = &arg
	if s.originIssue == nil {
		return db.Issue{}, pgx.ErrNoRows
	}
	return *s.originIssue, nil
}

func (s *stubIssueThreadQueries) TryClaimIssueChatThread(_ context.Context, arg db.TryClaimIssueChatThreadParams) (db.IssueChatThread, error) {
	s.claimParams = arg
	if s.claimErr != nil {
		return db.IssueChatThread{}, s.claimErr
	}
	if s.winnerRoot != "" || s.pendingRoot {
		return db.IssueChatThread{}, pgx.ErrNoRows
	}
	return db.IssueChatThread{
		WorkspaceID:    arg.WorkspaceID,
		InstallationID: arg.InstallationID,
		IssueID:        arg.IssueID,
		ChatID:         arg.ChatID,
		// The claim installs an empty root: the topic root does not exist until
		// the bot posts the entry message that becomes it.
		RootMessageID: "",
	}, nil
}

// GetIssueChatThread must be able to return ErrNoRows too: a winner whose row
// vanished between the two statements leaves the caller with no topic.
func (s *stubIssueThreadQueries) GetIssueChatThread(_ context.Context, key db.GetIssueChatThreadParams) (db.IssueChatThread, error) {
	s.readCount++
	if s.winnerRoot == "" && !s.pendingRoot {
		return db.IssueChatThread{}, pgx.ErrNoRows
	}
	root := s.winnerRoot
	if s.pendingRoot {
		root = ""
		if s.pendingRootAfterRead && s.readCount > 1 {
			root = "om_root_installed"
		}
	}
	chatID := s.winnerChatID
	if chatID == "" {
		chatID = "oc_chat"
	}
	return db.IssueChatThread{
		WorkspaceID:    key.WorkspaceID,
		InstallationID: key.InstallationID,
		IssueID:        key.IssueID,
		ChatID:         chatID,
		RootMessageID:  root,
	}, nil
}

func (s *stubIssueThreadQueries) GetIssueChatThreadByRootMessage(_ context.Context, arg db.GetIssueChatThreadByRootMessageParams) (db.IssueChatThread, error) {
	if s.winnerRoot == "" {
		return db.IssueChatThread{}, pgx.ErrNoRows
	}
	return db.IssueChatThread{
		WorkspaceID:    arg.WorkspaceID,
		InstallationID: arg.InstallationID,
		IssueID:        s.issue.ID,
		ChatID:         "oc_chat",
		RootMessageID:  arg.RootMessageID,
	}, nil
}

func (s *stubIssueThreadQueries) DeleteIssueChatThread(_ context.Context, arg db.DeleteIssueChatThreadParams) error {
	s.deleteParams = append(s.deleteParams, arg)
	return s.deleteErr
}

func (s *stubIssueThreadQueries) GetWorkspace(_ context.Context, id pgtype.UUID) (db.Workspace, error) {
	if s.workspaceErr != nil {
		return db.Workspace{}, s.workspaceErr
	}
	workspace := s.workspace
	workspace.ID = id
	if len(workspace.Settings) == 0 {
		workspace.Settings = s.settings
	}
	return workspace, nil
}

func (s *stubIssueThreadQueries) GetIssue(_ context.Context, id pgtype.UUID) (db.Issue, error) {
	s.issueLookups++
	if s.issueErr != nil {
		return db.Issue{}, s.issueErr
	}
	if !s.issue.ID.Valid {
		return db.Issue{}, pgx.ErrNoRows
	}
	return s.issue, nil
}

// stubPatcherQueries satisfies PatcherQueries by embedding it (never called in
// these tests) alongside the issue-topic stub, so the Patcher's field accepts it.
type stubPatcherQueries struct {
	PatcherQueries
	*stubIssueThreadQueries
}

func enabledSettings() []byte {
	raw, err := json.Marshal(map[string]any{
		"feishu_issue_thread": map[string]any{"enabled": true},
	})
	if err != nil {
		panic(err)
	}
	return raw
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func someUUID(n byte) pgtype.UUID {
	return pgtype.UUID{Bytes: [16]byte{n}, Valid: true}
}

func TestIssueThreadEnabled(t *testing.T) {
	tests := []struct {
		name     string
		settings []byte
		want     bool
	}{
		{name: "opt in", settings: enabledSettings(), want: true},
		{name: "explicit opt out", settings: []byte(`{"feishu_issue_thread":{"enabled":false}}`)},
		{name: "setting absent", settings: []byte(`{"claude_context_compaction":{"threshold_tokens":1}}`)},
		{name: "empty blob", settings: nil},
		{name: "malformed json", settings: []byte(`{not json`)},
		{name: "not an object", settings: []byte(`["feishu_issue_thread"]`)},
		{name: "truthy but not true", settings: []byte(`{"feishu_issue_thread":{"enabled":"yes"}}`)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := issueThreadEnabled(db.Workspace{Settings: tc.settings}); got != tc.want {
				t.Fatalf("issueThreadEnabled = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestResolveIssueTopic covers the three states a reply can meet: nobody holds
// the topic yet, somebody else holds it, and somebody else claimed it but has
// not installed its root yet.
func TestResolveIssueTopic(t *testing.T) {
	ctx := context.Background()
	issueID := someUUID(1)
	inst := someUUID(2)
	ws := someUUID(3)

	base := issueThreadParams{
		WorkspaceID:    ws,
		InstallationID: inst,
		IssueID:        issueID,
		ChatID:         "oc_chat",
		ChatType:       string(ChatTypeP2P),
	}

	t.Run("a group chat collects issue topics too", func(t *testing.T) {
		q := &stubIssueThreadQueries{
			settings: enabledSettings(),
			issue:    db.Issue{ID: issueID, Number: 42, Title: "Fix login"},
		}
		params := base
		params.ChatType = string(ChatTypeGroup)

		plan, err := resolveIssueTopic(ctx, q, params)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if !plan.buildRoot {
			t.Fatal("a group chat must collect issue topics")
		}
	})

	t.Run("an unknown conversation kind collects nothing", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings()}
		params := base
		params.ChatType = ""

		plan, err := resolveIssueTopic(ctx, q, params)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if plan.buildRoot || plan.root != "" {
			t.Fatalf("plan = %+v, want an empty plan", plan)
		}
	})

	t.Run("a topic opened in another conversation is not reused", func(t *testing.T) {
		q := &stubIssueThreadQueries{
			settings:     enabledSettings(),
			winnerRoot:   "om_root",
			winnerChatID: "oc_other",
		}

		plan, err := resolveIssueTopic(ctx, q, base)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if plan.root != "" {
			t.Fatalf("root = %q, want empty — that topic lives in another conversation", plan.root)
		}
		if plan.buildRoot {
			t.Fatal("a second topic for the same issue must not be opened")
		}
	})

	t.Run("a reply without an issue has no topic", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings()}
		params := base
		params.IssueID = pgtype.UUID{}

		plan, err := resolveIssueTopic(ctx, q, params)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if plan.buildRoot || plan.root != "" {
			t.Fatalf("plan = %+v, want an empty plan", plan)
		}
	})

	t.Run("an opted-out workspace keeps the historical path", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: []byte(`{"feishu_issue_thread":{"enabled":false}}`)}

		plan, err := resolveIssueTopic(ctx, q, base)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if plan.buildRoot || plan.root != "" {
			t.Fatalf("plan = %+v, want an empty plan", plan)
		}
		if q.claimParams.IssueID.Valid {
			t.Fatal("the topic must not be claimed for an opted-out workspace")
		}
	})

	t.Run("the first reply claims the topic and owns the root", func(t *testing.T) {
		q := &stubIssueThreadQueries{
			settings:  enabledSettings(),
			workspace: db.Workspace{IssuePrefix: "MUL"},
			issue:     db.Issue{ID: issueID, Number: 42, Title: "Fix login"},
		}

		plan, err := resolveIssueTopic(ctx, q, base)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if !plan.buildRoot {
			t.Fatal("the first reply must own the topic root")
		}
		if plan.issue.Number != 42 {
			t.Fatalf("issue number = %d, want 42", plan.issue.Number)
		}
		if q.claimParams.ChatID != "oc_chat" {
			t.Fatalf("claimed chat = %q, want oc_chat", q.claimParams.ChatID)
		}
	})

	t.Run("a later reply reads the installed root back", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings(), winnerRoot: "om_root"}

		plan, err := resolveIssueTopic(ctx, q, base)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if plan.buildRoot {
			t.Fatal("a later reply must not post a second entry message")
		}
		if plan.root != "om_root" {
			t.Fatalf("root = %q, want om_root", plan.root)
		}
	})

	t.Run("a claim whose root is still missing degrades to a flat reply", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings(), pendingRoot: true}

		plan, err := resolveIssueTopic(ctx, q, base)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if plan.buildRoot {
			t.Fatal("a loser must never post an entry message")
		}
		if plan.root != "" {
			t.Fatalf("root = %q, want empty", plan.root)
		}
		if q.readCount < 2 {
			t.Fatalf("reads = %d, want the claim to be re-read before giving up", q.readCount)
		}
	})

	t.Run("a claim whose root arrives on the re-read is used", func(t *testing.T) {
		q := &stubIssueThreadQueries{
			settings:             enabledSettings(),
			pendingRoot:          true,
			pendingRootAfterRead: true,
		}

		plan, err := resolveIssueTopic(ctx, q, base)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if plan.root != "om_root_installed" {
			t.Fatalf("root = %q, want om_root_installed", plan.root)
		}
	})
}

// TestOpenIssueTopic pins the entry message: the winner posts it, installs it
// as the topic root, and the reply hangs under it.
func TestOpenIssueTopic(t *testing.T) {
	ctx := context.Background()
	issueID := someUUID(1)
	inst := someUUID(2)
	ws := someUUID(3)

	params := issueThreadParams{
		WorkspaceID:    ws,
		InstallationID: inst,
		IssueID:        issueID,
		ChatID:         "oc_chat",
		ChatType:       string(ChatTypeP2P),
	}

	t.Run("the winner posts the entry message and installs it", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings()}
		plan := issueTopicPlan{
			buildRoot: true,
			issue:     db.Issue{ID: issueID, Number: 7, Title: "Fix login"},
			params:    params,
		}
		var sent []string
		target, err := openIssueTopic(ctx, discardLogger(), q, plan, "MUL-7 — Fix login", func(_ context.Context, text string) (string, error) {
			sent = append(sent, text)
			return "om_entry", nil
		})
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		if len(sent) != 1 || sent[0] != "MUL-7 — Fix login" {
			t.Fatalf("entry messages = %v, want one entry", sent)
		}
		if target.MessageID != "om_entry" || !target.InThread {
			t.Fatalf("target = %+v, want the entry message as an in-thread target", target)
		}
		if len(q.rootUpdates) != 1 {
			t.Fatalf("root updates = %d, want 1", len(q.rootUpdates))
		}
		update := q.rootUpdates[0]
		if update.RootMessageID != "om_entry" || update.IssueID != issueID || update.ChatID != "oc_chat" {
			t.Fatalf("root update = %+v, want the entry message installed for this issue", update)
		}
	})

	t.Run("a failed entry message releases the claim", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings()}
		plan := issueTopicPlan{buildRoot: true, params: params}

		target, err := openIssueTopic(ctx, discardLogger(), q, plan, "entry", func(context.Context, string) (string, error) {
			return "", errors.New("boom")
		})
		if err == nil {
			t.Fatal("a failed entry message must surface as an error")
		}
		if target.MessageID != "" {
			t.Fatalf("target = %+v, want the zero target", target)
		}
		if len(q.deleteParams) != 1 {
			t.Fatalf("claim releases = %d, want 1 so the next reply can claim again", len(q.deleteParams))
		}
		if len(q.rootUpdates) != 0 {
			t.Fatalf("root updates = %d, want 0", len(q.rootUpdates))
		}
	})

	t.Run("a root that cannot be installed releases the claim", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings(), rootUpdateErr: errors.New("db down")}
		plan := issueTopicPlan{buildRoot: true, params: params}

		target, err := openIssueTopic(ctx, discardLogger(), q, plan, "entry", func(context.Context, string) (string, error) {
			return "om_entry", nil
		})
		if err != nil {
			t.Fatalf("a failed root install must not sink the reply: %v", err)
		}
		if target.MessageID != "om_entry" {
			t.Fatalf("target = %+v, want the entry message", target)
		}
		if len(q.deleteParams) != 1 {
			t.Fatalf("claim releases = %d, want 1 so the next reply can claim again", len(q.deleteParams))
		}
	})

	t.Run("an existing root is reused without a new entry message", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings()}
		plan := issueTopicPlan{root: "om_root", params: params}

		target, err := openIssueTopic(ctx, discardLogger(), q, plan, "entry", func(context.Context, string) (string, error) {
			t.Fatal("an existing root must not post another entry message")
			return "", nil
		})
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		if target.MessageID != "om_root" || !target.InThread {
			t.Fatalf("target = %+v, want the existing root", target)
		}
	})
}

// TestDropIssueTopicAnchor pins the self-healing path: a topic Feishu can no
// longer accept is forgotten, so the next reply opens a fresh one.
func TestDropIssueTopicAnchor(t *testing.T) {
	q := &stubIssueThreadQueries{}
	p := issueThreadParams{
		WorkspaceID:    someUUID(1),
		InstallationID: someUUID(2),
		IssueID:        someUUID(3),
		ChatID:         "oc_chat",
	}

	drop := dropIssueTopicAnchor(discardLogger(), q, context.Background(), ReplyTarget{MessageID: "om_root", InThread: true}, p)
	if drop == nil {
		t.Fatal("a topic target must arm the cleanup")
	}
	drop()
	if len(q.deleteParams) != 1 {
		t.Fatalf("deletes = %d, want 1", len(q.deleteParams))
	}
	if q.deleteParams[0].IssueID != p.IssueID {
		t.Fatalf("deleted issue = %v, want %v", q.deleteParams[0].IssueID, p.IssueID)
	}

	if got := dropIssueTopicAnchor(discardLogger(), q, context.Background(), ReplyTarget{}, p); got != nil {
		t.Fatal("a flat reply must not arm the cleanup")
	}
}

// TestIssueForTask covers the two links that connect a finished task to the
// issue its replies belong to.
func TestIssueForTask(t *testing.T) {
	ctx := context.Background()
	ws := someUUID(3)
	taskID := someUUID(4)
	issueID := someUUID(5)

	t.Run("task already carries the issue", func(t *testing.T) {
		q := &stubIssueThreadQueries{}
		task := db.AgentTaskQueue{ID: taskID, IssueID: issueID}

		got := issueForTask(ctx, q, ws, task)
		if got != issueID {
			t.Fatalf("issue = %v, want %v", got, issueID)
		}
	})

	t.Run("agent-created issue is found through its origin", func(t *testing.T) {
		q := &stubIssueThreadQueries{originIssue: &db.Issue{ID: issueID}}
		task := db.AgentTaskQueue{ID: taskID}

		got := issueForTask(ctx, q, ws, task)
		if got != issueID {
			t.Fatalf("issue = %v, want %v", got, issueID)
		}
		// The lookup must be keyed on the agent-create origin and THIS task,
		// otherwise it could pick up an unrelated issue.
		if q.originParams == nil {
			t.Fatal("origin lookup was never called")
		}
		if q.originParams.OriginType.String != "agent_create" {
			t.Fatalf("origin_type = %q, want agent_create", q.originParams.OriginType.String)
		}
		if q.originParams.OriginID != taskID {
			t.Fatalf("origin_id = %v, want the task id %v", q.originParams.OriginID, taskID)
		}
		if q.originParams.WorkspaceID != ws {
			t.Fatalf("workspace = %v, want %v", q.originParams.WorkspaceID, ws)
		}
	})

	t.Run("task with no issue yields nothing", func(t *testing.T) {
		q := &stubIssueThreadQueries{}
		task := db.AgentTaskQueue{ID: taskID}

		got := issueForTask(ctx, q, ws, task)
		if got.Valid {
			t.Fatalf("issue = %v, want an invalid uuid", got)
		}
	})
}

// TestExistingIssueTopicRoot pins the lookup the proactive push path uses.
func TestExistingIssueTopicRoot(t *testing.T) {
	ctx := context.Background()
	ws := someUUID(1)
	inst := someUUID(2)
	issueID := someUUID(3)

	t.Run("the topic of this chat is found", func(t *testing.T) {
		q := &stubIssueThreadQueries{winnerRoot: "om_root", winnerChatID: "oc_chat"}

		root, ok := existingIssueTopicRoot(ctx, q, ws, inst, issueID, "oc_chat")
		if !ok {
			t.Fatal("the topic must be found")
		}
		if root != "om_root" {
			t.Fatalf("root = %q, want om_root", root)
		}
	})

	t.Run("a topic in another conversation is not joined", func(t *testing.T) {
		q := &stubIssueThreadQueries{winnerRoot: "om_root", winnerChatID: "oc_other"}

		if _, ok := existingIssueTopicRoot(ctx, q, ws, inst, issueID, "oc_chat"); ok {
			t.Fatal("a push must not land in another conversation's topic")
		}
	})

	t.Run("an issue without a topic has none", func(t *testing.T) {
		q := &stubIssueThreadQueries{}

		if _, ok := existingIssueTopicRoot(ctx, q, ws, inst, issueID, "oc_chat"); ok {
			t.Fatal("an issue without a topic must report none")
		}
	})
}

// stubIssueLookup answers the origin lookup the push attribution needs.
type stubIssueLookup struct {
	issue *db.Issue
	asked *db.GetEarliestIssueByOriginParams
}

func (s *stubIssueLookup) GetEarliestIssueByOrigin(_ context.Context, arg db.GetEarliestIssueByOriginParams) (db.Issue, error) {
	s.asked = &arg
	if s.issue == nil {
		return db.Issue{}, pgx.ErrNoRows
	}
	return *s.issue, nil
}

// TestIssueForPush pins the fallback that files a push under the issue its
// task was about, even when the agent named no issue.
func TestIssueForPush(t *testing.T) {
	ctx := context.Background()
	ws := someUUID(1)
	taskID := someUUID(2)
	issueID := someUUID(3)

	t.Run("an issue task knows its issue", func(t *testing.T) {
		q := &stubIssueLookup{}
		task := db.AgentTaskQueue{ID: taskID, IssueID: issueID}

		if got := IssueForPush(ctx, q, ws, task); got != issueID {
			t.Fatalf("issue = %v, want %v", got, issueID)
		}
		if q.asked != nil {
			t.Fatal("the origin lookup must not run when the task already names the issue")
		}
	})

	t.Run("a chat task that opened an issue is found through its origin", func(t *testing.T) {
		q := &stubIssueLookup{issue: &db.Issue{ID: issueID}}
		task := db.AgentTaskQueue{ID: taskID}

		if got := IssueForPush(ctx, q, ws, task); got != issueID {
			t.Fatalf("issue = %v, want %v", got, issueID)
		}
		if q.asked == nil {
			t.Fatal("the origin lookup must run for a task that names no issue")
		}
		if q.asked.OriginType.String != issueOriginTypeAgentCreate {
			t.Fatalf("origin_type = %q, want %q", q.asked.OriginType.String, issueOriginTypeAgentCreate)
		}
		if q.asked.OriginID != taskID {
			t.Fatalf("origin_id = %v, want the task id %v", q.asked.OriginID, taskID)
		}
	})

	t.Run("a task that opened no issue yields nothing", func(t *testing.T) {
		q := &stubIssueLookup{}
		task := db.AgentTaskQueue{ID: taskID}

		if got := IssueForPush(ctx, q, ws, task); got.Valid {
			t.Fatalf("issue = %v, want an invalid uuid", got)
		}
	})
}

// TestIssueOriginConversation pins the two meanings of issue.origin_id: an
// agent-opened issue records the task that opened it, a channel-opened issue
// records the conversation it ran in.
func TestIssueOriginConversation(t *testing.T) {
	conversation := someUUID(9)

	t.Run("a channel-opened issue records its conversation", func(t *testing.T) {
		issue := db.Issue{OriginType: pgtype.Text{String: originFeishuChat, Valid: true}, OriginID: conversation}

		got, ok := issueOriginConversation(issue)
		if !ok {
			t.Fatal("the origin must be read as a conversation")
		}
		if got != conversation {
			t.Fatalf("conversation = %v, want %v", got, conversation)
		}
	})

	t.Run("an agent-opened issue records its task, not a conversation", func(t *testing.T) {
		issue := db.Issue{OriginType: pgtype.Text{String: issueOriginTypeAgentCreate, Valid: true}, OriginID: conversation}

		if _, ok := issueOriginConversation(issue); ok {
			t.Fatal("an agent-opened issue records a task, not a conversation")
		}
	})

	t.Run("an issue without an origin has no conversation", func(t *testing.T) {
		issue := db.Issue{OriginType: pgtype.Text{String: originFeishuChat, Valid: true}}

		if _, ok := issueOriginConversation(issue); ok {
			t.Fatal("an issue without an origin id must report no conversation")
		}
	})
}

func TestIssueIdentifier(t *testing.T) {
	tests := []struct {
		name      string
		workspace db.Workspace
		issue     db.Issue
		want      string
	}{
		{
			name:      "configured prefix",
			workspace: db.Workspace{IssuePrefix: "MUL"},
			issue:     db.Issue{Number: 42},
			want:      "MUL-42",
		},
		{
			name:      "prefix derived from the workspace name",
			workspace: db.Workspace{Name: "My Team"},
			issue:     db.Issue{Number: 42},
			want:      "MYT-42",
		},
		{
			name:      "no usable name falls back to the bare number",
			workspace: db.Workspace{Name: "???"},
			issue:     db.Issue{Number: 42},
			want:      "WS-42",
		},
		{
			name:  "issue without a number has no key",
			issue: db.Issue{},
			want:  "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := issueIdentifier(tc.workspace, tc.issue); got != tc.want {
				t.Fatalf("identifier = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIssueTopicEntryText(t *testing.T) {
	tests := []struct {
		name       string
		identifier string
		title      string
		want       string
	}{
		{name: "identifier and title", identifier: "MUL-7", title: "Fix login", want: "MUL-7 — Fix login"},
		{name: "identifier only", identifier: "MUL-7", want: "MUL-7"},
		{name: "title only", title: "Fix login", want: "Fix login"},
		{name: "neither", want: ""},
		{name: "blank title", identifier: "MUL-7", title: "   ", want: "MUL-7"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := issueTopicEntryText(tc.identifier, tc.title); got != tc.want {
				t.Fatalf("entry text = %q, want %q", got, tc.want)
			}
		})
	}
}

// stubTopicLookup answers the one query the inbound topic lookup needs.
type stubTopicLookup struct {
	issueID  pgtype.UUID
	askedFor []string
}

func (s *stubTopicLookup) GetIssueChatThreadByRootMessage(_ context.Context, arg db.GetIssueChatThreadByRootMessageParams) (db.IssueChatThread, error) {
	s.askedFor = append(s.askedFor, arg.RootMessageID)
	if arg.RootMessageID != "om_entry" {
		return db.IssueChatThread{}, pgx.ErrNoRows
	}
	return db.IssueChatThread{IssueID: s.issueID}, nil
}

// TestIssueForTopic covers the inbound side: a follow-up written inside an
// issue's topic must be attributed back to that issue.
func TestIssueForTopic(t *testing.T) {
	ctx := context.Background()
	ws := someUUID(1)
	inst := someUUID(2)
	issueID := someUUID(3)

	t.Run("a follow-up in the topic resolves to its issue", func(t *testing.T) {
		q := &stubTopicLookup{issueID: issueID}
		msg := channel.InboundMessage{
			Source:  channel.Source{ChatID: "oc_chat", ChatType: channel.ChatTypeP2P},
			ReplyTo: &channel.ReplyCtx{MessageID: "om_entry", RootID: "om_entry"},
		}

		got, ok := issueForTopic(ctx, q, ws, inst, msg)
		if !ok {
			t.Fatal("the follow-up must resolve to its issue")
		}
		if got != issueID {
			t.Fatalf("issue = %v, want %v", got, issueID)
		}
	})

	t.Run("a reply form carries the root as its parent id", func(t *testing.T) {
		q := &stubTopicLookup{issueID: issueID}
		msg := channel.InboundMessage{
			Source:  channel.Source{ChatID: "oc_chat", ChatType: channel.ChatTypeP2P},
			ReplyTo: &channel.ReplyCtx{MessageID: "om_entry"},
		}

		got, ok := issueForTopic(ctx, q, ws, inst, msg)
		if !ok {
			t.Fatal("the reply form must resolve to its issue")
		}
		if got != issueID {
			t.Fatalf("issue = %v, want %v", got, issueID)
		}
	})

	t.Run("a group topic is left alone", func(t *testing.T) {
		q := &stubTopicLookup{issueID: issueID}
		msg := channel.InboundMessage{
			Source:  channel.Source{ChatID: "oc_group", ChatType: channel.ChatTypeGroup},
			ReplyTo: &channel.ReplyCtx{MessageID: "om_entry", RootID: "om_entry"},
		}

		if _, ok := issueForTopic(ctx, q, ws, inst, msg); ok {
			t.Fatal("a group topic must never be attributed to an issue topic")
		}
		if len(q.askedFor) != 0 {
			t.Fatalf("lookups = %v, want none for a group chat", q.askedFor)
		}
	})

	t.Run("a follow-up in a group topic resolves to its issue", func(t *testing.T) {
		q := &stubTopicLookup{issueID: issueID}
		msg := channel.InboundMessage{
			Source: channel.Source{
				ChatID: "oc_group", ChatType: channel.ChatTypeGroup,
				ThreadID: "omt_topic",
			},
			ReplyTo: &channel.ReplyCtx{MessageID: "om_entry"},
		}

		got, ok := issueForTopic(ctx, q, ws, inst, msg)
		if !ok {
			t.Fatal("the follow-up must resolve to its issue")
		}
		if got != issueID {
			t.Fatalf("issue = %v, want %v", got, issueID)
		}
	})

	t.Run("a group message that merely quotes the topic root is not in it", func(t *testing.T) {
		q := &stubTopicLookup{issueID: issueID}
		msg := channel.InboundMessage{
			Source:  channel.Source{ChatID: "oc_group", ChatType: channel.ChatTypeGroup},
			ReplyTo: &channel.ReplyCtx{MessageID: "om_entry"},
		}

		if _, ok := issueForTopic(ctx, q, ws, inst, msg); ok {
			t.Fatal("a plain group message must not be attributed to an issue topic")
		}
		if len(q.askedFor) != 0 {
			t.Fatalf("lookups = %v, want none for a plain group message", q.askedFor)
		}
	})

	t.Run("a message outside any topic resolves to nothing", func(t *testing.T) {
		q := &stubTopicLookup{issueID: issueID}
		msg := channel.InboundMessage{
			Source: channel.Source{ChatID: "oc_chat", ChatType: channel.ChatTypeP2P},
		}

		if _, ok := issueForTopic(ctx, q, ws, inst, msg); ok {
			t.Fatal("a plain message must not resolve to an issue")
		}
	})
}

// TestSendChatReplyOpensIssueTopic pins the outbound shape: the first reply of
// an issue posts the entry message and then hangs the reply under it.
func TestSendChatReplyOpensIssueTopic(t *testing.T) {
	ctx := context.Background()
	ws := someUUID(1)
	inst := someUUID(2)
	issueID := someUUID(3)

	binding := ChatSessionBinding{
		InstallationID: inst,
		ChannelChatID:  "oc_chat",
		ChatType:       string(ChatTypeP2P),
	}
	payload := map[string]any{"content": "登录已经修好了。"}

	t.Run("the first reply posts the entry message and replies under it", func(t *testing.T) {
		stub := &stubIssueThreadQueries{
			settings:  enabledSettings(),
			workspace: db.Workspace{IssuePrefix: "MUL"},
			issue:     db.Issue{ID: issueID, Number: 42, Title: "Fix login"},
		}
		api := &fakeAPIClient{textSendReturn: "om_sent"}
		patcher := NewPatcher(&stubPatcherQueries{stubIssueThreadQueries: stub}, fakeCredentials{secret: "shh"}, api, PatcherConfig{
			Logger: discardLogger(),
		})

		if err := patcher.sendChatReply(ctx, InstallationCredentials{}, binding, payload, "", issueID, ws); err != nil {
			t.Fatalf("send chat reply: %v", err)
		}
		if len(api.textSent) != 2 {
			t.Fatalf("messages = %d, want the entry message and the reply", len(api.textSent))
		}
		entry := api.textSent[0]
		if entry.ReplyTarget.IsSet() {
			t.Fatal("the entry message must be posted at chat level so it can become the topic root")
		}
		if entry.Text != "MUL-42 — Fix login" {
			t.Fatalf("entry text = %q, want the issue identifier and title", entry.Text)
		}
		reply := api.textSent[1]
		if !reply.ReplyTarget.IsSet() || !reply.ReplyTarget.InThread {
			t.Fatalf("reply target = %+v, want an in-thread reply under the entry", reply.ReplyTarget)
		}
		if len(stub.rootUpdates) != 1 {
			t.Fatalf("root updates = %d, want 1", len(stub.rootUpdates))
		}
		if stub.rootUpdates[0].RootMessageID != "om_sent" {
			t.Fatalf("installed root = %q, want om_sent", stub.rootUpdates[0].RootMessageID)
		}
	})

	t.Run("a later reply skips the entry message", func(t *testing.T) {
		stub := &stubIssueThreadQueries{
			settings:   enabledSettings(),
			winnerRoot: "om_entry",
		}
		api := &fakeAPIClient{textSendReturn: "om_reply"}
		patcher := NewPatcher(&stubPatcherQueries{stubIssueThreadQueries: stub}, fakeCredentials{secret: "shh"}, api, PatcherConfig{
			Logger: discardLogger(),
		})

		if err := patcher.sendChatReply(ctx, InstallationCredentials{}, binding, payload, "", issueID, ws); err != nil {
			t.Fatalf("send chat reply: %v", err)
		}
		if len(api.textSent) != 1 {
			t.Fatalf("messages = %d, want only the reply", len(api.textSent))
		}
		reply := api.textSent[0]
		if reply.ReplyTarget.MessageID != "om_entry" || !reply.ReplyTarget.InThread {
			t.Fatalf("reply target = %+v, want the existing topic root", reply.ReplyTarget)
		}
		if len(stub.rootUpdates) != 0 {
			t.Fatalf("root updates = %d, want 0", len(stub.rootUpdates))
		}
	})
}
