ALTER TABLE experiments
    MODIFY status ENUM('CREATED','QUEUED','RUNNING','WAITING_FOR_QUOTA','COMPLETED','PARTIAL_FAILURE','FAILED') NOT NULL DEFAULT 'CREATED';

ALTER TABLE multimodal_experiment_jobs
    MODIFY status ENUM('PENDING','PROCESSING','RATE_LIMITED','COMPLETED','FAILED') NOT NULL DEFAULT 'PENDING',
    ADD COLUMN next_retry_at TIMESTAMP(6) NULL AFTER last_error,
    ADD INDEX idx_multimodal_job_next_retry (experiment_id, status, next_retry_at);
