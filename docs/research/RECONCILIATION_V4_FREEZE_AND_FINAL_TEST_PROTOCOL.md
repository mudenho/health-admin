# Reconciliation v4 Freeze and Held-Out Final TEST Protocol

## Freeze decision

The selected reconciliation method is frozen as:

- Schema: `health-admin-reconciliation-schema-v1`
- Pairing: `episode_pairing_v2_canonical`
- Reconciliation: `eob_bill_reconciliation_v4_signed_reductions`
- Classification model: `gemini-3.5-flash-lite`
- Classification prompt: `health-admin-doc-classification-v1`
- Extraction model: `gemini-3.5-flash-lite`
- Extraction prompt: `health-admin-structured-extraction-v2-schema-constrained`
- Canonical development benchmark: `health-admin-reconciliation-v3`
- Paired-PDF development benchmark: `health-admin-reconciliation-v4`

The method was selected after both frozen development benchmarks reached 100% on their designed cases. Those scores are
method-selection/development evidence, not held-out final accuracy.

Any later change to schema mapping, pairing weights/thresholds, date tolerance, signed-reduction semantics, financial
equations, model ID, prompt contract, or scoring logic requires a new method version. The v4 freeze is never
overwritten.

## Held-out final TEST

The final TEST is registered as `health-admin-reconciliation-final-test · test-v1`.

It contains 16 new synthetic PDFs forming eight new scenarios. The TEST extends beyond the development cases with the
following challenge types:

1. zero insurer payment;
2. aggregated/multiple provider adjustments;
3. overstated provider balance;
4. cross-document insurer-payment disagreement with internally balanced ledgers;
5. a true episode expected to land in `POSSIBLE_MATCH` rather than `LIKELY_SAME_EPISODE`;
6. strong episode identity but insufficient finalized financial evidence;
7. provider credits represented as positive magnitudes instead of negative ledger entries;
8. a no-match scenario with a superficially similar distractor.

The PDFs contain no real PHI.

## Locking rules

- Expectations are persisted before execution.
- Every frozen TEST PDF has a persisted SHA-256 fingerprint; the API verifies the embedded bytes against that
  fingerprint before creating the run.
- The UI/API seal fixture PDFs, expected fields, pair labels, and expected outcomes until the TEST completes.
- Prior upstream outputs cannot be reused.
- The final TEST permits exactly one run record. A database row lock (`SELECT ... FOR UPDATE`) makes this invariant
  concurrency-safe even if two start requests arrive simultaneously.
- Provider quota/capacity pauses and local-service startup recovery resume the same run; they do not create another
  attempt.
- A completed or terminally failed final TEST cannot be restarted as a second run under v4.
- No post-TEST tuning is allowed under v4. Any follow-on work must be a separately versioned method and separately
  labeled evaluation.

## Metrics reported after completion

- classification accuracy;
- extraction presence F1;
- normalized-value accuracy;
- extraction exact-field accuracy;
- top-1 true-pair ranking accuracy;
- no-match abstention accuracy;
- reconciliation accuracy;
- end-to-end scenario accuracy.

Per-scenario rule diagnostics remain available after completion to support interpretation, but they must not be used to
revise v4 and rerun the same TEST.
