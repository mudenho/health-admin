# EXP-004 — Text-only Structured Extraction Baseline

EXP-004 is the first structured-field extraction experiment against the immutable `health-admin-extraction-v1`
benchmark.

## Purpose

Establish a deliberately simple, reproducible text-only baseline before adding layout or multimodal information.

## Inputs

- Parsed page text only.
- Frozen document class from the extraction benchmark.
- Frozen CORE field names for that class.
- No coordinates, layout elements, page images, or LLM calls.

## Method

The intelligence service performs case-insensitive label matching, extracts a nearby same-line or next-line value, and
applies lightweight type-aware normalization for dates and monetary fields. Missing matches are emitted as `ABSENT`.

## Evaluation

Only frozen CORE rows on the VALIDATION split are scored. `TEMPLATE_PLACEHOLDER` rows are excluded. Metrics include:

- field-presence precision / recall / F1;
- normalized-value accuracy on PRESENT ground truth;
- exact field accuracy (state + value);
- all-CORE-fields-correct document rate.

The TEST split remains untouched during EXP-004 model selection.
