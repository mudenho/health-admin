CREATE TABLE IF NOT EXISTS final_test_classification_results (
    id CHAR(36) PRIMARY KEY,
    experiment_id CHAR(36) NOT NULL,
    document_id CHAR(36) NOT NULL,
    actual_class ENUM('EOB','MEDICAL_BILL','CLAIM_DENIAL','OTHER') NOT NULL,
    predicted_class ENUM('EOB','MEDICAL_BILL','CLAIM_DENIAL','OTHER') NOT NULL,
    confidence DECIMAL(8,7) NULL,
    correct BOOLEAN NOT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_final_test_experiment_document (experiment_id, document_id),
    INDEX idx_final_test_experiment (experiment_id),
    CONSTRAINT fk_ftr_experiment FOREIGN KEY (experiment_id) REFERENCES experiments(id) ON DELETE CASCADE,
    CONSTRAINT fk_ftr_document FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS final_test_metrics (
    id CHAR(36) PRIMARY KEY,
    experiment_id CHAR(36) NOT NULL UNIQUE,
    evaluation_split ENUM('TEST') NOT NULL DEFAULT 'TEST',
    training_sample_count INT UNSIGNED NOT NULL DEFAULT 0,
    evaluation_sample_count INT UNSIGNED NOT NULL,
    accuracy DECIMAL(10,9) NOT NULL,
    macro_precision DECIMAL(10,9) NOT NULL,
    macro_recall DECIMAL(10,9) NOT NULL,
    macro_f1 DECIMAL(10,9) NOT NULL,
    label_order_json JSON NOT NULL,
    confusion_matrix_json JSON NOT NULL,
    per_class_json JSON NOT NULL,
    evaluation_class_counts_json JSON NOT NULL,
    model_json JSON NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    CONSTRAINT fk_ftm_experiment FOREIGN KEY (experiment_id) REFERENCES experiments(id) ON DELETE CASCADE
);
