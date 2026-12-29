-- Workflow package versions are shared server-wide; each workspace picks its own active version.
-- Remove duplicate versions across workspaces before enforcing global uniqueness.
DELETE FROM workflow_package_snapshot a
USING workflow_package_snapshot b
WHERE a.ctid < b.ctid AND a.version = b.version;
DROP INDEX IF EXISTS idx_workflow_package_snapshot_workspace_version;
ALTER TABLE workflow_package_snapshot DROP COLUMN IF EXISTS workspace_id;
