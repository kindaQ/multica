CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS memory_key_idx ON project_memory (workspace_id, project_id, key);
