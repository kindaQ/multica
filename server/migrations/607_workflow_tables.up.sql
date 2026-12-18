CREATE TABLE workflow_release (
    id UUID NOT NULL,
    workspace_id UUID NOT NULL,
    name TEXT NOT NULL,
    version TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    snapshot JSONB NOT NULL,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE workflow_workspace (
    workspace_id UUID NOT NULL,
    release_id UUID NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE workflow_instance (
    id UUID NOT NULL,
    workspace_id UUID NOT NULL,
    release_id UUID NOT NULL,
    root_issue_id UUID NOT NULL,
    issue_id UUID NOT NULL,
    squad_id UUID NOT NULL,
    request_key TEXT NOT NULL,
    request_body JSONB NOT NULL,
    options JSONB NOT NULL,
    status TEXT NOT NULL,
    current_step_id UUID,
    revision BIGINT NOT NULL DEFAULT 1,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE workflow_step (
    id UUID NOT NULL,
    workspace_id UUID NOT NULL,
    instance_id UUID NOT NULL,
    stage_key TEXT NOT NULL,
    issue_id UUID NOT NULL,
    task_id UUID NOT NULL,
    agent_id UUID NOT NULL,
    status TEXT NOT NULL,
    result JSONB,
    result_version TEXT NOT NULL DEFAULT '',
    source_comment_id UUID,
    approval_comment_id UUID,
    recovery_count INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE workflow_event (
    id UUID NOT NULL,
    workspace_id UUID NOT NULL,
    instance_id UUID NOT NULL,
    step_id UUID,
    event_type TEXT NOT NULL,
    source_task_id UUID,
    source_comment_id UUID,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE workflow_notification (
    id UUID NOT NULL,
    workspace_id UUID NOT NULL,
    instance_id UUID NOT NULL,
    step_id UUID NOT NULL,
    issue_id UUID NOT NULL,
    agent_id UUID NOT NULL,
    task_id UUID NOT NULL,
    comment_id UUID NOT NULL,
    content TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    attempts INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE workflow_action (
    id UUID NOT NULL,
    workspace_id UUID NOT NULL,
    instance_id UUID NOT NULL,
    step_id UUID NOT NULL,
    task_id UUID NOT NULL,
    action_name TEXT NOT NULL,
    spec JSONB NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    attempts INTEGER NOT NULL DEFAULT 0,
    receipt JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
