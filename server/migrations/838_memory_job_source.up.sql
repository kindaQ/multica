CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS memory_job_source_idx ON project_memory_job (source_task_id) WHERE source_task_id IS NOT NULL;
