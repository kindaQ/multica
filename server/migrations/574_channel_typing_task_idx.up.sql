CREATE INDEX CONCURRENTLY IF NOT EXISTS channel_typing_reaction_task_idx ON channel_typing_reaction (agent_task_id) WHERE agent_task_id IS NOT NULL AND cleaned_at IS NULL AND abandoned_at IS NULL;
