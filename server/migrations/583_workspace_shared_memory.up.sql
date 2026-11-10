ALTER TABLE project_memory ALTER COLUMN project_id DROP NOT NULL;
ALTER TABLE project_memory_job ALTER COLUMN project_id DROP NOT NULL;
ALTER TABLE workspace ADD COLUMN memory_revision BIGINT NOT NULL DEFAULT 0;
