package handler

import (
	"context"
	"log/slog"
	"time"
)

func (h *Handler) RunWorkflowNotifications(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		for range 20 {
			found, err := h.WorkflowService.DeliverNotification(ctx, nil)
			if err != nil {
				slog.Warn("workflow notification outbox failed", "error", err)
				break
			}
			if !found {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
