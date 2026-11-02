ALTER TABLE experiments
    MODIFY status ENUM('CREATED','QUEUED','RUNNING','COMPLETED','PARTIAL_FAILURE','FAILED') NOT NULL DEFAULT 'CREATED';

CREATE TABLE IF NOT EXISTS multimodal_experiment_jobs (
    id CHAR(36) PRIMARY KEY,
    experiment_id CHAR(36) NOT NULL,
    document_id CHAR(36) NOT NULL,
    split ENUM('VALIDATION','TEST') NOT NULL,
    actual_class ENUM('EOB','MEDICAL_BILL','CLAIM_DENIAL','OTHER') NOT NULL,
    status ENUM('PENDING','PROCESSING','COMPLETED','FAILED') NOT NULL DEFAULT 'PENDING',
    attempt_count INT UNSIGNED NOT NULL DEFAULT 0,
    predicted_class ENUM('EOB','MEDICAL_BILL','CLAIM_DENIAL','OTHER') NULL,
    confidence DECIMAL(8,7) NULL,
    last_error TEXT NULL,
    started_at TIMESTAMP(6) NULL,
    completed_at TIMESTAMP(6) NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_multimodal_job_experiment_document (experiment_id, document_id),
    INDEX idx_multimodal_job_status (experiment_id, status),
    CONSTRAINT fk_mmj_experiment FOREIGN KEY (experiment_id) REFERENCES experiments(id) ON DELETE CASCADE,
    CONSTRAINT fk_mmj_document FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE CASCADE
);
