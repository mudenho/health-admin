ALTER TABLE multimodal_experiment_jobs
    MODIFY status ENUM('PENDING','PROCESSING','RATE_LIMITED','RETRY_SCHEDULED','DEFERRED_PROVIDER_ERROR','COMPLETED','FAILED') NOT NULL DEFAULT 'PENDING',
    ADD COLUMN provider_attempt_count INT NOT NULL DEFAULT 0 AFTER attempt_count,
    ADD COLUMN provider_attempt_day DATE NULL AFTER provider_attempt_count,
    ADD INDEX idx_multimodal_provider_deferred (experiment_id, status, provider_attempt_count, provider_attempt_day);

-- Existing transient failures should be treated as provider-deferred work rather
-- than terminal sample failures. Completed predictions remain untouched.
UPDATE multimodal_experiment_jobs
SET status='DEFERRED_PROVIDER_ERROR',
    completed_at=NULL,
    next_retry_at=NULL,
    provider_attempt_count=LEAST(GREATEST(attempt_count,1),3),
    provider_attempt_day=UTC_DATE()
WHERE status='FAILED'
  AND (LOWER(COALESCE(last_error,'')) LIKE '%high demand%'
    OR LOWER(COALESCE(last_error,'')) LIKE '%temporarily unavailable%'
    OR LOWER(COALESCE(last_error,'')) LIKE '%service unavailable%'
    OR LOWER(COALESCE(last_error,'')) LIKE '%timed out%');
