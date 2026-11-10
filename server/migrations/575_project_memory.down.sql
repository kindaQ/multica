DROP TABLE IF EXISTS project_memory_job;
DROP TABLE IF EXISTS project_memory_revision;
DROP TABLE IF EXISTS project_memory;
ALTER TABLE project DROP COLUMN IF EXISTS memory_revision;
ALTER TABLE agent DROP COLUMN IF EXISTS memory_source_agent_id;
