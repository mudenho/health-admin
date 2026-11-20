# Canonical Reconciliation Schema and Benchmark v1

## Purpose

The classification/extraction corpus was sourced for document understanding and does not contain verified
EOB-medical-bill episode pairs. Health Admin therefore separates two questions:

1. Can heterogeneous field names be normalized into a stable reconciliation vocabulary?
2. Given correct structured facts, do the pairing and reconciliation rules behave correctly?

`health-admin-reconciliation-v1` answers the second question with controlled synthetic structured records. It does not
claim end-to-end PDF accuracy.

## Canonical schema

Version: `health-admin-reconciliation-schema-v1`

The mapper preserves the original annotation/prediction field and creates a canonical lookup key. Examples:

- provider_name <- provider_name, billing_provider, facility_name, hospital_name, professional_provider,
  rendering_provider_*
- service_date <- service_date, date_of_service, date_of_care, service_date_range, service_date_start, last_service_date
- billed_amount <- amount_billed, total_charges, total_provider_charged, claim_amount
- plan_paid <- plan_paid, paid_by_plan, insurer_payment
- insurance_payment <- insurance_payment, insurance_payments, professional_insurance_payment
- balance_due <- balance_due, amount_due, total_balance_due, professional_balance_due, hospital_amount_due,
  account_balance

The source field name, value, page and evidence are not replaced. Canonicalization is an interpretation layer over the
existing evidence.

## Episode pairing v2

Version: `episode_pairing_v2_canonical`

Candidate score weights:

- provider similarity: 30%
- service-date proximity: 30%
- patient/member identity: 20%
- billed amount / total charge: 20%

Missing fields reduce evidence coverage instead of counting as mismatches.

Thresholds:

- coverage < 40% -> INSUFFICIENT_INFORMATION
- score >= 80, adequate coverage, no hard identity/date conflict -> LIKELY_SAME_EPISODE
- score >= 55 with at most one hard conflict -> POSSIBLE_MATCH
- otherwise -> UNLIKELY_MATCH

The same scorer is now used by candidate ranking and by persisted reconciliation runs so the two views cannot disagree
because of separate pairing rules.

## Reconciliation v2

Version: `eob_bill_reconciliation_v2_canonical`

Primary financial comparisons:

- EOB billed_amount vs bill billed_amount
- EOB plan_paid vs bill insurance_payment
- EOB patient_responsibility vs bill balance_due

The engine remains conservative:

- unrelated or insufficiently supported pairs -> INSUFFICIENT_INFORMATION
- plausible episode + at least two comparable financial fields + any mismatch -> MISMATCH
- plausible episode + at least two comparable financial fields + no mismatch -> CONSISTENT

These are administrative-consistency labels, not coverage, legal, or payment determinations.

## Frozen synthetic benchmark

Benchmark: `health-admin-reconciliation-v1`

The benchmark is seeded as FROZEN and contains four scenarios / ten candidate pairs:

- exact same episode with consistent finances
- same episode with a controlled patient-balance mismatch
- near-date true pair
- unrelated distractors
- sparse-evidence candidates
- a no-true-match scenario to test abstention

The benchmark uses synthetic canonical field sets so logic quality is measured independently of OCR/extraction error and
without PHI.

## Metrics

Each benchmark run persists:

- exact pair-status accuracy
- reconciliation-outcome accuracy
- joint pair+outcome accuracy
- positive-pair recall
- negative rejection rate
- top-1 ranking accuracy for scenarios containing a true pair
- no-match abstention accuracy
- per-case score, coverage, status, outcome and comparisons

## Research interpretation

A high score on this benchmark means the deterministic association/reconciliation rules behave correctly on the
controlled cases. It does not establish performance on real paired healthcare episodes. A future
`health-admin-reconciliation-v2` should use independently sourced or appropriately de-identified paired episode
documents and evaluate the full chain:

PDF -> classification -> extraction -> canonical mapping -> episode pairing -> reconciliation.
