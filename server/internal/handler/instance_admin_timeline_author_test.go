package handler

import (
	"net/http"
	"testing"

	"github.com/multica-ai/multica/server/internal/testutil"
)

// The client names members from the workspace member directory, and an
// instance administrator is in none of them — so an admin's comment renders
// as "Unknown" unless the server ships the name with the timeline entry.
// The flag is attribution only; the name is what makes the entry readable.
func TestListTimeline_NamesInstanceAdminAuthor(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}

	adminID := dbfx.User(t, "Instance Admin", "instance-admin-timeline@multica.test")
	dbfx.InsertNoID(t, "instance_admin", testutil.Cols{
		"email":   "instance-admin-timeline@multica.test",
		"user_id": adminID,
		"status":  "active",
	}, "user_id = $1", adminID)

	issueID := dbfx.Issue(t, "timeline names its instance admin author")
	adminCommentID := dbfx.Comment(t, issueID, "an admin remark", testutil.Cols{
		"author_type": "member",
		"author_id":   adminID,
	})
	memberCommentID := dbfx.Comment(t, issueID, "a colleague remark")

	resp := testutil.Call(t, testHandler.ListTimeline, testutil.WithURLParams(
		newRequest(http.MethodGet, "/api/issues/"+issueID+"/timeline", nil),
		"id", issueID,
	)).Want(http.StatusOK)

	var entries []TimelineEntry
	resp.JSON(&entries)

	byID := make(map[string]TimelineEntry, len(entries))
	for _, e := range entries {
		byID[e.ID] = e
	}

	adminEntry, ok := byID[adminCommentID]
	if !ok {
		t.Fatalf("comment %s missing from the timeline", adminCommentID)
	}
	if !adminEntry.AuthorIsInstanceAdmin {
		t.Fatalf("admin comment is not flagged as instance-admin authored: %+v", adminEntry)
	}
	if adminEntry.AuthorDisplayName != "Instance Admin" {
		t.Fatalf("admin comment author name = %q; want %q", adminEntry.AuthorDisplayName, "Instance Admin")
	}

	memberEntry, ok := byID[memberCommentID]
	if !ok {
		t.Fatalf("comment %s missing from the timeline", memberCommentID)
	}
	if memberEntry.AuthorIsInstanceAdmin {
		t.Fatalf("ordinary member comment is flagged as instance-admin authored: %+v", memberEntry)
	}
	if memberEntry.AuthorDisplayName != "" {
		t.Fatalf("ordinary member comment carries an author name %q; want none", memberEntry.AuthorDisplayName)
	}
}
