# Week 5 - Text-Only Classification Baseline

## Purpose

Experiment 001 establishes the simplest meaningful document-classification baseline before layout-aware or multimodal
methods are introduced. It answers a narrow question: how well can healthcare administrative document type be predicted
using only the extracted text?

## Research taxonomy

- `EOB` - Explanation of Benefits
- `MEDICAL_BILL` - provider bill or patient statement requesting payment
- `CLAIM_DENIAL` - denial/adverse benefit determination or comparable claim-denial correspondence
- `OTHER` - documents outside the three target administrative classes

## Dataset eligibility

A document is eligible for an experiment only when:

1. it belongs to the experiment dataset;
2. it has completed parsing (`PARSED`);
3. it has human ground truth;
4. ground truth is `REVIEWED` or `APPROVED`.

`DRAFT` annotations are intentionally excluded.

## Split protocol

### DEVELOPMENT

Used to fit the TF-IDF vocabulary and Logistic Regression classifier. It must contain at least two document classes. The
final dataset should contain representative examples of all target classes.

### VALIDATION

Used for baseline evaluation while methods, features, thresholds, and configurations are still being selected. Week 5
runs evaluate this split by default.

### TEST

Reserved for final evaluation after the method has been selected. Do not repeatedly inspect test failures and modify the
method based on them.

## Baseline model

The v1 baseline is deliberately conventional and interpretable:

1. native PDF/OCR text already stored in `document_pages` is concatenated in page order;
2. TF-IDF converts text to numerical features;
3. unigram and bigram features are used by default;
4. Logistic Regression predicts one of the four research classes;
5. class balancing is enabled to reduce bias from moderate class imbalance.

Default configuration:

```json
{
  "ngram_min": 1,
  "ngram_max": 2,
  "max_features": 20000,
  "min_df": 1,
  "sublinear_tf": true,
  "class_weight": "balanced",
  "random_state": 42,
  "max_iter": 2000
}
```

This configuration is stored with the experiment record for reproducibility.

## Evaluation

The system persists:

- accuracy;
- macro precision;
- macro recall;
- macro F1;
- per-class precision, recall, F1, and support;
- confusion matrix;
- per-document prediction;
- prediction confidence;
- actual human label;
- dataset split and sample counts.

Macro F1 is especially important because it gives each document class equal weight rather than allowing the largest
class to dominate the result.

## Running the experiment

1. Upload and parse research documents.
2. Create human ground truth and mark it `REVIEWED` or `APPROVED`.
3. Assign documents to `DEVELOPMENT`, `VALIDATION`, and `TEST`.
4. Open the Research page and verify **Classification readiness**.
5. Register `EXP-001 Text Baseline`.
6. Select **Run validation**.
7. Review overall metrics, per-class metrics, confusion matrix, and individual predictions.

The API equivalents are:

```text
GET  /api/v1/datasets/{dataset_id}/classification-readiness
POST /api/v1/experiments/{experiment_id}/run-text-baseline
GET  /api/v1/experiments/{experiment_id}/classification-results
```

## What this baseline does not use

It intentionally ignores:

- bounding boxes;
- page geometry;
- document images;
- font/style information;
- spatial relationship between labels and values;
- LLM reasoning.

Therefore it becomes the control condition for later layout-aware and multimodal experiments.

## Interpretation

A strong text-only score would show that document vocabulary alone carries substantial class information. A material
improvement from a later layout-aware method would provide evidence that spatial/document structure contributes
additional information beyond OCR/native text. Failure analysis should therefore focus not only on overall accuracy but
also on which document types are confused and why.
