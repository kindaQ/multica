CREATE INDEX CONCURRENTLY IF NOT EXISTS memory_revision_task_idx ON project_memory_revision (task_id) WHERE task_id IS NOT NULL;
