CREATE INDEX CONCURRENTLY idx_task_live_input_pending ON task_live_input (updated_at) WHERE status IN ('pending', 'delivering');
