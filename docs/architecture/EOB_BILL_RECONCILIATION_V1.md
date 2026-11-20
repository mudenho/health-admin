# EOB ↔ Medical Bill Reconciliation v1

## Purpose

This phase moves Health Admin from single-document understanding to patient-side administrative reconciliation. The
engine compares a selected Explanation of Benefits (EOB) and provider medical bill using structured, source-grounded
fields.

The engine deliberately avoids legal, coverage, or payment determinations. It reports only whether the available
administrative records appear related and whether comparable fields agree.

## Input modes

### GROUND_TRUTH

Uses reviewed/approved human annotations. This isolates reconciliation-rule quality from extraction quality and is the
preferred mode for validating the reconciliation engine itself.

### MODEL_OUTPUT

Uses stored EXP-006B (`multimodal_extraction`, pipeline v2) predictions when available. This measures end-to-end
behavior, including upstream extraction errors.

The engine never silently falls back from model output to ground truth.

## Pair evidence

The first version uses three strong episode-association signals:

1. provider name similarity;
2. service date agreement;
3. EOB billed amount versus bill total charges.

Pair status is one of:

- `LIKELY_SAME_EPISODE`
- `POSSIBLE_MATCH`
- `UNLIKELY_MATCH`
- `INSUFFICIENT_INFORMATION`

Pair association and financial reconciliation are intentionally separate concepts.

## Financial comparisons

When comparable fields are available, v1 evaluates:

- EOB billed amount ↔ bill total charges;
- EOB plan-paid amount ↔ bill insurance payment;
- EOB patient responsibility ↔ provider bill balance/amount due.

Each comparison is stored as:

- `MATCH`
- `MISMATCH`
- `INSUFFICIENT_INFORMATION`
- `NOT_APPLICABLE`

Source field names, values, page numbers, and evidence text are snapshotted with the reconciliation run.

## Overall outcome

The overall administrative outcome is:

- `CONSISTENT` — likely same episode, at least two comparable financial values, and no observed financial mismatch;
- `MISMATCH` — documents appear related and at least one comparable financial value disagrees;
- `INSUFFICIENT_INFORMATION` — episode association is weak/uncertain or too few financial values can be compared safely.

A `CONSISTENT` result means only that the available records agree administratively. It does not establish that a charge
is medically necessary, legally collectible, contractually correct, or covered under a plan.

## API

- `GET /api/v1/reconciliation/candidates`
- `POST /api/v1/reconciliations`
- `GET /api/v1/reconciliations`
- `GET /api/v1/reconciliations/:id`

## Database

Migration `018_eob_bill_reconciliation.sql` creates:

- `reconciliation_runs`
- `reconciliation_comparisons`

The persisted record is an audit trail of the inputs, source mode, pair status, overall result, field-level comparisons,
differences, and rationale.

## Current limitations

- v1 reconciles one manually selected EOB/bill pair at a time;
- service-date matching is exact for a single normalized date;
- provider-name matching is token based;
- line-item reconciliation is not yet implemented;
- prior patient payments, previous balances, refunds, and multi-claim statements can explain apparent balance
  differences and need richer rules in later versions;
- automatic episode/case association remains a separate future layer.

## Next engineering step

After validating v1 on controlled pairs, extend the engine to line-item/claim-level reconciliation and case association,
while retaining provenance and conservative `INSUFFICIENT_INFORMATION` behavior.
