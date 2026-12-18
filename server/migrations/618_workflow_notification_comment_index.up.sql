CREATE UNIQUE INDEX CONCURRENTLY idx_workflow_notification_comment ON workflow_notification (workspace_id, comment_id);
