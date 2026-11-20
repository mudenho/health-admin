-- Reconciliation rules v4: provider-bill payments/adjustments are semantic reductions.
-- Preserve v1/v2 canonical and v2/v3 E2E results. Create new frozen benchmark versions
-- so the sign-semantics refinement is evaluated without overwriting prior evidence.

INSERT IGNORE INTO reconciliation_benchmarks
(id,name,version,description,status,schema_version,pairing_version,reconciliation_version)
VALUES
('61b1b2f1-d2b5-4bb1-a275-b7dd39ce1d07','health-admin-reconciliation','v3',
 'Canonical reconciliation benchmark for signed provider-ledger semantics. Cloned from v2, with medical-bill insurance payments and adjustments represented as negative credits to mirror the actual paired-PDF extraction output.',
 'FROZEN','health-admin-reconciliation-schema-v1','episode_pairing_v2_canonical','eob_bill_reconciliation_v4_signed_reductions');

INSERT IGNORE INTO reconciliation_benchmark_cases
(id,benchmark_id,scenario_key,case_key,candidate_label,expected_is_same_episode,expected_pair_status,expected_overall_status,eob_fields_json,bill_fields_json,notes)
SELECT UUID(),'61b1b2f1-d2b5-4bb1-a275-b7dd39ce1d07',scenario_key,case_key,candidate_label,expected_is_same_episode,expected_pair_status,expected_overall_status,eob_fields_json,bill_fields_json,CONCAT(COALESCE(notes,''),' [v3 signed-provider-ledger variant]')
FROM reconciliation_benchmark_cases
WHERE benchmark_id='7872192d-7c31-4e38-bf0e-fc13634eaf03';

UPDATE reconciliation_benchmark_cases
SET bill_fields_json = JSON_SET(
    bill_fields_json,
    '$.insurance_payment',
    CAST(-ABS(CAST(JSON_UNQUOTE(JSON_EXTRACT(bill_fields_json,'$.insurance_payment')) AS DECIMAL(12,2))) AS CHAR)
)
WHERE benchmark_id='61b1b2f1-d2b5-4bb1-a275-b7dd39ce1d07'
  AND JSON_CONTAINS_PATH(bill_fields_json,'one','$.insurance_payment');

UPDATE reconciliation_benchmark_cases
SET bill_fields_json = JSON_SET(
    bill_fields_json,
    '$.adjustments',
    CAST(-ABS(CAST(JSON_UNQUOTE(JSON_EXTRACT(bill_fields_json,'$.adjustments')) AS DECIMAL(12,2))) AS CHAR)
)
WHERE benchmark_id='61b1b2f1-d2b5-4bb1-a275-b7dd39ce1d07'
  AND JSON_CONTAINS_PATH(bill_fields_json,'one','$.adjustments');

INSERT IGNORE INTO reconciliation_e2e_benchmarks
(id,name,version,description,status,model_name,classification_prompt_version,extraction_prompt_version,schema_version,pairing_version,reconciliation_version)
VALUES
('0a8db0b4-1668-4a0e-84ae-3d41d420c26b','health-admin-reconciliation','v4',
 'Signed-reduction reconciliation evaluation over the same eight frozen synthetic PDFs. v4 changes only reconciliation semantics: insurer payments and adjustments on provider bills are interpreted as reductions regardless of whether the extracted statement encodes them as negative credits or positive magnitudes. Compatible completed upstream outputs can be reused with zero model calls.',
 'FROZEN','gemini-3.5-flash-lite','health-admin-doc-classification-v1','health-admin-structured-extraction-v2-schema-constrained','health-admin-reconciliation-schema-v1','episode_pairing_v2_canonical','eob_bill_reconciliation_v4_signed_reductions');

INSERT IGNORE INTO reconciliation_e2e_documents
(id,benchmark_id,document_key,episode_key,role,filename,fixture_path,expected_document_type,expected_fields_json)
SELECT UUID(),'0a8db0b4-1668-4a0e-84ae-3d41d420c26b',document_key,episode_key,role,filename,fixture_path,expected_document_type,expected_fields_json
FROM reconciliation_e2e_documents
WHERE benchmark_id='be684880-ce4c-4f25-a167-f2d79f9a78c8';

INSERT IGNORE INTO reconciliation_e2e_scenarios
(id,benchmark_id,scenario_key,eob_document_key,expected_bill_document_key,expected_pair_status,expected_overall_status,notes)
SELECT UUID(),'0a8db0b4-1668-4a0e-84ae-3d41d420c26b',scenario_key,eob_document_key,expected_bill_document_key,expected_pair_status,expected_overall_status,notes
FROM reconciliation_e2e_scenarios
WHERE benchmark_id='be684880-ce4c-4f25-a167-f2d79f9a78c8';
