CREATE UNIQUE INDEX CONCURRENTLY idx_workflow_action_name ON workflow_action (workspace_id, step_id, action_name);
