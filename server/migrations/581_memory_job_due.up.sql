CREATE INDEX CONCURRENTLY IF NOT EXISTS memory_job_due_idx ON project_memory_job (state, available_at);
