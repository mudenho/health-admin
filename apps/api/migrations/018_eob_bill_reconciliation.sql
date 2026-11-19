CREATE TABLE IF NOT EXISTS reconciliation_runs (
    id CHAR(36) PRIMARY KEY,
    eob_document_id CHAR(36) NOT NULL,
    bill_document_id CHAR(36) NOT NULL,
    source_mode ENUM('GROUND_TRUTH','MODEL_OUTPUT') NOT NULL,
    extraction_experiment_id CHAR(36) NULL,
    pair_status ENUM('LIKELY_SAME_EPISODE','POSSIBLE_MATCH','UNLIKELY_MATCH','INSUFFICIENT_INFORMATION') NOT NULL,
    overall_status ENUM('CONSISTENT','MISMATCH','INSUFFICIENT_INFORMATION') NOT NULL,
    summary TEXT NOT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    INDEX idx_reconciliation_documents (eob_document_id, bill_document_id),
    INDEX idx_reconciliation_created (created_at),
    CONSTRAINT fk_reconciliation_eob FOREIGN KEY (eob_document_id) REFERENCES documents(id) ON DELETE RESTRICT,
    CONSTRAINT fk_reconciliation_bill FOREIGN KEY (bill_document_id) REFERENCES documents(id) ON DELETE RESTRICT,
    CONSTRAINT fk_reconciliation_experiment FOREIGN KEY (extraction_experiment_id) REFERENCES experiments(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS reconciliation_comparisons (
    id CHAR(36) PRIMARY KEY,
    run_id CHAR(36) NOT NULL,
    comparison_key VARCHAR(64) NOT NULL,
    label VARCHAR(128) NOT NULL,
    category ENUM('IDENTITY','SERVICE','FINANCIAL') NOT NULL,
    eob_field_name VARCHAR(128) NULL,
    bill_field_name VARCHAR(128) NULL,
    eob_value TEXT NULL,
    bill_value TEXT NULL,
    eob_page_number INT UNSIGNED NULL,
    bill_page_number INT UNSIGNED NULL,
    eob_evidence_text TEXT NULL,
    bill_evidence_text TEXT NULL,
    status ENUM('MATCH','MISMATCH','INSUFFICIENT_INFORMATION','NOT_APPLICABLE') NOT NULL,
    difference_amount DECIMAL(14,2) NULL,
    rationale TEXT NOT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_reconciliation_comparison (run_id, comparison_key),
    INDEX idx_reconciliation_comparison_status (run_id, status),
    CONSTRAINT fk_reconciliation_comparison_run FOREIGN KEY (run_id) REFERENCES reconciliation_runs(id) ON DELETE CASCADE
);
