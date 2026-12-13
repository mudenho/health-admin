# Hybrid OCR Parser v3

## Why this change exists

The original parser treated a page as digital whenever PyMuPDF returned at least 20 native text characters. Some PDFs contain only a sparse native text layer (for example, a heading, page number, or footer) while most visible content is a scanned page image. In that case the parser silently skipped OCR and the text-only classifier received incomplete evidence.

The Inclusa sample adverse-benefit-determination document exposed this failure: page 1 had only 12 native words while a large embedded image occupied about 58.5% of the page.

## v3 page decision rule

OCR runs when either condition is true:

1. native word count is below 40; or
2. embedded image coverage is at least 50% and native word count is below 100.

Pages with no native words are OCR pages. Pages with sparse native words plus OCR content are marked HYBRID. Pages with sufficient native text stay NATIVE_TEXT.

## Hybrid reconstruction

For HYBRID pages:

- OCR reconstructs the main page text.
- Native-only lines that OCR did not recover are appended.
- OCR word boxes are retained for layout analysis.
- Native word boxes are added only when an overlapping OCR word does not already represent them.

This avoids duplicating the same word at nearly identical coordinates.

## Diagnostics persisted per page

`document_page_diagnostics` records:

- extraction_source: NATIVE_TEXT / OCR / HYBRID
- native_word_count
- ocr_word_count
- ocr_confidence
- image_area_ratio

The document content API also returns these values so the document page can show how each page was interpreted.

## Corpus reprocessing

The Research page includes **Reprocess dataset**. It reprocesses all dataset documents sequentially to avoid launching many OCR jobs at once.

After starting reprocessing, wait until all documents return to PARSED and the Classification Readiness table is READY before running the corrected text-only baseline.

## Experimental record

Do not overwrite the interpretation of the first result. Record:

- EXP-001 v1: initial text-only baseline, parser defect discovered after failure analysis.
- EXP-001B: corrected text-only baseline after hybrid OCR reprocessing.

Keep the same Health Admin v1 DEVELOPMENT / VALIDATION / TEST split. TEST remains untouched until method selection.
