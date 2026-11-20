from __future__ import annotations

import hashlib
import json
import uuid
from pathlib import Path

from generate_final_test_v1_fixtures import SCENARIOS

ROOT = Path(__file__).resolve().parents[2]
OUT = Path(__file__).resolve().parent / "final_test_v1_manifest.json"
FIXTURE_DIR = ROOT / "apps/api/internal/httpapi/reconciliation_final_test_v1_fixtures"

existing = json.loads(OUT.read_text()) if OUT.exists() else {}
existing_doc_ids = {d["document_key"]: d["id"] for d in existing.get("documents", [])}
existing_scenario_ids = {s["scenario_key"]: s["id"] for s in existing.get("scenarios", [])}


def stable_id(existing_map, key):
    return existing_map.get(key) or str(uuid.uuid4())


def fixture_sha256(filename: str) -> str:
    return hashlib.sha256((FIXTURE_DIR / filename).read_bytes()).hexdigest()


EXPECTATIONS = {
    "TST-001": ("TST-001-BILL", "LIKELY_SAME_EPISODE", "CONSISTENT",
                "Zero insurer payment; patient owes the full allowed amount after a contractual reduction."),
    "TST-002": ("TST-002-BILL", "LIKELY_SAME_EPISODE", "CONSISTENT",
                "Multiple provider adjustment line items roll into one total adjustment; finances remain consistent."),
    "TST-003": ("TST-003-BILL", "LIKELY_SAME_EPISODE", "MISMATCH",
                "Same episode, but provider balance due is deliberately overstated."),
    "TST-004": ("TST-004-BILL", "LIKELY_SAME_EPISODE", "MISMATCH",
                "Same episode; provider ledger is internally balanced but insurer payment differs from the EOB."),
    "TST-005": ("TST-005-BILL", "POSSIBLE_MATCH", "CONSISTENT",
                "Same episode with provider-name variation and a three-day service-date offset; finances remain consistent."),
    "TST-006": ("TST-006-BILL", "LIKELY_SAME_EPISODE", "INSUFFICIENT_INFORMATION",
                "Strong episode identity but too few finalized financial fields to reconcile safely."),
    "TST-007": ("TST-007-BILL", "LIKELY_SAME_EPISODE", "CONSISTENT",
                "Provider statement expresses payments and adjustments as positive credit magnitudes rather than negative ledger entries."),
    "TST-008": (None, "UNLIKELY_MATCH", "INSUFFICIENT_INFORMATION",
                "No matching bill exists; nearest distractor shares provider and billed amount but conflicts on patient identity and service date."),
}


def iso_date(mmddyyyy: str) -> str:
    m, d, y = mmddyyyy.split('/')
    return f"{y}-{m}-{d}"


def eob_fields(d):
    return {
        "provider_name": d["provider"], "patient_name": d["patient"], "member_id": d["member"],
        "service_date": iso_date(d["date"]), "claim_number": d.get("claim"), "billed_amount": d["billed"],
        "allowed_amount": d.get("allowed"), "plan_paid": d.get("paid"),
        "patient_responsibility": d.get("responsibility"),
    }


def bill_fields(d):
    return {
        "provider_name": d["provider"], "patient_name": d["patient"], "member_id": d["member"],
        "service_date": iso_date(d["date"]), "claim_number": d.get("claim"), "billed_amount": d["billed"],
        "insurance_payment": d.get("payment"), "adjustments": d.get("adjustments"), "balance_due": d.get("balance"),
    }


benchmark_id = "8c7df50a-fd8d-4c19-b8a9-75bb6ef0bb5a"
docs = [];
scenarios = []
for key, meta in SCENARIOS.items():
    eob_key = f"{key}-EOB";
    bill_key = f"{key}-DISTRACTOR" if meta.get("distractor") else f"{key}-BILL"
    eob_filename = f"{key.lower()}-eob.pdf"
    docs.append({"id": stable_id(existing_doc_ids, eob_key), "document_key": eob_key, "episode_key": key, "role": "EOB",
                 "filename": eob_filename, "fixture_path": f"reconciliation_final_test_v1_fixtures/{eob_filename}",
                 "fixture_sha256": fixture_sha256(eob_filename), "expected_document_type": "EOB",
                 "expected_fields": eob_fields(meta["eob"])})
    suffix = "distractor-bill" if meta.get("distractor") else "bill"
    bill_filename = f"{key.lower()}-{suffix}.pdf"
    docs.append({"id": stable_id(existing_doc_ids, bill_key), "document_key": bill_key,
                 "episode_key": None if meta.get("distractor") else key, "role": "MEDICAL_BILL",
                 "filename": bill_filename, "fixture_path": f"reconciliation_final_test_v1_fixtures/{bill_filename}",
                 "fixture_sha256": fixture_sha256(bill_filename), "expected_document_type": "MEDICAL_BILL",
                 "expected_fields": bill_fields(meta["bill"])})
    exp_bill, pair, outcome, notes = EXPECTATIONS[key]
    scenarios.append({"id": stable_id(existing_scenario_ids, key), "scenario_key": key, "eob_document_key": eob_key,
                      "expected_bill_document_key": exp_bill, "expected_pair_status": pair,
                      "expected_overall_status": outcome, "notes": notes})

manifest = {
    "benchmark_id": benchmark_id,
    "name": "health-admin-reconciliation-final-test",
    "version": "test-v1",
    "evaluation_role": "FINAL_TEST",
    "run_limit": 1,
    "method_freeze_key": "reconciliation-v4-selected-2026-11-19",
    "model_name": "gemini-3.5-flash-lite",
    "classification_prompt_version": "health-admin-doc-classification-v1",
    "extraction_prompt_version": "health-admin-structured-extraction-v2-schema-constrained",
    "schema_version": "health-admin-reconciliation-schema-v1",
    "pairing_version": "episode_pairing_v2_canonical",
    "reconciliation_version": "eob_bill_reconciliation_v4_signed_reductions",
    "documents": docs,
    "scenarios": scenarios,
    "protocol": "Expectations are frozen before execution. One full-pipeline attempt only. No output reuse. No post-TEST rule/prompt/schema tuning under v4.",
}
OUT.write_text(json.dumps(manifest, indent=2) + "\n")
print(OUT)
