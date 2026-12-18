CREATE UNIQUE INDEX CONCURRENTLY idx_workflow_release_version ON workflow_release (workspace_id, name, version);
