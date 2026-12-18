CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_workflow_step_instance ON workflow_step (workspace_id, instance_id, created_at, id);
