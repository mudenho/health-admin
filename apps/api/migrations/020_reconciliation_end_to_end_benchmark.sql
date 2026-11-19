CREATE TABLE IF NOT EXISTS reconciliation_e2e_benchmarks (
    id CHAR(36) PRIMARY KEY,
    name VARCHAR(128) NOT NULL,
    version VARCHAR(32) NOT NULL,
    description TEXT NOT NULL,
    status ENUM('DRAFT','FROZEN') NOT NULL DEFAULT 'FROZEN',
    model_name VARCHAR(128) NOT NULL,
    classification_prompt_version VARCHAR(128) NOT NULL,
    extraction_prompt_version VARCHAR(128) NOT NULL,
    schema_version VARCHAR(96) NOT NULL,
    pairing_version VARCHAR(96) NOT NULL,
    reconciliation_version VARCHAR(96) NOT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_reconciliation_e2e_benchmark_version (name, version)
);

CREATE TABLE IF NOT EXISTS reconciliation_e2e_documents (
    id CHAR(36) PRIMARY KEY,
    benchmark_id CHAR(36) NOT NULL,
    document_key VARCHAR(64) NOT NULL,
    episode_key VARCHAR(64) NULL,
    role ENUM('EOB','MEDICAL_BILL') NOT NULL,
    filename VARCHAR(255) NOT NULL,
    fixture_path VARCHAR(255) NOT NULL,
    expected_document_type ENUM('EOB','MEDICAL_BILL','CLAIM_DENIAL','OTHER') NOT NULL,
    expected_fields_json JSON NOT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_reconciliation_e2e_document_key (benchmark_id, document_key),
    CONSTRAINT fk_reconciliation_e2e_document_benchmark FOREIGN KEY (benchmark_id) REFERENCES reconciliation_e2e_benchmarks(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS reconciliation_e2e_scenarios (
    id CHAR(36) PRIMARY KEY,
    benchmark_id CHAR(36) NOT NULL,
    scenario_key VARCHAR(64) NOT NULL,
    eob_document_key VARCHAR(64) NOT NULL,
    expected_bill_document_key VARCHAR(64) NULL,
    expected_pair_status ENUM('LIKELY_SAME_EPISODE','POSSIBLE_MATCH','UNLIKELY_MATCH','INSUFFICIENT_INFORMATION') NOT NULL,
    expected_overall_status ENUM('CONSISTENT','MISMATCH','INSUFFICIENT_INFORMATION') NOT NULL,
    notes TEXT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_reconciliation_e2e_scenario (benchmark_id, scenario_key),
    CONSTRAINT fk_reconciliation_e2e_scenario_benchmark FOREIGN KEY (benchmark_id) REFERENCES reconciliation_e2e_benchmarks(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS reconciliation_e2e_runs (
    id CHAR(36) PRIMARY KEY,
    benchmark_id CHAR(36) NOT NULL,
    status ENUM('QUEUED','RUNNING','WAITING_FOR_QUOTA','WAITING_FOR_PROVIDER','COMPLETED','FAILED') NOT NULL DEFAULT 'QUEUED',
    total_documents INT UNSIGNED NOT NULL,
    completed_documents INT UNSIGNED NOT NULL DEFAULT 0,
    current_document_key VARCHAR(64) NULL,
    classification_accuracy DECIMAL(8,6) NULL,
    extraction_presence_f1 DECIMAL(8,6) NULL,
    extraction_normalized_value_accuracy DECIMAL(8,6) NULL,
    extraction_field_exact_accuracy DECIMAL(8,6) NULL,
    pairing_top1_accuracy DECIMAL(8,6) NULL,
    no_match_abstention_accuracy DECIMAL(8,6) NULL,
    reconciliation_accuracy DECIMAL(8,6) NULL,
    end_to_end_scenario_accuracy DECIMAL(8,6) NULL,
    next_retry_at DATETIME(6) NULL,
    last_error TEXT NULL,
    started_at DATETIME(6) NULL,
    completed_at DATETIME(6) NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    INDEX idx_reconciliation_e2e_run_benchmark (benchmark_id, created_at),
    CONSTRAINT fk_reconciliation_e2e_run_benchmark FOREIGN KEY (benchmark_id) REFERENCES reconciliation_e2e_benchmarks(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS reconciliation_e2e_document_jobs (
    id CHAR(36) PRIMARY KEY,
    run_id CHAR(36) NOT NULL,
    document_id CHAR(36) NOT NULL,
    status ENUM('PENDING','INGESTING','CLASSIFYING','EXTRACTING','WAITING_FOR_QUOTA','WAITING_FOR_PROVIDER','COMPLETED','FAILED') NOT NULL DEFAULT 'PENDING',
    stage ENUM('INGESTION','CLASSIFICATION','EXTRACTION','COMPLETED') NOT NULL DEFAULT 'INGESTION',
    attempt_count INT UNSIGNED NOT NULL DEFAULT 0,
    parser_source_type VARCHAR(32) NULL,
    parser_page_count INT UNSIGNED NULL,
    parser_layout_version VARCHAR(64) NULL,
    predicted_document_type VARCHAR(32) NULL,
    classification_confidence DECIMAL(8,6) NULL,
    classification_reason TEXT NULL,
    classification_correct BOOLEAN NULL,
    extraction_predictions_json JSON NULL,
    canonical_fields_json JSON NULL,
    classification_gemini_file_name VARCHAR(255) NULL,
    classification_gemini_file_uri TEXT NULL,
    classification_gemini_file_expires_at DATETIME(6) NULL,
    extraction_gemini_file_name VARCHAR(255) NULL,
    extraction_gemini_file_uri TEXT NULL,
    extraction_gemini_file_expires_at DATETIME(6) NULL,
    next_retry_at DATETIME(6) NULL,
    last_error TEXT NULL,
    started_at DATETIME(6) NULL,
    completed_at DATETIME(6) NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_reconciliation_e2e_job_document (run_id, document_id),
    INDEX idx_reconciliation_e2e_job_status (run_id, status, next_retry_at),
    CONSTRAINT fk_reconciliation_e2e_job_run FOREIGN KEY (run_id) REFERENCES reconciliation_e2e_runs(id) ON DELETE CASCADE,
    CONSTRAINT fk_reconciliation_e2e_job_document FOREIGN KEY (document_id) REFERENCES reconciliation_e2e_documents(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS reconciliation_e2e_scenario_results (
    id CHAR(36) PRIMARY KEY,
    run_id CHAR(36) NOT NULL,
    scenario_key VARCHAR(64) NOT NULL,
    expected_bill_document_key VARCHAR(64) NULL,
    actual_top_bill_document_key VARCHAR(64) NULL,
    expected_pair_status ENUM('LIKELY_SAME_EPISODE','POSSIBLE_MATCH','UNLIKELY_MATCH','INSUFFICIENT_INFORMATION') NOT NULL,
    actual_pair_status ENUM('LIKELY_SAME_EPISODE','POSSIBLE_MATCH','UNLIKELY_MATCH','INSUFFICIENT_INFORMATION') NOT NULL,
    expected_overall_status ENUM('CONSISTENT','MISMATCH','INSUFFICIENT_INFORMATION') NOT NULL,
    actual_overall_status ENUM('CONSISTENT','MISMATCH','INSUFFICIENT_INFORMATION') NOT NULL,
    episode_score DECIMAL(5,1) NOT NULL,
    evidence_coverage DECIMAL(5,1) NOT NULL,
    ranking_correct BOOLEAN NOT NULL,
    pair_status_correct BOOLEAN NOT NULL,
    reconciliation_correct BOOLEAN NOT NULL,
    end_to_end_correct BOOLEAN NOT NULL,
    comparisons_json JSON NOT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_reconciliation_e2e_scenario_result (run_id, scenario_key),
    CONSTRAINT fk_reconciliation_e2e_scenario_result_run FOREIGN KEY (run_id) REFERENCES reconciliation_e2e_runs(id) ON DELETE CASCADE
);

INSERT INTO reconciliation_e2e_benchmarks
(id,name,version,description,status,model_name,classification_prompt_version,extraction_prompt_version,schema_version,pairing_version,reconciliation_version)
VALUES
('36d36593-4ed4-4845-b548-5393a939ff92','health-admin-reconciliation','v2',
 'Paired-PDF end-to-end benchmark for Health Admin. Eight synthetic PDFs exercise document classification, schema-constrained multimodal extraction, canonical field mapping, EOB-to-bill candidate ranking, financial reconciliation, distractor rejection, and no-match abstention.',
 'FROZEN','gemini-3.5-flash-lite','health-admin-doc-classification-v1','health-admin-structured-extraction-v2-schema-constrained','health-admin-reconciliation-schema-v1','episode_pairing_v2_canonical','eob_bill_reconciliation_v2_canonical');

INSERT INTO reconciliation_e2e_documents
(id,benchmark_id,document_key,episode_key,role,filename,fixture_path,expected_document_type,expected_fields_json)
VALUES
('650aca2b-6ac3-483f-85f3-3b14c1963a3b','36d36593-4ed4-4845-b548-5393a939ff92','E2E-001-EOB','E2E-001','EOB','e2e-001-eob.pdf','reconciliation_v2_fixtures/e2e-001-eob.pdf','EOB',
 '{"provider_name":"Summit Health Center","patient_name":"Alice Carter","member_id":"M1001","service_date":"2026-05-01","claim_number":"CLM1001","billed_amount":"1200.00","allowed_amount":"800.00","plan_paid":"600.00","patient_responsibility":"200.00"}'),
('28551e59-15a3-4096-8d27-468227842676','36d36593-4ed4-4845-b548-5393a939ff92','E2E-001-BILL','E2E-001','MEDICAL_BILL','e2e-001-bill.pdf','reconciliation_v2_fixtures/e2e-001-bill.pdf','MEDICAL_BILL',
 '{"provider_name":"Summit Health Center","patient_name":"Alice Carter","member_id":"M1001","service_date":"2026-05-01","claim_number":"CLM1001","billed_amount":"1200.00","insurance_payment":"600.00","adjustments":"400.00","balance_due":"200.00"}'),
('6e8f8a04-8b33-4ffb-b34b-6bf654752e71','36d36593-4ed4-4845-b548-5393a939ff92','E2E-002-EOB','E2E-002','EOB','e2e-002-eob.pdf','reconciliation_v2_fixtures/e2e-002-eob.pdf','EOB',
 '{"provider_name":"Valley Orthopedics","patient_name":"Brian Lee","member_id":"M2002","service_date":"2026-06-14","claim_number":"CLM2002","billed_amount":"850.00","allowed_amount":"600.00","plan_paid":"480.00","patient_responsibility":"120.00"}'),
('2244415a-04c1-486c-9be7-ef4653d69657','36d36593-4ed4-4845-b548-5393a939ff92','E2E-002-BILL','E2E-002','MEDICAL_BILL','e2e-002-bill.pdf','reconciliation_v2_fixtures/e2e-002-bill.pdf','MEDICAL_BILL',
 '{"provider_name":"Valley Orthopedics Clinic","patient_name":"Brian Lee","member_id":"M2002","service_date":"2026-06-14","claim_number":"CLM2002","billed_amount":"850.00","insurance_payment":"480.00","adjustments":"250.00","balance_due":"220.00"}'),
('58d89cff-d383-41b3-88a5-ad04e336be7a','36d36593-4ed4-4845-b548-5393a939ff92','E2E-003-EOB','E2E-003','EOB','e2e-003-eob.pdf','reconciliation_v2_fixtures/e2e-003-eob.pdf','EOB',
 '{"provider_name":"Mercy Medical Group","patient_name":"Carol Diaz","member_id":"M3003","service_date":"2026-07-10","claim_number":null,"billed_amount":"500.00","allowed_amount":"350.00","plan_paid":"280.00","patient_responsibility":"70.00"}'),
('7c87eaa2-90f8-42ce-83cf-da8e135534b3','36d36593-4ed4-4845-b548-5393a939ff92','E2E-003-BILL','E2E-003','MEDICAL_BILL','e2e-003-bill.pdf','reconciliation_v2_fixtures/e2e-003-bill.pdf','MEDICAL_BILL',
 '{"provider_name":"Mercy Medical Group - Riverside","patient_name":"Carol Diaz","member_id":"M3003","service_date":"2026-07-11","claim_number":null,"billed_amount":"500.00","insurance_payment":"280.00","adjustments":"150.00","balance_due":"70.00"}'),
('94a51155-ea04-4d19-85fe-b40faae10350','36d36593-4ed4-4845-b548-5393a939ff92','E2E-004-EOB','E2E-004','EOB','e2e-004-eob.pdf','reconciliation_v2_fixtures/e2e-004-eob.pdf','EOB',
 '{"provider_name":"Cedar Imaging Center","patient_name":"David Nguyen","member_id":"M4004","service_date":"2026-08-20","claim_number":"CLM4004","billed_amount":"900.00","allowed_amount":"600.00","plan_paid":"450.00","patient_responsibility":"150.00"}'),
('b3cc900d-2e34-41f5-a2e7-1ae955a2fee7','36d36593-4ed4-4845-b548-5393a939ff92','E2E-004-DISTRACTOR',NULL,'MEDICAL_BILL','e2e-004-distractor-bill.pdf','reconciliation_v2_fixtures/e2e-004-distractor-bill.pdf','MEDICAL_BILL',
 '{"provider_name":"Cedar Imaging Center","patient_name":"Emma Stone","member_id":"M9999","service_date":"2026-09-30","claim_number":"CLM9999","billed_amount":"900.00","insurance_payment":"600.00","adjustments":"150.00","balance_due":"150.00"}');

INSERT INTO reconciliation_e2e_scenarios
(id,benchmark_id,scenario_key,eob_document_key,expected_bill_document_key,expected_pair_status,expected_overall_status,notes)
VALUES
('75ff26d7-3d47-44d0-9f3c-036b83aa00c5','36d36593-4ed4-4845-b548-5393a939ff92','E2E-001','E2E-001-EOB','E2E-001-BILL','LIKELY_SAME_EPISODE','CONSISTENT','Exact episode match with fully consistent financial values.'),
('dd969b2d-eb69-48a2-a7dd-8ce381acf2cd','36d36593-4ed4-4845-b548-5393a939ff92','E2E-002','E2E-002-EOB','E2E-002-BILL','LIKELY_SAME_EPISODE','MISMATCH','Same episode with a deliberately overstated provider balance due.'),
('abe8e909-7172-4ba0-be41-011b83d31475','36d36593-4ed4-4845-b548-5393a939ff92','E2E-003','E2E-003-EOB','E2E-003-BILL','LIKELY_SAME_EPISODE','CONSISTENT','Provider-name variation and a one-day service-date offset; finances remain consistent.'),
('87ee2f64-fca6-4a68-8a2e-e712050a75c0','36d36593-4ed4-4845-b548-5393a939ff92','E2E-004','E2E-004-EOB',NULL,'UNLIKELY_MATCH','INSUFFICIENT_INFORMATION','No true matching bill exists. The nearest distractor shares provider and billed amount but has conflicting patient identity and a distant service date.');
