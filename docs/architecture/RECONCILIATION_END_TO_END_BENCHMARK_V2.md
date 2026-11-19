# Health Admin Reconciliation v2 - End-to-End Paired-PDF Benchmark

## Purpose

`health-admin-reconciliation-v2` tests the complete Health Admin document-understanding and reconciliation chain on actual synthetic PDF files rather than pre-structured canonical field records.

The pipeline is:

1. PDF ingestion through the existing intelligence parser/OCR endpoint.
2. Zero-shot multimodal document classification using Gemini 3.5 Flash-Lite and `health-admin-doc-classification-v1`.
3. Schema-constrained multimodal structured extraction using the EXP-006B prompt `health-admin-structured-extraction-v2-schema-constrained`.
4. Canonical reconciliation field mapping (`health-admin-reconciliation-schema-v1`).
5. Episode candidate ranking (`episode_pairing_v2_canonical`).
6. EOB-to-medical-bill administrative reconciliation (`eob_bill_reconciliation_v2_canonical`).

This benchmark is synthetic and contains no real PHI.

## Frozen fixture design

The benchmark contains eight PDFs: four EOBs and four medical bills. Every EOB is ranked against all four bills.

- **E2E-001:** exact same episode; finances consistent.
- **E2E-002:** true episode pair; provider wording varies and the provider bill deliberately overstates the patient balance.
- **E2E-003:** true episode pair; provider wording varies, service dates are one day apart, and claim number is absent; finances are consistent.
- **E2E-004:** no matching bill exists. The nearest distractor shares provider and billed amount but has conflicting patient identity and a distant service date.

The small eight-PDF design is deliberate. Classification plus extraction requires two Gemini inference calls per PDF (16 expected model calls), keeping the first end-to-end research run within the practical free-tier request budget while still including multiple bill distractors per EOB.

## Stage metrics

The harness persists metrics separately so an end-to-end error can be localized:

- classification accuracy;
- extraction presence F1;
- extraction normalized-value accuracy;
- extraction field-exact accuracy;
- top-1 true-pair ranking accuracy;
- no-match abstention accuracy;
- reconciliation outcome accuracy;
- end-to-end scenario accuracy.

End-to-end scenario success requires the selected episode relationship and reconciliation outcome to be correct and the relevant EOB/true-bill document classifications to be correct.

## Execution behavior

The run is asynchronous and persisted in MySQL. Each PDF advances through:

`INGESTION -> CLASSIFICATION -> EXTRACTION -> COMPLETED`

Gemini `429` and `503` responses move the current job and run into explicit waiting states. Completed documents are not rerun. On API restart, in-flight local stages are returned to `PENDING`, while quota/provider waits resume when due.

The first completed run for frozen v2 is treated as immutable. Any benchmark, prompt, scoring, or fixture change should be represented as a new benchmark version rather than silently overwriting v2.

## Research interpretation

v1 answers: **Do the deterministic pairing and reconciliation rules work when correct canonical fields are available?**

v2 answers: **How much of that performance survives when the system must first understand real PDF surfaces and generate those canonical fields automatically?**

The gap between v1 and v2 therefore measures upstream document-understanding error propagation into the patient-side reconciliation task.
