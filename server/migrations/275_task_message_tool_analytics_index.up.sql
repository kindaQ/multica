CREATE INDEX CONCURRENTLY idx_task_message_tool_analytics ON task_message (type, created_at, tool, task_id);
