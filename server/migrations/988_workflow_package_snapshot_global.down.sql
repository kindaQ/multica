ALTER TABLE workflow_package_snapshot DROP COLUMN IF EXISTS shared;
CREATE UNIQUE INDEX IF NOT EXISTS idx_workflow_package_snapshot_workspace_version
    ON workflow_package_snapshot (workspace_id, version);
