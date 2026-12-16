-- name: CreateTaskLiveInput :one
INSERT INTO task_live_input (id, workspace_id, issue_id, agent_id, task_id, runtime_id, comment_id, receipt_comment_id, delivery_id, content)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
RETURNING *;

-- name: GetTaskLiveInput :one
SELECT * FROM task_live_input WHERE id = $1 AND task_id = $2;

-- name: SetTaskLiveInputDelivery :exec
UPDATE task_live_input SET delivery_id = $2 WHERE id = $1 AND status = 'pending';

-- name: ListTaskLiveInputs :many
SELECT * FROM task_live_input WHERE task_id = $1 ORDER BY created_at, id;

-- name: GetRunningIssueTasksForLiveInput :many
SELECT t.* FROM agent_task_queue t
JOIN issue i ON i.id = t.issue_id
WHERE t.issue_id = $1 AND t.agent_id = $2 AND i.workspace_id = $3 AND t.status = 'running';

-- name: ClaimTaskLiveInput :one
UPDATE task_live_input AS input SET status = 'delivering', updated_at = now()
WHERE input.id = $1 AND input.task_id = $2 AND input.status = 'pending'
  AND input.created_at > now() - interval '1 minute'
  AND EXISTS (SELECT 1 FROM agent_task_queue t WHERE t.id = input.task_id AND t.runtime_id = input.runtime_id AND t.status = 'running')
RETURNING input.*;

-- name: FinishTaskLiveInput :one
UPDATE task_live_input SET status = sqlc.arg(status), updated_at = now()
WHERE id = sqlc.arg(id) AND task_id = sqlc.arg(task_id)
  AND (status IN ('delivering', 'unknown') OR status = sqlc.arg(status))
RETURNING *;

-- name: ListExpiredTaskLiveInputs :many
SELECT * FROM task_live_input
WHERE status IN ('pending', 'delivering') AND updated_at < now() - interval '2 minutes'
ORDER BY updated_at LIMIT 100;

-- name: ExpireTaskLiveInput :one
UPDATE task_live_input SET status = CASE WHEN status = 'pending' THEN 'unavailable' ELSE 'unknown' END,
updated_at = now()
WHERE id = $1 AND status IN ('pending', 'delivering') AND updated_at < now() - interval '2 minutes'
RETURNING *;

-- name: TaskCanReplyToLiveInput :one
SELECT EXISTS (SELECT 1 FROM task_live_input
WHERE task_id = $1 AND comment_id = $2 AND status IN ('delivering', 'delivered', 'unknown'));
