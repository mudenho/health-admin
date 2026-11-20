# EXP-003 asynchronous execution

EXP-003 uses an external multimodal model and therefore runs as a persisted background job rather than a single long
HTTP request.

- `POST /api/v1/experiments/:id/run-multimodal` returns `202 Accepted` after queueing validation documents.
- Each document has a durable MySQL job row with `PENDING`, `PROCESSING`, `COMPLETED`, or `FAILED` status.
- Up to two documents are processed concurrently by default (`max_workers: 2`).
- Each document is retried up to three times. Completed predictions are persisted immediately and are not resent during
  retries.
- `GET /api/v1/experiments/:id/multimodal-progress` reports document-level progress.
- A run with exhausted failures ends as `PARTIAL_FAILURE`; `POST /api/v1/experiments/:id/retry-multimodal` retries only
  failed/interrupted documents.
- When every document is complete, the API computes the same accuracy, macro metrics, per-class metrics, and confusion
  matrix used by EXP-001B and EXP-002.
- On API restart, queued/running multimodal experiments are resumed and interrupted `PROCESSING` jobs are returned to
  `PENDING`.

This changes execution reliability only; the EXP-003 research method, fixed prompt, model, validation split, and
untouched TEST split remain unchanged.

## Quota-aware pause/resume

EXP-003 now treats Gemini HTTP 429 `RESOURCE_EXHAUSTED` as a scheduling condition rather than a document failure.

- The intelligence service preserves HTTP 429 and extracts `RetryInfo.retryDelay` as `retry_after_seconds`.
- The affected document is persisted as `RATE_LIMITED` with `next_retry_at`.
- The experiment is persisted as `WAITING_FOR_QUOTA`.
- A quota event does not consume the document's three-attempt transient-failure retry budget.
- Because quota is shared at the project/model level, the worker stops sending additional PDFs after the first quota
  response.
- The API schedules an automatic wake-up at `next_retry_at`. When due, the job returns to `PENDING`, the experiment
  returns to `QUEUED`, and processing resumes.
- On API restart, `WAITING_FOR_QUOTA` experiments are reloaded; due jobs resume immediately and future jobs get a new
  wake-up timer.
- Research metrics are still calculated only after all evaluation documents complete.

Migration `008_multimodal_quota_pause.sql` adds `WAITING_FOR_QUOTA`, `RATE_LIMITED`, and `next_retry_at`.
