# EXP-006B Final Extraction TEST Protocol

Selected method: EXP-006B Schema-Constrained Multimodal Extraction.

Locked configuration:

- Benchmark: health-admin-extraction-v1 (FROZEN)
- Model: gemini-3.5-flash-lite
- Pipeline: multimodal_extraction v2
- Prompt: health-admin-structured-extraction-v2-schema-constrained
- Field tier: CORE
- Evaluation split: TEST

Protocol:

1. EXP-006B validation must already be completed and persisted.
2. TEST jobs are created from the frozen TEST split only.
3. Validation jobs/results are never overwritten or mixed with TEST jobs/results.
4. TEST uses the same async Gemini file-reuse, retry, quota, and provider-pause behavior as validation.
5. TEST metrics are persisted as a separate extraction_experiment_runs row with evaluation_split=TEST.
6. Once a TEST result exists, the API permanently rejects another TEST start for the same experiment.
7. TEST results are final for health-admin-extraction-v1 and must not be used for further tuning.
