CREATE UNIQUE INDEX CONCURRENTLY idx_workflow_instance_request ON workflow_instance (workspace_id, request_key);
