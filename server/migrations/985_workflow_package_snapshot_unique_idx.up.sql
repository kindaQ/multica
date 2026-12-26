CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS idx_workflow_package_snapshot_workspace_version
    ON workflow_package_snapshot (workspace_id, version);
