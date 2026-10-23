-- One topic per issue. The chat that opened it is kept on the row, so a reply
-- into another conversation can tell that this topic lives elsewhere and stay
-- flat instead of opening a second topic for the same issue.
CREATE UNIQUE INDEX CONCURRENTLY idx_issue_chat_thread_single_issue
ON issue_chat_thread (workspace_id, installation_id, issue_id);
