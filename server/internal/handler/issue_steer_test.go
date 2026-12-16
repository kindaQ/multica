package handler

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/integrations/channel"
	"github.com/multica-ai/multica/server/internal/integrations/channel/engine"
	"github.com/multica-ai/multica/server/internal/integrations/lark"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

type issueSteerNotifier struct {
	inputs []protocol.TaskSteerAvailablePayload
	queued int
}

func TestIssueSteerFeishuIngressPreservesDestinationWithoutEnqueue(t *testing.T) {
	ctx := context.Background()
	runtime := dbfx.Runtime(t, "feishu-steer", testutil.Cols{"provider": "codex", "metadata": testutil.Raw(`'{"capabilities":["issue-steer-v1"]}'::jsonb`)})
	agent := dbfx.Agent(t, "feishu-steer", runtime)
	issue := dbfx.Issue(t, "feishu-steer")
	task := dbfx.Task(t, agent, testutil.Cols{"issue_id": issue, "runtime_id": runtime, "status": "running"})
	installation := dbfx.Insert(t, "channel_installation", testutil.Cols{"workspace_id": testWorkspaceID, "installer_user_id": testUserID, "agent_id": agent, "target_type": "agent", "target_id": agent, "channel_type": "feishu", "config": testutil.Raw(`'{"app_id":"steer_ingress_test"}'::jsonb`)})
	dbfx.Cleanup(t, "DELETE FROM channel_delivery WHERE issue_id=$1", issue)
	dbfx.Cleanup(t, "DELETE FROM task_live_input WHERE issue_id=$1", issue)
	notifier := &issueSteerNotifier{}
	previous := testHandler.TaskService.Wakeup
	testHandler.TaskService.Wakeup = notifier
	t.Cleanup(func() { testHandler.TaskService.Wakeup = previous })
	ingester := lark.NewIssueIngester(testHandler.Queries, testPool, testHandler.TaskService, nil, nil, nil)
	result, err := ingester.IngestIssueMessage(ctx, engine.IssueIngressParams{
		IssueID:      parseUUID(issue),
		Installation: engine.ResolvedInstallation{ID: parseUUID(installation), WorkspaceID: parseUUID(testWorkspaceID), AgentID: parseUUID(agent)},
		Sender:       engine.ResolvedIdentity{UserID: parseUUID(testUserID)},
		Message: channel.InboundMessage{
			Text: "quoted context", CommandText: "/steer new request", MessageID: "om_steer", Source: channel.Source{ChatID: "oc_steer"},
			Raw: []byte(`{"ChatType":"group","AddressedToBot":true,"CommandBody":"/steer new request","SelectedDiscussion":"产品补充 /fresh"}`),
		},
	})
	if err != nil || result.ControlMessage == "" || result.TaskID != parseUUID(task) {
		t.Fatalf("ingest=%+v err=%v", result, err)
	}
	if notifier.queued != 0 || len(notifier.inputs) != 1 {
		t.Fatalf("notifier=%+v", notifier)
	}
	inputs, err := testHandler.Queries.ListTaskLiveInputs(ctx, parseUUID(task))
	if err != nil || len(inputs) != 1 || inputs[0].Content != "new request"+protocol.FeishuDiscussionBlock("产品补充 /fresh") {
		t.Fatalf("inputs=%+v err=%v", inputs, err)
	}
	delivery, err := testHandler.Queries.GetChannelDelivery(ctx, inputs[0].DeliveryID)
	if err != nil || delivery.TaskID.Valid || delivery.DestinationChatID.String != "oc_steer" || delivery.DestinationMessageID.String != "om_steer" {
		t.Fatalf("delivery=%+v err=%v", delivery, err)
	}
	var count int
	dbfx.QueryRow(t, "SELECT count(*) FROM agent_task_queue WHERE issue_id=$1", issue).Scan(&count)
	if count != 1 {
		t.Fatalf("created extra tasks: %d", count)
	}
}

func (n *issueSteerNotifier) NotifyTaskAvailable(string, string) { n.queued++ }
func (n *issueSteerNotifier) NotifyTaskSteerAvailable(p protocol.TaskSteerAvailablePayload) {
	n.inputs = append(n.inputs, p)
}

func TestIssueSteerCommentKeepsTaskAndReplySource(t *testing.T) {
	for _, supported := range []bool{false, true} {
		t.Run(fmt.Sprint(supported), func(t *testing.T) {
			ctx := context.Background()
			metadata := `'{"capabilities":["codex-steer-v1"]}'::jsonb`
			if supported {
				metadata = `'{"capabilities":["codex-steer-v1","issue-steer-v1"]}'::jsonb`
			}
			runtime := dbfx.Runtime(t, "steer runtime", testutil.Cols{"provider": "codex", "metadata": testutil.Raw(metadata)})
			agent := dbfx.Agent(t, "steer-agent", runtime)
			issueID := dbfx.Issue(t, "live input", testutil.Cols{"assignee_type": "agent", "assignee_id": agent})
			originalComment := dbfx.Comment(t, issueID, "original request")
			taskID := dbfx.Task(t, agent, testutil.Cols{"issue_id": issueID, "runtime_id": runtime, "status": "running", "trigger_comment_id": originalComment})
			dbfx.Cleanup(t, "DELETE FROM task_live_input WHERE issue_id=$1", issueID)
			notifier := &issueSteerNotifier{}
			previous := testHandler.TaskService.Wakeup
			testHandler.TaskService.Wakeup = notifier
			t.Cleanup(func() { testHandler.TaskService.Wakeup = previous })
			req := withURLParam(newRequest("POST", "/api/issues/"+issueID+"/comments", map[string]any{"content": "/steer stop after the current tool"}), "id", issueID)
			var comment CommentResponse
			testutil.Call(t, testHandler.CreateComment, req).Want(201).JSON(&comment)
			var count int
			dbfx.QueryRow(t, "SELECT count(*) FROM agent_task_queue WHERE issue_id=$1", issueID).Scan(&count)
			if count != 1 || notifier.queued != 0 {
				t.Fatalf("created task: count=%d queued=%d", count, notifier.queued)
			}
			if !supported {
				if len(notifier.inputs) != 0 {
					t.Fatal("sent new protocol to old daemon")
				}
				var receipt string
				dbfx.QueryRow(t, "SELECT content FROM comment WHERE parent_id=$1 AND author_type='system'", comment.ID).Scan(&receipt)
				if !strings.Contains(receipt, "不支持") {
					t.Fatal(receipt)
				}
				return
			}
			if len(notifier.inputs) != 1 {
				t.Fatalf("inputs=%d", len(notifier.inputs))
			}
			p := notifier.inputs[0]
			if p.ActiveTaskID != taskID || p.CarrierTaskID != "" {
				t.Fatalf("wrong target: %+v", p)
			}
			claim, err := testHandler.TaskService.ClaimIssueSteer(ctx, parseUUID(taskID), parseUUID(p.InputID))
			if err != nil || !claim.Claimed || !strings.Contains(claim.Content, comment.ID) {
				t.Fatalf("claim=%+v err=%v", claim, err)
			}
			claim2, err := testHandler.TaskService.ClaimIssueSteer(ctx, parseUUID(taskID), parseUUID(p.InputID))
			if err != nil || claim2.Claimed {
				t.Fatalf("duplicate claim: %+v %v", claim2, err)
			}
			if err := testHandler.TaskService.FinishIssueSteer(ctx, parseUUID(taskID), parseUUID(p.InputID), "delivered"); err != nil {
				t.Fatal(err)
			}
			reply := withURLParam(newRequest("POST", "/api/issues/"+issueID+"/comments", map[string]any{"content": "received", "parent_id": comment.ID}), "id", issueID)
			reply.Header.Set("X-Agent-ID", agent)
			reply.Header.Set("X-Task-ID", taskID)
			testutil.Call(t, testHandler.CreateComment, reply).Want(201)
			row, err := testHandler.Queries.GetAgentTask(ctx, parseUUID(taskID))
			if err != nil || row.Status != "running" || row.TriggerCommentID != parseUUID(originalComment) {
				t.Fatalf("original task changed: %+v %v", row, err)
			}
			allowed, err := testHandler.Queries.TaskCanReplyToLiveInput(ctx, db.TaskCanReplyToLiveInputParams{TaskID: parseUUID(taskID), CommentID: parseUUID(comment.ID)})
			if err != nil || !allowed {
				t.Fatalf("source not permitted: %v %v", allowed, err)
			}
		})
	}
}

func TestIssueSteerExpiredAndEndedInputsAreNotReplayed(t *testing.T) {
	ctx := context.Background()
	runtime := dbfx.Runtime(t, "steer runtime")
	agent := dbfx.Agent(t, "steer-agent-expiry", runtime)
	issue := dbfx.Issue(t, "expiry")
	task := dbfx.Task(t, agent, testutil.Cols{"issue_id": issue, "runtime_id": runtime, "status": "completed"})
	for _, status := range []string{"pending", "delivering"} {
		comment := dbfx.Comment(t, issue, "/steer input")
		receipt := dbfx.Comment(t, issue, "pending")
		id := dbfx.Insert(t, "task_live_input", testutil.Cols{"id": testutil.Raw("gen_random_uuid()"), "workspace_id": testWorkspaceID, "issue_id": issue, "agent_id": agent, "task_id": task, "runtime_id": runtime, "comment_id": comment, "receipt_comment_id": receipt, "content": "input", "status": status, "created_at": testutil.Raw("now()-interval '5 minutes'"), "updated_at": testutil.Raw("now()-interval '5 minutes'")})
		claim, err := testHandler.TaskService.ClaimIssueSteer(ctx, parseUUID(task), parseUUID(id))
		if err != nil || claim.Claimed {
			t.Fatalf("ended task claim: %+v %v", claim, err)
		}
		if err := testHandler.TaskService.ExpireIssueSteerReceipts(ctx); err != nil {
			t.Fatal(err)
		}
		row, err := testHandler.Queries.GetTaskLiveInput(ctx, db.GetTaskLiveInputParams{ID: parseUUID(id), TaskID: parseUUID(task)})
		want := "unavailable"
		if status == "delivering" {
			want = "unknown"
		}
		if err != nil || row.Status != want {
			t.Fatalf("expired state %s, %v", row.Status, err)
		}
	}
}

func TestIssueSteerCompletionNeverRequeuesInput(t *testing.T) {
	for _, state := range []string{"pending", "delivering", "delivered", "unknown", "unavailable", "unsupported"} {
		t.Run(state, func(t *testing.T) {
			ctx := context.Background()
			capabilities := `'{"capabilities":["issue-steer-v1"]}'::jsonb`
			if state == "unsupported" {
				capabilities = `'{}'::jsonb`
			}
			runtime := dbfx.Runtime(t, "steer completion", testutil.Cols{"provider": "codex", "metadata": testutil.Raw(capabilities)})
			agent := dbfx.Agent(t, "steer completion", runtime)
			issue := dbfx.Issue(t, "steer completion", testutil.Cols{"assignee_type": "agent", "assignee_id": agent})
			task := dbfx.Task(t, agent, testutil.Cols{"issue_id": issue, "runtime_id": runtime, "status": "running"})
			dbfx.Cleanup(t, "DELETE FROM task_live_input WHERE issue_id=$1", issue)
			notifier := &issueSteerNotifier{}
			previous := testHandler.TaskService.Wakeup
			testHandler.TaskService.Wakeup = notifier
			t.Cleanup(func() { testHandler.TaskService.Wakeup = previous })
			req := withURLParam(newRequest("POST", "/api/issues/"+issue+"/comments", map[string]any{"content": "/steer change the requested city"}), "id", issue)
			testutil.Call(t, testHandler.CreateComment, req).Want(201)
			if state != "unsupported" {
				if len(notifier.inputs) != 1 {
					t.Fatalf("expected live input, got %+v", notifier)
				}
				inputID := parseUUID(notifier.inputs[0].InputID)
				if state != "pending" {
					claim, err := testHandler.TaskService.ClaimIssueSteer(ctx, parseUUID(task), inputID)
					if err != nil || !claim.Claimed {
						t.Fatalf("claim=%+v err=%v", claim, err)
					}
					if state != "delivering" {
						if err := testHandler.TaskService.FinishIssueSteer(ctx, parseUUID(task), inputID, state); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			complete := withURLParam(newDaemonTokenRequest("POST", "/api/daemon/tasks/"+task+"/complete", map[string]any{"output": "done"}, testWorkspaceID, "legit-daemon"), "taskId", task)
			testutil.Call(t, testHandler.CompleteTask, complete).Want(200)
			var count int
			dbfx.QueryRow(t, "SELECT count(*) FROM agent_task_queue WHERE issue_id=$1", issue).Scan(&count)
			if count != 1 || pendingTaskCountForAgentIssue(t, issue, agent) != 0 {
				t.Fatalf("completion replayed /steer: tasks=%d", count)
			}
		})
	}
}
