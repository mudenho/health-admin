# EXP-003B: Gemini 3.5 Flash-Lite Zero-Shot

## Purpose

EXP-003B is a separate multimodal zero-shot classification experiment created after EXP-003 (Gemini 3.8 Flash) was
repeatedly blocked by upstream HTTP 503 UNAVAILABLE responses.

## Experimental control

- Dataset: health-admin v1
- Evaluation split: VALIDATION only
- Prompt: health-admin-doc-classification-v1
- Pipeline: multimodal_zero_shot v1
- Model: gemini-3.5-flash-lite
- No DEVELOPMENT fitting is performed.
- TEST remains untouched.

The model is the only intended experimental change from EXP-003. Existing EXP-003 results are not copied into EXP-003B.
Each validation document is evaluated independently under the new model.

## Why a separate experiment

Using a different model inside EXP-003 would mix predictions from different model families and invalidate attribution.
EXP-003B keeps model identity explicit and preserves reproducibility.
