from __future__ import annotations

import json
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
manifest = json.loads((HERE / 'final_test_v1_manifest.json').read_text())


def q(v):
    if v is None: return 'NULL'
    return "'" + str(v).replace("\\", "\\\\").replace("'", "''") + "'"


def j(v): return q(json.dumps(v, separators=(',', ':'), ensure_ascii=True))


lines = []
lines += [
    "-- Freeze selected reconciliation v4 and register a sealed one-attempt held-out final TEST.",
    "-- This migration intentionally does NOT execute the TEST. Expectations are fixed before first run.",
    "",
    "ALTER TABLE reconciliation_e2e_benchmarks",
    "    ADD COLUMN evaluation_role ENUM('DEVELOPMENT','FINAL_TEST') NOT NULL DEFAULT 'DEVELOPMENT' AFTER status,",
    "    ADD COLUMN run_limit INT UNSIGNED NULL AFTER evaluation_role,",
    "    ADD COLUMN method_freeze_key VARCHAR(96) NULL AFTER run_limit,",
    "    ADD COLUMN expectations_frozen_at DATETIME(6) NULL AFTER method_freeze_key;",
    "",
    "ALTER TABLE reconciliation_e2e_run_provenance",
    "    MODIFY COLUMN evaluation_mode ENUM('FULL_PIPELINE','REUSED_UPSTREAM_OUTPUTS','FINAL_TEST_FULL_PIPELINE') NOT NULL DEFAULT 'FULL_PIPELINE';",
    "",
    "ALTER TABLE reconciliation_e2e_documents",
    "    ADD COLUMN fixture_sha256 CHAR(64) NULL AFTER fixture_path;",
    "",
    "CREATE TABLE IF NOT EXISTS reconciliation_method_freezes (",
    "    id CHAR(36) PRIMARY KEY,",
    "    freeze_key VARCHAR(96) NOT NULL UNIQUE,",
    "    status ENUM('SELECTED_FROZEN') NOT NULL DEFAULT 'SELECTED_FROZEN',",
    "    schema_version VARCHAR(96) NOT NULL,",
    "    pairing_version VARCHAR(96) NOT NULL,",
    "    reconciliation_version VARCHAR(96) NOT NULL,",
    "    model_name VARCHAR(128) NOT NULL,",
    "    classification_prompt_version VARCHAR(128) NOT NULL,",
    "    extraction_prompt_version VARCHAR(128) NOT NULL,",
    "    canonical_benchmark_id CHAR(36) NOT NULL,",
    "    canonical_run_id CHAR(36) NULL,",
    "    development_e2e_benchmark_id CHAR(36) NOT NULL,",
    "    development_e2e_run_id CHAR(36) NULL,",
    "    notes TEXT NOT NULL,",
    "    frozen_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),",
    "    CONSTRAINT fk_reconciliation_freeze_canonical_benchmark FOREIGN KEY (canonical_benchmark_id) REFERENCES reconciliation_benchmarks(id),",
    "    CONSTRAINT fk_reconciliation_freeze_canonical_run FOREIGN KEY (canonical_run_id) REFERENCES reconciliation_benchmark_runs(id),",
    "    CONSTRAINT fk_reconciliation_freeze_e2e_benchmark FOREIGN KEY (development_e2e_benchmark_id) REFERENCES reconciliation_e2e_benchmarks(id),",
    "    CONSTRAINT fk_reconciliation_freeze_e2e_run FOREIGN KEY (development_e2e_run_id) REFERENCES reconciliation_e2e_runs(id)",
    ");",
    "",
    "CREATE TABLE IF NOT EXISTS reconciliation_e2e_final_test_locks (",
    "    benchmark_id CHAR(36) PRIMARY KEY,",
    "    run_id CHAR(36) NULL UNIQUE,",
    "    locked_at DATETIME(6) NULL,",
    "    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),",
    "    CONSTRAINT fk_reconciliation_final_test_lock_benchmark FOREIGN KEY (benchmark_id) REFERENCES reconciliation_e2e_benchmarks(id),",
    "    CONSTRAINT fk_reconciliation_final_test_lock_run FOREIGN KEY (run_id) REFERENCES reconciliation_e2e_runs(id)",
    ");",
    "",
    "INSERT IGNORE INTO reconciliation_method_freezes",
    "(id,freeze_key,status,schema_version,pairing_version,reconciliation_version,model_name,classification_prompt_version,extraction_prompt_version,canonical_benchmark_id,canonical_run_id,development_e2e_benchmark_id,development_e2e_run_id,notes)",
    "VALUES",
    "('75b9139e-9285-4d49-9788-8a0f407d6e44','reconciliation-v4-selected-2026-11-19','SELECTED_FROZEN',",
    " 'health-admin-reconciliation-schema-v1','episode_pairing_v2_canonical','eob_bill_reconciliation_v4_signed_reductions',",
    " 'gemini-3.5-flash-lite','health-admin-doc-classification-v1','health-admin-structured-extraction-v2-schema-constrained',",
    " '61b1b2f1-d2b5-4bb1-a275-b7dd39ce1d07',",
    " (SELECT id FROM reconciliation_benchmark_runs WHERE benchmark_id='61b1b2f1-d2b5-4bb1-a275-b7dd39ce1d07' ORDER BY created_at DESC LIMIT 1),",
    " '0a8db0b4-1668-4a0e-84ae-3d41d420c26b',",
    " (SELECT id FROM reconciliation_e2e_runs WHERE benchmark_id='0a8db0b4-1668-4a0e-84ae-3d41d420c26b' AND status='COMPLETED' ORDER BY completed_at DESC,created_at DESC LIMIT 1),",
    " 'Selected after canonical v3 and paired-PDF E2E v4 both reached 100% on the frozen development benchmarks. Any later rule/schema/prompt change requires a new method version and does not alter this freeze.');",
    "",
    "UPDATE reconciliation_e2e_benchmarks",
    "SET evaluation_role='DEVELOPMENT', method_freeze_key='reconciliation-v4-selected-2026-11-19', expectations_frozen_at=COALESCE(expectations_frozen_at,UTC_TIMESTAMP(6))",
    "WHERE id='0a8db0b4-1668-4a0e-84ae-3d41d420c26b';",
    "",
    "INSERT IGNORE INTO reconciliation_e2e_benchmarks",
    "(id,name,version,description,status,evaluation_role,run_limit,method_freeze_key,expectations_frozen_at,model_name,classification_prompt_version,extraction_prompt_version,schema_version,pairing_version,reconciliation_version)",
    "VALUES",
    f"({q(manifest['benchmark_id'])},{q(manifest['name'])},{q(manifest['version'])},",
    q("Held-out final reconciliation TEST over sixteen new synthetic PDFs and eight unseen scenarios. The selected v4 method is frozen before execution. TEST fixtures/expectations remain sealed in the UI until completion; output reuse is prohibited; only one full-pipeline run record may ever be created.") + ",",
    " 'FROZEN','FINAL_TEST',1,'reconciliation-v4-selected-2026-11-19',UTC_TIMESTAMP(6),",
    f" {q(manifest['model_name'])},{q(manifest['classification_prompt_version'])},{q(manifest['extraction_prompt_version'])},{q(manifest['schema_version'])},{q(manifest['pairing_version'])},{q(manifest['reconciliation_version'])});",
    "",
    f"INSERT IGNORE INTO reconciliation_e2e_final_test_locks (benchmark_id) VALUES ({q(manifest['benchmark_id'])});",
    "",
]

lines.append(
    "INSERT IGNORE INTO reconciliation_e2e_documents\n(id,benchmark_id,document_key,episode_key,role,filename,fixture_path,fixture_sha256,expected_document_type,expected_fields_json)\nVALUES")
vals = []
for d in manifest['documents']:
    vals.append("(" + ",".join(
        [q(d['id']), q(manifest['benchmark_id']), q(d['document_key']), q(d['episode_key']), q(d['role']),
         q(d['filename']), q(d['fixture_path']), q(d['fixture_sha256']), q(d['expected_document_type']),
         j(d['expected_fields'])]) + ")")
lines.append(",\n".join(vals) + ";")
lines.append("")
lines.append(
    "INSERT IGNORE INTO reconciliation_e2e_scenarios\n(id,benchmark_id,scenario_key,eob_document_key,expected_bill_document_key,expected_pair_status,expected_overall_status,notes)\nVALUES")
vals = []
for s in manifest['scenarios']:
    vals.append("(" + ",".join([q(s['id']), q(manifest['benchmark_id']), q(s['scenario_key']), q(s['eob_document_key']),
                                q(s['expected_bill_document_key']), q(s['expected_pair_status']),
                                q(s['expected_overall_status']), q(s['notes'])]) + ")")
lines.append(",\n".join(vals) + ";")
lines.append("")

out = ROOT / 'apps/api/internal/db/migrations/023_reconciliation_v4_freeze_final_test_v1.sql'
out.write_text("\n".join(lines) + "\n")
legacy = ROOT / 'apps/api/migrations/023_reconciliation_v4_freeze_final_test_v1.sql'
legacy.write_text(out.read_text())
print(out)
