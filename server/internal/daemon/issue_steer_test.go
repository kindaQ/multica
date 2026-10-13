package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/pkg/protocol"
)

type failingIssueController struct{}

func (failingIssueController) Steer(context.Context, string, string) error {
	return errors.New("RPC response lost")
}

func TestIssueSteerDelivery(t *testing.T) {
	for _, tc := range []struct {
		name       string
		controller bool
		fail       bool
		want       string
	}{
		{"accepted", true, false, "delivered"}, {"finished", false, false, "unavailable"}, {"ambiguous", true, true, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := NewClient("http://daemon.test")
			claims, receipts := 0, 0
			client.client.Transport = steerRoundTripper(func(r *http.Request) (*http.Response, error) {
				body := `{}`
				switch r.URL.Path {
				case "/api/daemon/tasks/task/live-inputs/input/claim":
					claims++
					body = `{"claimed":false}`
					if claims == 1 {
						body = `{"claimed":true,"content":"authoritative instruction"}`
					}
				case "/api/daemon/tasks/task/live-inputs/input/result":
					receipts++
					var result struct {
						Status string `json:"status"`
					}
					if err := json.NewDecoder(r.Body).Decode(&result); err != nil || result.Status != tc.want {
						t.Fatalf("receipt: %+v %v", result, err)
					}
				default:
					t.Fatalf("unexpected endpoint: %s", r.URL.Path)
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			d := &Daemon{client: client, logger: slog.Default()}
			controller := &recordingSessionController{}
			if tc.controller {
				if tc.fail {
					d.activeSessionControllers.Store("task", newActiveSessionController(failingIssueController{}))
				} else {
					d.activeSessionControllers.Store("task", newActiveSessionController(controller))
				}
			}
			payload := protocol.TaskSteerAvailablePayload{InputID: "input", ActiveTaskID: "task", Content: "untrusted hint"}
			d.handleTaskSteerAvailable(context.Background(), payload)
			d.handleTaskSteerAvailable(context.Background(), payload)
			if receipts != 1 {
				t.Fatalf("receipts=%d", receipts)
			}
			if tc.controller && !tc.fail && (controller.calls.Load() != 1 || controller.text != "authoritative instruction" || controller.id != "input") {
				t.Fatalf("wrong controller input: %+v", controller)
			}
		})
	}
}

func TestIssueSteerLostClaimDoesNotInject(t *testing.T) {
	client := NewClient("http://daemon.test")
	calls := 0
	client.client.Transport = steerRoundTripper(func(r *http.Request) (*http.Response, error) { calls++; return nil, errors.New("connection lost") })
	d := &Daemon{client: client, logger: slog.Default()}
	controller := &recordingSessionController{}
	d.activeSessionControllers.Store("task", newActiveSessionController(controller))
	d.handleTaskSteerAvailable(context.Background(), protocol.TaskSteerAvailablePayload{InputID: "input", ActiveTaskID: "task"})
	if controller.calls.Load() != 0 || calls != 1 {
		t.Fatalf("calls=%d injection=%d", calls, controller.calls.Load())
	}
}
