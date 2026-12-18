CREATE INDEX CONCURRENTLY IF NOT EXISTS workflow_event_task_idx ON workflow_event (source_task_id, workspace_id) WHERE source_task_id IS NOT NULL;
