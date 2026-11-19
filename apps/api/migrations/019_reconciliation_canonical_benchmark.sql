ALTER TABLE reconciliation_runs
    ADD COLUMN episode_score DECIMAL(5,1) NULL AFTER pair_status,
    ADD COLUMN evidence_coverage DECIMAL(5,1) NULL AFTER episode_score,
    ADD COLUMN pairing_version VARCHAR(64) NULL AFTER evidence_coverage;

CREATE TABLE IF NOT EXISTS reconciliation_benchmarks (
    id CHAR(36) PRIMARY KEY,
    name VARCHAR(128) NOT NULL,
    version VARCHAR(32) NOT NULL,
    description TEXT NOT NULL,
    status ENUM('DRAFT','FROZEN') NOT NULL DEFAULT 'FROZEN',
    schema_version VARCHAR(96) NOT NULL,
    pairing_version VARCHAR(96) NOT NULL,
    reconciliation_version VARCHAR(96) NOT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_reconciliation_benchmark_version (name, version)
);

CREATE TABLE IF NOT EXISTS reconciliation_benchmark_cases (
    id CHAR(36) PRIMARY KEY,
    benchmark_id CHAR(36) NOT NULL,
    scenario_key VARCHAR(64) NOT NULL,
    case_key VARCHAR(64) NOT NULL,
    candidate_label VARCHAR(160) NOT NULL,
    expected_is_same_episode BOOLEAN NOT NULL DEFAULT FALSE,
    expected_pair_status ENUM('LIKELY_SAME_EPISODE','POSSIBLE_MATCH','UNLIKELY_MATCH','INSUFFICIENT_INFORMATION') NOT NULL,
    expected_overall_status ENUM('CONSISTENT','MISMATCH','INSUFFICIENT_INFORMATION') NOT NULL,
    eob_fields_json JSON NOT NULL,
    bill_fields_json JSON NOT NULL,
    notes TEXT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_reconciliation_benchmark_case (benchmark_id, case_key),
    INDEX idx_reconciliation_benchmark_scenario (benchmark_id, scenario_key),
    CONSTRAINT fk_reconciliation_benchmark_case FOREIGN KEY (benchmark_id) REFERENCES reconciliation_benchmarks(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS reconciliation_benchmark_runs (
    id CHAR(36) PRIMARY KEY,
    benchmark_id CHAR(36) NOT NULL,
    schema_version VARCHAR(96) NOT NULL,
    pairing_version VARCHAR(96) NOT NULL,
    reconciliation_version VARCHAR(96) NOT NULL,
    case_count INT UNSIGNED NOT NULL,
    scenario_count INT UNSIGNED NOT NULL,
    pair_status_accuracy DECIMAL(8,6) NOT NULL,
    overall_status_accuracy DECIMAL(8,6) NOT NULL,
    joint_accuracy DECIMAL(8,6) NOT NULL,
    positive_pair_recall DECIMAL(8,6) NOT NULL,
    negative_rejection_rate DECIMAL(8,6) NOT NULL,
    ranking_top1_accuracy DECIMAL(8,6) NOT NULL,
    no_match_abstention_accuracy DECIMAL(8,6) NOT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    INDEX idx_reconciliation_benchmark_run_created (benchmark_id, created_at),
    CONSTRAINT fk_reconciliation_benchmark_run FOREIGN KEY (benchmark_id) REFERENCES reconciliation_benchmarks(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS reconciliation_benchmark_case_results (
    id CHAR(36) PRIMARY KEY,
    run_id CHAR(36) NOT NULL,
    case_id CHAR(36) NOT NULL,
    actual_pair_status ENUM('LIKELY_SAME_EPISODE','POSSIBLE_MATCH','UNLIKELY_MATCH','INSUFFICIENT_INFORMATION') NOT NULL,
    actual_overall_status ENUM('CONSISTENT','MISMATCH','INSUFFICIENT_INFORMATION') NOT NULL,
    episode_score DECIMAL(5,1) NOT NULL,
    evidence_coverage DECIMAL(5,1) NOT NULL,
    pair_correct BOOLEAN NOT NULL,
    overall_correct BOOLEAN NOT NULL,
    joint_correct BOOLEAN NOT NULL,
    comparisons_json JSON NOT NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_reconciliation_benchmark_case_result (run_id, case_id),
    CONSTRAINT fk_reconciliation_benchmark_case_result_run FOREIGN KEY (run_id) REFERENCES reconciliation_benchmark_runs(id) ON DELETE CASCADE,
    CONSTRAINT fk_reconciliation_benchmark_case_result_case FOREIGN KEY (case_id) REFERENCES reconciliation_benchmark_cases(id) ON DELETE CASCADE
);

INSERT INTO reconciliation_benchmarks
(id,name,version,description,status,schema_version,pairing_version,reconciliation_version)
VALUES
('4c695040-a36c-499e-b808-6ee01d8165bd','health-admin-reconciliation','v1',
 'Synthetic canonical benchmark for isolating EOB-to-medical-bill episode pairing and administrative reconciliation logic from extraction error. Includes true pairs, distractors, sparse evidence, and controlled financial mismatches.',
 'FROZEN','health-admin-reconciliation-schema-v1','episode_pairing_v2_canonical','eob_bill_reconciliation_v2_canonical');

INSERT INTO reconciliation_benchmark_cases
(id,benchmark_id,scenario_key,case_key,candidate_label,expected_is_same_episode,expected_pair_status,expected_overall_status,eob_fields_json,bill_fields_json,notes)
VALUES
('9e1d05f0-e8be-4e64-a1d8-8145e507cf27','4c695040-a36c-499e-b808-6ee01d8165bd','S-001','S-001-TRUE','Exact episode; finances consistent',TRUE,'LIKELY_SAME_EPISODE','CONSISTENT',
 '{"provider_name":"Summit Health Center","patient_name":"Alice Carter","member_id":"M1001","service_date":"2026-05-01","claim_number":"CLM1001","billed_amount":"1200.00","allowed_amount":"800.00","plan_paid":"600.00","patient_responsibility":"200.00"}',
 '{"provider_name":"Summit Health Center","patient_name":"Alice Carter","member_id":"M1001","service_date":"2026-05-01","claim_number":"CLM1001","billed_amount":"1200.00","insurance_payment":"600.00","adjustments":"400.00","balance_due":"200.00"}',
 'Positive control with exact identity/date/charge alignment and consistent payment/balance.'),

('f164c407-2f40-487f-8bab-eec6d2502be9','4c695040-a36c-499e-b808-6ee01d8165bd','S-001','S-001-UNRELATED','Unrelated provider, patient, date, and amount',FALSE,'UNLIKELY_MATCH','INSUFFICIENT_INFORMATION',
 '{"provider_name":"Summit Health Center","patient_name":"Alice Carter","member_id":"M1001","service_date":"2026-05-01","billed_amount":"1200.00","plan_paid":"600.00","patient_responsibility":"200.00"}',
 '{"provider_name":"Harbor Orthopedics","patient_name":"Brian Lee","member_id":"M8800","service_date":"2026-08-19","billed_amount":"725.00","insurance_payment":"500.00","balance_due":"125.00"}',
 'Negative control with multiple hard conflicts.'),

('9317c30b-9efa-4a80-86eb-85a61396c612','4c695040-a36c-499e-b808-6ee01d8165bd','S-001','S-001-SPARSE','Only one matching amount observed',FALSE,'INSUFFICIENT_INFORMATION','INSUFFICIENT_INFORMATION',
 '{"billed_amount":"1200.00"}',
 '{"billed_amount":"1200.00"}',
 'A single monetary coincidence must not establish episode identity.'),

('046e4f97-220e-49d2-a615-34ed1337808f','4c695040-a36c-499e-b808-6ee01d8165bd','S-002','S-002-TRUE-MISMATCH','Same episode; patient balance mismatch',TRUE,'LIKELY_SAME_EPISODE','MISMATCH',
 '{"provider_name":"Cedar Valley Hospital","patient_name":"Ben Ortiz","member_id":"CV204","service_date":"2026-06-12","billed_amount":"2400.00","plan_paid":"1700.00","patient_responsibility":"300.00"}',
 '{"provider_name":"Cedar Valley Hospital","patient_name":"Ben Ortiz","member_id":"CV204","service_date":"2026-06-12","billed_amount":"2400.00","insurance_payment":"1700.00","balance_due":"450.00"}',
 'Pairing should remain strong even though the provider balance conflicts with EOB patient responsibility.'),

('c02b5441-6135-43fe-94a7-d0283fe711ca','4c695040-a36c-499e-b808-6ee01d8165bd','S-002','S-002-DISTRACTOR-DATE','Same provider/charge but different patient and distant date',FALSE,'UNLIKELY_MATCH','INSUFFICIENT_INFORMATION',
 '{"provider_name":"Cedar Valley Hospital","patient_name":"Ben Ortiz","member_id":"CV204","service_date":"2026-06-12","billed_amount":"2400.00","plan_paid":"1700.00","patient_responsibility":"300.00"}',
 '{"provider_name":"Cedar Valley Hospital","patient_name":"Dana Price","member_id":"CV901","service_date":"2026-08-22","billed_amount":"2400.00","insurance_payment":"1700.00","balance_due":"300.00"}',
 'Provider and charge coincidence should not override patient/date conflicts.'),

('0c2320c7-cdf8-4d7e-840a-2741fdbd48a1','4c695040-a36c-499e-b808-6ee01d8165bd','S-002','S-002-DISTRACTOR-AMOUNT','Date and amount align but provider/patient conflict',FALSE,'UNLIKELY_MATCH','INSUFFICIENT_INFORMATION',
 '{"provider_name":"Cedar Valley Hospital","patient_name":"Ben Ortiz","member_id":"CV204","service_date":"2026-06-12","billed_amount":"2400.00","plan_paid":"1700.00","patient_responsibility":"300.00"}',
 '{"provider_name":"Eastside Radiology","patient_name":"Morgan Fox","member_id":"ER444","service_date":"2026-06-12","billed_amount":"2400.00","insurance_payment":"1700.00","balance_due":"300.00"}',
 'Shared date/amount alone should not outweigh provider and identity conflicts.'),

('d8cce5e2-490e-45a1-ba28-50b19885448f','4c695040-a36c-499e-b808-6ee01d8165bd','S-003','S-003-TRUE-NEAR-DATE','Same episode with one-day service-date offset',TRUE,'LIKELY_SAME_EPISODE','CONSISTENT',
 '{"provider_name":"North County Clinic","patient_name":"Carla Green","member_id":"NC771","service_date":"2026-07-14","billed_amount":"650.00","plan_paid":"500.00","patient_responsibility":"150.00"}',
 '{"provider_name":"North County Clinic","patient_name":"Carla Green","member_id":"NC771","service_date":"2026-07-15","billed_amount":"650.00","insurance_payment":"500.00","balance_due":"150.00"}',
 'Tests tolerant pairing for adjacent service dates while financial reconciliation remains consistent.'),

('80f05a2b-b112-4e8c-abb8-4bc16a7c7ed8','4c695040-a36c-499e-b808-6ee01d8165bd','S-003','S-003-DISTRACTOR','Same provider/charge, wrong patient and 10-day date gap',FALSE,'UNLIKELY_MATCH','INSUFFICIENT_INFORMATION',
 '{"provider_name":"North County Clinic","patient_name":"Carla Green","member_id":"NC771","service_date":"2026-07-14","billed_amount":"650.00","plan_paid":"500.00","patient_responsibility":"150.00"}',
 '{"provider_name":"North County Clinic","patient_name":"Evan Stone","member_id":"NC110","service_date":"2026-07-24","billed_amount":"650.00","insurance_payment":"500.00","balance_due":"150.00"}',
 'Distractor retains superficial provider/amount similarity but conflicts on identity and date.'),

('c5f3ce5b-3a04-49b4-9e16-83c8bdcda5cf','4c695040-a36c-499e-b808-6ee01d8165bd','S-004','S-004-NO-MATCH-UNRELATED','No-match scenario: unrelated bill',FALSE,'UNLIKELY_MATCH','INSUFFICIENT_INFORMATION',
 '{"provider_name":"Lakeside Medical Group","patient_name":"Fiona Hall","member_id":"LM551","service_date":"2026-09-02","billed_amount":"980.00","plan_paid":"700.00","patient_responsibility":"180.00"}',
 '{"provider_name":"Metro Dental","patient_name":"George King","member_id":"MD882","service_date":"2026-03-03","billed_amount":"310.00","insurance_payment":"200.00","balance_due":"110.00"}',
 'Scenario intentionally has no correct candidate.'),

('b7f74fbd-0b7d-4e1b-aa7e-30abce19af27','4c695040-a36c-499e-b808-6ee01d8165bd','S-004','S-004-NO-MATCH-SPARSE','No-match scenario: sparse amount-only candidate',FALSE,'INSUFFICIENT_INFORMATION','INSUFFICIENT_INFORMATION',
 '{"provider_name":"Lakeside Medical Group","patient_name":"Fiona Hall","member_id":"LM551","service_date":"2026-09-02","billed_amount":"980.00"}',
 '{"billed_amount":"980.00"}',
 'Matching charge alone should lead to abstention, not automatic episode association.');
