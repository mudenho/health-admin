# EOB ↔ Medical Bill Episode Pairing v1

## Purpose

Before reconciling financial values, Health Admin should establish whether an EOB and provider bill plausibly describe
the same care episode. Pairing is therefore a separate decision from financial reconciliation.

## Inputs

The ranking endpoint accepts one EOB and a structured-field source:

- `GROUND_TRUTH` — evaluates pairing logic independently of extraction quality.
- `MODEL_OUTPUT` — uses stored EXP-006B structured predictions where available.

## Candidate evidence

Each medical bill is scored with four evidence components:

| Component                     | Weight | Behavior                                                                        |
|-------------------------------|-------:|---------------------------------------------------------------------------------|
| Provider                      |     30 | Token similarity between provider names.                                        |
| Service date                  |     30 | Exact match scores highest; near dates receive decreasing partial credit.       |
| Patient/member identity       |     20 | Exact normalized IDs when both exist; otherwise patient/member name similarity. |
| Billed amount / total charges |     20 | Exact/near amount agreement receives decreasing partial credit.                 |

Missing evidence is **not** treated as a mismatch. It lowers evidence coverage instead.

## Scores

`episode score` is the weighted similarity across evidence that can actually be compared.

`evidence coverage` is the percentage of the 100 possible evidence weight available on both documents.

This distinction prevents a candidate with only one matching field from appearing as equally well-supported as a
candidate with several matching fields.

## Pair status

- `LIKELY_SAME_EPISODE`: coverage >= 40%, score >= 80, and no hard identity/date conflict.
- `POSSIBLE_MATCH`: coverage >= 40%, score >= 55, with at most one hard identity/date conflict.
- `UNLIKELY_MATCH`: sufficient evidence exists but score/conflicts do not support the pair.
- `INSUFFICIENT_INFORMATION`: evidence coverage < 40%.

Candidates are ranked by status confidence first, then episode score, then evidence coverage.

## API

`GET /api/v1/reconciliation/pair-candidates?eob_document_id=<id>&source_mode=GROUND_TRUTH|MODEL_OUTPUT`

The result includes each candidate's score, coverage, pair status, and evidence-component rationale. Ranking does not
itself create a reconciliation run.

## Safety boundary

Pairing is an administrative association signal, not a coverage, legal, or payment determination. Financial
reconciliation remains a separate step and is only meaningful when the episode relationship is sufficiently plausible.
