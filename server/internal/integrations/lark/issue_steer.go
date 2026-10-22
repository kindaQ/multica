package lark

import (
	"context"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/service"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type liveInputQueries interface {
	ListTaskLiveInputs(context.Context, pgtype.UUID) ([]db.TaskLiveInput, error)
	GetChannelDelivery(context.Context, pgtype.UUID) (db.ChannelDelivery, error)
}

// Steered replies use their own source. They never replace the original task
// destination or fan out to other users who happen to steer the same task.
func (p *Patcher) liveInputReplyDeliveries(ctx context.Context, taskID, parentID pgtype.UUID, original []db.ChannelDelivery) ([]db.ChannelDelivery, error) {
	q, ok := p.queries.(liveInputQueries)
	if !ok || !parentID.Valid {
		return original, nil
	}
	inputs, err := q.ListTaskLiveInputs(ctx, taskID)
	if err != nil {
		return nil, err
	}
	for _, input := range inputs {
		if input.CommentID != parentID {
			continue
		}
		if !input.DeliveryID.Valid || (input.Status != "delivering" && input.Status != "delivered" && input.Status != "unknown") {
			return nil, nil
		}
		delivery, err := q.GetChannelDelivery(ctx, input.DeliveryID)
		if err != nil {
			return nil, err
		}
		return []db.ChannelDelivery{delivery}, nil
	}
	return original, nil
}

func (p *Patcher) processLiveInputReceipt(ctx context.Context, e events.Event) error {
	input, ok := e.Payload.(db.TaskLiveInput)
	if !ok || !input.DeliveryID.Valid {
		return nil
	}
	q, ok := p.queries.(liveInputQueries)
	if !ok {
		return nil
	}
	dq, ok := p.queries.(deliveryQueries)
	if !ok {
		return nil
	}
	delivery, err := q.GetChannelDelivery(ctx, input.DeliveryID)
	if err != nil {
		return err
	}
	return p.sendDeliveryMessage(ctx, dq, delivery, input.CommentID, "steer:"+uuidString(input.ID)+":"+input.Status, service.IssueSteerReceipt(input.Status), "", "")
}
