CREATE TABLE IF NOT EXISTS workflow_package_hidden (
    workspace_id UUID NOT NULL,
    version TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
