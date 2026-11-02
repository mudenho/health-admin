# EXP-003 asynchronous execution

EXP-003 uses an external multimodal model and therefore runs as a persisted background job rather than a single long HTTP request.

- `POST /api/v1/experiments/:id/run-multimodal` returns `202 Accepted` after queueing validation documents.
- Each document has a durable MySQL job row with `PENDING`, `PROCESSING`, `COMPLETED`, or `FAILED` status.
- Up to two documents are processed concurrently by default (`max_workers: 2`).
- Each document is retried up to three times. Completed predictions are persisted immediately and are not resent during retries.
- `GET /api/v1/experiments/:id/multimodal-progress` reports document-level progress.
- A run with exhausted failures ends as `PARTIAL_FAILURE`; `POST /api/v1/experiments/:id/retry-multimodal` retries only failed/interrupted documents.
- When every document is complete, the API computes the same accuracy, macro metrics, per-class metrics, and confusion matrix used by EXP-001B and EXP-002.
- On API restart, queued/running multimodal experiments are resumed and interrupted `PROCESSING` jobs are returned to `PENDING`.

This changes execution reliability only; the EXP-003 research method, fixed prompt, model, validation split, and untouched TEST split remain unchanged.
