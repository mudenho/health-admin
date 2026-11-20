# EXP-006B - Schema-Constrained Multimodal Structured Extraction

EXP-006B is a controlled refinement of EXP-006.

## Constant factors

- Frozen benchmark: `health-admin-extraction-v1`
- Evaluation split: VALIDATION only
- Primary classes: CLAIM_DENIAL, EOB, MEDICAL_BILL
- Field tier: CORE
- Input: original PDF
- Model: Gemini 3.5 Flash-Lite
- Temperature: 0
- Scoring: identical to EXP-004/005/006
- TEST remains locked.

## Experimental variable

Only the prompt/output contract changes. Prompt version:
`health-admin-structured-extraction-v2-schema-constrained`.

The revised contract requires exact transcription, deterministic normalization, `Yes`/`No` rather than boolean literals,
ISO dates, two-decimal money, exact identifiers, no paraphrase/expansion for names and free text, table row+column
binding, and ABSENT rather than guessing ambiguous values.

## Research question

Does stricter schema and normalization discipline improve exact field-value accuracy while preserving the high presence
detection achieved by EXP-006?
