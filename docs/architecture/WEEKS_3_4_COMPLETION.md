# Weeks 3-4 Completion Record

## Objective

Establish a reproducible web-based research prototype for ingesting and organizing healthcare administrative documents before beginning model/classification experiments in Week 5.

## Implemented

- Next.js web client
- Go API
- MySQL 8.4 persistence
- MinIO/S3-compatible object storage
- Python/FastAPI document-intelligence service
- PDF validation, size limits, and SHA-256 integrity fingerprinting
- Native PDF text extraction with OCR fallback
- DIGITAL_PDF / SCANNED_PDF / MIXED_PDF source detection
- Processing-run tracking and status transitions
- Document list, PDF viewer, and parsed-content viewer
- Optional session authentication with bcrypt password hashing and configurable enforcement
- Human ground-truth annotation API and UI
- Versioned datasets and DEVELOPMENT / VALIDATION / TEST split assignment
- Dataset document listing
- Experiment registry with pipeline/model/prompt/schema/dataset metadata
- Experiment lifecycle status tracking
- Extraction-result persistence with confidence, page number, and evidence text

## Research Boundary

The prototype does not yet perform document-type classification, semantic case association, or consumer explanation generation. Those are intentionally reserved for Weeks 5 onward so the research can evaluate alternative approaches against a stable ingestion and ground-truth foundation.

## Reproducibility Metadata

Each experiment can record:

- dataset version
- pipeline name/version
- model name/version
- prompt version
- schema version
- configuration JSON

This metadata is intended to support repeatable experiments and final reporting.

## Privacy Boundary

The current application is a research prototype. It displays a warning not to upload real patient health information. Development should use synthetic, public, or appropriately de-identified material unless the study receives the necessary authorization for other data.

## Week 5 Entry Criteria

Before beginning classification experiments, confirm:

1. A development dataset exists.
2. A validation dataset exists or is assigned through explicit splits.
3. A held-out test split is protected from prompt/model tuning.
4. Ground truth has been reviewed for the test documents used in the first experiment.
5. The baseline document-processing pipeline produces stable text/page output.
6. Experiment records are created before each comparative run.
