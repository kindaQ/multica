CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS idx_workflow_package_hidden_ws_version
    ON workflow_package_hidden (workspace_id, version);
