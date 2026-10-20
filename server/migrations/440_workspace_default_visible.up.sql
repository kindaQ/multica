-- Per-workspace flag for the instance-admin issue surface to remember which
-- workspaces a given admin (or workspace owner) wants to land on by default.
-- Off by default so existing rows keep the previous "all workspaces visible"
-- behaviour until somebody opts in.
ALTER TABLE workspace
    ADD COLUMN default_visible BOOLEAN NOT NULL DEFAULT FALSE;
