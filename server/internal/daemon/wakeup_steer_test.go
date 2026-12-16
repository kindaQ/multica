package daemon

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/multica-ai/multica/server/pkg/protocol"
)

type steerRoundTripper func(*http.Request) (*http.Response, error)

func (f steerRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type recordingSessionController struct {
	calls atomic.Int32
	text  string
	id    string
}

func (c *recordingSessionController) Steer(_ context.Context, text, clientMessageID string) error {
	c.calls.Add(1)
	c.text = text
	c.id = clientMessageID
	return nil
}

func TestHandleTaskSteerAvailableSteersOnceAndRetiresCarrier(t *testing.T) {
	var callbacks atomic.Int32
	client := NewClient("http://daemon.test")
	client.client.Transport = steerRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/daemon/tasks/carrier-1/steer-complete" {
			t.Fatalf("unexpected callback %s %s", r.Method, r.URL.Path)
		}
		callbacks.Add(1)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"status":"steered"}`)),
			Header:     make(http.Header),
		}, nil
	})
	controller := &recordingSessionController{}
	d := &Daemon{client: client, logger: slog.Default()}
	d.activeSessionControllers.Store("active-1", newActiveSessionController(controller))
	payload := protocol.TaskSteerAvailablePayload{
		RuntimeID:       "runtime-1",
		ActiveTaskID:    "active-1",
		CarrierTaskID:   "carrier-1",
		ClientMessageID: "message-1",
		Content:         "please include the new constraint",
	}

	d.handleTaskSteerAvailable(context.Background(), payload)
	d.handleTaskSteerAvailable(context.Background(), payload)

	if got := controller.calls.Load(); got != 1 {
		t.Fatalf("steer calls = %d, want 1", got)
	}
	if controller.text != payload.Content || controller.id != payload.ClientMessageID {
		t.Fatalf("steer payload = (%q, %q)", controller.text, controller.id)
	}
	if got := callbacks.Load(); got != 1 {
		t.Fatalf("retirement callbacks = %d, want 1", got)
	}
}

func TestHandleTaskSteerAvailableLeavesCarrierQueuedWithoutController(t *testing.T) {
	var callbacks atomic.Int32
	client := NewClient("http://daemon.test")
	client.client.Transport = steerRoundTripper(func(*http.Request) (*http.Response, error) {
		callbacks.Add(1)
		return nil, nil
	})
	d := &Daemon{client: client, logger: slog.Default()}

	d.handleTaskSteerAvailable(context.Background(), protocol.TaskSteerAvailablePayload{
		ActiveTaskID:  "already-finished",
		CarrierTaskID: "carrier-1",
		Content:       "keep me queued",
	})

	if got := callbacks.Load(); got != 0 {
		t.Fatalf("callbacks = %d, want 0", got)
	}
	if _, stillMarked := d.steeringCarriers.Load("carrier-1"); stillMarked {
		t.Fatal("failed steer must remain eligible for a later hint")
	}
}
