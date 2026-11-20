from __future__ import annotations

import hashlib
import json
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
MANIFEST = HERE / "final_test_v1_manifest.json"
FIXTURE_DIR = ROOT / "apps/api/internal/httpapi/reconciliation_final_test_v1_fixtures"


def main() -> int:
    manifest = json.loads(MANIFEST.read_text())
    errors: list[str] = []

    if manifest.get("evaluation_role") != "FINAL_TEST":
        errors.append("evaluation_role must be FINAL_TEST")
    if manifest.get("run_limit") != 1:
        errors.append("run_limit must be 1")
    documents = manifest.get("documents", [])
    scenarios = manifest.get("scenarios", [])
    if len(documents) != 16:
        errors.append(f"expected 16 frozen PDFs, found {len(documents)}")
    if len(scenarios) != 8:
        errors.append(f"expected 8 frozen scenarios, found {len(scenarios)}")

    seen_keys: set[str] = set()
    for doc in documents:
        key = doc.get("document_key", "")
        if not key or key in seen_keys:
            errors.append(f"duplicate or empty document key: {key!r}")
        seen_keys.add(key)
        path = FIXTURE_DIR / doc.get("filename", "")
        if not path.is_file():
            errors.append(f"missing fixture for {key}: {path}")
            continue
        actual = hashlib.sha256(path.read_bytes()).hexdigest()
        expected = doc.get("fixture_sha256", "")
        if actual != expected:
            errors.append(f"SHA-256 mismatch for {key}")

    if errors:
        print("FINAL TEST freeze validation FAILED")
        for error in errors:
            print(f"- {error}")
        return 1

    print("FINAL TEST freeze validation OK")
    print(f"- benchmark: {manifest['name']} · {manifest['version']}")
    print(f"- method freeze: {manifest['method_freeze_key']}")
    print(f"- frozen PDFs: {len(documents)}")
    print(f"- frozen scenarios: {len(scenarios)}")
    print(f"- expected model calls: {len(documents) * 2}")
    print("- fixture SHA-256 fingerprints: all verified")
    print("- run limit: 1")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
