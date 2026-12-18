ALTER TABLE workflow_step
    ADD COLUMN lease_owner TEXT NOT NULL DEFAULT '',
    ADD COLUMN lease_until TIMESTAMPTZ,
    ADD COLUMN heartbeat_at TIMESTAMPTZ,
    ADD COLUMN deadline_at TIMESTAMPTZ;

ALTER TABLE workflow_instance
    ADD COLUMN waiting_since TIMESTAMPTZ;

ALTER TABLE workflow_action
    ADD COLUMN deadline_at TIMESTAMPTZ;

CREATE INDEX workflow_step_deadline_idx
    ON workflow_step (workspace_id, deadline_at)
    WHERE deadline_at IS NOT NULL;

CREATE INDEX workflow_action_deadline_idx
    ON workflow_action (workspace_id, deadline_at)
    WHERE deadline_at IS NOT NULL;
