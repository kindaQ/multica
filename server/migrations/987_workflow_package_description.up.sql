ALTER TABLE workflow_package_snapshot
    ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';
