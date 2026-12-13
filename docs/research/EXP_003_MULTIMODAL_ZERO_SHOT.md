# EXP-003 - Multimodal Zero-Shot PDF Classification

## Purpose

EXP-003 tests whether a pretrained multimodal document model improves healthcare administrative document classification beyond the corrected text-only and handcrafted-layout baselines.

## Controlled comparison

The dataset and family-held-out split remain unchanged (`health-admin v1`). EXP-003 evaluates the same VALIDATION documents used by EXP-001B and EXP-002. TEST remains untouched until model selection.

Unlike EXP-001B and EXP-002, EXP-003 is zero-shot: DEVELOPMENT documents are not used to fit the model or supplied as in-context examples.

## Model

Default provider/model: Google Gemini API, `gemini-3.8-flash`.

Input: original PDF bytes. The model receives the PDF directly, allowing it to use visual layout, text, headings, tables, and other page-level relationships.

## Fixed taxonomy prompt

Prompt version: `health-admin-doc-classification-v1`.

The prompt defines exactly four classes:

- `EOB`
- `MEDICAL_BILL`
- `CLAIM_DENIAL`
- `OTHER`

The prompt explicitly distinguishes an insurer denial notice from a member appeal letter and an EOB containing a denied line item from a document whose primary purpose is denial notification.

## Metrics

The experiment persists the same metrics as previous classification experiments:

- Accuracy
- Macro precision
- Macro recall
- Macro F1
- Per-class precision/recall/F1
- Confusion matrix
- Per-document predictions

Model-reported confidence is stored for inspection but is not treated as a calibrated probability.

## Environment

Set `GEMINI_API_KEY` in the local `.env` before running EXP-003. The key is injected only into the intelligence container and is not stored in the database or experiment configuration.

## Interpretation

EXP-003 is intended to test pretrained visual-semantic document understanding, not the effect of training on this small corpus. A performance gain over EXP-001B/EXP-002 would suggest that richer pretrained multimodal reasoning contributes information that simple lexical or spatial-feature representations do not capture.
