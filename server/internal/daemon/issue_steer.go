package daemon

import (
	"context"
	"fmt"
	"time"

	"github.com/multica-ai/multica/server/pkg/protocol"
)

func (c *Client) claimIssueSteer(ctx context.Context, taskID, inputID string) (protocol.IssueSteerClaimResponse, error) {
	var response protocol.IssueSteerClaimResponse
	err := c.postJSON(ctx, fmt.Sprintf("/api/daemon/tasks/%s/live-inputs/%s/claim", taskID, inputID), struct{}{}, &response)
	return response, err
}

func (c *Client) finishIssueSteer(ctx context.Context, taskID, inputID, status string) error {
	return c.postJSONWithRetry(ctx, fmt.Sprintf("/api/daemon/tasks/%s/live-inputs/%s/result", taskID, inputID), map[string]string{"status": status}, nil, defaultTerminalRetrySchedule)
}

func (d *Daemon) handleIssueSteer(parent context.Context, payload protocol.TaskSteerAvailablePayload) {
	if payload.InputID == "" || payload.ActiveTaskID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	claim, err := d.client.claimIssueSteer(ctx, payload.ActiveTaskID, payload.InputID)
	cancel()
	if err != nil || !claim.Claimed {
		// Never retry an ambiguous claim: another process may own this input.
		d.logger.Info("issue live input not claimed", "input_id", payload.InputID, "error", err)
		return
	}
	status := "unavailable"
	if value, ok := d.activeSessionControllers.Load(payload.ActiveTaskID); ok {
		if state, ok := value.(*activeSessionController); ok {
			if controller, ok := state.acquire(); ok {
				ctx, cancel := context.WithTimeout(parent, 20*time.Second)
				err = controller.Steer(ctx, claim.Content, payload.InputID)
				cancel()
				state.release()
				status = "delivered"
				if err != nil {
					status = "unknown"
				}
			}
		}
	}
	ctx, cancel = context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := d.client.finishIssueSteer(ctx, payload.ActiveTaskID, payload.InputID, status); err != nil {
		d.logger.Error("issue live input receipt failed", "input_id", payload.InputID, "status", status, "error", err)
	}
}
