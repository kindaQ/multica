CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS memory_history_idx ON project_memory_revision (memory_id, revision);
