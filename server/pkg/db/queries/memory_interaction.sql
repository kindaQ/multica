-- name: RefreshMemoryInteractions :exec
INSERT INTO memory_interaction (workspace_id,source_kind,source_id,project_id,requested_by,last_activity_at,processed_at)
SELECT DISTINCT ON (e.workspace_id,e.source_kind,e.source_id)
 e.workspace_id,e.source_kind,e.source_id,e.project_id,e.requested_by,e.occurred_at,w.memory_auto_after
FROM memory_source_evidence e JOIN workspace w ON w.id=e.workspace_id
WHERE (w.settings->'project_memory_enabled') IS DISTINCT FROM 'false'::jsonb AND e.occurred_at>w.memory_auto_after
ORDER BY e.workspace_id,e.source_kind,e.source_id,e.occurred_at DESC,e.event_id DESC
ON CONFLICT (workspace_id,source_kind,source_id) DO UPDATE SET
 project_id=EXCLUDED.project_id,requested_by=EXCLUDED.requested_by,last_activity_at=EXCLUDED.last_activity_at,
 processed_at=GREATEST(memory_interaction.processed_at,EXCLUDED.processed_at);

-- name: QueueIdleMemoryInteractions :exec
INSERT INTO project_memory_job (workspace_id,project_id,requested_by,interaction_id,state,available_at)
SELECT m.workspace_id,m.project_id,m.requested_by,m.id,'waiting_idle',
 m.last_activity_at + make_interval(hours => COALESCE((w.settings->>'memory_idle_hours')::integer,3))
FROM memory_interaction m JOIN workspace w ON w.id=m.workspace_id
WHERE (w.settings->'project_memory_enabled') IS DISTINCT FROM 'false'::jsonb
 AND EXISTS(SELECT 1 FROM memory_source_evidence e WHERE e.workspace_id=m.workspace_id AND e.source_kind=m.source_kind AND e.source_id=m.source_id
 AND e.occurred_at>w.memory_auto_after AND (e.occurred_at,e.event_id)>(m.processed_at,m.processed_id))
ON CONFLICT DO NOTHING;

-- name: RefreshWaitingMemoryJobs :exec
UPDATE project_memory_job j SET project_id=m.project_id,
 available_at=CASE WHEN j.attempts=0 THEN m.last_activity_at+make_interval(hours => COALESCE((w.settings->>'memory_idle_hours')::integer,3)) ELSE GREATEST(j.available_at,m.last_activity_at+make_interval(hours => COALESCE((w.settings->>'memory_idle_hours')::integer,3))) END,
 state=CASE WHEN m.last_activity_at+make_interval(hours => COALESCE((w.settings->>'memory_idle_hours')::integer,3))<=now()
 AND NOT EXISTS (SELECT 1 FROM memory_source_task t WHERE t.memory_workspace_id=m.workspace_id AND t.memory_source_kind=m.source_kind AND t.memory_source_id=m.source_id AND t.status IN ('queued','dispatched','running','waiting_local_directory','deferred'))
 THEN 'pending' ELSE 'waiting_idle' END
FROM memory_interaction m JOIN workspace w ON w.id=m.workspace_id
WHERE j.interaction_id=m.id AND j.state IN ('waiting_idle','pending');

-- name: GetMemoryInteractionProgress :one
SELECT * FROM memory_interaction WHERE id= @id FOR UPDATE;

-- name: GetMemoryInteractionActivity :one
SELECT COALESCE(max(e.occurred_at),'epoch'::timestamptz)::timestamptz AS last_activity_at,
 EXISTS(SELECT 1 FROM memory_source_task t WHERE t.memory_workspace_id= @workspace_id AND t.memory_source_kind= @source_kind AND t.memory_source_id= @source_id AND t.status IN ('queued','dispatched','running','waiting_local_directory','deferred'))::boolean AS busy
FROM memory_source_evidence e WHERE e.workspace_id= @workspace_id AND e.source_kind= @source_kind AND e.source_id= @source_id;

-- name: ListMemoryInteractionEvidence :many
SELECT e.occurred_at,e.event_id,e.task_id,e.body FROM memory_source_evidence e
WHERE e.workspace_id= @workspace_id AND e.source_kind= @source_kind AND e.source_id= @source_id
 AND (e.occurred_at,e.event_id)>(@after_at::timestamptz,@after_id::uuid)
 AND e.occurred_at<= @until_at
ORDER BY e.occurred_at,e.event_id LIMIT 101;

-- name: PrepareMemoryInteractionJob :exec
UPDATE project_memory_job SET source_payload= @source_payload,previous_summary= @previous_summary,
 source_end_at= @source_end_at,source_end_id= @source_end_id,has_more= @has_more WHERE id= @id;

-- name: DeferMemoryInteractionJob :exec
UPDATE project_memory_job SET state='waiting_idle',available_at= @available_at WHERE id= @id;

-- name: CompleteMemoryInteraction :exec
UPDATE memory_interaction m SET processed_at=j.source_end_at,processed_id=j.source_end_id,
 context_summary=CASE WHEN @context_summary::text='' THEN m.context_summary ELSE @context_summary END
FROM project_memory_job j WHERE j.id= @job_id AND j.interaction_id=m.id AND j.state='submitted'
 AND j.source_end_at IS NOT NULL;

-- name: CancelDeletedMemoryInteractions :exec
UPDATE project_memory_job j SET state='cancelled',updated_at=now()
FROM memory_interaction m WHERE j.interaction_id=m.id AND j.state IN ('waiting_idle','pending','running','submitted','failed')
 AND (NOT EXISTS(SELECT 1 FROM memory_source_evidence e WHERE e.workspace_id=m.workspace_id AND e.source_kind=m.source_kind AND e.source_id=m.source_id)
 OR (j.state<>'waiting_idle' AND EXISTS(SELECT 1 FROM memory_source_evidence e WHERE e.workspace_id=m.workspace_id AND e.source_kind=m.source_kind AND e.source_id=m.source_id AND e.project_id IS DISTINCT FROM j.project_id)));

-- name: ResetAutomaticMemoryStart :exec
UPDATE workspace SET memory_auto_after=now() WHERE id= @workspace_id;

-- name: RetryMemoryJob :one
UPDATE project_memory_job SET state=CASE WHEN interaction_id IS NULL THEN 'pending' ELSE 'waiting_idle' END,
 attempts=0,error='',available_at=now(),task_id=NULL
WHERE id= @id AND workspace_id= @workspace_id AND state='failed' RETURNING *;

-- name: MemoryJobSourceExists :one
SELECT EXISTS(SELECT 1 FROM memory_interaction m JOIN memory_source_evidence e
 ON e.workspace_id=m.workspace_id AND e.source_kind=m.source_kind AND e.source_id=m.source_id
 WHERE m.id= @interaction_id AND e.project_id IS NOT DISTINCT FROM sqlc.narg(project_id))::boolean;

-- name: GetMemoryEvidenceByID :one
SELECT e.body FROM memory_source_evidence e JOIN memory_interaction m ON e.workspace_id=m.workspace_id AND e.source_kind=m.source_kind AND e.source_id=m.source_id
WHERE m.id= @interaction_id AND e.event_id= @event_id AND e.occurred_at<= @until_at LIMIT 1;

-- name: GetMemoryJobEvidenceSource :one
SELECT m.source_kind,m.source_id FROM project_memory_job j JOIN memory_interaction m ON m.id=j.interaction_id
WHERE j.workspace_id= @workspace_id AND j.task_id= @task_id AND j.state='running'
 AND EXISTS(SELECT 1 FROM memory_source_evidence e WHERE e.workspace_id=m.workspace_id
 AND e.source_kind=m.source_kind AND e.source_id=m.source_id AND e.event_id::text= @message_id::text
 AND e.occurred_at<=j.source_end_at AND (@source_task_id::text='' OR e.task_id::text= @source_task_id::text));

-- name: GetRetainedMemoryEvidence :one
SELECT e.body FROM memory_source_evidence e
WHERE e.workspace_id = @workspace_id AND e.event_id = @message_id
AND EXISTS (SELECT 1 FROM project_memory m, jsonb_array_elements(m.sources) s
 WHERE m.workspace_id = @workspace_id AND m.project_id IS NOT DISTINCT FROM sqlc.narg(project_id)
 AND m.state <> 'deleted' AND s->>'message_id' = e.event_id::text)
LIMIT 1;

-- name: GetRetainedMemoryTask :one
SELECT t.* FROM agent_task_queue t
WHERE t.id = @task_id AND EXISTS (
 SELECT 1 FROM project_memory m, jsonb_array_elements(m.sources) s
 WHERE m.workspace_id = @workspace_id AND m.project_id IS NOT DISTINCT FROM sqlc.narg(project_id)
 AND m.state <> 'deleted' AND s->>'task_id' = t.id::text);

-- name: CancelOrphanedMemoryTasks :many
UPDATE agent_task_queue SET status='cancelled',completed_at=now(),prepare_lease_expires_at=NULL,
 cancelled_by_type='system',cancelled_by_id=NULL,cancelled_by_name=NULL
WHERE id IN (SELECT task_id FROM project_memory_job WHERE interaction_id IS NOT NULL AND state='cancelled')
 AND status IN ('queued','dispatched','running','waiting_local_directory','deferred') RETURNING *;

-- name: CompleteEmptyMemoryJob :exec
UPDATE project_memory_job SET state='completed',updated_at=now() WHERE id= @id AND state='pending';
