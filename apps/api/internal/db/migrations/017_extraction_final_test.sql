CREATE TABLE IF NOT EXISTS extraction_final_test_state (
    experiment_id CHAR(36) PRIMARY KEY,
    benchmark_id CHAR(36) NOT NULL,
    status ENUM('QUEUED','RUNNING','WAITING_FOR_QUOTA','WAITING_FOR_PROVIDER','PARTIAL_FAILURE','COMPLETED','FAILED') NOT NULL DEFAULT 'QUEUED',
    started_at DATETIME(6) NULL,
    completed_at DATETIME(6) NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    CONSTRAINT fk_extraction_final_test_experiment FOREIGN KEY (experiment_id) REFERENCES experiments(id) ON DELETE CASCADE,
    CONSTRAINT fk_extraction_final_test_benchmark FOREIGN KEY (benchmark_id) REFERENCES extraction_benchmarks(id) ON DELETE RESTRICT
);
