CREATE TABLE IF NOT EXISTS extraction_benchmarks (
    id CHAR(36) PRIMARY KEY,
    dataset_id CHAR(36) NOT NULL,
    name VARCHAR(128) NOT NULL,
    version VARCHAR(32) NOT NULL,
    status ENUM('FROZEN') NOT NULL DEFAULT 'FROZEN',
    source_dataset_name VARCHAR(128) NOT NULL,
    source_dataset_version VARCHAR(32) NOT NULL,
    primary_classes_json JSON NOT NULL,
    other_policy VARCHAR(64) NOT NULL,
    tier_criteria_json JSON NOT NULL,
    evaluation_rules_json JSON NOT NULL,
    audit_summary_json JSON NOT NULL,
    frozen_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_extraction_benchmark_dataset_name_version (dataset_id, name, version),
    CONSTRAINT fk_extraction_benchmark_dataset FOREIGN KEY (dataset_id) REFERENCES datasets(id) ON DELETE RESTRICT
);

CREATE TABLE IF NOT EXISTS extraction_benchmark_documents (
    benchmark_id CHAR(36) NOT NULL,
    document_id CHAR(36) NOT NULL,
    split ENUM('DEVELOPMENT','VALIDATION','TEST') NOT NULL,
    document_type ENUM('EOB','MEDICAL_BILL','CLAIM_DENIAL','OTHER') NOT NULL,
    scope ENUM('PRIMARY_EXTRACTION','SCHEMA_ROUTING_ONLY') NOT NULL,
    annotation_version VARCHAR(32) NOT NULL,
    review_status ENUM('DRAFT','REVIEWED','APPROVED') NOT NULL,
    PRIMARY KEY (benchmark_id, document_id),
    INDEX idx_extraction_benchmark_documents_split (benchmark_id, split),
    CONSTRAINT fk_ebd_benchmark FOREIGN KEY (benchmark_id) REFERENCES extraction_benchmarks(id) ON DELETE CASCADE,
    CONSTRAINT fk_ebd_document FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE RESTRICT
);

CREATE TABLE IF NOT EXISTS extraction_benchmark_fields (
    benchmark_id CHAR(36) NOT NULL,
    document_type ENUM('EOB','MEDICAL_BILL','CLAIM_DENIAL','OTHER') NOT NULL,
    field_name VARCHAR(128) NOT NULL,
    canonical_name VARCHAR(128) NOT NULL,
    tier ENUM('CORE','EXTENDED','RARE','OUT_OF_SCOPE') NOT NULL,
    annotated_docs INT UNSIGNED NOT NULL,
    present_docs INT UNSIGNED NOT NULL,
    development_present INT UNSIGNED NOT NULL,
    validation_present INT UNSIGNED NOT NULL,
    test_present INT UNSIGNED NOT NULL,
    raw_value_count INT UNSIGNED NOT NULL,
    normalized_value_count INT UNSIGNED NOT NULL,
    page_evidence_count INT UNSIGNED NOT NULL,
    PRIMARY KEY (benchmark_id, document_type, field_name),
    INDEX idx_extraction_benchmark_fields_tier (benchmark_id, document_type, tier),
    CONSTRAINT fk_ebf_benchmark FOREIGN KEY (benchmark_id) REFERENCES extraction_benchmarks(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS extraction_benchmark_ground_truth (
    benchmark_id CHAR(36) NOT NULL,
    source_field_id CHAR(36) NOT NULL,
    document_id CHAR(36) NOT NULL,
    split ENUM('DEVELOPMENT','VALIDATION','TEST') NOT NULL,
    document_type ENUM('EOB','MEDICAL_BILL','CLAIM_DENIAL','OTHER') NOT NULL,
    field_name VARCHAR(128) NOT NULL,
    canonical_name VARCHAR(128) NOT NULL,
    tier ENUM('CORE','EXTENDED','RARE','OUT_OF_SCOPE') NOT NULL,
    semantic_state ENUM('PRESENT','ABSENT','TEMPLATE_PLACEHOLDER') NOT NULL,
    raw_value TEXT NULL,
    normalized_value TEXT NULL,
    page_number INT UNSIGNED NULL,
    PRIMARY KEY (benchmark_id, source_field_id),
    INDEX idx_ebgt_document (benchmark_id, document_id),
    INDEX idx_ebgt_field (benchmark_id, document_type, field_name),
    INDEX idx_ebgt_semantic_state (benchmark_id, semantic_state),
    CONSTRAINT fk_ebgt_benchmark FOREIGN KEY (benchmark_id) REFERENCES extraction_benchmarks(id) ON DELETE CASCADE,
    CONSTRAINT fk_ebgt_document FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE RESTRICT
);
