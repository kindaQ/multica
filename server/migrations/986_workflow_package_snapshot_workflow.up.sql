ALTER TABLE workflow_package_snapshot
    ADD COLUMN IF NOT EXISTS workflow_steps JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS statuses JSONB NOT NULL DEFAULT '[]'::jsonb;
