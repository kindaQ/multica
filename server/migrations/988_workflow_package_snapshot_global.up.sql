-- Workflow package versions have one global row per version, owned by the workspace
-- that created them. Version names are globally unique; sharing and per-workspace
-- hiding are controlled separately.
DELETE FROM workflow_package_snapshot a
USING workflow_package_snapshot b
WHERE a.ctid < b.ctid AND a.version = b.version;
DROP INDEX IF EXISTS idx_workflow_package_snapshot_workspace_version;
ALTER TABLE workflow_package_snapshot ADD COLUMN IF NOT EXISTS shared BOOLEAN NOT NULL DEFAULT false;
UPDATE workflow_package_snapshot SET shared = true WHERE ref <> 'manual';
