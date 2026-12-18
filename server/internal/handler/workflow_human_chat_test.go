package handler

import (
	"context"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util"
	"testing"
)

func TestWorkflowLeaderChatApprovalUsesRealMessageWithoutCopyingComment(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	v := f.start(t, "requirement")
	step := v.Steps[0]
	f.running(t, step)
	s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	var err error
	v, err = s.Submit(ctx, ws, step.TaskID, step.ID, workflowSuccess())
	if err != nil {
		t.Fatal(err)
	}
	step = v.Steps[0]
	planner, err := s.Queries.GetAgent(ctx, parseUUID(f.planner))
	if err != nil {
		t.Fatal(err)
	}
	leader := f.f.Agent(t, "brain", util.UUIDToString(planner.RuntimeID))
	f.f.SquadMember(t, f.squad, "agent", leader, testutil.Cols{"role": "leader"})
	f.f.Exec(t, `UPDATE squad SET leader_id=$1 WHERE id=$2`, leader, f.squad)
	session := f.f.ChatSession(t, leader)
	task := f.f.Task(t, leader, testutil.Cols{"chat_session_id": session, "runtime_id": planner.RuntimeID, "status": "running"})
	message := f.f.Insert(t, "chat_message", testutil.Cols{"chat_session_id": session, "role": "user", "content": "Approve this requirement-only delivery"})
	assistant := f.f.Insert(t, "chat_message", testutil.Cols{"chat_session_id": session, "role": "assistant", "content": "Approved"})
	count := f.f.Count(t, `SELECT count(*) FROM comment WHERE issue_id=$1`, step.IssueID)
	p := service.WorkflowHumanResponse{StepID: step.ID, SourceChatMessageID: parseUUID(assistant), ExpectedVersion: step.ResultVersion, Intent: "approve"}
	if _, err = s.HumanResponse(ctx, ws, v.Instance.ID, parseUUID(task), pgtype.UUID{}, p); err == nil {
		t.Fatal("assistant text counted as human approval")
	}
	p.SourceChatMessageID = parseUUID(message)
	v, err = s.HumanResponse(ctx, ws, v.Instance.ID, parseUUID(task), pgtype.UUID{}, p)
	if err != nil || v.Instance.Status != "completed" {
		t.Fatalf("chat approval failed: %+v %v", v, err)
	}
	if f.f.Count(t, `SELECT count(*) FROM comment WHERE issue_id=$1`, step.IssueID) != count {
		t.Fatal("chat approval fabricated an issue comment")
	}
	if _, err = s.HumanResponse(ctx, ws, v.Instance.ID, parseUUID(task), pgtype.UUID{}, p); err != nil {
		t.Fatal("chat approval retry was not idempotent", err)
	}
}
