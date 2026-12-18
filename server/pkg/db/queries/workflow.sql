-- name: CreateWorkflowRelease :one
INSERT INTO workflow_release (id, workspace_id, name, version, content_hash, snapshot, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (workspace_id, name, version) DO UPDATE SET content_hash = workflow_release.content_hash
RETURNING *;

-- name: GetWorkflowRelease :one
SELECT * FROM workflow_release WHERE workspace_id = $1 AND id = $2;

-- name: ListWorkflowReleases :many
SELECT id, workspace_id, name, version, content_hash, created_by, created_at FROM workflow_release WHERE workspace_id = $1 ORDER BY created_at DESC, id DESC LIMIT 100;

-- name: EnableWorkflowRelease :one
INSERT INTO workflow_workspace (workspace_id, release_id) VALUES ($1, $2)
ON CONFLICT (workspace_id) DO UPDATE SET release_id = EXCLUDED.release_id, updated_at = now()
RETURNING *;

-- name: GetEnabledWorkflowRelease :one
SELECT r.* FROM workflow_release r JOIN workflow_workspace w ON w.release_id = r.id AND w.workspace_id = r.workspace_id
WHERE r.workspace_id = $1;

-- name: HasWorkflowLegacyActiveTasks :one
SELECT EXISTS (
  SELECT 1 FROM agent_task_queue t JOIN agent a ON a.id=t.agent_id
  WHERE a.workspace_id=$1 AND t.status IN ('queued','dispatched','running','deferred','waiting_local_directory')
    AND NOT EXISTS (SELECT 1 FROM workflow_step s WHERE s.workspace_id=$1 AND s.task_id=t.id)
);

-- name: ListWorkflowSquadsForAgent :many
SELECT DISTINCT s.* FROM squad s JOIN squad_member m ON m.squad_id=s.id
WHERE s.workspace_id=$1 AND s.archived_at IS NULL AND m.member_type='agent' AND m.member_id=$2;

-- name: CreateWorkflowInstance :one
INSERT INTO workflow_instance (id, workspace_id, release_id, root_issue_id, issue_id, squad_id, request_key, request_body, options, status, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING *;

-- name: GetWorkflowInstance :one
SELECT * FROM workflow_instance WHERE workspace_id = $1 AND id = $2;

-- name: LockWorkflowInstance :one
SELECT * FROM workflow_instance WHERE workspace_id = $1 AND id = $2 FOR UPDATE;

-- name: GetWorkflowInstanceByRequest :one
SELECT * FROM workflow_instance WHERE workspace_id = $1 AND request_key = $2;

-- name: GetWorkflowInstanceByIssue :one
SELECT * FROM workflow_instance WHERE workspace_id = $1 AND issue_id = $2;

-- name: ListWorkflowInstances :many
SELECT * FROM workflow_instance WHERE workspace_id = $1 ORDER BY created_at DESC, id DESC LIMIT 100;

-- name: UpdateWorkflowInstance :one
UPDATE workflow_instance SET status = $3, current_step_id = $4, revision = revision + 1, updated_at = now()
WHERE workspace_id = $1 AND id = $2 RETURNING *;

-- name: CreateWorkflowStep :one
INSERT INTO workflow_step (id, workspace_id, instance_id, stage_key, issue_id, task_id, agent_id, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING *;

-- name: UpdateWorkflowOptions :one
UPDATE workflow_instance SET options=$3, revision=revision+1, updated_at=now()
WHERE workspace_id=$1 AND id=$2 RETURNING *;

-- name: DeferWorkflowEntryTask :one
UPDATE agent_task_queue SET status='deferred', fire_at=$3,
context=COALESCE(context,'{}'::jsonb)||'{"channel_issue_media_pending":true}'::jsonb
WHERE id=$1 AND issue_id=$2 AND status='queued' RETURNING *;

-- name: LockWorkflowRootIssue :one
SELECT id FROM issue WHERE workspace_id=$1 AND id=$2 FOR UPDATE;

-- name: ResumeWorkflowActionStep :one
UPDATE workflow_step SET task_id=$3, agent_id=$4, status='awaiting_actions', updated_at=now()
WHERE workspace_id=$1 AND id=$2 RETURNING *;

-- name: RebindWorkflowActions :exec
UPDATE workflow_action SET task_id=$3,
resume_generation=CASE WHEN status IN ('failed','missing_capability') THEN resume_generation+1 ELSE resume_generation END,
status=CASE WHEN status IN ('failed','missing_capability') THEN 'pending' ELSE status END,
receipt=CASE WHEN status IN ('failed','missing_capability') THEN NULL ELSE receipt END,
attempts=CASE WHEN status IN ('failed','missing_capability') THEN 0 ELSE attempts END,
updated_at=now() WHERE workspace_id=$1 AND step_id=$2;

-- name: GetWorkflowStep :one
SELECT * FROM workflow_step WHERE workspace_id = $1 AND id = $2;

-- name: GetWorkflowStepByTask :one
SELECT * FROM workflow_step WHERE workspace_id = $1 AND task_id = $2;

-- name: ListWorkflowSteps :many
SELECT * FROM workflow_step WHERE workspace_id = $1 AND instance_id = $2 ORDER BY created_at, id;

-- name: UpdateWorkflowStepResult :one
UPDATE workflow_step SET status = $3, result = $4, submitted_result=COALESCE(submitted_result,$4), result_version = $5, source_comment_id = $6, updated_at = now()
WHERE workspace_id = $1 AND id = $2 RETURNING *;

-- name: UpdateWorkflowStepStatus :one
UPDATE workflow_step SET status = $3, approval_comment_id = $4, updated_at = now()
WHERE workspace_id = $1 AND id = $2 RETURNING *;

-- name: RecoverWorkflowStep :one
UPDATE workflow_step SET task_id = $3, agent_id = $4, recovery_count = recovery_count + 1, updated_at = now()
WHERE workspace_id = $1 AND id = $2 AND recovery_count = 0 AND result IS NULL RETURNING *;

-- name: CreateWorkflowEvent :one
INSERT INTO workflow_event (id, workspace_id, instance_id, step_id, event_type, source_task_id, source_comment_id, payload)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING *;

-- name: ListWorkflowEvents :many
SELECT * FROM workflow_event WHERE workspace_id = $1 AND instance_id = $2 ORDER BY created_at DESC, id DESC LIMIT 200;

-- name: HasWorkflowEntryStarted :one
SELECT EXISTS(SELECT 1 FROM workflow_event WHERE workspace_id=$1 AND instance_id=$2 AND event_type='entry_started');

-- name: CreateWorkflowNotification :one
INSERT INTO workflow_notification (id, workspace_id, instance_id, step_id, issue_id, agent_id, task_id, comment_id, content, post, image_installation_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING *;

-- name: ListPendingWorkflowNotifications :many
SELECT * FROM workflow_notification
WHERE status = 'pending' AND available_at <= now() ORDER BY available_at LIMIT 20 FOR UPDATE SKIP LOCKED;

-- name: ClaimWorkflowNotification :one
WITH candidate AS (
    SELECT id FROM workflow_notification
    WHERE status IN ('pending', 'sending') AND available_at <= now()
    ORDER BY available_at, id LIMIT 1 FOR UPDATE SKIP LOCKED
)
UPDATE workflow_notification n SET status='sending', available_at=now()+interval '2 minutes'
FROM candidate c WHERE n.id=c.id RETURNING n.*;

-- name: ListWorkflowNotifications :many
SELECT * FROM workflow_notification WHERE workspace_id=$1 AND instance_id=$2 ORDER BY created_at, id;

-- name: UpdateWorkflowNotification :exec
UPDATE workflow_notification SET status = $3, attempts = attempts + 1, last_error = $4, available_at = $5
WHERE workspace_id = $1 AND id = $2;

-- name: CreateWorkflowAction :one
INSERT INTO workflow_action (id, workspace_id, instance_id, step_id, task_id, action_name, spec)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING *;

-- name: ListWorkflowActions :many
SELECT * FROM workflow_action WHERE workspace_id = $1 AND step_id = $2 ORDER BY created_at, id;

-- name: UpdateWorkflowAction :one
UPDATE workflow_action SET status = $3, receipt = $4, attempts = attempts + $5, updated_at = now()
WHERE workspace_id = $1 AND id = $2 RETURNING *;

-- name: SetWorkflowIssueOwner :one
UPDATE issue SET assignee_type = 'agent', assignee_id = $3, revision = revision + 1, updated_at = now()
WHERE workspace_id = $1 AND id = $2 RETURNING *;

-- name: LockWorkflowWorkspace :one
SELECT id FROM workspace WHERE id = $1 FOR UPDATE;

-- name: ListWorkflowCurrentStepsForTask :many
SELECT s.* FROM workflow_step s
JOIN workflow_instance i ON i.current_step_id = s.id AND i.workspace_id = s.workspace_id
JOIN agent_task_queue t ON t.issue_id = s.issue_id AND t.agent_id = s.agent_id
WHERE s.workspace_id = $1 AND t.id = $2 AND i.status NOT IN ('completed', 'cancelled');

-- name: IsManagedWorkflowTask :one
SELECT EXISTS(SELECT 1 FROM workflow_step WHERE task_id=$1)
    OR EXISTS(SELECT 1 FROM workflow_event WHERE source_task_id=$1) AS managed;

-- name: ListWorkflowTerminalSteps :many
SELECT s.* FROM workflow_step s
JOIN workflow_instance i ON i.workspace_id=s.workspace_id AND i.current_step_id=s.id
JOIN agent_task_queue t ON t.id=s.task_id
WHERE i.status IN ('running','awaiting_actions','revision_pending')
  AND t.status IN ('completed','failed','cancelled')
ORDER BY s.updated_at, s.id LIMIT 100;

-- name: GetWorkflowRetryChild :one
SELECT t.* FROM agent_task_queue t JOIN agent a ON a.id=t.agent_id
WHERE a.workspace_id=$1 AND t.retry_of_task_id=$2
ORDER BY t.created_at DESC, t.id DESC LIMIT 1;

-- name: GetWorkflowRetryAncestorStep :one
WITH RECURSIVE lineage AS (
    SELECT t.id,t.retry_of_task_id,0 AS depth FROM agent_task_queue t
    JOIN agent a ON a.id=t.agent_id WHERE a.workspace_id=$1 AND t.id=$2
    UNION ALL
    SELECT t.id,t.retry_of_task_id,l.depth+1 FROM agent_task_queue t
    JOIN lineage l ON t.id=l.retry_of_task_id WHERE l.depth<20
)
SELECT s.* FROM workflow_step s JOIN lineage l ON l.id=s.task_id
JOIN workflow_instance i ON i.workspace_id=s.workspace_id AND i.current_step_id=s.id
WHERE s.workspace_id=$1 ORDER BY l.depth LIMIT 1;

-- name: RebindWorkflowRetryTask :one
UPDATE workflow_step SET task_id=$3, updated_at=now()
WHERE workspace_id=$1 AND id=$2 AND result IS NULL RETURNING *;

-- name: HasWorkflowRunnablePeer :one
SELECT EXISTS(SELECT 1 FROM agent_task_queue
WHERE issue_id=$1 AND agent_id=$2 AND id<>$3
  AND status IN ('queued','dispatched','running','waiting_local_directory','deferred')) AS present;

-- name: ListWorkflowInstancesForIssue :many
SELECT * FROM workflow_instance WHERE workspace_id=$1 AND (issue_id=$2 OR root_issue_id=$2);

-- name: DeleteWorkflowDataForIssue :exec
WITH targets AS (SELECT wi.id, wi.issue_id FROM workflow_instance wi WHERE wi.workspace_id=$1 AND (wi.issue_id=$2 OR wi.root_issue_id=$2)),
actions AS (DELETE FROM workflow_action a WHERE a.workspace_id=$1 AND a.instance_id IN (SELECT id FROM targets)),
notifications AS (DELETE FROM workflow_notification n WHERE n.workspace_id=$1 AND n.instance_id IN (SELECT id FROM targets)),
events AS (DELETE FROM workflow_event e WHERE e.workspace_id=$1 AND e.instance_id IN (SELECT id FROM targets)),
steps AS (DELETE FROM workflow_step s WHERE s.workspace_id=$1 AND s.instance_id IN (SELECT id FROM targets)),
metadata AS (UPDATE issue md SET metadata=md.metadata-'workflow_instance_id' WHERE md.workspace_id=$1 AND md.id IN (SELECT issue_id FROM targets))
DELETE FROM workflow_instance di WHERE di.workspace_id=$1 AND di.id IN (SELECT id FROM targets);

-- name: DeleteWorkspaceWorkflowData :exec
WITH actions AS (DELETE FROM workflow_action a WHERE a.workspace_id=$1),
notifications AS (DELETE FROM workflow_notification n WHERE n.workspace_id=$1),
events AS (DELETE FROM workflow_event e WHERE e.workspace_id=$1),
steps AS (DELETE FROM workflow_step s WHERE s.workspace_id=$1),
instances AS (DELETE FROM workflow_instance i WHERE i.workspace_id=$1),
enabled AS (DELETE FROM workflow_workspace w WHERE w.workspace_id=$1)
DELETE FROM workflow_release r WHERE r.workspace_id=$1;

-- name: SetWorkflowStepDeadline :one
UPDATE workflow_step
SET deadline_at = $3, lease_owner = $4, lease_until = $5, heartbeat_at = now(), updated_at = now()
WHERE workspace_id = $1 AND id = $2 RETURNING *;

-- name: ClearWorkflowStepDeadline :exec
UPDATE workflow_step
SET deadline_at = NULL, lease_owner = '', lease_until = NULL, updated_at = now()
WHERE workspace_id = $1 AND id = $2;

-- name: ListStalledWorkflowSteps :many
SELECT s.* FROM workflow_step s
JOIN workflow_instance i ON i.workspace_id = s.workspace_id AND i.id = s.instance_id
WHERE i.status IN ('running','awaiting_actions','awaiting_approval','revision_pending')
  AND s.status IN ('running','awaiting_actions','awaiting_approval')
  AND s.deadline_at IS NOT NULL
  AND s.deadline_at < $1
ORDER BY s.deadline_at, s.id LIMIT 100;

-- name: SetWorkflowActionDeadline :one
UPDATE workflow_action SET deadline_at = $3, updated_at = now()
WHERE workspace_id = $1 AND id = $2 RETURNING *;

-- name: ListStalledWorkflowActions :many
SELECT a.* FROM workflow_action a
JOIN workflow_instance i ON i.workspace_id = a.workspace_id AND i.id = a.instance_id
WHERE i.status IN ('running','awaiting_actions')
  AND a.status IN ('running','unknown')
  AND a.deadline_at IS NOT NULL
  AND a.deadline_at < $1
ORDER BY a.deadline_at, a.id LIMIT 100;

-- name: ExpireWorkflowAction :one
UPDATE workflow_action SET status = 'unknown', deadline_at = NULL, updated_at = now()
WHERE workspace_id = $1 AND id = $2 AND status = 'running' RETURNING *;

-- name: RecoverWorkflowStepBounded :one
UPDATE workflow_step
SET task_id = $3, agent_id = $4, recovery_count = recovery_count + 1, updated_at = now()
WHERE workspace_id = $1 AND id = $2 AND recovery_count < $5 AND result IS NULL RETURNING *;

-- name: GetWorkflowActionById :one
SELECT * FROM workflow_action WHERE workspace_id = $1 AND id = $2;
