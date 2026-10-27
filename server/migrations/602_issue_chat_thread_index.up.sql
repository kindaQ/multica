CREATE UNIQUE INDEX CONCURRENTLY idx_issue_chat_thread_issue ON issue_chat_thread (workspace_id, installation_id, issue_id, chat_id);
