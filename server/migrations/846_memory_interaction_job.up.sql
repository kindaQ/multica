CREATE UNIQUE INDEX CONCURRENTLY memory_interaction_job ON project_memory_job (interaction_id) WHERE interaction_id IS NOT NULL AND state IN ('waiting_idle','pending','running','submitted','failed');
