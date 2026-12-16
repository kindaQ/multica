-- name: ListProjectMemories :many
SELECT * FROM project_memory WHERE workspace_id = @workspace_id AND project_id IS NOT DISTINCT FROM sqlc.narg(project_id)
AND (state <> 'deleted' OR @include_deleted::boolean)
AND (@search::text = '' OR title ILIKE '%' || @search || '%' OR content ILIKE '%' || @search || '%' OR keywords ILIKE '%' || @search || '%')
ORDER BY curated DESC, updated_at DESC, id LIMIT @page_limit OFFSET @page_offset;

-- name: GetProjectMemory :one
SELECT * FROM project_memory WHERE workspace_id = @workspace_id AND project_id IS NOT DISTINCT FROM sqlc.narg(project_id) AND id = @id;

-- name: CountProjectMemories :one
SELECT count(*) FROM project_memory
WHERE workspace_id = @workspace_id AND project_id IS NOT DISTINCT FROM sqlc.narg(project_id) AND state <> 'deleted';

-- name: LockMemoryProject :one
SELECT * FROM project WHERE workspace_id = @workspace_id AND id = @project_id FOR UPDATE;

-- name: BumpProjectMemoryRevision :exec
WITH shared AS (
 UPDATE workspace SET memory_revision = memory_revision + 1
 WHERE workspace.id = @workspace_id AND sqlc.narg(project_id)::uuid IS NULL
)
UPDATE project SET memory_revision = memory_revision + 1 WHERE project.workspace_id = @workspace_id AND project.id = sqlc.narg(project_id);

-- name: SaveProjectMemory :one
INSERT INTO project_memory (workspace_id, project_id, key, title, summary, content, applicability, keywords, state, sources, curated, updated_by)
SELECT @workspace_id, sqlc.narg(project_id), @key, @title, @summary, @content, @applicability, @keywords, @state, @sources, @curated, @updated_by
WHERE @expected_revision::bigint = 0
ON CONFLICT DO NOTHING RETURNING *;

-- name: ReviseProjectMemory :one
UPDATE project_memory SET title = @title, summary = @summary, content = @content,
applicability = @applicability, keywords = @keywords, state = @state, sources = @sources,
curated = curated OR @curated::boolean, revision = revision + 1, updated_by = @updated_by, updated_at = now()
WHERE workspace_id = @workspace_id AND project_id IS NOT DISTINCT FROM sqlc.narg(project_id) AND id = @id
AND revision = @expected_revision AND state <> 'deleted'
AND (NOT curated OR @allow_curated::boolean) RETURNING *;

-- name: DeleteProjectMemory :one
UPDATE project_memory SET state = 'deleted', content = '', summary = '', applicability = '', keywords = '',
revision = revision + 1, curated = true, updated_by = @updated_by, updated_at = now()
WHERE workspace_id = @workspace_id AND project_id IS NOT DISTINCT FROM sqlc.narg(project_id) AND id = @id AND revision = @expected_revision
AND state <> 'deleted' AND (NOT curated OR @allow_curated::boolean) RETURNING *;

-- name: RecordProjectMemoryRevision :exec
INSERT INTO project_memory_revision (memory_id, revision, snapshot, task_id) VALUES (@memory_id, @revision, @snapshot, sqlc.narg(task_id));

-- name: CreateManualMemoryJob :one
INSERT INTO project_memory_job (workspace_id, project_id, requested_by, request)
VALUES (@workspace_id, sqlc.narg(project_id), @requested_by, @request) RETURNING *;

-- name: ListPendingMemoryJobs :many
SELECT pending.* FROM (
 SELECT DISTINCT ON (j.workspace_id) j.* FROM project_memory_job j
 JOIN agent a ON a.workspace_id = j.workspace_id AND a.system_key = 'project_memory_manager' AND a.archived_at IS NULL AND a.runtime_id IS NOT NULL
 JOIN workspace w ON w.id = j.workspace_id
 WHERE j.state = 'pending' AND j.available_at <= now()
 AND (j.request <> '' OR (w.settings->'project_memory_enabled') = 'true'::jsonb)
 AND NOT EXISTS (SELECT 1 FROM agent_task_queue t WHERE t.agent_id = a.id AND t.status IN ('queued','dispatched','running','waiting_local_directory'))
 ORDER BY j.workspace_id, (j.request <> '') DESC, j.created_at
) pending ORDER BY (pending.request <> '') DESC, pending.created_at LIMIT 50;

-- name: ListProjectMemoryJobs :many
SELECT j.id,j.workspace_id,j.project_id,j.source_task_id,j.requested_by,j.request,j.task_id,j.state,j.attempts,j.available_at,j.created_at,j.updated_at,j.error,t.status AS task_status,
 COALESCE(i.title,c.title,NULLIF(left(j.request,120),''),'')::text AS source_title,
 CASE WHEN j.request<>'' THEN 'manual' WHEN i.id IS NOT NULL THEN 'issue' WHEN c.id IS NOT NULL THEN 'chat' ELSE COALESCE(m.source_kind,'unknown') END::text AS source_kind,
 COALESCE(t.completed_at,t.started_at,t.created_at,j.created_at)::timestamptz AS executed_at,
 COALESCE(t.result->>'output','')::text AS result_text,
 j.result_available,
 CASE WHEN t.id IS NULL THEN NULL ELSE jsonb_build_object('id',t.id,'agent_id',t.agent_id,'runtime_id',t.runtime_id,
 'status',t.status,'created_at',t.created_at,'started_at',t.started_at,'completed_at',t.completed_at,
 'result',t.result,'error',t.error) END AS run,
 COALESCE((SELECT jsonb_agg(jsonb_build_object('memory_id',x.memory_id,'title',x.snapshot->>'title','action',
 CASE WHEN x.snapshot->>'state'='deleted' THEN 'deleted' WHEN x.first_revision=1 THEN 'created' ELSE 'updated' END,
 'before_title',CASE WHEN x.first_revision>1 AND x.snapshot->>'state'<>'deleted' THEN previous.snapshot->>'title' END,
 'before_content',CASE WHEN x.first_revision>1 AND x.snapshot->>'state'<>'deleted' THEN previous.snapshot->>'content' END,
 'after_content',CASE WHEN x.first_revision>1 AND x.snapshot->>'state'<>'deleted' THEN x.snapshot->>'content' END) ORDER BY x.memory_id)
 FROM (SELECT DISTINCT ON (r.memory_id) r.memory_id,r.snapshot,min(r.revision) OVER (PARTITION BY r.memory_id) AS first_revision
 FROM project_memory_revision r WHERE r.task_id=j.task_id ORDER BY r.memory_id,r.revision DESC) x
 LEFT JOIN project_memory_revision previous ON previous.memory_id=x.memory_id AND previous.revision=x.first_revision-1),'[]'::jsonb) AS changes
FROM project_memory_job j LEFT JOIN agent_task_queue t ON t.id=j.task_id
LEFT JOIN memory_interaction m ON m.id=j.interaction_id
LEFT JOIN agent_task_queue source ON source.id=j.source_task_id
LEFT JOIN issue i ON i.workspace_id=j.workspace_id AND i.id=COALESCE(CASE WHEN m.source_kind='issue' THEN m.source_id END,source.issue_id)
LEFT JOIN chat_session c ON c.workspace_id=j.workspace_id AND c.id=COALESCE(CASE WHEN m.source_kind='chat' THEN m.source_id END,source.chat_session_id)
WHERE j.workspace_id = @workspace_id AND j.project_id IS NOT DISTINCT FROM sqlc.narg(project_id) ORDER BY COALESCE(t.created_at,j.created_at) DESC,j.id DESC LIMIT 30;

-- name: GetMemoryJob :one
SELECT * FROM project_memory_job WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockMemoryJob :one
SELECT * FROM project_memory_job WHERE id = @id FOR UPDATE;

-- name: AssignMemoryJob :exec
UPDATE project_memory_job SET task_id = @task_id, attempts = attempts + 1, state = 'running', result_available = true, updated_at = now(), error = '' WHERE id = @id;

-- name: SubmitMemoryJob :one
UPDATE project_memory_job SET state = 'submitted', updated_at = now() WHERE task_id = @task_id AND state = 'running' RETURNING *;

-- name: ReconcileMemoryJobs :exec
UPDATE project_memory_job j SET
state = CASE WHEN j.state = 'submitted' THEN 'completed' WHEN j.attempts >= 3 THEN 'failed' ELSE 'pending' END,
available_at = now() + interval '1 minute' * j.attempts,
error = CASE WHEN j.state = 'submitted' THEN '' ELSE COALESCE(NULLIF(t.error,''),'Memory run ended before submission; retry scheduled or exhausted') END,
updated_at = now()
FROM agent_task_queue t WHERE j.task_id = t.id AND j.state IN ('running','submitted')
AND t.status IN ('completed','failed','cancelled');

-- name: MemoryWorkspaceLock :one
SELECT * FROM workspace WHERE id = @workspace_id FOR UPDATE;

-- name: GetMemoryManager :one
SELECT * FROM agent WHERE workspace_id = @workspace_id AND system_key = 'project_memory_manager';

-- name: ProvisionMemoryManager :one
-- Creates the memory manager from an operator-selected runtime with built-in
-- defaults. No user agent configuration is copied: the manager carries only
-- the runtime it runs on and the built-in memory instructions.
INSERT INTO agent (workspace_id, name, description, runtime_mode, runtime_config, runtime_id, owner_id,
 visibility, permission_mode, max_concurrent_tasks, instructions, system_key)
SELECT @workspace_id, 'Memory Manager', 'Project memory extraction and maintenance',
 r.runtime_mode, '{}'::jsonb, r.id, r.owner_id, 'workspace', 'private', 1, @instructions, 'project_memory_manager'
FROM agent_runtime r
WHERE r.id = @runtime_id AND r.workspace_id = @workspace_id AND r.status <> 'offline'
ON CONFLICT (workspace_id) WHERE system_key = 'project_memory_manager' DO UPDATE SET
runtime_mode = EXCLUDED.runtime_mode, runtime_config = EXCLUDED.runtime_config, runtime_id = EXCLUDED.runtime_id,
owner_id = EXCLUDED.owner_id, instructions = EXCLUDED.instructions,
archived_at = NULL, archived_by = NULL, updated_at = now()
RETURNING *;

-- name: ListMemoryWorkspaces :many
-- A workspace opts in by selecting a manager runtime in its settings. It
-- enters the scheduler before the manager agent exists, so discovery cannot
-- key off the agent row (that would deadlock provisioning on first tick).
SELECT id AS workspace_id FROM workspace
WHERE COALESCE(settings->>'memory_manager_runtime_id', '') <> ''
   OR EXISTS (SELECT 1 FROM agent a WHERE a.workspace_id = workspace.id AND a.system_key = 'project_memory_manager' AND a.archived_at IS NULL);

-- name: CreateMemoryTask :one
INSERT INTO agent_task_queue (id, agent_id, runtime_id, status, priority, context, force_fresh_session, originator_user_id, accountable_user_id)
SELECT @id, @agent_id, @runtime_id, 'queued', @priority, @context, true, @user_id, @user_id
WHERE lock_task_owner_rows(@agent_id, NULL, @runtime_id) RETURNING *;

-- name: ListMemorySourceMessages :many
SELECT * FROM task_message WHERE task_id = @task_id AND seq > @after_seq ORDER BY seq LIMIT 50;

-- name: DeleteProjectMemoryData :exec
WITH histories AS (DELETE FROM project_memory_revision WHERE memory_id IN (SELECT id FROM project_memory WHERE project_memory.project_id IS NOT DISTINCT FROM sqlc.narg(project_id) AND project_memory.workspace_id = @workspace_id)),
jobs AS (DELETE FROM project_memory_job WHERE project_memory_job.project_id IS NOT DISTINCT FROM sqlc.narg(project_id) AND project_memory_job.workspace_id = @workspace_id)
DELETE FROM project_memory WHERE project_memory.project_id IS NOT DISTINCT FROM sqlc.narg(project_id) AND project_memory.workspace_id = @workspace_id;

-- name: MemoryManagerBusy :one
SELECT EXISTS(SELECT 1 FROM agent_task_queue WHERE agent_id = @agent_id AND status IN ('queued','dispatched','running','waiting_local_directory'));

-- name: ListMemoryRelatedTasks :many
SELECT t.id, t.status, t.created_at FROM agent_task_queue t JOIN agent_task_queue source ON source.id = @source_task_id
WHERE t.created_at <= source.created_at AND (t.id=source.id OR (source.issue_id IS NOT NULL AND t.issue_id=source.issue_id) OR (source.chat_session_id IS NOT NULL AND t.chat_session_id=source.chat_session_id))
ORDER BY t.created_at DESC LIMIT 50;

-- name: GetMemoryInteraction :one
SELECT jsonb_build_object('issue_id',t.issue_id,'chat_session_id',t.chat_session_id,'task_result',t.result,'task_context',t.context,'task_error',t.error,'issue_title',i.title,'issue_description',i.description,
'comments',COALESCE((SELECT jsonb_agg(x) FROM (SELECT cm.id,cm.content,cm.author_type,cm.created_at FROM comment cm WHERE cm.issue_id=t.issue_id AND cm.created_at<= @cutoff ORDER BY cm.created_at DESC LIMIT 100) x),'[]'::jsonb),
'chat_messages',COALESCE((SELECT jsonb_agg(x) FROM (SELECT cm.id,cm.role,cm.content,cm.created_at FROM chat_message cm WHERE cm.chat_session_id=t.chat_session_id AND cm.created_at<= @cutoff ORDER BY cm.created_at DESC LIMIT 100) x),'[]'::jsonb)) AS interaction
FROM agent_task_queue t LEFT JOIN issue i ON i.id=t.issue_id WHERE t.id= @task_id;

-- name: DeleteWorkspaceMemoryData :exec
WITH histories AS (DELETE FROM project_memory_revision WHERE memory_id IN (SELECT m.id FROM project_memory m WHERE m.workspace_id = @workspace_id)),
interactions AS (DELETE FROM memory_interaction WHERE workspace_id = @workspace_id),
jobs AS (DELETE FROM project_memory_job WHERE project_memory_job.workspace_id = @workspace_id)
DELETE FROM project_memory WHERE project_memory.workspace_id = @workspace_id;

-- name: MemorySourceMessageExists :one
SELECT EXISTS (
 SELECT tm.id FROM task_message tm WHERE tm.task_id = @task_id AND tm.id = @message_id
 UNION ALL
 SELECT cm.id FROM comment cm JOIN agent_task_queue t ON t.issue_id = cm.issue_id WHERE t.id = @task_id AND cm.id = @message_id
 UNION ALL
 SELECT cm.id FROM chat_message cm JOIN agent_task_queue t ON t.chat_session_id = cm.chat_session_id WHERE t.id = @task_id AND cm.id = @message_id
);

-- name: CancelWorkspaceMemoryTasks :many
UPDATE agent_task_queue SET status = 'cancelled', completed_at = now(), prepare_lease_expires_at = NULL,
 cancelled_by_type = 'system', cancelled_by_id = NULL, cancelled_by_name = NULL
WHERE status IN ('queued','dispatched','running','waiting_local_directory','deferred')
AND agent_id IN (SELECT a.id FROM agent a WHERE a.workspace_id = @workspace_id AND a.system_key = 'project_memory_manager')
AND (@include_manual::boolean OR id IN (
 SELECT j.task_id FROM project_memory_job j WHERE j.workspace_id = @workspace_id AND j.request = ''
)) RETURNING *;

-- name: CancelAutomaticMemoryJobs :exec
UPDATE project_memory_job SET state = 'cancelled', error = '', updated_at = now()
WHERE workspace_id = @workspace_id AND request = '' AND state IN ('waiting_idle','pending','running','submitted','failed');

-- name: BumpWorkspaceMemoryRevisions :exec
WITH shared AS (UPDATE workspace SET memory_revision = memory_revision + 1 WHERE id = @workspace_id)
UPDATE project SET memory_revision = memory_revision + 1 WHERE workspace_id = @workspace_id;

-- name: GetProjectMemoryPreviews :many
SELECT DISTINCT ON (project_id) project_id, left(content, 240)::text AS preview
FROM project_memory
WHERE workspace_id = @workspace_id AND project_id = ANY(@project_ids::uuid[]) AND state <> 'deleted'
ORDER BY project_id, curated DESC, updated_at DESC, id;
