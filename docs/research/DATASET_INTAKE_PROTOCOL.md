# Health Admin v1 - Dataset Intake Protocol

## Purpose

Create a reproducible healthcare administrative document corpus for classification and extraction experiments without
using real patient PHI.

## Supported classes

- EOB
- MEDICAL_BILL
- CLAIM_DENIAL
- OTHER

## Intake workflow

1. Upload the document and confirm parsing/layout extraction succeeds.
2. Record research corpus metadata: provenance, source organization, source URL, template family, and rights/usage
   notes.
3. Mark the document CANDIDATE while reviewing it.
4. Create human ground truth and use the class-specific field preset as a starting point.
5. Set ground truth to REVIEWED or APPROVED only after checking the original document.
6. Mark the research metadata INCLUDED when the document meets study criteria; otherwise EXCLUDED with a reason.
7. Assign INCLUDED + REVIEWED/APPROVED documents to DEVELOPMENT, VALIDATION, or TEST.
8. Keep each template family in only one split to reduce template leakage.

## Provenance categories

- PUBLIC_SAMPLE: public sample from CMS, an insurer, provider, educational source, or similar.
- SYNTHETIC: created specifically for the study without real PHI.
- DEIDENTIFIED_RESEARCH: appropriately de-identified research material whose use is permitted.
- OTHER: source that does not fit the categories above; document the rationale.

## Inclusion criteria

- Relevant to one of the four study classes.
- No real patient PHI for this research prototype.
- Legible enough to establish reliable human ground truth.
- Provenance/usage information recorded.
- Not an exact duplicate of another corpus document unless retained for a documented reason.

## Exclusion examples

- Contains real PHI.
- Corrupt/unreadable document.
- Ground truth cannot be established reliably.
- Duplicate with no research value.
- Usage/provenance is unclear.

## Template family

Template family identifies documents that share substantially the same visual/form structure, such as
`insurer-a-eob-2026`. A family must remain within one dataset split. This reduces leakage in which a classifier sees
essentially the same template during training and evaluation.

## Ground truth field presets

The UI provides recommended fields for EOB, medical bill, and claim denial documents. Presets are starting points, not
assumptions: annotate only fields actually supported by the document.

## Split policy

Use DEVELOPMENT for model fitting and iterative debugging, VALIDATION for model/prompt/threshold selection, and TEST
only for final held-out evaluation after the method has been selected.
