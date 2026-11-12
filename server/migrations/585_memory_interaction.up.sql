CREATE TABLE memory_interaction (
 id UUID NOT NULL DEFAULT gen_random_uuid(), workspace_id UUID NOT NULL,
 source_kind TEXT NOT NULL, source_id UUID NOT NULL, project_id UUID,
 requested_by UUID NOT NULL, last_activity_at TIMESTAMPTZ NOT NULL,
 processed_at TIMESTAMPTZ NOT NULL DEFAULT 'epoch',
 processed_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
 context_summary TEXT NOT NULL DEFAULT ''
);
ALTER TABLE workspace ADD COLUMN memory_auto_after TIMESTAMPTZ NOT NULL DEFAULT 'epoch';
ALTER TABLE project_memory_job ADD COLUMN interaction_id UUID;
ALTER TABLE project_memory_job ADD COLUMN source_payload JSONB NOT NULL DEFAULT '[]';
ALTER TABLE project_memory_job ADD COLUMN previous_summary TEXT NOT NULL DEFAULT '';
ALTER TABLE project_memory_job ADD COLUMN source_end_at TIMESTAMPTZ;
ALTER TABLE project_memory_job ADD COLUMN source_end_id UUID;
ALTER TABLE project_memory_job ADD COLUMN has_more BOOLEAN NOT NULL DEFAULT false;
UPDATE project_memory_job SET state='cancelled' WHERE request='' AND state='pending';

CREATE VIEW memory_source_task AS
SELECT t.*, a.workspace_id AS memory_workspace_id,
 COALESCE(t.originator_user_id,a.owner_id) AS memory_requested_by,
 CASE WHEN t.issue_id IS NOT NULL THEN 'issue' WHEN t.chat_session_id IS NOT NULL THEN 'chat' ELSE 'autopilot' END AS memory_source_kind,
 COALESCE(t.issue_id,t.chat_session_id,t.autopilot_run_id) AS memory_source_id,
 CASE WHEN t.issue_id IS NOT NULL THEN i.project_id WHEN t.chat_session_id IS NOT NULL THEN c.project_id ELSE ap.project_id END AS memory_project_id
FROM agent_task_queue t JOIN agent a ON a.id=t.agent_id
LEFT JOIN issue i ON i.id=t.issue_id AND i.workspace_id=a.workspace_id
LEFT JOIN chat_session c ON c.id=t.chat_session_id AND c.workspace_id=a.workspace_id
LEFT JOIN autopilot_run ar ON ar.id=t.autopilot_run_id
LEFT JOIN autopilot ap ON ap.id=ar.autopilot_id AND ap.workspace_id=a.workspace_id
WHERE COALESCE(a.system_key,'')<>'project_memory_manager'
 AND COALESCE(t.context->>'type','')<>'memory_consolidation'
 AND COALESCE(t.trigger_evidence_kind,'')<>'workflow_check'
 AND COALESCE(t.originator_user_id,a.owner_id) IS NOT NULL
 AND (i.id IS NOT NULL OR (t.issue_id IS NULL AND c.id IS NOT NULL) OR (t.issue_id IS NULL AND t.chat_session_id IS NULL AND ap.id IS NOT NULL));

CREATE VIEW memory_source_evidence AS
SELECT i.workspace_id, 'issue'::text AS source_kind, i.id AS source_id, i.project_id,
 CASE WHEN i.creator_type='member' THEN i.creator_id ELSE a.owner_id END AS requested_by,
 i.updated_at AS occurred_at, i.id AS event_id, NULL::uuid AS task_id,
 jsonb_build_object('kind','issue','title',i.title,'description',i.description) AS body
FROM issue i LEFT JOIN agent a ON i.creator_type='agent' AND a.id=i.creator_id
WHERE (i.creator_type='member' OR a.owner_id IS NOT NULL) AND COALESCE(a.system_key,'')<>'project_memory_manager'
UNION ALL
SELECT i.workspace_id,'issue',i.id,i.project_id,
 CASE WHEN i.creator_type='member' THEN i.creator_id ELSE a.owner_id END,
 cm.updated_at,cm.id,cm.source_task_id,
 jsonb_build_object('kind','comment','role',cm.author_type,'content',cm.content)
FROM comment cm JOIN issue i ON i.id=cm.issue_id
LEFT JOIN agent a ON i.creator_type='agent' AND a.id=i.creator_id
LEFT JOIN agent author ON cm.author_type='agent' AND author.id=cm.author_id
WHERE cm.deleted_at IS NULL AND (i.creator_type='member' OR a.owner_id IS NOT NULL)
 AND COALESCE(author.system_key,'')<>'project_memory_manager'
 AND (cm.source_task_id IS NULL OR EXISTS(SELECT 1 FROM memory_source_task t WHERE t.id=cm.source_task_id))
UNION ALL
SELECT c.workspace_id,'chat',c.id,c.project_id,c.creator_id,cm.created_at,cm.id,cm.task_id,
 jsonb_build_object('kind','chat_message','role',cm.role,'content',cm.content)
FROM chat_message cm JOIN chat_session c ON c.id=cm.chat_session_id JOIN agent a ON a.id=c.agent_id
WHERE cm.message_kind<>'channel_command' AND COALESCE(a.system_key,'')<>'project_memory_manager'
UNION ALL
SELECT t.memory_workspace_id,t.memory_source_kind,t.memory_source_id,t.memory_project_id,t.memory_requested_by,
 COALESCE(t.completed_at,t.started_at,t.created_at),t.id,t.id,
 jsonb_build_object('kind','run','status',t.status,'context',t.context,'result',t.result,'error',t.error)
FROM memory_source_task t
WHERE t.status IN ('completed','failed') OR (t.status='cancelled' AND t.started_at IS NOT NULL)
UNION ALL
SELECT t.memory_workspace_id,t.memory_source_kind,t.memory_source_id,t.memory_project_id,t.memory_requested_by,
 tm.created_at,tm.id,t.id,jsonb_build_object('kind','run_message','type',tm.type,'tool',tm.tool,'content',tm.content,'input',tm.input,'output',tm.output)
FROM task_message tm JOIN memory_source_task t ON t.id=tm.task_id
WHERE t.status IN ('completed','failed') OR (t.status='cancelled' AND t.started_at IS NOT NULL);
