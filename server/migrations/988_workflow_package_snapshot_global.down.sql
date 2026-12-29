ALTER TABLE workflow_package_snapshot ADD COLUMN IF NOT EXISTS workspace_id UUID;
CREATE UNIQUE INDEX IF NOT EXISTS idx_workflow_package_snapshot_workspace_version
    ON workflow_package_snapshot (workspace_id, version);
