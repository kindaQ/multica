CREATE UNIQUE INDEX CONCURRENTLY idx_workflow_step_task ON workflow_step (workspace_id, task_id);
