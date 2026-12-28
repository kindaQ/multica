ALTER TABLE workflow_package_snapshot
    DROP COLUMN IF EXISTS workflow_steps,
    DROP COLUMN IF EXISTS statuses;
