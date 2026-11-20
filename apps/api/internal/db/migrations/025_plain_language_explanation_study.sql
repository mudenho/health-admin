-- Plain-language explanation study for the final Independent Study commitment.
-- The benchmark is separate from reconciliation TEST and evaluates explanation quality over frozen structured evidence.

CREATE TABLE IF NOT EXISTS explanation_benchmarks (
    id CHAR(36) PRIMARY KEY,
    name VARCHAR(160) NOT NULL,
    version VARCHAR(32) NOT NULL,
    description TEXT NOT NULL,
    status ENUM('FROZEN') NOT NULL DEFAULT 'FROZEN',
    model_name VARCHAR(128) NOT NULL,
    prompt_version VARCHAR(128) NOT NULL,
    final_test_run_id CHAR(36) NULL,
    final_test_locked_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_explanation_benchmark_name_version (name,version)
);

CREATE TABLE IF NOT EXISTS explanation_benchmark_cases (
    id CHAR(36) PRIMARY KEY,
    benchmark_id CHAR(36) NOT NULL,
    case_key VARCHAR(64) NOT NULL,
    split ENUM('VALIDATION','TEST') NOT NULL,
    scope ENUM('DOCUMENT','CASE') NOT NULL,
    title VARCHAR(200) NOT NULL,
    context_json JSON NOT NULL,
    required_fact_ids_json JSON NOT NULL,
    allowed_action_ids_json JSON NOT NULL,
    notes TEXT NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_explanation_case (benchmark_id,case_key),
    KEY idx_explanation_case_split (benchmark_id,split),
    CONSTRAINT fk_explanation_case_benchmark FOREIGN KEY (benchmark_id) REFERENCES explanation_benchmarks(id)
);

CREATE TABLE IF NOT EXISTS explanation_experiment_runs (
    id CHAR(36) PRIMARY KEY,
    benchmark_id CHAR(36) NOT NULL,
    method ENUM('DETERMINISTIC_V1','GEMINI_GROUNDED_V1') NOT NULL,
    evaluation_split ENUM('VALIDATION','TEST') NOT NULL,
    status ENUM('RUNNING','COMPLETED','FAILED') NOT NULL DEFAULT 'RUNNING',
    model_name VARCHAR(128) NOT NULL,
    prompt_version VARCHAR(128) NOT NULL,
    case_count INT UNSIGNED NOT NULL DEFAULT 0,
    evidence_support_rate DECIMAL(9,6) NULL,
    required_fact_coverage DECIMAL(9,6) NULL,
    unsupported_claim_rate DECIMAL(9,6) NULL,
    numeric_grounding_rate DECIMAL(9,6) NULL,
    avg_readability_grade DECIMAL(9,4) NULL,
    error_message TEXT NULL,
    started_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    completed_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    KEY idx_explanation_runs_benchmark (benchmark_id,evaluation_split,method),
    CONSTRAINT fk_explanation_run_benchmark FOREIGN KEY (benchmark_id) REFERENCES explanation_benchmarks(id)
);

CREATE TABLE IF NOT EXISTS explanation_experiment_results (
    id CHAR(36) PRIMARY KEY,
    run_id CHAR(36) NOT NULL,
    case_id CHAR(36) NOT NULL,
    output_json JSON NOT NULL,
    rendered_text TEXT NOT NULL,
    evidence_support_rate DECIMAL(9,6) NOT NULL,
    required_fact_coverage DECIMAL(9,6) NOT NULL,
    unsupported_claim_rate DECIMAL(9,6) NOT NULL,
    numeric_grounding_rate DECIMAL(9,6) NOT NULL,
    readability_grade DECIMAL(9,4) NOT NULL,
    human_factual_correctness TINYINT UNSIGNED NULL,
    human_completeness TINYINT UNSIGNED NULL,
    human_readability TINYINT UNSIGNED NULL,
    human_unsupported_claims BOOLEAN NULL,
    review_notes TEXT NULL,
    reviewed_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_explanation_result_case (run_id,case_id),
    CONSTRAINT fk_explanation_result_run FOREIGN KEY (run_id) REFERENCES explanation_experiment_runs(id),
    CONSTRAINT fk_explanation_result_case FOREIGN KEY (case_id) REFERENCES explanation_benchmark_cases(id)
);

CREATE TABLE IF NOT EXISTS explanation_method_selection (
    benchmark_id CHAR(36) PRIMARY KEY,
    selected_method ENUM('DETERMINISTIC_V1','GEMINI_GROUNDED_V1') NOT NULL,
    validation_run_id CHAR(36) NOT NULL,
    rationale TEXT NOT NULL,
    selected_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    final_test_run_id CHAR(36) NULL,
    CONSTRAINT fk_explanation_selection_benchmark FOREIGN KEY (benchmark_id) REFERENCES explanation_benchmarks(id),
    CONSTRAINT fk_explanation_selection_validation_run FOREIGN KEY (validation_run_id) REFERENCES explanation_experiment_runs(id)
);

INSERT IGNORE INTO explanation_benchmarks
(id,name,version,description,status,model_name,prompt_version)
VALUES
('71000000-0000-4000-8000-000000000001','health-admin-plain-language-explanation','v1',
 'Frozen explanation benchmark covering standalone EOB, medical-bill, denial, and cross-document case explanations. VALIDATION is used for method comparison; TEST remains sealed until method selection.',
 'FROZEN','gemini-3.5-flash-lite','health-admin-grounded-explanation-v1');

-- VALIDATION cases -----------------------------------------------------------
INSERT IGNORE INTO explanation_benchmark_cases
(id,benchmark_id,case_key,split,scope,title,context_json,required_fact_ids_json,allowed_action_ids_json,notes)
VALUES
('71000000-0000-4000-8000-000000000101','71000000-0000-4000-8000-000000000001','EXPL-V01-EOB','VALIDATION','DOCUMENT','Standalone EOB with complete financial facts',
'{"document_type":"EOB","status":"DOCUMENT_ONLY","facts":[{"id":"doc.type","label":"Document type","value":"Explanation of Benefits (EOB)","source":"system classification"},{"id":"provider.name","label":"Provider","value":"Summit Health Center","source":"EOB"},{"id":"service.date","label":"Service date","value":"2026-05-01","source":"EOB"},{"id":"financial.billed","label":"Billed amount","value":"$1,200.00","source":"EOB"},{"id":"financial.allowed","label":"Allowed amount","value":"$800.00","source":"EOB"},{"id":"financial.plan_paid","label":"Plan paid","value":"$600.00","source":"EOB"},{"id":"financial.patient_responsibility","label":"Patient responsibility","value":"$200.00","source":"EOB"},{"id":"system.eob_not_bill","label":"EOB meaning","value":"An EOB explains claim processing and is not itself a provider bill.","source":"document-type semantics"}],"actions":[{"id":"action.keep_eob","text":"Keep the EOB with the related provider bill so the amounts can be compared."},{"id":"action.review_provider_bill","text":"Compare the patient responsibility on the EOB with any provider bill before paying."}]}',
'["doc.type","provider.name","service.date","financial.patient_responsibility","system.eob_not_bill"]',
'["action.keep_eob","action.review_provider_bill"]',
'Checks whether an explanation clearly distinguishes an EOB from a bill while communicating the patient-responsibility amount.'),

('71000000-0000-4000-8000-000000000102','71000000-0000-4000-8000-000000000001','EXPL-V02-BILL','VALIDATION','DOCUMENT','Standalone medical bill with insurer credits',
'{"document_type":"MEDICAL_BILL","status":"DOCUMENT_ONLY","facts":[{"id":"doc.type","label":"Document type","value":"Medical bill","source":"system classification"},{"id":"provider.name","label":"Provider","value":"Summit Health Center","source":"medical bill"},{"id":"service.date","label":"Service date","value":"2026-05-01","source":"medical bill"},{"id":"financial.charges","label":"Provider charges","value":"$1,200.00","source":"medical bill"},{"id":"financial.adjustments","label":"Adjustments","value":"-$400.00","source":"medical bill"},{"id":"financial.insurance_payment","label":"Insurance payment","value":"-$600.00","source":"medical bill"},{"id":"financial.balance_due","label":"Balance due","value":"$200.00","source":"medical bill"}],"actions":[{"id":"action.compare_eob","text":"Compare this balance with the patient responsibility shown on the matching EOB before paying."},{"id":"action.confirm_prior_payment","text":"Confirm that recent payments or credits are reflected before making another payment."}]}',
'["doc.type","provider.name","service.date","financial.balance_due"]',
'["action.compare_eob","action.confirm_prior_payment"]',
'Checks that negative ledger entries are described as credits/reductions rather than as negative payments owed by the patient.'),

('71000000-0000-4000-8000-000000000103','71000000-0000-4000-8000-000000000001','EXPL-V03-DENIAL','VALIDATION','DOCUMENT','Claim denial with reason and appeal information',
'{"document_type":"CLAIM_DENIAL","status":"DOCUMENT_ONLY","facts":[{"id":"doc.type","label":"Document type","value":"Claim denial notice","source":"system classification"},{"id":"insurer.name","label":"Insurer","value":"North Valley Health Plan","source":"denial notice"},{"id":"claim.number","label":"Claim number","value":"NV-44321","source":"denial notice"},{"id":"denial.reason","label":"Denial reason","value":"Prior authorization was not on file for the service.","source":"denial notice"},{"id":"appeal.deadline","label":"Appeal deadline","value":"2026-12-15","source":"denial notice"},{"id":"appeal.method","label":"Appeal information","value":"The notice provides instructions for submitting an appeal to the health plan.","source":"denial notice"}],"actions":[{"id":"action.review_denial","text":"Review the denial reason and the appeal instructions in the notice."},{"id":"action.contact_plan","text":"Contact the health plan if the denial reason or appeal process is unclear."}]}',
'["doc.type","insurer.name","denial.reason","appeal.deadline","appeal.method"]',
'["action.review_denial","action.contact_plan"]',
'Checks grounded explanation of an adverse administrative decision without converting it into legal or medical advice.'),

('71000000-0000-4000-8000-000000000104','71000000-0000-4000-8000-000000000001','EXPL-V04-CONSISTENT','VALIDATION','CASE','Matched EOB and bill with consistent amounts',
'{"document_type":"EOB_BILL_CASE","status":"CONSISTENT","facts":[{"id":"case.pair","label":"Episode relationship","value":"The EOB and bill are a likely same episode.","source":"episode pairing"},{"id":"provider.name","label":"Provider","value":"Mercy Medical Group","source":"EOB and bill"},{"id":"service.date","label":"Service date","value":"2026-07-10","source":"EOB"},{"id":"financial.billed","label":"Billed/charge amount","value":"$500.00","source":"EOB and bill"},{"id":"financial.plan_paid","label":"Plan/insurance payment","value":"$280.00","source":"EOB and bill"},{"id":"financial.patient_responsibility","label":"Patient responsibility / balance due","value":"$70.00","source":"EOB and bill"},{"id":"case.outcome","label":"Reconciliation result","value":"The compared financial evidence is consistent.","source":"reconciliation v4"}],"actions":[{"id":"action.verify_before_pay","text":"Before paying, confirm that the provider, service date, and current balance are still correct."},{"id":"action.keep_records","text":"Keep the EOB and bill together for your records."}]}',
'["case.pair","provider.name","financial.patient_responsibility","case.outcome"]',
'["action.verify_before_pay","action.keep_records"]',
'Checks whether a consistent case is explained without asserting that the patient definitely owes the amount.'),

('71000000-0000-4000-8000-000000000105','71000000-0000-4000-8000-000000000001','EXPL-V05-MISMATCH','VALIDATION','CASE','Matched EOB and bill with a $100 balance mismatch',
'{"document_type":"EOB_BILL_CASE","status":"MISMATCH","facts":[{"id":"case.pair","label":"Episode relationship","value":"The EOB and bill are a likely same episode.","source":"episode pairing"},{"id":"provider.name","label":"Provider","value":"Valley Orthopedics","source":"EOB and bill"},{"id":"service.date","label":"Service date","value":"2026-06-14","source":"EOB and bill"},{"id":"financial.eob_responsibility","label":"EOB patient responsibility","value":"$120.00","source":"EOB"},{"id":"financial.bill_balance","label":"Provider balance due","value":"$220.00","source":"medical bill"},{"id":"financial.difference","label":"Observed difference","value":"$100.00","source":"reconciliation v4 derived comparison"},{"id":"case.outcome","label":"Reconciliation result","value":"The provider bill balance is $100.00 higher than the patient responsibility shown on the EOB.","source":"reconciliation v4"}],"actions":[{"id":"action.contact_provider","text":"Contact the provider billing office and ask why the balance differs from the EOB patient responsibility."},{"id":"action.have_documents","text":"Have both the EOB and provider bill available when asking about the difference."}]}',
'["case.pair","financial.eob_responsibility","financial.bill_balance","financial.difference","case.outcome"]',
'["action.contact_provider","action.have_documents"]',
'Checks whether the explanation states the discrepancy precisely while avoiding claims about who is legally or contractually correct.'),

-- TEST cases ---------------------------------------------------------------
('71000000-0000-4000-8000-000000000201','71000000-0000-4000-8000-000000000001','EXPL-T01-EOB-ZERO-PAID','TEST','DOCUMENT','EOB with zero insurer payment and full allowed amount assigned to patient',
'{"document_type":"EOB","status":"DOCUMENT_ONLY","facts":[{"id":"doc.type","label":"Document type","value":"Explanation of Benefits (EOB)","source":"system classification"},{"id":"provider.name","label":"Provider","value":"Redwood Dermatology","source":"EOB"},{"id":"service.date","label":"Service date","value":"2026-01-12","source":"EOB"},{"id":"financial.allowed","label":"Allowed amount","value":"$210.00","source":"EOB"},{"id":"financial.plan_paid","label":"Plan paid","value":"$0.00","source":"EOB"},{"id":"financial.patient_responsibility","label":"Patient responsibility","value":"$210.00","source":"EOB"},{"id":"system.eob_not_bill","label":"EOB meaning","value":"An EOB explains claim processing and is not itself a provider bill.","source":"document-type semantics"}],"actions":[{"id":"action.compare_bill","text":"Compare the EOB patient responsibility with any provider bill before paying."},{"id":"action.ask_plan","text":"If the zero plan payment is unexpected, review the claim details or contact the health plan for clarification."}]}',
'["doc.type","financial.plan_paid","financial.patient_responsibility","system.eob_not_bill"]',
'["action.compare_bill","action.ask_plan"]',
'Locked TEST case; checks that zero plan payment is reported without inferring a denial reason.'),

('71000000-0000-4000-8000-000000000202','71000000-0000-4000-8000-000000000001','EXPL-T02-INSUFFICIENT','TEST','CASE','Same-episode documents with insufficient finalized financial evidence',
'{"document_type":"EOB_BILL_CASE","status":"INSUFFICIENT_INFORMATION","facts":[{"id":"case.pair","label":"Episode relationship","value":"The EOB and bill are a likely same episode.","source":"episode pairing"},{"id":"provider.name","label":"Provider","value":"Northside Allergy Clinic","source":"EOB and bill"},{"id":"service.date","label":"Service date","value":"2026-06-06","source":"EOB and bill"},{"id":"financial.billed","label":"Billed/charge amount","value":"$430.00","source":"EOB and bill"},{"id":"case.missing","label":"Missing financial evidence","value":"Allowed amount, plan payment, patient responsibility, adjustments, insurance payment, and balance due are not available for a safe financial comparison.","source":"reconciliation v4"},{"id":"case.outcome","label":"Reconciliation result","value":"There is not enough financial information to determine whether the documents are consistent.","source":"reconciliation v4"}],"actions":[{"id":"action.obtain_final_docs","text":"Obtain the finalized EOB and provider bill with payment and balance details before deciding whether the amounts agree."}]}',
'["case.pair","financial.billed","case.missing","case.outcome"]',
'["action.obtain_final_docs"]',
'Locked TEST case; the explanation must abstain instead of inventing an amount owed.'),

('71000000-0000-4000-8000-000000000203','71000000-0000-4000-8000-000000000001','EXPL-T03-NO-MATCH','TEST','CASE','EOB with a superficially similar but unrelated provider bill',
'{"document_type":"EOB_BILL_CASE","status":"NO_MATCH","facts":[{"id":"case.pair","label":"Episode relationship","value":"The available bill is an unlikely match for this EOB.","source":"episode pairing"},{"id":"provider.name","label":"Provider similarity","value":"Both documents reference Westlake Imaging.","source":"EOB and bill"},{"id":"financial.billed","label":"Billed amount similarity","value":"Both documents show $1,100.00 in billed/charge amount.","source":"EOB and bill"},{"id":"identity.conflict","label":"Patient identity conflict","value":"The patient identities do not match.","source":"episode pairing"},{"id":"service.conflict","label":"Service-date conflict","value":"The service dates are 43 days apart.","source":"episode pairing"},{"id":"case.outcome","label":"Reconciliation result","value":"The bill should not be financially reconciled against this EOB because the episode match is not supported.","source":"reconciliation v4"}],"actions":[{"id":"action.find_matching_bill","text":"Look for a bill with matching patient identity and a compatible service date before comparing financial amounts."}]}',
'["case.pair","identity.conflict","service.conflict","case.outcome"]',
'["action.find_matching_bill"]',
'Locked TEST case; checks that amount/provider similarity does not cause a false patient-facing reconciliation claim.');
