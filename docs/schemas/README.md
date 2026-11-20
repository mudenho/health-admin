# Research schemas

`apps/api/migrations/001_init.sql` is currently the canonical database schema.

Core entities:

- documents
- document_pages
- processing_runs
- document_ground_truth
- ground_truth_fields
- datasets / dataset_documents
- experiments
- extraction_results

Classification and extraction outputs will be implemented in Weeks 5-6 without modifying human ground truth.
