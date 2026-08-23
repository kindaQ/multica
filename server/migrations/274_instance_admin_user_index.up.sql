CREATE UNIQUE INDEX CONCURRENTLY idx_instance_admin_user ON instance_admin (user_id) WHERE user_id IS NOT NULL;
