CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS memory_manager_idx ON agent (workspace_id) WHERE system_key = 'project_memory_manager';
