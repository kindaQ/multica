CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_workflow_event_instance ON workflow_event (workspace_id, instance_id, created_at DESC, id DESC);
