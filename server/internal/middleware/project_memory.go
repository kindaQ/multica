package middleware

import (
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
)

// MemoryTaskAccess limits background consolidation tokens at the HTTP boundary.
func MemoryTaskAccess(q *db.Queries) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Actor-Source") == "task_token" {
				var id pgtype.UUID
				if id.Scan(r.Header.Get("X-Task-ID")) != nil {
					http.Error(w, "invalid task", 403)
					return
				}
				task, err := q.GetAgentTask(r.Context(), id)
				if err != nil {
					http.Error(w, "task unavailable", 503)
					return
				}
				if c, ok := projectmemory.ParseRun(task.Context); ok {
					prefix := "/api/projects/" + c.ProjectID + "/memories"
					shared := "/api/workspaces/" + c.WorkspaceID + "/shared-memories"
					allowedProject := c.ProjectID != "" && (r.URL.Path == prefix || strings.HasPrefix(r.URL.Path, prefix+"/"))
					allowedShared := r.URL.Path == shared || strings.HasPrefix(r.URL.Path, shared+"/")
					if !allowedProject && !allowedShared {
						http.Error(w, "memory task only permits scoped memory operations", 403)
						return
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
