-- A workflow package snapshot is a complete, self-contained version of the
-- role instructions and Skill set for one workspace. Administrators publish
-- snapshots on the server and activate one; daemon claims resolve the active
-- snapshot so every runtime uses the same workflow without local deployment.
-- No FK, no cascade (workspace DB rules): workspace teardown removes rows explicitly.
CREATE TABLE IF NOT EXISTS workflow_package_snapshot (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    version TEXT NOT NULL,
    ref TEXT NOT NULL DEFAULT '',
    commit_sha TEXT NOT NULL DEFAULT '',
    synced_at TIMESTAMPTZ NULL,
    agents JSONB NOT NULL DEFAULT '{}'::jsonb,
    skills JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by UUID NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
