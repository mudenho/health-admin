# Health Admin Independent Study

Research prototype for automated understanding and organization of U.S. healthcare administrative documents.

## Weeks 3-4 scope

- Next.js web client
- Go API
- MySQL persistence
- MinIO/S3-compatible object storage
- Python document-intelligence service
- PDF upload and validation
- SHA-256 integrity fingerprinting
- Native PDF text extraction
- Document processing status
- Authentication endpoints with configurable enforcement
- Human ground-truth annotation UI
- Dataset registry and development/validation/test split assignment
- Experiment registry with versioned pipeline/model/prompt/schema metadata
- Processing-run and extraction-result query APIs

> Research prototype only. Do not upload real patient health information (PHI).

## Local startup

```bash
cp .env.example .env
docker compose up --build
```

Services:
- Web: http://localhost:3000
- API: http://localhost:8080
- Intelligence: http://localhost:7000
- MinIO Console: http://localhost:9001
- MySQL: localhost:3306


## Research UI
- Documents: http://localhost:3000
- Research: http://localhost:3000/research

## Authentication
Authentication endpoints are available at `/api/v1/auth/register` and `/api/v1/auth/login`. Set `REQUIRE_AUTH=true` only after wiring the frontend session flow; the default is `false` to keep the research annotation workflow frictionless during Weeks 3-4.

## Layout-aware document representation (Week 4.5)

The ingestion pipeline now preserves word-level spatial information in addition to plain text.

For each word the system stores:

- page number and reading order
- native PDF coordinates (`x1`, `y1`, `x2`, `y2`)
- normalized 0-1 coordinates for model-independent comparisons
- extraction source (`NATIVE_TEXT` or `OCR`)
- OCR confidence when applicable
- block / line / word identifiers when available

Digital PDFs use PyMuPDF word geometry. Image-only pages use Tesseract `image_to_data`; pixel boxes are mapped back to the original PDF coordinate system.

Existing documents can be upgraded from the document detail page using **Reprocess layout**. New processing runs are recorded as `layout_pdf_parser` version `v2`.

Research endpoint:

```text
GET /api/v1/documents/{id}/layout?page=1
POST /api/v1/documents/{id}/reprocess
```

This representation supports the upcoming comparison of text-only, layout-aware, and multimodal document-understanding approaches.
