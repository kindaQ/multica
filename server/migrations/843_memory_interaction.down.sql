DROP VIEW IF EXISTS memory_source_evidence;
DROP VIEW IF EXISTS memory_source_task;
ALTER TABLE project_memory_job DROP COLUMN IF EXISTS interaction_id, DROP COLUMN IF EXISTS source_payload,
 DROP COLUMN IF EXISTS previous_summary, DROP COLUMN IF EXISTS source_end_at, DROP COLUMN IF EXISTS source_end_id, DROP COLUMN IF EXISTS has_more;
ALTER TABLE workspace DROP COLUMN IF EXISTS memory_auto_after;
DROP TABLE IF EXISTS memory_interaction;
