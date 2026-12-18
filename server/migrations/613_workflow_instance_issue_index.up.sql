CREATE UNIQUE INDEX CONCURRENTLY idx_workflow_instance_issue ON workflow_instance (workspace_id, issue_id);
