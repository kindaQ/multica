ALTER TABLE workflow_step ADD COLUMN submitted_result JSONB;
UPDATE workflow_step SET submitted_result=result WHERE result IS NOT NULL;
