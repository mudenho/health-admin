# Plain-Language Explanation Study Protocol

## Why this phase exists

The approved CSE 6950 proposal explicitly includes generation of consumer-understandable explanations and evaluation of
factual correctness, completeness, readability, and unsupported output. Classification, extraction, association, and
reconciliation have already been evaluated. This phase closes the remaining explanation-generation commitment without
expanding into a production case-management platform.

## Research question

Given frozen structured administrative evidence, which explanation approach communicates the important facts in plain
language while minimizing unsupported claims?

## Frozen benchmark

`health-admin-plain-language-explanation · v1`

The benchmark contains eight evidence bundles rather than new PDFs because the research question is explanation quality
after document understanding. The upstream evidence is frozen and supplied directly to the explanation method.

### VALIDATION (5 cases)

1. complete EOB;
2. medical bill with signed insurer credits;
3. claim denial with reason and appeal information;
4. consistent EOB + bill case;
5. EOB + bill mismatch case.

### TEST (3 sealed cases)

1. EOB with zero plan payment;
2. same-episode case with insufficient finalized financial evidence;
3. no-match case with provider/amount similarity but identity/date conflicts.

TEST case evidence remains sealed in the API/UI until the selected method completes the one permitted TEST run.

## Methods

### DETERMINISTIC_V1

An auditable template baseline. It renders only frozen fact values and approved next-action text. Every key point
carries a fact ID.

### GEMINI_GROUNDED_V1

Gemini 3.5 Flash-Lite receives only frozen facts/fact IDs, required fact IDs, approved safe actions/action IDs, and the
document/case status. The prompt forbids new amounts, dates, organizations, denial reasons, diagnoses, coverage
conclusions, legal conclusions, or debt conclusions. Key points must cite fact IDs. Gemini may select a safe action ID,
but the API replaces generated action wording with the canonical frozen action text before evaluation/display.

Prompt version: `health-admin-grounded-explanation-v1`.

## Automated metrics

- **Evidence support rate** - fraction of key points/actions that reference valid frozen fact/action IDs.
- **Required-fact coverage** - fraction of required fact IDs referenced by the explanation.
- **Unsupported-claim rate** - fraction of explanation statements with missing/invalid evidence/action references.
- **Numeric grounding rate** - fraction of numbers/dates/amounts in rendered output that also occur in the frozen facts.
- **Readability grade** - approximate Flesch-Kincaid grade level; used as a readability indicator, not a factuality
  metric.

## Human review rubric

Every VALIDATION result must be reviewed before method selection: factual correctness (1-5), completeness (1-5),
readability (1-5), unsupported factual claim (yes/no), and notes. A run containing a human-reviewed unsupported factual
claim cannot be selected.

## Selection and final TEST rules

1. Run both methods on the same frozen VALIDATION cases.
2. Review every output from both completed validation runs.
3. Select one method using recorded metrics and human review.
4. Selection freezes the explanation method for TEST.
5. Run TEST once using only the selected method.
6. Provider/infrastructure failure may resume the same TEST run record; it does not create a second TEST attempt.
7. After TEST completes, the benchmark stores the final run ID and lock timestamp and exposes the previously sealed TEST
   evidence.
8. No post-TEST prompt/template tuning is permitted under explanation v1.

## Safety boundary

Outputs are administrative document explanations. They must not diagnose, recommend treatment, decide legal rights,
decide insurance coverage, or state that a patient definitely owes a particular amount. Recommended actions are limited
to frozen, low-risk administrative steps such as comparing records, obtaining final documents, or contacting the
provider/health plan for clarification.
