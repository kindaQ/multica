ALTER TABLE agent ADD COLUMN memory_source_agent_id UUID;
ALTER TABLE project ADD COLUMN memory_revision BIGINT NOT NULL DEFAULT 0;
CREATE TABLE project_memory (
 id UUID NOT NULL DEFAULT gen_random_uuid(), workspace_id UUID NOT NULL, project_id UUID NOT NULL,
 key TEXT NOT NULL, title TEXT NOT NULL, summary TEXT NOT NULL, content TEXT NOT NULL,
 applicability TEXT NOT NULL DEFAULT '', keywords TEXT NOT NULL DEFAULT '',
 state TEXT NOT NULL DEFAULT 'active' CHECK (state IN ('active','candidate','deleted')),
 sources JSONB NOT NULL DEFAULT '[]', revision BIGINT NOT NULL DEFAULT 1,
 curated BOOLEAN NOT NULL DEFAULT false, updated_by UUID NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE project_memory_revision (
 memory_id UUID NOT NULL, revision BIGINT NOT NULL, snapshot JSONB NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE project_memory_job (
 id UUID NOT NULL DEFAULT gen_random_uuid(), workspace_id UUID NOT NULL, project_id UUID NOT NULL,
 source_task_id UUID, requested_by UUID NOT NULL, request TEXT NOT NULL DEFAULT '',
 task_id UUID, state TEXT NOT NULL DEFAULT 'pending', attempts INTEGER NOT NULL DEFAULT 0,
 available_at TIMESTAMPTZ NOT NULL DEFAULT now(), created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(), error TEXT NOT NULL DEFAULT ''
);
