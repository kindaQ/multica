package lark

import (
	"context"
	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"testing"
)

type steerDeliveryQueries struct {
	*fakePatcherQueries
	inputs   []db.TaskLiveInput
	delivery db.ChannelDelivery
}

func (q *steerDeliveryQueries) ListTaskLiveInputs(context.Context, pgtype.UUID) ([]db.TaskLiveInput, error) {
	return q.inputs, nil
}
func (q *steerDeliveryQueries) GetChannelDelivery(context.Context, pgtype.UUID) (db.ChannelDelivery, error) {
	return q.delivery, nil
}

func TestIssueSteerReplyDoesNotFanOut(t *testing.T) {
	parent := uuidFromString(t, "00000000-0000-0000-0000-000000000001")
	id := uuidFromString(t, "00000000-0000-0000-0000-000000000002")
	q := &steerDeliveryQueries{fakePatcherQueries: &fakePatcherQueries{}, inputs: []db.TaskLiveInput{{CommentID: parent, DeliveryID: id, Status: "delivered"}}, delivery: db.ChannelDelivery{ID: id}}
	p := &Patcher{queries: q}
	original := []db.ChannelDelivery{{DestinationChatID: pgtype.Text{String: "original group", Valid: true}}}
	got, err := p.liveInputReplyDeliveries(context.Background(), id, parent, original)
	if err != nil || len(got) != 1 || got[0].ID != id {
		t.Fatalf("wrong destination: %+v %v", got, err)
	}
	q.inputs[0].DeliveryID = pgtype.UUID{}
	got, err = p.liveInputReplyDeliveries(context.Background(), id, parent, original)
	if err != nil || len(got) != 0 {
		t.Fatalf("web input leaked to Feishu: %+v %v", got, err)
	}
	got, err = p.liveInputReplyDeliveries(context.Background(), id, id, original)
	if err != nil || len(got) != 1 || got[0].DestinationChatID.String != "original group" {
		t.Fatalf("original route changed: %+v %v", got, err)
	}
}
