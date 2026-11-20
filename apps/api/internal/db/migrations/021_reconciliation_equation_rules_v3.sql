CREATE TABLE IF NOT EXISTS reconciliation_e2e_run_provenance (
    run_id CHAR(36) PRIMARY KEY,
    evaluation_mode ENUM('FULL_PIPELINE','REUSED_UPSTREAM_OUTPUTS') NOT NULL DEFAULT 'FULL_PIPELINE',
    source_run_id CHAR(36) NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    CONSTRAINT fk_reconciliation_e2e_provenance_run FOREIGN KEY (run_id) REFERENCES reconciliation_e2e_runs(id) ON DELETE CASCADE,
    CONSTRAINT fk_reconciliation_e2e_provenance_source FOREIGN KEY (source_run_id) REFERENCES reconciliation_e2e_runs(id) ON DELETE SET NULL
);

INSERT IGNORE INTO reconciliation_benchmarks
(id,name,version,description,status,schema_version,pairing_version,reconciliation_version)
VALUES
('7872192d-7c31-4e38-bf0e-fc13634eaf03','health-admin-reconciliation','v2',
 'Canonical reconciliation benchmark evaluated with equation-based financial consistency rules. Cloned from frozen v1 cases so the reconciliation-rule change can be tested while holding scenario inputs constant.',
 'FROZEN','health-admin-reconciliation-schema-v1','episode_pairing_v2_canonical','eob_bill_reconciliation_v3_equation_based');

INSERT IGNORE INTO reconciliation_benchmark_cases
(id,benchmark_id,scenario_key,case_key,candidate_label,expected_is_same_episode,expected_pair_status,expected_overall_status,eob_fields_json,bill_fields_json,notes)
SELECT UUID(),'7872192d-7c31-4e38-bf0e-fc13634eaf03',scenario_key,case_key,candidate_label,expected_is_same_episode,expected_pair_status,expected_overall_status,eob_fields_json,bill_fields_json,notes
FROM reconciliation_benchmark_cases
WHERE benchmark_id='4c695040-a36c-499e-b808-6ee01d8165bd';

INSERT IGNORE INTO reconciliation_e2e_benchmarks
(id,name,version,description,status,model_name,classification_prompt_version,extraction_prompt_version,schema_version,pairing_version,reconciliation_version)
VALUES
('be684880-ce4c-4f25-a167-f2d79f9a78c8','health-admin-reconciliation','v3',
 'Equation-based reconciliation evaluation over the same eight frozen synthetic PDFs used by v2. Upstream classification/extraction outputs may be reused from a completed compatible v2 run so reconciliation changes can be isolated without additional model calls.',
 'FROZEN','gemini-3.5-flash-lite','health-admin-doc-classification-v1','health-admin-structured-extraction-v2-schema-constrained','health-admin-reconciliation-schema-v1','episode_pairing_v2_canonical','eob_bill_reconciliation_v3_equation_based');

INSERT IGNORE INTO reconciliation_e2e_documents
(id,benchmark_id,document_key,episode_key,role,filename,fixture_path,expected_document_type,expected_fields_json)
SELECT UUID(),'be684880-ce4c-4f25-a167-f2d79f9a78c8',document_key,episode_key,role,filename,fixture_path,expected_document_type,expected_fields_json
FROM reconciliation_e2e_documents
WHERE benchmark_id='36d36593-4ed4-4845-b548-5393a939ff92';

INSERT IGNORE INTO reconciliation_e2e_scenarios
(id,benchmark_id,scenario_key,eob_document_key,expected_bill_document_key,expected_pair_status,expected_overall_status,notes)
SELECT UUID(),'be684880-ce4c-4f25-a167-f2d79f9a78c8',scenario_key,eob_document_key,expected_bill_document_key,expected_pair_status,expected_overall_status,notes
FROM reconciliation_e2e_scenarios
WHERE benchmark_id='36d36593-4ed4-4845-b548-5393a939ff92';
