CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_workflow_notification_due ON workflow_notification (available_at, id) WHERE status IN ('pending', 'sending');
