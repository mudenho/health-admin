# Health Admin Independent Study

Research prototype for automated understanding and organization of U.S. healthcare administrative documents.

> Research prototype only. Do not upload real patient health information (PHI).

## Current architecture

- Next.js web client
- Go API
- Existing local MySQL server on the host machine
- RustFS S3-compatible object storage
- Python document-intelligence service
- Native PDF text extraction + OCR fallback
- Word-level layout extraction and normalized bounding boxes
- Human ground-truth annotation
- Dataset registry with DEVELOPMENT / VALIDATION / TEST splits
- Reproducible experiment registry
- Week 5 TF-IDF + Logistic Regression text-classification baseline

## Port allocation

All application services use host ports in the 7000-7100 range. Your existing local MySQL remains on 3306.

| Service | URL / Port |
|---|---|
| Web | http://localhost:7000 |
| Go API | http://localhost:7001 |
| Intelligence API | http://localhost:7002 |
| RustFS S3 endpoint | http://localhost:7003 |
| RustFS console | http://localhost:7004 |
| Local MySQL | localhost:3306 |

## 1. Prepare local MySQL

The Docker stack intentionally does **not** start another MySQL container. The Go API connects from Docker to the MySQL server already running on your host at port 3306.

Create the research database and a user that Docker can connect with:

```sql
CREATE DATABASE IF NOT EXISTS health_admin
  CHARACTER SET utf8mb4
  COLLATE utf8mb4_unicode_ci;

CREATE USER IF NOT EXISTS 'healthadmin'@'%'
  IDENTIFIED BY 'healthadmin_dev';

GRANT ALL PRIVILEGES ON health_admin.*
  TO 'healthadmin'@'%';

FLUSH PRIVILEGES;
```

If you prefer different credentials, update `.env` before startup. The API runs all schema migrations automatically once it connects. It also waits for RustFS and creates the object-storage bucket automatically.

## 2. Environment

```bash
cp .env.example .env
```

Default development values:

```text
MYSQL_DATABASE=health_admin
MYSQL_USER=healthadmin
MYSQL_PASSWORD=healthadmin_dev
MYSQL_PORT=3306

S3_ACCESS_KEY=healthadmin
S3_SECRET_KEY=healthadmin-local-secret
S3_BUCKET=health-admin-documents

REQUIRE_AUTH=false
CORS_ALLOWED_ORIGINS=http://localhost:7000,http://127.0.0.1:7000
```

## 3. Start

```bash
docker compose up --build
```

The API reaches host MySQL through `host.docker.internal:3306`. An `extra_hosts` mapping is included for environments that require the Docker host-gateway alias.

## 4. Smoke checks

```bash
curl http://localhost:7001/health
curl http://localhost:7002/health
```

Expected response:

```json
{"status":"ok"}
```

Then open:

- Documents: http://localhost:7000
- Research: http://localhost:7000/research

## Why the previous browser error occurred

The earlier web build called `http://localhost:8080/api/v1`. Port 8080 was already occupied, so the browser reached a different service, received `404`, and then reported a CORS error because that service did not send Health Admin's CORS headers.

This revision fixes both causes:

1. the Health Admin API now listens on **7001**;
2. the Next.js public API URL is passed at **build time**, so the browser bundle uses `http://localhost:7001/api/v1`;
3. the Go API permits the Health Admin web origins on port **7000**.

## Layout-aware representation

The ingestion pipeline preserves word-level spatial information in addition to plain text.

For each word it stores:

- page number and reading order
- PDF coordinates (`x1`, `y1`, `x2`, `y2`)
- normalized 0-1 coordinates
- extraction source (`NATIVE_TEXT` or `OCR`)
- OCR confidence when applicable
- block / line / word identifiers when available

Digital PDFs use PyMuPDF word geometry. Image-only pages use Tesseract `image_to_data`; pixel boxes are mapped back to the PDF coordinate system.

Research endpoints:

```text
GET  /api/v1/documents/{id}/layout?page=1
POST /api/v1/documents/{id}/reprocess
```

## Week 5 baseline

The research UI supports the first text-only baseline:

- class labels: `EOB`, `MEDICAL_BILL`, `CLAIM_DENIAL`, `OTHER`
- train split: `DEVELOPMENT`
- default evaluation split: `VALIDATION`
- classifier: TF-IDF + Logistic Regression
- stored metrics: accuracy, macro precision/recall/F1, per-class metrics, confusion matrix, confidence, and per-document predictions

The `TEST` split should remain untouched until the candidate method has been selected.

## Hybrid OCR parser (v3)

The document processor now detects sparse native-text layers over page-sized images and runs OCR on those pages instead of assuming that any native text means the page is fully digital. Page-level extraction diagnostics are persisted, and the Research screen can reprocess an entire dataset sequentially before rerunning experiments. See `docs/research/HYBRID_OCR_PARSER_V3.md`.


## EXP-003 multimodal classification

EXP-003 uses the Google Gemini API to classify the original validation PDFs directly (zero-shot). Add a Gemini API key to your local `.env` before starting the stack:

```env
GEMINI_API_KEY=your_key_here
GEMINI_MODEL=gemini-3.8-flash
```

The key is passed only to the `intelligence` container. Do not commit it. Use only the public, synthetic, or de-identified research corpus; do not send real patient PHI to an external model API.

After startup, use **EXP-003 multimodal preset** on the Research page, register the experiment, and run VALIDATION. TEST remains untouched until model selection.

## EXP-003 background execution
Multimodal validation is asynchronous and persisted in MySQL. The Research UI shows per-experiment progress and supports retrying failed documents without resending completed predictions. See `docs/research/EXP_003_ASYNC_EXECUTION.md`.

## Gemini debug logging
To troubleshoot EXP-003 upstream failures, set `GEMINI_DEBUG_LOG=true` on the intelligence service. Debug logs include request phase, endpoint, model, filename, PDF byte count/SHA-256 prefix, Files API metadata, sanitized generateContent payload, HTTP status, and response/error body. The Gemini API key and raw PDF/base64 bytes are never logged. Disable after troubleshooting.

### EXP-003 quota-aware execution
Multimodal experiments persist Gemini quota exhaustion as `WAITING_FOR_QUOTA` / `RATE_LIMITED` and automatically resume at the upstream `RetryInfo.retryDelay` time. Migration 008 adds the required states and `next_retry_at` field.

## EXP-003 transient backoff update

Multimodal validation now distinguishes provider quota exhaustion from temporary provider overload. Gemini 429 responses enter a quota wait without consuming the transient retry budget. Gemini 503/network timeout responses enter persisted exponential backoff (30s, 60s, 120s) and automatically resume. Gemini Files API metadata is stored per job and reused across retries until expiration, avoiding repeated PDF uploads.

## Migration runner fix

The API now records applied migrations in `schema_migrations`. Existing databases created before migration tracking are bootstrapped by inspecting the current schema, preventing migrations 008/009 from re-adding existing columns on every restart.

## EXP-003 retry scheduler recovery fix

EXP-003 now uses two resume mechanisms for `WAITING_FOR_RETRY` and `WAITING_FOR_QUOTA`:

1. the existing per-job in-memory timer for prompt wake-up; and
2. a durable 15-second database sweeper that resumes any overdue job whose `next_retry_at` has passed.

All due-time SQL comparisons use `UTC_TIMESTAMP(6)` to avoid MySQL session timezone ambiguity. This prevents a persisted `RETRY_SCHEDULED` or `RATE_LIMITED` job from remaining stuck indefinitely if an in-memory timer is lost or an API restart occurs.

### EXP-003 provider circuit breaker
Repeated Gemini 503/temporary-unavailability responses now open a model-wide circuit breaker. EXP-003 pauses as `WAITING_FOR_PROVIDER`, resumes automatically after a 5/10/20-minute cooldown, reuses active Gemini Files API uploads, and preserves the fixed model for research validity. See `docs/research/EXP_003_PROVIDER_CIRCUIT_BREAKER.md`.


## EXP-003B model alternative
The Research page now includes an EXP-003B preset using `gemini-3.5-flash-lite`. Multimodal experiment registration persists the selected provider model ID in `configuration_json`; changing the display label alone no longer silently leaves the provider model at Gemini 3.8 Flash.

## Final held-out TEST evaluation
The Research UI supports a one-time locked TEST evaluation for the selected multimodal experiment. Validation metrics remain immutable; TEST predictions/metrics are persisted separately. See `docs/research/FINAL_TEST_PROTOCOL.md`.

## Extraction readiness / benchmark audit

The Research page now derives an extraction benchmark audit from the existing reviewed/approved field annotations. `GET /api/v1/datasets/:id/extraction-readiness` reports class/split coverage, field inventory, explicit-absence semantics, candidate CORE/EXTENDED/RARE tiers, normalization/page-evidence warnings, and canonical field-name conflicts. See `docs/research/EXTRACTION_BENCHMARK_AUDIT.md`.

## Frozen extraction benchmark

The Research page can freeze the audited field-level corpus as `health-admin-extraction-v1`. The immutable snapshot distinguishes PRESENT, ABSENT, and manually verified TEMPLATE_PLACEHOLDER rows and is intended as the fixed evaluation source for EXP-004 and later extraction experiments. See `docs/research/EXTRACTION_BENCHMARK_FREEZE.md`.

## EXP-004 text-only structured extraction baseline
After `health-admin-extraction-v1` is frozen, register EXP-004 from Research. The baseline uses parsed text only (no layout/images/LLM), evaluates frozen CORE fields on VALIDATION, and preserves TEST for final method selection.

## EXP-005 Layout-Aware Structured Extraction
- Adds a deterministic spatial extraction baseline using frozen CORE fields from health-admin-extraction-v1.
- Validation-only; TEST remains locked.
- See docs/research/EXP_005_LAYOUT_EXTRACTION_BASELINE.md.

### EXP-006 multimodal structured extraction
The Research page can register and run `EXP-006 Multimodal Structured Extraction` against frozen `health-admin-extraction-v1`. It uses Gemini 3.5 Flash-Lite on original PDFs, runs asynchronously with persisted per-document jobs, and evaluates only VALIDATION until a final extraction method is selected.

## Episode candidate ranking
The reconciliation workspace now ranks medical bills for a selected EOB before financial reconciliation. Ranking uses provider, service-date, patient/member identity, and billed-amount evidence and reports both an episode score and evidence coverage. See `docs/architecture/EOB_BILL_EPISODE_PAIRING_V1.md`.

## Reconciliation research phase

The reconciliation layer now uses `health-admin-reconciliation-schema-v1` to canonicalize heterogeneous EOB/bill field names before episode pairing. A frozen synthetic benchmark, `health-admin-reconciliation-v1`, is available at `/reconciliation/benchmark` to evaluate pairing and administrative-consistency rules independently of extraction error. See `docs/architecture/CANONICAL_RECONCILIATION_SCHEMA_AND_BENCHMARK_V1.md`.

## Reconciliation research benchmarks

- `/reconciliation/benchmark` - frozen v1 canonical-logic benchmark using controlled structured fields.
- `/reconciliation/end-to-end` - frozen v2 paired-PDF benchmark covering ingestion, Gemini classification, EXP-006B extraction, canonical mapping, episode ranking, and reconciliation.


## CSE 6950 explanation and integration closure

The Independent Study prototype now includes a separate plain-language explanation research phase and an integrated demonstration route:

- `/research/explanations` - frozen explanation benchmark; deterministic vs grounded-Gemini VALIDATION comparison; human review; method selection; sealed one-run TEST.
- `/prototype` - patient-oriented research demonstration of PDF -> classify -> extract -> associate -> reconcile -> explain using completed synthetic benchmark evidence.

See `docs/research/PLAIN_LANGUAGE_EXPLANATION_PROTOCOL.md` and `docs/architecture/INTEGRATED_RESEARCH_PROTOTYPE.md`.

## Explanation final TEST attestation

Migration `026_explanation_final_test_attestation.sql` closes the explanation study after the single TEST run has completed and every TEST output has a saved human review. It creates a SHA-256 research attestation over the frozen method, automated metrics, exact per-case outputs, and human review values. The attested TEST run, reviews, and selected method are then frozen by the research API/state machine. The SHA-256 attestation is recomputed on read to make out-of-band database changes detectable. The explanation research UI displays the fingerprint, integrity status, and final human scores read-only. See `docs/research/EXPLANATION_FINAL_TEST_CLOSURE.md`.

### Integrated prototype: compare explanation methods

Open `/prototype`, choose a completed synthetic benchmark case, and go to section 6.
- **Deterministic** loads automatically using `GET .../plain-language-explanation` (no Gemini call).
- **Grounded Gemini** uses `POST .../plain-language-explanation` only after clicking **Generate Gemini explanation**. It uses the existing intelligence service, model `gemini-3.5-flash-lite`, and the selected `health-admin-grounded-explanation-v1` prompt. It receives the stored case facts, not the PDFs or expected labels.
- Both modes use the same completed reconciliation evidence and return `evaluation_mode: DEMO_ONLY`. The page retains successful results by run, case and method until reload; switching methods does not spend additional model calls. Failed requests can be retried explicitly. The stored case verdict remains fixed.
- Demo safeguards enforce required evidence references, recognized numeric tokens and approved next-action IDs. The action text and caveat are controlled by the backend. The original automated evaluation metrics are displayed as diagnostics, not proof of semantic factual correctness. No research benchmark, selected method, or final-test attestation is changed or rerun.

Update the existing deployment (keep `.env`, MySQL data and storage volumes):

```bash
docker compose up -d --build api web
```

The existing intelligence container must be running with a valid `GEMINI_API_KEY`. No migration or new Python dependency is required. For the full backend tests, run `go test ./internal/httpapi` inside `apps/api` with dependencies available.
