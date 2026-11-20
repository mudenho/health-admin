# EXP-003 Provider Circuit Breaker

EXP-003 remains fixed to the configured Gemini model. No fallback model is used because mixing models inside one
validation experiment would confound the research comparison.

## Why this exists

Gemini may return HTTP 503 `UNAVAILABLE` when the selected model is temporarily overloaded. Per-document retries alone
can consume multiple document retry budgets during a model-wide capacity incident. The circuit breaker treats repeated
transient failures as a provider-wide condition.

## Policy

- First consecutive Gemini transient failure: the affected document is scheduled for its normal transient retry and the
  worker may continue to another pending validation document.
- Second consecutive transient failure before any successful classification: open the provider circuit.
- Experiment status becomes `WAITING_FOR_PROVIDER`.
- No additional validation PDFs are sent while the circuit is open.
- Provider cooldowns are 5 minutes, then 10 minutes, then 20 minutes, capped at 20 minutes.
- When the cooldown expires, the durable scheduler returns the experiment to `QUEUED` and processing resumes
  automatically.
- A successful Gemini classification resets the provider failure streak and cooldown count.
- A provider-wide pause does not consume the triggering document's retry budget.
- Uploaded Gemini file metadata remains persisted and is reused while the file is still active.

## Recovery of earlier transient failures

Migration `010_multimodal_provider_circuit_breaker.sql` restores previously terminal multimodal jobs to
`RETRY_SCHEDULED` when their stored error indicates Gemini high demand, temporary unavailability, service
unavailability, timeout, or retry-budget exhaustion caused by the older transient policy. The experiment is placed into
an initial 5-minute provider cooldown rather than requiring a new EXP-003 registration.

## Research integrity

The circuit breaker changes only execution reliability. It does not change the classification prompt, model, dataset,
split, or evaluation metrics. EXP-003 therefore remains a single-model zero-shot experiment using the configured Gemini
model for every validation document.
