CREATE TABLE IF NOT EXISTS users (
    id CHAR(36) PRIMARY KEY,
    email VARCHAR(255) NOT NULL UNIQUE,
    password_hash VARCHAR(255) NOT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6)
);

CREATE TABLE IF NOT EXISTS documents (
    id CHAR(36) PRIMARY KEY,
    user_id CHAR(36) NULL,
    original_filename VARCHAR(512) NOT NULL,
    storage_key VARCHAR(768) NOT NULL UNIQUE,
    mime_type VARCHAR(128) NOT NULL,
    file_size BIGINT UNSIGNED NOT NULL,
    sha256 CHAR(64) NOT NULL,
    page_count INT UNSIGNED NULL,
    source_type ENUM('UNKNOWN','DIGITAL_PDF','SCANNED_PDF','MIXED_PDF') NOT NULL DEFAULT 'UNKNOWN',
    processing_status ENUM('UPLOADED','PARSING','PARSED','PROCESSING','COMPLETED','FAILED') NOT NULL DEFAULT 'UPLOADED',
    error_message TEXT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    INDEX idx_documents_sha256 (sha256),
    INDEX idx_documents_status (processing_status),
    CONSTRAINT fk_documents_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS document_pages (
    id CHAR(36) PRIMARY KEY,
    document_id CHAR(36) NOT NULL,
    page_number INT UNSIGNED NOT NULL,
    text LONGTEXT NOT NULL,
    width DECIMAL(12,4) NULL,
    height DECIMAL(12,4) NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_document_page (document_id, page_number),
    CONSTRAINT fk_pages_document FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS processing_runs (
    id CHAR(36) PRIMARY KEY,
    document_id CHAR(36) NOT NULL,
    pipeline_name VARCHAR(128) NOT NULL,
    pipeline_version VARCHAR(64) NOT NULL,
    status ENUM('QUEUED','RUNNING','COMPLETED','FAILED') NOT NULL DEFAULT 'QUEUED',
    started_at TIMESTAMP(6) NULL,
    completed_at TIMESTAMP(6) NULL,
    error_message TEXT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    INDEX idx_runs_document (document_id),
    CONSTRAINT fk_runs_document FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS document_ground_truth (
    id CHAR(36) PRIMARY KEY,
    document_id CHAR(36) NOT NULL UNIQUE,
    document_type ENUM('EOB','MEDICAL_BILL','CLAIM_DENIAL','OTHER') NOT NULL,
    annotation_version VARCHAR(32) NOT NULL DEFAULT 'v1',
    annotated_by VARCHAR(255) NULL,
    review_status ENUM('DRAFT','REVIEWED','APPROVED') NOT NULL DEFAULT 'DRAFT',
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    CONSTRAINT fk_ground_truth_document FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS ground_truth_fields (
    id CHAR(36) PRIMARY KEY,
    ground_truth_id CHAR(36) NOT NULL,
    field_name VARCHAR(128) NOT NULL,
    raw_value TEXT NULL,
    normalized_value TEXT NULL,
    page_number INT UNSIGNED NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    INDEX idx_gt_fields_name (field_name),
    CONSTRAINT fk_gt_fields_ground_truth FOREIGN KEY (ground_truth_id) REFERENCES document_ground_truth(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS datasets (
    id CHAR(36) PRIMARY KEY,
    name VARCHAR(128) NOT NULL,
    version VARCHAR(32) NOT NULL,
    description TEXT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_dataset_name_version (name, version)
);

CREATE TABLE IF NOT EXISTS dataset_documents (
    dataset_id CHAR(36) NOT NULL,
    document_id CHAR(36) NOT NULL,
    split ENUM('DEVELOPMENT','VALIDATION','TEST') NOT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (dataset_id, document_id),
    INDEX idx_dataset_split (dataset_id, split),
    CONSTRAINT fk_dd_dataset FOREIGN KEY (dataset_id) REFERENCES datasets(id) ON DELETE CASCADE,
    CONSTRAINT fk_dd_document FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS experiments (
    id CHAR(36) PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    description TEXT NULL,
    pipeline_name VARCHAR(128) NOT NULL,
    pipeline_version VARCHAR(64) NOT NULL,
    model_name VARCHAR(128) NULL,
    model_version VARCHAR(128) NULL,
    prompt_version VARCHAR(64) NULL,
    schema_version VARCHAR(64) NULL,
    dataset_id CHAR(36) NOT NULL,
    configuration_json JSON NULL,
    status ENUM('CREATED','RUNNING','COMPLETED','FAILED') NOT NULL DEFAULT 'CREATED',
    started_at TIMESTAMP(6) NULL,
    completed_at TIMESTAMP(6) NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    CONSTRAINT fk_experiment_dataset FOREIGN KEY (dataset_id) REFERENCES datasets(id)
);

CREATE TABLE IF NOT EXISTS extraction_results (
    id CHAR(36) PRIMARY KEY,
    processing_run_id CHAR(36) NOT NULL,
    experiment_id CHAR(36) NULL,
    field_name VARCHAR(128) NOT NULL,
    raw_value TEXT NULL,
    normalized_value TEXT NULL,
    confidence DECIMAL(6,5) NULL,
    page_number INT UNSIGNED NULL,
    evidence_text TEXT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    INDEX idx_extraction_field (field_name),
    CONSTRAINT fk_er_run FOREIGN KEY (processing_run_id) REFERENCES processing_runs(id) ON DELETE CASCADE,
    CONSTRAINT fk_er_experiment FOREIGN KEY (experiment_id) REFERENCES experiments(id) ON DELETE SET NULL
);
