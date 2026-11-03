ALTER TABLE experiments
    MODIFY status ENUM('CREATED','QUEUED','RUNNING','WAITING_FOR_QUOTA','WAITING_FOR_RETRY','WAITING_FOR_PROVIDER','COMPLETED','PARTIAL_FAILURE','FAILED') NOT NULL DEFAULT 'CREATED',
    ADD COLUMN provider_failure_streak INT NOT NULL DEFAULT 0 AFTER completed_at,
    ADD COLUMN provider_pause_count INT NOT NULL DEFAULT 0 AFTER provider_failure_streak,
    ADD COLUMN provider_next_retry_at TIMESTAMP(6) NULL AFTER provider_pause_count;

-- Recover jobs that were marked terminal by the older per-document retry policy
-- even though their last failures were transient Gemini capacity/time-out errors.
UPDATE multimodal_experiment_jobs j
JOIN experiments e ON e.id=j.experiment_id
SET j.status='RETRY_SCHEDULED',
    j.attempt_count=0,
    j.next_retry_at=UTC_TIMESTAMP(6) + INTERVAL 5 MINUTE,
    j.completed_at=NULL
WHERE e.pipeline_name='multimodal_zero_shot'
  AND j.status='FAILED'
  AND (
      LOWER(COALESCE(j.last_error,'')) LIKE '%high demand%'
      OR LOWER(COALESCE(j.last_error,'')) LIKE '%temporarily unavailable%'
      OR LOWER(COALESCE(j.last_error,'')) LIKE '%service unavailable%'
      OR LOWER(COALESCE(j.last_error,'')) LIKE '%timed out%'
      OR LOWER(COALESCE(j.last_error,'')) LIKE '%retry budget exhausted%'
  );

UPDATE experiments e
SET e.status='WAITING_FOR_PROVIDER',
    e.provider_failure_streak=2,
    e.provider_pause_count=1,
    e.provider_next_retry_at=UTC_TIMESTAMP(6) + INTERVAL 5 MINUTE,
    e.completed_at=NULL
WHERE e.pipeline_name='multimodal_zero_shot'
  AND EXISTS (
      SELECT 1 FROM multimodal_experiment_jobs j
      WHERE j.experiment_id=e.id AND j.status='RETRY_SCHEDULED'
  )
  AND e.status IN ('RUNNING','WAITING_FOR_RETRY','PARTIAL_FAILURE','FAILED');
