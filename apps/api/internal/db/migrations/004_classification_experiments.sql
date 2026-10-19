CREATE TABLE IF NOT EXISTS classification_results (
    id CHAR(36) PRIMARY KEY,
    experiment_id CHAR(36) NOT NULL,
    document_id CHAR(36) NOT NULL,
    split ENUM('DEVELOPMENT','VALIDATION','TEST') NOT NULL,
    actual_class ENUM('EOB','MEDICAL_BILL','CLAIM_DENIAL','OTHER') NOT NULL,
    predicted_class ENUM('EOB','MEDICAL_BILL','CLAIM_DENIAL','OTHER') NOT NULL,
    confidence DECIMAL(8,7) NULL,
    correct BOOLEAN NOT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_classification_experiment_document (experiment_id, document_id),
    INDEX idx_classification_experiment (experiment_id),
    INDEX idx_classification_document (document_id),
    INDEX idx_classification_split (experiment_id, split),
    CONSTRAINT fk_cr_experiment FOREIGN KEY (experiment_id) REFERENCES experiments(id) ON DELETE CASCADE,
    CONSTRAINT fk_cr_document FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS experiment_metrics (
    id CHAR(36) PRIMARY KEY,
    experiment_id CHAR(36) NOT NULL UNIQUE,
    evaluation_split ENUM('VALIDATION','TEST') NOT NULL,
    training_sample_count INT UNSIGNED NOT NULL,
    evaluation_sample_count INT UNSIGNED NOT NULL,
    accuracy DECIMAL(10,9) NOT NULL,
    macro_precision DECIMAL(10,9) NOT NULL,
    macro_recall DECIMAL(10,9) NOT NULL,
    macro_f1 DECIMAL(10,9) NOT NULL,
    label_order_json JSON NOT NULL,
    confusion_matrix_json JSON NOT NULL,
    per_class_json JSON NOT NULL,
    training_class_counts_json JSON NOT NULL,
    evaluation_class_counts_json JSON NOT NULL,
    model_json JSON NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    CONSTRAINT fk_em_experiment FOREIGN KEY (experiment_id) REFERENCES experiments(id) ON DELETE CASCADE
);
