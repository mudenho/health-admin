# Extraction Readiness / Benchmark Audit

## Purpose

The classification corpus already contains human-reviewed field-level ground truth. This audit converts those
annotations into a reproducible extraction benchmark definition without asking annotators to repeat the work.

Endpoint:

```text
GET /api/v1/datasets/:id/extraction-readiness
```

The Research page loads this endpoint beside Classification Readiness.

## Benchmark identity

The derived benchmark is named `health-admin-extraction-v1` and references the existing `health-admin-v1` dataset and
its frozen DEVELOPMENT / VALIDATION / TEST assignments.

Primary structured-extraction classes:

- `CLAIM_DENIAL`
- `EOB`
- `MEDICAL_BILL`

`OTHER` remains part of the corpus for classification and future schema-routing experiments, but is marked
`SCHEMA_ROUTING_ONLY` for the primary field-value extraction benchmark because it intentionally contains heterogeneous
document types.

## Presence semantics

A ground-truth field row is considered **present** when at least one of these is populated:

- `raw_value`
- `normalized_value`
- `page_number`

A row with all three empty/null is treated as **explicitly annotated but absent**. This is important because a model
that correctly returns no value for a genuinely absent field should not be penalized as though annotation were missing.

## Candidate field tiers

The audit does not delete sparse fields. It assigns a candidate reporting tier:

- **CORE** — field is present in at least 2 documents and represented in at least 2 dataset splits.
- **EXTENDED** — field is present in at least 2 documents within one split, or appears at least once in VALIDATION/TEST,
  but lacks CORE cross-split support.
- **RARE** — too sparse for comparative per-field claims; retained for descriptive/error analysis.
- **OUT_OF_SCOPE** — fields on `OTHER` documents for the primary extraction benchmark.

These are benchmark-design rules, not claims that a rare field is unimportant to the product.

## Quality checks

The endpoint audits:

- dataset and primary-class document counts
- split coverage by class
- missing ground truth
- unreviewed ground truth
- primary documents with no field rows
- field-name canonicalization conflicts
- present rows missing page evidence
- raw values without normalized values
- normalized values without raw values
- explicit absent field rows

A dataset is reported as `READY` when:

1. every dataset document has ground truth;
2. all ground truth is REVIEWED or APPROVED;
3. every primary extraction document has field rows;
4. no canonical field-name conflicts exist;
5. CLAIM_DENIAL, EOB, and MEDICAL_BILL occur in DEVELOPMENT, VALIDATION, and TEST;
6. each primary class has at least one CORE field.

Missing page evidence and missing normalized values are surfaced as warnings because some free-text fields legitimately
do not have a useful normalized representation. They must be reviewed before provenance-sensitive or
normalized-exact-match metrics are frozen.

## Current dump sanity check

Using the database dump supplied on 2026-11-05, the audit logic observes:

- 50 dataset documents
- class distribution: CLAIM_DENIAL 19, EOB 5, MEDICAL_BILL 14, OTHER 12
- 329 ground-truth field rows
- 284 present rows
- 45 explicit-absent rows
- 0 canonical-name conflicts
- candidate CORE fields: CLAIM_DENIAL 8, EOB 4, MEDICAL_BILL 15
- 20 present raw values without normalized values
- 1 present row without page evidence

The final benchmark field list should be frozen only after reviewing the live UI audit and deciding whether any
semantically equivalent but differently named fields should be intentionally mapped before EXP-004.
