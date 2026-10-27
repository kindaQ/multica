-- The topic root is the bot's own entry message, and a follow-up written inside
-- the topic carries that root id. Looking the root up is how the inbound path
-- attributes such a follow-up back to the issue the topic was opened for.
--
-- A partially unique index: a claimed-but-not-yet-rooted topic stores an empty
-- root_message_id, and every pending claim would collide under a plain unique
-- index. Only real roots are indexed, and no two topics may share one.
CREATE UNIQUE INDEX CONCURRENTLY idx_issue_chat_thread_root_message
ON issue_chat_thread (workspace_id, installation_id, root_message_id)
WHERE root_message_id <> '';
