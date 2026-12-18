DROP INDEX IF EXISTS workflow_action_deadline_idx;
DROP INDEX IF EXISTS workflow_step_deadline_idx;

ALTER TABLE workflow_action
    DROP COLUMN IF EXISTS deadline_at;

ALTER TABLE workflow_instance
    DROP COLUMN IF EXISTS waiting_since;

ALTER TABLE workflow_step
    DROP COLUMN IF EXISTS deadline_at,
    DROP COLUMN IF EXISTS heartbeat_at,
    DROP COLUMN IF EXISTS lease_until,
    DROP COLUMN IF EXISTS lease_owner;
