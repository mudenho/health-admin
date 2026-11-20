-- Freeze selected reconciliation v4 and register a sealed one-attempt held-out final TEST.
-- This migration intentionally does NOT execute the TEST. Expectations are fixed before first run.

ALTER TABLE reconciliation_e2e_benchmarks
    ADD COLUMN evaluation_role ENUM('DEVELOPMENT','FINAL_TEST') NOT NULL DEFAULT 'DEVELOPMENT' AFTER status,
    ADD COLUMN run_limit INT UNSIGNED NULL AFTER evaluation_role,
    ADD COLUMN method_freeze_key VARCHAR(96) NULL AFTER run_limit,
    ADD COLUMN expectations_frozen_at DATETIME(6) NULL AFTER method_freeze_key;

ALTER TABLE reconciliation_e2e_run_provenance
    MODIFY COLUMN evaluation_mode ENUM('FULL_PIPELINE','REUSED_UPSTREAM_OUTPUTS','FINAL_TEST_FULL_PIPELINE') NOT NULL DEFAULT 'FULL_PIPELINE';

ALTER TABLE reconciliation_e2e_documents
    ADD COLUMN fixture_sha256 CHAR(64) NULL AFTER fixture_path;

CREATE TABLE IF NOT EXISTS reconciliation_method_freezes (
    id CHAR(36) PRIMARY KEY,
    freeze_key VARCHAR(96) NOT NULL UNIQUE,
    status ENUM('SELECTED_FROZEN') NOT NULL DEFAULT 'SELECTED_FROZEN',
    schema_version VARCHAR(96) NOT NULL,
    pairing_version VARCHAR(96) NOT NULL,
    reconciliation_version VARCHAR(96) NOT NULL,
    model_name VARCHAR(128) NOT NULL,
    classification_prompt_version VARCHAR(128) NOT NULL,
    extraction_prompt_version VARCHAR(128) NOT NULL,
    canonical_benchmark_id CHAR(36) NOT NULL,
    canonical_run_id CHAR(36) NULL,
    development_e2e_benchmark_id CHAR(36) NOT NULL,
    development_e2e_run_id CHAR(36) NULL,
    notes TEXT NOT NULL,
    frozen_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    CONSTRAINT fk_reconciliation_freeze_canonical_benchmark FOREIGN KEY (canonical_benchmark_id) REFERENCES reconciliation_benchmarks(id),
    CONSTRAINT fk_reconciliation_freeze_canonical_run FOREIGN KEY (canonical_run_id) REFERENCES reconciliation_benchmark_runs(id),
    CONSTRAINT fk_reconciliation_freeze_e2e_benchmark FOREIGN KEY (development_e2e_benchmark_id) REFERENCES reconciliation_e2e_benchmarks(id),
    CONSTRAINT fk_reconciliation_freeze_e2e_run FOREIGN KEY (development_e2e_run_id) REFERENCES reconciliation_e2e_runs(id)
);

CREATE TABLE IF NOT EXISTS reconciliation_e2e_final_test_locks (
    benchmark_id CHAR(36) PRIMARY KEY,
    run_id CHAR(36) NULL UNIQUE,
    locked_at DATETIME(6) NULL,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    CONSTRAINT fk_reconciliation_final_test_lock_benchmark FOREIGN KEY (benchmark_id) REFERENCES reconciliation_e2e_benchmarks(id),
    CONSTRAINT fk_reconciliation_final_test_lock_run FOREIGN KEY (run_id) REFERENCES reconciliation_e2e_runs(id)
);

INSERT IGNORE INTO reconciliation_method_freezes
(id,freeze_key,status,schema_version,pairing_version,reconciliation_version,model_name,classification_prompt_version,extraction_prompt_version,canonical_benchmark_id,canonical_run_id,development_e2e_benchmark_id,development_e2e_run_id,notes)
VALUES
('75b9139e-9285-4d49-9788-8a0f407d6e44','reconciliation-v4-selected-2026-11-19','SELECTED_FROZEN',
 'health-admin-reconciliation-schema-v1','episode_pairing_v2_canonical','eob_bill_reconciliation_v4_signed_reductions',
 'gemini-3.5-flash-lite','health-admin-doc-classification-v1','health-admin-structured-extraction-v2-schema-constrained',
 '61b1b2f1-d2b5-4bb1-a275-b7dd39ce1d07',
 (SELECT id FROM reconciliation_benchmark_runs WHERE benchmark_id='61b1b2f1-d2b5-4bb1-a275-b7dd39ce1d07' ORDER BY created_at DESC LIMIT 1),
 '0a8db0b4-1668-4a0e-84ae-3d41d420c26b',
 (SELECT id FROM reconciliation_e2e_runs WHERE benchmark_id='0a8db0b4-1668-4a0e-84ae-3d41d420c26b' AND status='COMPLETED' ORDER BY completed_at DESC,created_at DESC LIMIT 1),
 'Selected after canonical v3 and paired-PDF E2E v4 both reached 100% on the frozen development benchmarks. Any later rule/schema/prompt change requires a new method version and does not alter this freeze.');

UPDATE reconciliation_e2e_benchmarks
SET evaluation_role='DEVELOPMENT', method_freeze_key='reconciliation-v4-selected-2026-11-19', expectations_frozen_at=COALESCE(expectations_frozen_at,UTC_TIMESTAMP(6))
WHERE id='0a8db0b4-1668-4a0e-84ae-3d41d420c26b';

INSERT IGNORE INTO reconciliation_e2e_benchmarks
(id,name,version,description,status,evaluation_role,run_limit,method_freeze_key,expectations_frozen_at,model_name,classification_prompt_version,extraction_prompt_version,schema_version,pairing_version,reconciliation_version)
VALUES
('8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','health-admin-reconciliation-final-test','test-v1',
'Held-out final reconciliation TEST over sixteen new synthetic PDFs and eight unseen scenarios. The selected v4 method is frozen before execution. TEST fixtures/expectations remain sealed in the UI until completion; output reuse is prohibited; only one full-pipeline run record may ever be created.',
 'FROZEN','FINAL_TEST',1,'reconciliation-v4-selected-2026-11-19',UTC_TIMESTAMP(6),
 'gemini-3.5-flash-lite','health-admin-doc-classification-v1','health-admin-structured-extraction-v2-schema-constrained','health-admin-reconciliation-schema-v1','episode_pairing_v2_canonical','eob_bill_reconciliation_v4_signed_reductions');

INSERT IGNORE INTO reconciliation_e2e_final_test_locks (benchmark_id) VALUES ('8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a');

INSERT IGNORE INTO reconciliation_e2e_documents
(id,benchmark_id,document_key,episode_key,role,filename,fixture_path,fixture_sha256,expected_document_type,expected_fields_json)
VALUES
('f7f0cb8b-7ec9-423c-8d06-bb94c1cecda4','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-001-EOB','TST-001','EOB','tst-001-eob.pdf','reconciliation_final_test_v1_fixtures/tst-001-eob.pdf','8a6c0911277cd22d11488db0b57491696abd57522d1c963fb3088831801b5b23','EOB','{"provider_name":"Redwood Dermatology","patient_name":"Julia Price","member_id":"R1001","service_date":"2026-01-12","claim_number":"RD1001","billed_amount":"350.00","allowed_amount":"210.00","plan_paid":"0.00","patient_responsibility":"210.00"}'),
('35184edb-191b-4fb6-8968-2946571b6c78','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-001-BILL','TST-001','MEDICAL_BILL','tst-001-bill.pdf','reconciliation_final_test_v1_fixtures/tst-001-bill.pdf','5b1b20d82050b5ae6dfaf6ca8443fdcc219d12936a4d5dcc61e1ac09ca6d5b6b','MEDICAL_BILL','{"provider_name":"Redwood Dermatology","patient_name":"Julia Price","member_id":"R1001","service_date":"2026-01-12","claim_number":"RD1001","billed_amount":"350.00","insurance_payment":"0.00","adjustments":"-140.00","balance_due":"210.00"}'),
('a6da46bc-3089-4760-92dc-0cd333c5c4d9','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-002-EOB','TST-002','EOB','tst-002-eob.pdf','reconciliation_final_test_v1_fixtures/tst-002-eob.pdf','48408ecde55bc91bcf13638f1eb0890e729012ad7541fc5fafd0862f69e710b9','EOB','{"provider_name":"Blue Ridge Cardiology","patient_name":"Marcus Young","member_id":"B2002","service_date":"2026-02-03","claim_number":"BR2002","billed_amount":"1800.00","allowed_amount":"1200.00","plan_paid":"900.00","patient_responsibility":"300.00"}'),
('fb79b342-de39-466b-82b1-5747c83eb755','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-002-BILL','TST-002','MEDICAL_BILL','tst-002-bill.pdf','reconciliation_final_test_v1_fixtures/tst-002-bill.pdf','ad96699466f4af02d07a0f8054b2faa68ae8fbac859dc9b0d90177618e9ed812','MEDICAL_BILL','{"provider_name":"Blue Ridge Cardiology","patient_name":"Marcus Young","member_id":"B2002","service_date":"2026-02-03","claim_number":"BR2002","billed_amount":"1800.00","insurance_payment":"-900.00","adjustments":"-600.00","balance_due":"300.00"}'),
('88b59702-639c-43ec-ac80-4cf951573725','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-003-EOB','TST-003','EOB','tst-003-eob.pdf','reconciliation_final_test_v1_fixtures/tst-003-eob.pdf','678719679879085b412c7c5c943939b09fb0ee6ae84149d3a0493ebb5e0fecd0','EOB','{"provider_name":"Green Valley Pediatrics","patient_name":"Nadia Ross","member_id":"G3003","service_date":"2026-03-15","claim_number":"GV3003","billed_amount":"640.00","allowed_amount":"480.00","plan_paid":"380.00","patient_responsibility":"100.00"}'),
('ed357051-e3c6-4fdf-a869-e6d2643ec6d9','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-003-BILL','TST-003','MEDICAL_BILL','tst-003-bill.pdf','reconciliation_final_test_v1_fixtures/tst-003-bill.pdf','b773186195e8f2fbd26c23f4c5b3b40bb8b5b0242bc8a84ffdf616aab4d9e9d1','MEDICAL_BILL','{"provider_name":"Green Valley Pediatrics","patient_name":"Nadia Ross","member_id":"G3003","service_date":"2026-03-15","claim_number":"GV3003","billed_amount":"640.00","insurance_payment":"-380.00","adjustments":"-160.00","balance_due":"175.00"}'),
('3c3d920b-c942-4665-9ef7-adb77f9ebab5','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-004-EOB','TST-004','EOB','tst-004-eob.pdf','reconciliation_final_test_v1_fixtures/tst-004-eob.pdf','b4235cfec8b8867455204b04f37a35cc11811a5c949ddd5531c9a9498615ea11','EOB','{"provider_name":"Harbor Neurology Associates","patient_name":"Omar Reed","member_id":"H4004","service_date":"2026-04-22","claim_number":"HN4004","billed_amount":"1500.00","allowed_amount":"1000.00","plan_paid":"700.00","patient_responsibility":"300.00"}'),
('663e2784-b21d-4e7a-8c6c-167ff66c046a','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-004-BILL','TST-004','MEDICAL_BILL','tst-004-bill.pdf','reconciliation_final_test_v1_fixtures/tst-004-bill.pdf','975c0974e7ab2b2307df588e81f76a69923a346e1c177a63dc74511427b5dcba','MEDICAL_BILL','{"provider_name":"Harbor Neurology Associates","patient_name":"Omar Reed","member_id":"H4004","service_date":"2026-04-22","claim_number":"HN4004","billed_amount":"1500.00","insurance_payment":"-650.00","adjustments":"-500.00","balance_due":"350.00"}'),
('87417362-7347-44c8-afd5-5e105edff5f3','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-005-EOB','TST-005','EOB','tst-005-eob.pdf','reconciliation_final_test_v1_fixtures/tst-005-eob.pdf','d70e6188e49c94ff478563dd7ab16db3c1461d33517cedff71ae0ce4919461f6','EOB','{"provider_name":"Northstar Family Clinic","patient_name":"Priya Shah","member_id":"N5005","service_date":"2026-05-10","claim_number":null,"billed_amount":"725.50","allowed_amount":"500.50","plan_paid":"400.25","patient_responsibility":"100.25"}'),
('c94747c1-ac9a-4eca-aeef-44f6447eec43','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-005-BILL','TST-005','MEDICAL_BILL','tst-005-bill.pdf','reconciliation_final_test_v1_fixtures/tst-005-bill.pdf','688da0312f822dee6d810b3742d35f1b2f78868a842094c5b4ad9f0285d02488','MEDICAL_BILL','{"provider_name":"Northstar Medical Clinic","patient_name":"Priya Shah","member_id":"N5005","service_date":"2026-05-13","claim_number":null,"billed_amount":"725.50","insurance_payment":"-400.25","adjustments":"-225.00","balance_due":"100.25"}'),
('74e9be55-a8da-43cd-b7c0-7e0e1846f9f7','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-006-EOB','TST-006','EOB','tst-006-eob.pdf','reconciliation_final_test_v1_fixtures/tst-006-eob.pdf','c619e0119885795304ba89e54d71713c61f695f4ca6e567691489a87ca07302b','EOB','{"provider_name":"Northside Allergy Clinic","patient_name":"Samuel Brooks","member_id":"A6006","service_date":"2026-06-06","claim_number":"NA6006","billed_amount":"430.00","allowed_amount":null,"plan_paid":null,"patient_responsibility":null}'),
('6e9a208c-f374-4d54-9b0b-b2d931b1a520','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-006-BILL','TST-006','MEDICAL_BILL','tst-006-bill.pdf','reconciliation_final_test_v1_fixtures/tst-006-bill.pdf','fad0d53fac33dcf7a692b0f6eb3bf83828f8dc596c1bdc85de73ca555a2310f1','MEDICAL_BILL','{"provider_name":"Northside Allergy Clinic","patient_name":"Samuel Brooks","member_id":"A6006","service_date":"2026-06-06","claim_number":"NA6006","billed_amount":"430.00","insurance_payment":null,"adjustments":null,"balance_due":null}'),
('98f44e1a-140c-427a-9eff-f8c493f62813','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-007-EOB','TST-007','EOB','tst-007-eob.pdf','reconciliation_final_test_v1_fixtures/tst-007-eob.pdf','7ddb340789b5846ad14873460abf10edbe2ad312c04b3a86ee0b49a5ef9f29f5','EOB','{"provider_name":"Sunrise Physical Therapy","patient_name":"Tania Moore","member_id":"S7007","service_date":"2026-07-19","claim_number":"SP7007","billed_amount":"980.00","allowed_amount":"720.00","plan_paid":"520.00","patient_responsibility":"200.00"}'),
('042f1fbb-7461-4616-921a-f48d7dd4bd02','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-007-BILL','TST-007','MEDICAL_BILL','tst-007-bill.pdf','reconciliation_final_test_v1_fixtures/tst-007-bill.pdf','85446b6f8452ca16b29ae6ff2792dec75931f40162d36b7ce1685f3425cf758f','MEDICAL_BILL','{"provider_name":"Sunrise Physical Therapy","patient_name":"Tania Moore","member_id":"S7007","service_date":"2026-07-19","claim_number":"SP7007","billed_amount":"980.00","insurance_payment":"520.00","adjustments":"260.00","balance_due":"200.00"}'),
('c5c7a07a-477f-4cbf-9b6d-eed62201beab','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-008-EOB','TST-008','EOB','tst-008-eob.pdf','reconciliation_final_test_v1_fixtures/tst-008-eob.pdf','906047a16084a1d74666a4b96f1099697b739f75f21cee4171811d81be7fa463','EOB','{"provider_name":"Westlake Imaging","patient_name":"Victor Chen","member_id":"W8008","service_date":"2026-08-08","claim_number":"WI8008","billed_amount":"1100.00","allowed_amount":"750.00","plan_paid":"600.00","patient_responsibility":"150.00"}'),
('29d091fd-499c-431a-997d-184e7fe9f172','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-008-DISTRACTOR',NULL,'MEDICAL_BILL','tst-008-distractor-bill.pdf','reconciliation_final_test_v1_fixtures/tst-008-distractor-bill.pdf','8d61ff52d3ac29d8f1f55c6bff141040bbddd587ef71e1865a70d3c0f1c006b5','MEDICAL_BILL','{"provider_name":"Westlake Imaging","patient_name":"Wendy Park","member_id":"W8999","service_date":"2026-09-20","claim_number":"WI8999","billed_amount":"1100.00","insurance_payment":"-600.00","adjustments":"-350.00","balance_due":"150.00"}');

INSERT IGNORE INTO reconciliation_e2e_scenarios
(id,benchmark_id,scenario_key,eob_document_key,expected_bill_document_key,expected_pair_status,expected_overall_status,notes)
VALUES
('2afe449a-e12e-46cd-ab75-18fe236d51bb','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-001','TST-001-EOB','TST-001-BILL','LIKELY_SAME_EPISODE','CONSISTENT','Zero insurer payment; patient owes the full allowed amount after a contractual reduction.'),
('231092c3-bf22-4ed8-acc6-f80429e60585','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-002','TST-002-EOB','TST-002-BILL','LIKELY_SAME_EPISODE','CONSISTENT','Multiple provider adjustment line items roll into one total adjustment; finances remain consistent.'),
('195d2c3b-6168-4259-979b-f82fbb6eed87','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-003','TST-003-EOB','TST-003-BILL','LIKELY_SAME_EPISODE','MISMATCH','Same episode, but provider balance due is deliberately overstated.'),
('a3341402-b6ae-4a54-8723-baceb474b306','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-004','TST-004-EOB','TST-004-BILL','LIKELY_SAME_EPISODE','MISMATCH','Same episode; provider ledger is internally balanced but insurer payment differs from the EOB.'),
('14ed7c66-82e1-434f-84a9-5641f0669537','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-005','TST-005-EOB','TST-005-BILL','POSSIBLE_MATCH','CONSISTENT','Same episode with provider-name variation and a three-day service-date offset; finances remain consistent.'),
('dc4b17d3-9e95-4efd-82ec-db4ac4e40922','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-006','TST-006-EOB','TST-006-BILL','LIKELY_SAME_EPISODE','INSUFFICIENT_INFORMATION','Strong episode identity but too few finalized financial fields to reconcile safely.'),
('9870261b-8f97-49dc-bfee-83c989cbe182','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-007','TST-007-EOB','TST-007-BILL','LIKELY_SAME_EPISODE','CONSISTENT','Provider statement expresses payments and adjustments as positive credit magnitudes rather than negative ledger entries.'),
('5836b3eb-b65f-49a7-a794-3103e7d7b572','8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a','TST-008','TST-008-EOB',NULL,'UNLIKELY_MATCH','INSUFFICIENT_INFORMATION','No matching bill exists; nearest distractor shares provider and billed amount but conflicts on patient identity and service date.');

