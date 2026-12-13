# Reconciliation Final TEST Closure

## Selected frozen method

- Schema: `health-admin-reconciliation-schema-v1`
- Pairing: `episode_pairing_v2_canonical`
- Reconciliation: `eob_bill_reconciliation_v4_signed_reductions`
- Model: `gemini-3.5-flash-lite`
- Classification prompt: `health-admin-doc-classification-v1`
- Extraction prompt: `health-admin-structured-extraction-v2-schema-constrained`

## Development evidence

Canonical benchmark v3 and paired-PDF E2E v4 reached 100% on their frozen development scenarios. Those results were used for method selection and are not treated as held-out final evidence.

## Locked held-out final TEST

`health-admin-reconciliation-final-test · test-v1` contains 16 new synthetic PDFs across 8 unseen scenarios. It was frozen before execution, permitted one full-pipeline run only, prohibited output reuse, and verified every fixture by SHA-256 before execution.

Observed final TEST outcome:

- Classification accuracy: 100%
- Extraction presence F1: 100%
- Normalized value accuracy: 100%
- Extraction exact accuracy: 100%
- Top-1 true-pair ranking: 100%
- No-match abstention: 100%
- Reconciliation accuracy: 100%
- End-to-end scenario accuracy: 100%
- Scenario outcomes: 8/8 PASS

## Interpretation

The frozen v4 method successfully generalized across this small synthetic held-out benchmark, including zero insurer payment, aggregated adjustments, financial mismatches, a possible-match true episode, insufficient financial evidence, positive and negative provider credit conventions, and a no-match distractor. This supports moving the project from benchmark development into an evidence-aware patient workflow. It does **not** establish universal 100% performance on real-world healthcare documents.

## Research lock

The completed final TEST is snapshotted into `reconciliation_final_test_attestations`, including the method freeze key, evaluation mode, document/scenario counts, all eight metrics, scenario pass count, timestamp, and a SHA-256 result fingerprint. Any later change to schema, prompts, pairing, reconciliation rules, or model is a new method version and must not overwrite this result.
