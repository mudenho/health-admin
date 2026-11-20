-- Persist the completed explanation final TEST as an immutable research attestation.
-- The attestation is created only after every final TEST output has a saved human review.

CREATE TABLE IF NOT EXISTS explanation_final_test_attestations
(
    benchmark_id
    CHAR
(
    36
) PRIMARY KEY,
    run_id CHAR
(
    36
) NOT NULL UNIQUE,
    selected_method ENUM
(
    'DETERMINISTIC_V1',
    'GEMINI_GROUNDED_V1'
) NOT NULL,
    validation_run_id CHAR
(
    36
) NOT NULL,
    model_name VARCHAR
(
    128
) NOT NULL,
    prompt_version VARCHAR
(
    128
) NOT NULL,
    case_count INT UNSIGNED NOT NULL,
    evidence_support_rate DECIMAL
(
    9,
    6
) NOT NULL,
    required_fact_coverage DECIMAL
(
    9,
    6
) NOT NULL,
    unsupported_claim_rate DECIMAL
(
    9,
    6
) NOT NULL,
    numeric_grounding_rate DECIMAL
(
    9,
    6
) NOT NULL,
    avg_readability_grade DECIMAL
(
    9,
    4
) NOT NULL,
    human_review_count INT UNSIGNED NOT NULL,
    human_avg_factual_correctness DECIMAL
(
    9,
    4
) NOT NULL,
    human_avg_completeness DECIMAL
(
    9,
    4
) NOT NULL,
    human_avg_readability DECIMAL
(
    9,
    4
) NOT NULL,
    human_unsupported_claim_count INT UNSIGNED NOT NULL,
    result_sha256 CHAR
(
    64
) NOT NULL,
    conclusion ENUM
(
    'FINAL_TEST_LOCKED'
) NOT NULL DEFAULT 'FINAL_TEST_LOCKED',
    locked_at DATETIME
(
    6
) NOT NULL DEFAULT CURRENT_TIMESTAMP
(
    6
),
    CONSTRAINT fk_expl_final_attestation_benchmark FOREIGN KEY
(
    benchmark_id
) REFERENCES explanation_benchmarks
(
    id
),
    CONSTRAINT fk_expl_final_attestation_run FOREIGN KEY
(
    run_id
) REFERENCES explanation_experiment_runs
(
    id
),
    CONSTRAINT fk_expl_final_attestation_validation_run FOREIGN KEY
(
    validation_run_id
) REFERENCES explanation_experiment_runs
(
    id
)
    );

-- Backfill an attestation for an already-completed/reviewed TEST when this migration is deployed.
INSERT
IGNORE INTO explanation_final_test_attestations
(benchmark_id,run_id,selected_method,validation_run_id,model_name,prompt_version,case_count,
 evidence_support_rate,required_fact_coverage,unsupported_claim_rate,numeric_grounding_rate,avg_readability_grade,
 human_review_count,human_avg_factual_correctness,human_avg_completeness,human_avg_readability,
 human_unsupported_claim_count,result_sha256)
SELECT b.id,
       r.id,
       ms.selected_method,
       ms.validation_run_id,
       r.model_name,
       r.prompt_version,
       r.case_count,
       r.evidence_support_rate,
       r.required_fact_coverage,
       r.unsupported_claim_rate,
       r.numeric_grounding_rate,
       r.avg_readability_grade,
       (SELECT COUNT(*) FROM explanation_experiment_results er WHERE er.run_id = r.id AND er.reviewed_at IS NOT NULL),
       (SELECT AVG(er.human_factual_correctness) FROM explanation_experiment_results er WHERE er.run_id = r.id),
       (SELECT AVG(er.human_completeness) FROM explanation_experiment_results er WHERE er.run_id = r.id),
       (SELECT AVG(er.human_readability) FROM explanation_experiment_results er WHERE er.run_id = r.id),
       (SELECT COUNT(*)
        FROM explanation_experiment_results er
        WHERE er.run_id = r.id AND er.human_unsupported_claims = 1),
       SHA2(CONCAT_WS('|',
                      b.id, r.id, ms.selected_method, ms.validation_run_id, r.model_name, r.prompt_version,
                      r.case_count,
                      CAST(r.evidence_support_rate AS CHAR), CAST(r.required_fact_coverage AS CHAR),
                      CAST(r.unsupported_claim_rate AS CHAR),
                      CAST(r.numeric_grounding_rate AS CHAR), CAST(r.avg_readability_grade AS CHAR),
                      (SELECT COUNT(*)
                       FROM explanation_experiment_results er
                       WHERE er.run_id = r.id AND er.reviewed_at IS NOT NULL),
                      (SELECT CAST(AVG(er.human_factual_correctness) AS CHAR)
                       FROM explanation_experiment_results er
                       WHERE er.run_id = r.id),
                      (SELECT CAST(AVG(er.human_completeness) AS CHAR)
                       FROM explanation_experiment_results er
                       WHERE er.run_id = r.id),
                      (SELECT CAST(AVG(er.human_readability) AS CHAR)
                       FROM explanation_experiment_results er
                       WHERE er.run_id = r.id),
                      (SELECT COUNT(*)
                       FROM explanation_experiment_results er
                       WHERE er.run_id = r.id AND er.human_unsupported_claims = 1),
                      (SELECT GROUP_CONCAT(CONCAT_WS('~', er.case_id, SHA2(CAST(er.output_json AS CHAR), 256),
                                                     er.human_factual_correctness, er.human_completeness,
                                                     er.human_readability,
                                                     er.human_unsupported_claims) ORDER BY er.case_id SEPARATOR '||')
                       FROM explanation_experiment_results er
                       WHERE er.run_id = r.id)
            ), 256)
FROM explanation_benchmarks b
         JOIN explanation_method_selection ms ON ms.benchmark_id = b.id
         JOIN explanation_experiment_runs r ON r.id = b.final_test_run_id AND r.benchmark_id = b.id
WHERE r.evaluation_split = 'TEST'
  AND r.status = 'COMPLETED'
  AND r.case_count > 0
  AND (SELECT COUNT(*) FROM explanation_experiment_results er WHERE er.run_id = r.id) = r.case_count
  AND (SELECT COUNT(*) FROM explanation_experiment_results er WHERE er.run_id = r.id AND er.reviewed_at IS NOT NULL) =
      r.case_count
  AND NOT EXISTS (SELECT 1 FROM explanation_final_test_attestations a WHERE a.benchmark_id = b.id);

-- Portability note:
-- Do not create MySQL triggers here. Managed/binlog-enabled MySQL commonly rejects
-- CREATE TRIGGER for application users without SUPER/SYSTEM_VARIABLES_ADMIN (Error 1419).
-- Immutability is enforced by the API transaction/state machine; result_sha256 makes the
-- attestation tamper-evident and is reverified whenever the attestation is loaded.
