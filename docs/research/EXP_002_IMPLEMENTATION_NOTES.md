# EXP-002 implementation notes

Implemented components:

- Intelligence endpoint: `POST /v1/classify/layout-baseline`
- API experiment endpoint: `POST /api/v1/experiments/:id/run-layout-baseline`
- Layout samples loaded directly from `document_elements`
- Spatial representation uses normalized word bounding boxes already produced by the parser
- Same persisted metrics/results tables as the text baseline
- Research UI adds an `EXP-002 layout preset` and dispatches each experiment to the correct runner based on
  `pipeline_name`

Experiment registration preset:

- Name: `EXP-002 Layout-Aware Baseline`
- Pipeline: `layout_tfidf_logreg`
- Version: `v1`
- Model: `Spatial TF-IDF + Logistic Regression`
- Dataset: `health-admin v1`

The TEST split must remain untouched until method selection is complete.
