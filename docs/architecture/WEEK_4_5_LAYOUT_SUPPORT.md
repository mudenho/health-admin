# Week 4.5 - Layout-Aware Extraction and Storage

## Purpose

The original parser retained page text, which is sufficient for a text-only baseline but discards spatial relationships.
Healthcare EOBs, bills, and denial documents frequently use tables, columns, labels, totals, and repeated monetary
values. The upgraded pipeline preserves word position so later experiments can determine whether layout improves
classification and extraction.

## Representation

Each page keeps its existing plain-text representation and now also produces word-level elements with:

- text
- PDF-space bounding box
- normalized bounding box (0-1)
- extraction source
- confidence for OCR words
- block, line, and word identifiers

The database table is `document_elements`.

## Digital PDFs

PyMuPDF `get_text("words", sort=True)` provides word text, bounding boxes, and structural identifiers. Native words are
stored with confidence `1.0` and extraction source `NATIVE_TEXT`.

## Scanned PDFs

Pages without sufficient native text are rasterized at 2x resolution and processed with Tesseract `image_to_data`. OCR
pixel coordinates are scaled back into the PDF coordinate system and also normalized. OCR confidence is converted from
0-100 to 0-1.

## Reprocessing

Previously uploaded documents do not need to be deleted. `POST /api/v1/documents/{id}/reprocess` launches the current
parser. The processing transaction replaces both page text and layout elements so the stored representation always
corresponds to the latest completed processing run.

## Research use

This enables three distinct input conditions in later experiments:

1. Text only - page text.
2. Layout aware - word text plus position and structural metadata.
3. Multimodal - rendered page image/PDF, with the stored text/layout available for hybrid methods.

The current change does not yet implement classification or field extraction. It completes the research representation
required before those experiments begin.
