# Weeks 3-4 Prototype Architecture

## Objective

Provide a reproducible research foundation for ingesting healthcare administrative PDFs before classification/extraction
experiments begin.

## Components

- `apps/web`: Next.js research UI.
- `apps/api`: Go/Gin application API and research persistence layer.
- `apps/intelligence`: Python/FastAPI document parser and OCR fallback.
- MySQL 8.4: metadata, parsed pages, ground truth, datasets, experiments, results.
- MinIO: S3-compatible storage for original PDFs.

## Current ingestion flow

1. Browser uploads a PDF to `POST /api/v1/documents`.
2. Go validates PDF signature/MIME, upload limit, computes SHA-256, and stores the original object in MinIO.
3. Metadata is persisted in MySQL with status `UPLOADED`.
4. A background processing run changes the document to `PARSING`.
5. The Go API streams the stored PDF to the Python intelligence service.
6. The intelligence service extracts native text where available; image-only pages are rendered and passed to Tesseract
   OCR.
7. The service returns page text, dimensions, page count, and source type (`DIGITAL_PDF`, `SCANNED_PDF`, or
   `MIXED_PDF`).
8. Go persists pages and marks the document `PARSED` or `FAILED`.
9. The web application displays the original PDF beside parsed text.

## Research-versioning foundations

The initial schema already separates:

- original document metadata;
- processing runs and pipeline versions;
- human ground truth;
- dataset versions and development/validation/test splits;
- experiments, models, prompts and schema versions;
- extracted fields and evidence text.

This separation prevents model outputs from being confused with human ground truth and allows future experiments to be
reproduced.

## Privacy boundary

This is a research prototype. Do not upload real PHI. Use synthetic, public sample, or appropriately de-identified
documents only.
