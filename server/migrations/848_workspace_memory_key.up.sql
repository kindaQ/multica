CREATE UNIQUE INDEX CONCURRENTLY workspace_memory_key ON project_memory (workspace_id, key) WHERE project_id IS NULL;
