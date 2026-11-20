# EXP-003 transient backoff and Gemini file reuse

EXP-003 treats provider-wide quota exhaustion and temporary service overload as different persisted states.

- `429 RESOURCE_EXHAUSTED` -> job `RATE_LIMITED`, experiment `WAITING_FOR_QUOTA`; Gemini-provided retry delay is honored
  and does not consume the normal retry budget.
- `503 UNAVAILABLE`, network timeout, or transient URL failure -> job `RETRY_SCHEDULED`, experiment `WAITING_FOR_RETRY`;
  attempts use 30s, 60s, 120s exponential backoff (or a longer provider Retry-After).
- Uploaded Gemini file metadata is persisted on the job and reused for transient/quota retries until near expiration. A
  successful classification deletes the temporary Gemini file and clears persisted file metadata.
- The scheduler is restart-safe because `next_retry_at` and Gemini file metadata are stored in MySQL.
- The model is never silently changed on failure; all EXP-003 documents use the registered model/prompt.
