package handler

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestWorkflowReleaseViewer(t *testing.T) {
	f, other := newWorkflowFixture(t), newWorkflowFixture(t)
	active := f.publish(t)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "version: 1.0.0", "version: 2.0.0", 1)
	var draft db.WorkflowRelease
	testutil.Call(t, testHandler.PublishWorkflowRelease, f.request("POST", map[string]any{"yaml": f.bundle.YAML, "files": f.bundle.Files})).Want(201).JSON(&draft)
	var rows []struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	testutil.Call(t, testHandler.ListWorkflowReleases, f.request("GET", nil)).Want(200).JSON(&rows)
	if len(rows) != 2 || rows[0].ID != uuidToString(draft.ID) || rows[0].Enabled || !rows[1].Enabled {
		t.Fatalf("wrong active release: %+v", rows)
	}
	var view WorkflowReleaseView
	testutil.Call(t, testHandler.GetWorkflowRelease, withURLParam(f.request("GET", nil), "releaseId", uuidToString(active.ID))).Want(200).JSON(&view)
	if !view.Enabled || view.Definition.Entry != "requirement" || len(view.Definition.Stages) != 2 || len(view.Files) != 2 {
		t.Fatalf("incomplete release view: %+v", view)
	}
	var raw map[string]any
	testutil.Call(t, testHandler.GetWorkflowRelease, withURLParam(f.request("GET", nil), "releaseId", uuidToString(draft.ID))).Want(200).JSON(&raw)
	if raw["snapshot"] != nil || raw["bundle"] != nil || raw["enabled"] != false {
		t.Fatal("response exposes bundle or incorrect enabled state")
	}
	testutil.Call(t, testHandler.GetWorkflowRelease, withURLParam(other.request("GET", nil), "releaseId", uuidToString(active.ID))).Want(404)
	testutil.Call(t, testHandler.GetWorkflowRelease, withURLParam(f.request("GET", nil), "releaseId", "bad-id")).Want(400)
	// Keep the enabled release selectable beyond the recent-list limit.
	for i := 0; i < 101; i++ {
		f.f.Insert(t, "workflow_release", testutil.Cols{"id": uuid.NewString(), "workspace_id": f.ws, "name": "older-active", "version": fmt.Sprint(i), "content_hash": fmt.Sprint(i), "snapshot": testutil.Raw(`'{}'::jsonb`), "created_by": testUserID})
	}
	testutil.Call(t, testHandler.ListWorkflowReleases, f.request("GET", nil)).Want(200).JSON(&rows)
	enabled := 0
	for _, row := range rows {
		if row.Enabled {
			enabled++
			if row.ID != uuidToString(active.ID) {
				t.Fatal("incorrect enabled release")
			}
		}
	}
	if enabled != 1 || len(rows) != 101 {
		t.Fatalf("active release missing beyond limit: count=%d enabled=%d", len(rows), enabled)
	}
}
