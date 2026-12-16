DELETE FROM project_memory_revision WHERE memory_id IN (SELECT id FROM project_memory WHERE project_id IS NULL);
DELETE FROM project_memory WHERE project_id IS NULL;
DELETE FROM project_memory_job WHERE project_id IS NULL;
ALTER TABLE project_memory ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE project_memory_job ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE workspace DROP COLUMN memory_revision;
