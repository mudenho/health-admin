# Extraction Benchmark Freeze — health-admin-extraction-v1

## Purpose

This benchmark is an immutable snapshot of the field-level ground truth used for structured extraction experiments. It
is sourced from `health-admin v1` and preserves the existing DEVELOPMENT / VALIDATION / TEST split assignments.

## Primary scope

Primary structured extraction classes:

- CLAIM_DENIAL
- EOB
- MEDICAL_BILL

`OTHER` remains in the corpus for classification/schema-routing research, but is excluded from primary structured
field-value metrics.

## Ground-truth semantic states

Every frozen field row receives exactly one state:

- `PRESENT`: a real populated value exists and has normalized ground truth.
- `ABSENT`: the field was annotated but the document contains no value.
- `TEMPLATE_PLACEHOLDER`: the source document contains template text rather than a real populated value.

Before freeze, all 55 rows with a raw value and no normalized value were manually reviewed and confirmed to be template
placeholders. They are therefore preserved as `TEMPLATE_PLACEHOLDER`, not treated as missing annotation.

Template placeholders:

- do not contribute to populated-value support or CORE/EXTENDED tier assignment;
- are excluded from populated-value accuracy;
- are not counted as ABSENT;
- must not be scored as successful extraction merely because a model reproduces the placeholder text.

## Field tier rules

Tier assignment is frozen at benchmark creation time and is computed from scorable populated values only.

- `CORE`: present in at least 2 documents and represented in at least 2 dataset splits.
- `EXTENDED`: present in at least 2 documents in one split, or observed at least once in VALIDATION/TEST, but does not
  meet CORE cross-split coverage.
- `RARE`: only one DEVELOPMENT example or otherwise too sparse for comparative per-field claims; retained for
  descriptive analysis.
- `OUT_OF_SCOPE`: fields on `OTHER` documents.

## Evaluation rules

- Use normalized exact match where normalized ground truth exists.
- A predicted value on an `ABSENT` field is a false positive.
- `TEMPLATE_PLACEHOLDER` rows are excluded from real populated-value accuracy.
- Page evidence is preserved for provenance-sensitive evaluation.
- DEVELOPMENT / VALIDATION / TEST assignments are copied into the snapshot.

## Immutability

`health-admin-extraction-v1` can be frozen once. The API rejects a second freeze for the same dataset/name/version. Any
future annotation, tier, schema, or evaluation-rule change requires a new benchmark version such as
`health-admin-extraction-v2`.

## API

- `GET /api/v1/datasets/:id/extraction-benchmark`
- `POST /api/v1/datasets/:id/extraction-benchmark/freeze`

The freeze transaction snapshots:

1. benchmark metadata and evaluation rules;
2. document IDs, classes, annotation versions, and split assignments;
3. frozen field definitions and tiers;
4. every field-level ground-truth row and semantic state.
