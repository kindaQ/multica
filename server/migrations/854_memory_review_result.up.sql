ALTER TABLE project_memory_revision ADD COLUMN task_id UUID;
ALTER TABLE project_memory_job ADD COLUMN result_available BOOLEAN NOT NULL DEFAULT false;
