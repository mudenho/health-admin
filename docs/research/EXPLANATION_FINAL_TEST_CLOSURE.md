# Plain-Language Explanation Final TEST Closure

## Status

The CSE 6950 plain-language explanation phase is complete. The selected method is `GEMINI_GROUNDED_V1` with model `gemini-3.5-flash-lite` and prompt `health-admin-grounded-explanation-v1`.

The frozen benchmark contains five VALIDATION cases and three held-out TEST cases. Method selection occurred after both VALIDATION methods were completed and every VALIDATION output received human review. The selected method was then run once on the sealed TEST split.

## Final TEST result

The final TEST completed all three held-out cases:

- EXPL-T01-EOB-ZERO-PAID - zero insurer payment without inventing a denial reason.
- EXPL-T02-INSUFFICIENT - abstention when finalized payment/balance evidence is missing.
- EXPL-T03-NO-MATCH - refusal to reconcile an unrelated provider bill.

Automated TEST metrics:

- Evidence support rate: 100%.
- Required-fact coverage: 100%.
- Unsupported-claim rate: 0%.
- Numeric grounding rate: 100%.
- Average reading grade: 11.2.

All three TEST explanations received saved human review. The recorded review values are part of the final-test attestation and are read-only through the research API after the attestation exists. The stored SHA-256 is recomputed on read so any out-of-band database tampering is detectable.

## Immutable attestation

Migration `026_explanation_final_test_attestation.sql` creates `explanation_final_test_attestations` and backfills the attestation when the single final TEST is completed and every TEST result has been human-reviewed.

The attestation snapshots:

- benchmark and TEST run IDs;
- selected method and selected VALIDATION run;
- model and prompt version;
- TEST case count;
- all automated TEST metrics;
- human review count and mean factual-correctness/completeness/readability scores;
- human unsupported-claim count;
- a SHA-256 fingerprint derived from the frozen method, aggregate metrics, per-case outputs, and human review values;
- lock timestamp and `FINAL_TEST_LOCKED` conclusion.

The application research state machine prevents supported API workflows from modifying or deleting:

1. the attestation row;
2. the attested final TEST run;
3. the attested TEST result/review rows; and
4. the selected explanation method.

The API also rejects attempts to update a human review once the TEST is attested, and the research UI renders the saved scores as read-only evidence.

## Interpretation

The final result supports the original Independent Study proposal requirement to generate consumer-understandable explanations and evaluate factual correctness, completeness, readability, and unsupported output. The result is evidence for this small frozen synthetic benchmark, not a claim of universal performance on real healthcare documents.

The automated reading-grade metric remains an important limitation: the selected model was more readable on VALIDATION than the deterministic baseline, but the final TEST average grade level was 11.2. Future product work should simplify language for broader consumer accessibility without changing the locked CSE 6950 result.

## Independent Study closure

With this final TEST, the original four proposed capabilities have now been demonstrated:

1. healthcare administrative document classification;
2. structured information extraction;
3. grounded plain-language explanation; and
4. association of related documents into administrative cases.

The study also contributed an experimentally validated EOB-to-medical-bill reconciliation layer and an integrated research prototype demonstrating the complete evidence chain.
