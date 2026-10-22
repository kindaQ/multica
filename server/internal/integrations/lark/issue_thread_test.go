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
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// stubIssueThreadQueries pins the three calls resolveIssueThreadTarget makes so
// the test can decide, per case, whether the workspace is opted in and whether
// the anchor was freshly claimed or read back from a concurrent winner.
type stubIssueThreadQueries struct {
	settings     []byte
	workspaceErr error

	// winnerRoot, when set, makes TryClaimIssueChatThread report a conflict and
	// seeds the anchor that GetIssueChatThread reads back.
	winnerRoot string

	claimParams  db.TryClaimIssueChatThreadParams
	claimErr     error
	deleteParams []db.DeleteIssueChatThreadParams
	deleteErr    error
}

func (s *stubIssueThreadQueries) TryClaimIssueChatThread(_ context.Context, arg db.TryClaimIssueChatThreadParams) (db.IssueChatThread, error) {
	s.claimParams = arg
	if s.claimErr != nil {
		return db.IssueChatThread{}, s.claimErr
	}
	if s.winnerRoot != "" {
		return db.IssueChatThread{}, pgx.ErrNoRows
	}
	return db.IssueChatThread{
		WorkspaceID:    arg.WorkspaceID,
		InstallationID: arg.InstallationID,
		IssueID:        arg.IssueID,
		ChatID:         arg.ChatID,
		RootMessageID:  arg.RootMessageID,
	}, nil
}

// GetIssueChatThread must be able to return ErrNoRows too: a winner whose row
// vanished between the two statements leaves the caller with no anchor.
func (s *stubIssueThreadQueries) GetIssueChatThread(_ context.Context, key db.GetIssueChatThreadParams) (db.IssueChatThread, error) {
	if s.winnerRoot == "" {
		return db.IssueChatThread{}, pgx.ErrNoRows
	}
	return db.IssueChatThread{
		WorkspaceID:    key.WorkspaceID,
		InstallationID: key.InstallationID,
		IssueID:        key.IssueID,
		ChatID:         key.ChatID,
		RootMessageID:  s.winnerRoot,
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
	return db.Workspace{ID: id, Settings: s.settings}, nil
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

func TestResolveIssueThreadTarget(t *testing.T) {
	ctx := context.Background()
	issue := someUUID(1)
	inst := someUUID(2)
	ws := someUUID(3)

	base := issueThreadParams{
		WorkspaceID:    ws,
		InstallationID: inst,
		IssueID:        issue,
		ChatID:         "oc_chat",
		RootMessageID:  "om_trigger",
		ChatType:       string(ChatTypeP2P),
	}

	t.Run("direct chat with opt in claims the trigger as anchor", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings()}

		got, err := resolveIssueThreadTarget(ctx, q, base)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		want := ReplyTarget{MessageID: "om_trigger", InThread: true}
		if got != want {
			t.Fatalf("target = %+v, want %+v", got, want)
		}
		if q.claimParams.IssueID != issue || q.claimParams.InstallationID != inst {
			t.Fatalf("claim keyed by issue=%v installation=%v", q.claimParams.IssueID, q.claimParams.InstallationID)
		}
		if q.claimParams.WorkspaceID != ws || q.claimParams.ChatID != "oc_chat" {
			t.Fatalf("claim keyed by workspace=%v chat=%q", q.claimParams.WorkspaceID, q.claimParams.ChatID)
		}
	})

	t.Run("concurrent loser re-reads the winner's anchor", func(t *testing.T) {
		// The claim statement reports a conflict; only a FRESH read sees the row
		// the winner committed, which is why this must not be a CTE.
		q := &stubIssueThreadQueries{settings: enabledSettings(), winnerRoot: "om_winner"}
		params := base
		params.RootMessageID = "om_second_trigger"

		got, err := resolveIssueThreadTarget(ctx, q, params)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		want := ReplyTarget{MessageID: "om_winner", InThread: true}
		if got != want {
			t.Fatalf("target = %+v, want %+v", got, want)
		}
	})

	t.Run("winner row that vanished leaves no topic", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings()}
		q.winnerRoot = "" // conflict on claim, but nothing to read back
		q.claimErr = pgx.ErrNoRows

		got, err := resolveIssueThreadTarget(ctx, q, base)
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("err = %v, want ErrNoRows so the caller degrades", err)
		}
		if got != (ReplyTarget{}) {
			t.Fatalf("target = %+v, want zero", got)
		}
	})

	t.Run("opted-out workspace never claims", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: []byte(`{"feishu_issue_thread":{"enabled":false}}`)}

		got, err := resolveIssueThreadTarget(ctx, q, base)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if got != (ReplyTarget{}) {
			t.Fatalf("target = %+v, want zero", got)
		}
		if q.claimParams.RootMessageID != "" {
			t.Fatal("opted-out workspace must not write an anchor row")
		}
	})

	t.Run("group chat never claims", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings()}
		params := base
		params.ChatType = string(ChatTypeGroup)

		got, err := resolveIssueThreadTarget(ctx, q, params)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if got != (ReplyTarget{}) {
			t.Fatalf("target = %+v, want zero", got)
		}
		if q.claimParams.RootMessageID != "" {
			t.Fatal("group chat must not write an anchor row")
		}
	})

	t.Run("unknown chat type never claims", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings()}
		params := base
		params.ChatType = ""

		got, err := resolveIssueThreadTarget(ctx, q, params)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if got != (ReplyTarget{}) {
			t.Fatalf("target = %+v, want zero", got)
		}
	})

	t.Run("reply without an issue never claims", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings()}
		params := base
		params.IssueID = pgtype.UUID{}

		got, err := resolveIssueThreadTarget(ctx, q, params)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if got != (ReplyTarget{}) {
			t.Fatalf("target = %+v, want zero", got)
		}
	})

	t.Run("reply without a chat id never claims", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings()}
		params := base
		params.ChatID = ""

		got, err := resolveIssueThreadTarget(ctx, q, params)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if got != (ReplyTarget{}) {
			t.Fatalf("target = %+v, want zero", got)
		}
		if q.claimParams.RootMessageID != "" {
			t.Fatal("a chatless reply must not write an anchor row")
		}
	})

	t.Run("reply without a trigger message never claims", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings()}
		params := base
		params.RootMessageID = ""

		got, err := resolveIssueThreadTarget(ctx, q, params)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if got != (ReplyTarget{}) {
			t.Fatalf("target = %+v, want zero", got)
		}
	})
}

// TestIssueTopicTargetForArmsCleanupOnlyForAnchors guards the bug where the
// stale-anchor cleanup was wired to whatever target the caller ended up using,
// so recalling the USER's own trigger message deleted the issue's anchor and
// opened a second topic on the next reply.
func TestIssueTopicTargetForArmsCleanupOnlyForAnchors(t *testing.T) {
	ctx := context.Background()
	params := issueThreadParams{
		WorkspaceID:    someUUID(3),
		InstallationID: someUUID(2),
		IssueID:        someUUID(1),
		ChatID:         "oc_chat",
		RootMessageID:  "om_trigger",
		ChatType:       string(ChatTypeP2P),
	}
	patcher := &Patcher{cfg: PatcherConfig{Logger: discardLogger()}}
	patcher.cfg = patcher.cfg.withDefaults()

	t.Run("opted out returns no cleanup even though a fallback target exists", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: []byte(`{"feishu_issue_thread":{"enabled":false}}`)}
		patcher.queries = stubPatcherQueries{stubIssueThreadQueries: q}

		target, drop := patcher.issueTopicTargetFor(ctx, params)
		if target.MessageID != "" || drop != nil {
			t.Fatalf("target=%+v drop=%v, want zero and nil", target, drop != nil)
		}
		// The caller then falls back to the user's own trigger message. That
		// fallback must not arm cleanup.
		if len(q.deleteParams) != 0 {
			t.Fatal("no delete may be armed when the reply never entered an issue topic")
		}
	})

	t.Run("opted in arms cleanup for its own anchor only", func(t *testing.T) {
		q := &stubIssueThreadQueries{settings: enabledSettings()}
		patcher.queries = stubPatcherQueries{stubIssueThreadQueries: q}

		target, drop := patcher.issueTopicTargetFor(ctx, params)
		if target.MessageID != "om_trigger" || drop == nil {
			t.Fatalf("target=%+v drop=%v, want an anchor with cleanup", target, drop != nil)
		}
		drop()
		if len(q.deleteParams) != 1 {
			t.Fatalf("deleted %d anchors, want 1", len(q.deleteParams))
		}
		if got := q.deleteParams[0].ChatID; got != "oc_chat" {
			t.Fatalf("deleted anchor for chat %q, want oc_chat", got)
		}
	})
}

// TestSendWithThreadFallbackDropsStaleAnchor pins the self-healing path: a
// classified thread failure (recalled anchor, deleted topic) must run the
// cleanup so the next reply re-claims, while a non-classified failure must not.
func TestSendWithThreadFallbackDropsStaleAnchor(t *testing.T) {
	target := ReplyTarget{MessageID: "om_anchor", InThread: true}

	t.Run("recalled anchor is dropped and the reply still lands", func(t *testing.T) {
		dropped := 0
		var attempts []ReplyTarget
		err := sendWithThreadFallback(discardLogger(), "test", target, func(t ReplyTarget) error {
			attempts = append(attempts, t)
			if t.MessageID != "" {
				return &APIError{Op: "reply", Code: 230011, Msg: "message is recalled"}
			}
			return nil
		}, func() { dropped++ })
		if err != nil {
			t.Fatalf("fallback should succeed, got %v", err)
		}
		if dropped != 1 {
			t.Fatalf("anchor dropped %d times, want 1", dropped)
		}
		if len(attempts) != 2 || attempts[1].MessageID != "" {
			t.Fatalf("attempts = %+v, want a thread attempt then a chat-level retry", attempts)
		}
	})

	t.Run("transport failure keeps the anchor", func(t *testing.T) {
		dropped := 0
		err := sendWithThreadFallback(discardLogger(), "test", target, func(ReplyTarget) error {
			return &APIError{Op: "reply", Code: 99999, Msg: "rate limited"}
		}, func() { dropped++ })
		if err == nil {
			t.Fatal("non-classified failure must surface as an error")
		}
		if dropped != 0 {
			t.Fatalf("anchor dropped %d times on a transport failure, want 0", dropped)
		}
	})

	t.Run("successful topic reply drops nothing", func(t *testing.T) {
		dropped := 0
		if err := sendWithThreadFallback(discardLogger(), "test", target, func(ReplyTarget) error {
			return nil
		}, func() { dropped++ }); err != nil {
			t.Fatalf("send: %v", err)
		}
		if dropped != 0 {
			t.Fatalf("anchor dropped %d times on success, want 0", dropped)
		}
	})

	t.Run("callers without cleanup still work", func(t *testing.T) {
		if err := sendWithThreadFallback(discardLogger(), "test", target, func(t ReplyTarget) error {
			if t.MessageID != "" {
				return &APIError{Op: "reply", Code: 230019, Msg: "topic does not exist"}
			}
			return nil
		}); err != nil {
			t.Fatalf("fallback without cleanup: %v", err)
		}
	})
}
