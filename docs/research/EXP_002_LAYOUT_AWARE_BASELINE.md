# EXP-002 - Layout-Aware Classification Baseline

## Purpose

EXP-002 tests whether explicit word-position information improves healthcare administrative document classification over the corrected text-only baseline (EXP-001B).

## Controlled comparison

The dataset and split remain unchanged:

- Dataset: `health-admin v1`
- DEVELOPMENT: 30 documents
- VALIDATION: 10 documents
- TEST: 10 documents, untouched during method selection

The classifier family also remains Logistic Regression. The deliberate change is the representation.

### EXP-001B

Input: flattened parsed text.

Representation: TF-IDF unigram/bigram lexical features.

### EXP-002

Input: flattened parsed text plus word-level normalized PDF coordinates from `document_elements`.

Each word receives spatial tokens that encode:

- row bin (4 horizontal bands)
- column bin (3 vertical bands)
- row/column cell
- first/middle/last page position
- document page-count bucket

Example for the word `denied` near the upper-right of page 1:

```
denied
row0_denied
col2_denied
cell0_2_denied
page_first_denied
```

These tokens are included in the TF-IDF representation and classified with class-balanced Logistic Regression.

## Why this baseline comes before LayoutLM

The corpus is intentionally small (30 DEVELOPMENT documents). Fine-tuning a deep pretrained layout model at this stage would introduce substantial pretrained-model effects and make it difficult to attribute performance changes specifically to layout. EXP-002 therefore isolates spatial information while keeping the model family close to EXP-001B.

A later experiment may evaluate a pretrained multimodal/layout model as a separate method.

## Hypothesis

Layout-aware features will improve macro-F1 and, in particular, CLAIM_DENIAL recall on unseen template families because denial notices often communicate their administrative role through structured headings, decision blocks, outcome tables, and appeal sections whose relationships are weakened when the document is flattened to text.

## Primary comparison

Report:

- Accuracy
- Macro precision
- Macro recall
- Macro F1
- Per-class precision/recall/F1
- Confusion matrix
- Individual prediction confidence

Compare directly to EXP-001B:

- Accuracy: 80.0%
- Macro F1: 83.3%
- CLAIM_DENIAL recall: 50.0%

Do not evaluate TEST until the final method is selected.
