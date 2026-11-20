-- Persist the completed reconciliation final TEST as an immutable research attestation.
-- Safe on fresh databases: the INSERT only succeeds after the single FINAL_TEST run is COMPLETED.

CREATE TABLE IF NOT EXISTS reconciliation_final_test_attestations (
    benchmark_id CHAR(36) PRIMARY KEY,
    run_id CHAR(36) NOT NULL UNIQUE,
    freeze_key VARCHAR(96) NOT NULL,
    evaluation_mode VARCHAR(64) NOT NULL,
    total_documents INT UNSIGNED NOT NULL,
    scenario_count INT UNSIGNED NOT NULL,
    scenario_pass_count INT UNSIGNED NOT NULL,
    classification_accuracy DECIMAL(9,6) NOT NULL,
    extraction_presence_f1 DECIMAL(9,6) NOT NULL,
    extraction_normalized_value_accuracy DECIMAL(9,6) NOT NULL,
    extraction_field_exact_accuracy DECIMAL(9,6) NOT NULL,
    pairing_top1_accuracy DECIMAL(9,6) NOT NULL,
    no_match_abstention_accuracy DECIMAL(9,6) NOT NULL,
    reconciliation_accuracy DECIMAL(9,6) NOT NULL,
    end_to_end_scenario_accuracy DECIMAL(9,6) NOT NULL,
    result_sha256 CHAR(64) NOT NULL,
    conclusion ENUM('FINAL_TEST_LOCKED') NOT NULL DEFAULT 'FINAL_TEST_LOCKED',
    locked_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    CONSTRAINT fk_recon_final_attestation_benchmark FOREIGN KEY (benchmark_id) REFERENCES reconciliation_e2e_benchmarks(id),
    CONSTRAINT fk_recon_final_attestation_run FOREIGN KEY (run_id) REFERENCES reconciliation_e2e_runs(id)
);

INSERT IGNORE INTO reconciliation_final_test_attestations
(benchmark_id,run_id,freeze_key,evaluation_mode,total_documents,scenario_count,scenario_pass_count,
 classification_accuracy,extraction_presence_f1,extraction_normalized_value_accuracy,extraction_field_exact_accuracy,
 pairing_top1_accuracy,no_match_abstention_accuracy,reconciliation_accuracy,end_to_end_scenario_accuracy,result_sha256)
SELECT b.id,r.id,b.method_freeze_key,COALESCE(p.evaluation_mode,'FINAL_TEST_FULL_PIPELINE'),r.total_documents,
       (SELECT COUNT(*) FROM reconciliation_e2e_scenario_results s WHERE s.run_id=r.id),
       (SELECT COUNT(*) FROM reconciliation_e2e_scenario_results s WHERE s.run_id=r.id AND s.end_to_end_correct=1),
       r.classification_accuracy,r.extraction_presence_f1,r.extraction_normalized_value_accuracy,r.extraction_field_exact_accuracy,
       r.pairing_top1_accuracy,r.no_match_abstention_accuracy,r.reconciliation_accuracy,r.end_to_end_scenario_accuracy,
       SHA2(CONCAT_WS('|',r.id,b.method_freeze_key,COALESCE(p.evaluation_mode,'FINAL_TEST_FULL_PIPELINE'),r.total_documents,
         CAST(r.classification_accuracy AS CHAR),CAST(r.extraction_presence_f1 AS CHAR),CAST(r.extraction_normalized_value_accuracy AS CHAR),
         CAST(r.extraction_field_exact_accuracy AS CHAR),CAST(r.pairing_top1_accuracy AS CHAR),CAST(r.no_match_abstention_accuracy AS CHAR),
         CAST(r.reconciliation_accuracy AS CHAR),CAST(r.end_to_end_scenario_accuracy AS CHAR),
         (SELECT COUNT(*) FROM reconciliation_e2e_scenario_results s WHERE s.run_id=r.id),
         (SELECT COUNT(*) FROM reconciliation_e2e_scenario_results s WHERE s.run_id=r.id AND s.end_to_end_correct=1)),256)
FROM reconciliation_e2e_benchmarks b
JOIN reconciliation_e2e_runs r ON r.benchmark_id=b.id AND r.status='COMPLETED'
LEFT JOIN reconciliation_e2e_run_provenance p ON p.run_id=r.id
WHERE b.evaluation_role='FINAL_TEST'
  AND NOT EXISTS (SELECT 1 FROM reconciliation_final_test_attestations a WHERE a.benchmark_id=b.id);
