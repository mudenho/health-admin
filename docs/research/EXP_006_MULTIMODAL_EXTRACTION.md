# EXP-006 - Multimodal Structured Extraction

## Research question

Does a pretrained multimodal document model outperform deterministic text-only and handcrafted layout heuristics for
structured CORE-field extraction from heterogeneous healthcare administrative PDFs?

## Controlled comparison

EXP-006 uses the same immutable `health-admin-extraction-v1` benchmark, CORE field definitions, and VALIDATION split as
EXP-004 and EXP-005. TEST is not exposed by the EXP-006 validation path.

Only the extraction method changes:

- EXP-004: parsed text + deterministic label proximity.
- EXP-005: OCR/native word boxes + deterministic spatial scoring.
- EXP-006: original PDF + Gemini 3.5 Flash-Lite zero-shot multimodal extraction.

## Prompt contract

The model receives the known document class plus the exact frozen CORE field names for that class. It must return one
JSON object per requested field with:

- `predicted_state` (`PRESENT` or `ABSENT`)
- raw and normalized values
- page number
- short evidence text
- model-reported confidence

Template placeholders are explicitly treated as unpopulated, not real field values. The prompt forbids inference of
values not explicitly supported by the PDF.

## Execution

The API runs one PDF per Gemini request and persists each document as a durable job. Jobs reuse Gemini Files API
metadata across transient retries. HTTP 429 pauses until the provider retry time; HTTP 503 is backed off before another
provider call. The worker can recover after API restart.

## Evaluation

After all validation documents complete, predictions are scored with the same frozen scoring implementation used for
EXP-004/005:

- presence precision / recall / F1
- normalized-value accuracy
- field exact accuracy
- all-CORE-fields-correct document rate

Results are stored in the existing extraction experiment result tables so the three methods are directly comparable.
