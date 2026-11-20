# EXP-005 Layout-Aware Structured Extraction Baseline

## Purpose

EXP-005 tests whether spatial information improves structured field extraction relative to EXP-004 while holding the
frozen benchmark, CORE field set, validation documents, normalization rules, and scoring constant.

## Inputs

- Frozen benchmark: `health-admin-extraction-v1`
- Split: `VALIDATION` only
- Primary classes: `CLAIM_DENIAL`, `EOB`, `MEDICAL_BILL`
- Frozen CORE fields only
- Word-level `document_elements` with normalized bounding boxes and available block/line/word metadata
- No page images and no LLM

## Method

The extractor searches field-label aliases in reconstructed layout lines and scores candidate values by spatial
relation:

- same-row/right-of-label proximity
- below-label proximity
- horizontal overlap / same-column evidence
- vertical distance
- type-aware recognition for money, dates, and identifiers

The output schema and scoring are identical to EXP-004. Template placeholders remain excluded from populated-value
scoring.

## Controlled comparison

The intended comparison is EXP-004 vs EXP-005 on the exact same frozen validation rows. TEST remains untouched until a
final extraction method is selected.
