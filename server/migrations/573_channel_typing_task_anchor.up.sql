-- A chat message routed into an issue never becomes a chat_message row, so the
-- processing badge it owns has no chat input to anchor on. Give those anchors
-- the task instead: the task's terminal state is what retires the badge.
ALTER TABLE channel_typing_reaction ADD COLUMN IF NOT EXISTS agent_task_id uuid;
ALTER TABLE channel_typing_reaction ALTER COLUMN chat_session_id DROP NOT NULL;
ALTER TABLE channel_typing_reaction ALTER COLUMN chat_message_id DROP NOT NULL;
