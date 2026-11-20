from __future__ import annotations

import json
import os
import urllib.request
from dataclasses import dataclass
from typing import Any

from multimodal_classifier import (
    GeminiQuotaError,
    GeminiTransientError,
    _delete_gemini_file,
    _extract_output_text,
    _parse_json_object,
    _pdf_fingerprint,
    _request_json,
    _upload_pdf_to_gemini,
    _wait_for_gemini_file,
    _debug,
)

PROMPT_VERSION_V1 = "health-admin-structured-extraction-v1"
PROMPT_VERSION_V2 = "health-admin-structured-extraction-v2-schema-constrained"


@dataclass(frozen=True)
class MultimodalExtractionSample:
    document_id: str
    filename: str
    document_type: str
    fields: list[str]
    pdf_bytes: bytes
    gemini_file_name: str = ""
    gemini_file_uri: str = ""
    gemini_file_expires_at: str = ""


def _prompt_v1(document_type: str, fields: list[str]) -> str:
    field_lines = "\n".join(f"- {f}" for f in fields)
    return f"""You are extracting structured administrative facts from one U.S. healthcare PDF for a research benchmark.
The document class is already known: {document_type}.

Extract ONLY the requested field names below, using the entire PDF including visual layout, tables, labels, rows, columns, headings, and nearby explanatory text.

Requested fields:
{field_lines}

Rules:
1. Return exactly one result object for every requested field name, with the field_name copied exactly.
2. predicted_state must be PRESENT only when the PDF contains a real populated value for that field; otherwise ABSENT.
3. Template placeholders such as [Date], [Member Name], XX/XX/XXXX, Insert Name, or similar are NOT real populated values; return ABSENT for them.
4. Never invent or infer a value that is not explicitly supported by the PDF.
5. raw_value should preserve the value as shown in the document, without its label when practical.
6. normalized_value rules:
   - dates: ISO YYYY-MM-DD when an unambiguous real date is present;
   - money: decimal without currency symbol or thousands separators, e.g. 1250.00;
   - identifiers/names/free text: use a concise canonical transcription; do not fabricate normalization.
7. page_number is 1-based and must identify the page containing the evidence when PRESENT; otherwise null.
8. evidence_text should be a brief nearby phrase/table context supporting the value, not a long quotation.
9. confidence is 0 to 1 and reflects extraction confidence, not calibrated probability.

Return ONLY valid JSON in this exact top-level shape:
{{"fields":[{{"field_name":"...","predicted_state":"PRESENT|ABSENT","raw_value":"","normalized_value":"","page_number":null,"evidence_text":"","confidence":0.0}}]}}
Do not use markdown fences.
"""


def _prompt_v2(document_type: str, fields: list[str]) -> str:
    field_lines = "\n".join(f"- {f}" for f in fields)
    return f"""You are performing schema-constrained structured extraction from one U.S. healthcare administrative PDF for a frozen research benchmark.
The document class is already known: {document_type}.

Extract ONLY the requested fields below. Use the complete PDF, including visual layout, tables, labels, rows, columns, headings, and nearby text.

Requested fields:
{field_lines}

STRICT RULES:
1. Return exactly one object for every requested field_name and copy each field_name exactly. Do not add fields.
2. predicted_state is PRESENT only when a real populated value is explicitly supported by the PDF. Otherwise return ABSENT.
3. Template placeholders such as [Date], [Member Name], XX/XX/XXXX, Insert Name, blank underscore lines, or instructional placeholder text are not real values; return ABSENT.
4. Do not infer, calculate, paraphrase, summarize, expand, or complete missing information. When more than one candidate could match and the correct binding is not clear, return ABSENT rather than guess.
5. raw_value must be the shortest exact transcription of the value as printed in the PDF, excluding the field label when practical. Preserve spelling, punctuation, capitalization, identifiers, and leading zeros.
6. normalized_value must follow these canonical rules only:
   - date: YYYY-MM-DD only when the full date is explicit and unambiguous;
   - money: decimal digits with exactly two fractional digits, no currency symbol and no thousands separators, e.g. 1250.00;
   - yes/no or boolean-like administrative fields: exactly Yes or No, never true/false/1/0;
   - identifiers: exact trimmed identifier; preserve leading zeros and meaningful punctuation;
   - names, denial reasons, service descriptions/types, appeal/deadline/timeline wording, statuses, and other free text: exact trimmed transcription; do not paraphrase or expand;
   - if no deterministic normalization rule above applies, copy raw_value exactly into normalized_value.
7. For tables, bind a value using both its row and column headers. Do not choose the nearest number if it belongs to another column or row.
8. For repeated labels/values, use section context and page structure. Prefer the value explicitly associated with the requested concept; if association remains ambiguous, return ABSENT.
9. page_number is 1-based and must be the page containing the supporting value when PRESENT; otherwise null.
10. evidence_text must be a brief exact nearby phrase/table context that demonstrates the binding.
11. confidence is 0 to 1 and reflects extraction confidence only.

Return ONLY valid JSON in this exact top-level shape:
{{"fields":[{{"field_name":"...","predicted_state":"PRESENT|ABSENT","raw_value":"","normalized_value":"","page_number":null,"evidence_text":"","confidence":0.0}}]}}
Do not use markdown fences.
"""


def _prompt(document_type: str, fields: list[str], prompt_version: str) -> str:
    if prompt_version == PROMPT_VERSION_V2:
        return _prompt_v2(document_type, fields)
    return _prompt_v1(document_type, fields)


def extract_pdf_with_gemini(
        sample: MultimodalExtractionSample,
        model: str,
        api_key: str,
        timeout_seconds: int,
        prompt_version: str = PROMPT_VERSION_V1,
) -> dict[str, Any]:
    if not api_key:
        raise ValueError("GEMINI_API_KEY is not configured")
    if not sample.pdf_bytes.startswith(b"%PDF-"):
        raise ValueError("multimodal extraction requires a PDF")

    existing = None
    if sample.gemini_file_name and sample.gemini_file_uri:
        existing = {
            "name": sample.gemini_file_name,
            "uri": sample.gemini_file_uri,
            "mime_type": "application/pdf",
            "expires_at": sample.gemini_file_expires_at,
        }
    _debug(
        "extraction_start",
        filename=sample.filename,
        model=model,
        document_type=sample.document_type,
        requested_field_count=len(sample.fields),
        pdf_size_bytes=len(sample.pdf_bytes),
        pdf_sha256_prefix=_pdf_fingerprint(sample.pdf_bytes),
        existing_file_present=bool(existing),
    )
    file_info = dict(existing or {})
    if not (file_info.get("name") and file_info.get("uri")):
        file_info = _upload_pdf_to_gemini(sample.pdf_bytes, sample.filename, api_key, min(timeout_seconds, 120))

    try:
        _wait_for_gemini_file(file_info["name"], api_key, min(timeout_seconds, 120))
        request_payload = {
            "contents": [{
                "role": "user",
                "parts": [
                    {"text": _prompt(sample.document_type, sample.fields, prompt_version)},
                    {"file_data": {"mime_type": file_info.get("mime_type") or "application/pdf",
                                   "file_uri": file_info["uri"]}},
                ],
            }],
            "generationConfig": {"responseMimeType": "application/json", "temperature": 0},
        }
        api_base = os.environ.get("GEMINI_API_URL", "https://generativelanguage.googleapis.com/v1beta").rstrip("/")
        api_url = f"{api_base}/models/{model}:generateContent"
        req = urllib.request.Request(
            api_url,
            data=json.dumps(request_payload).encode("utf-8"),
            headers={"Content-Type": "application/json", "x-goog-api-key": api_key},
            method="POST",
        )
        payload, _ = _request_json(req, timeout_seconds, "Gemini generateContent")
    except (GeminiQuotaError, GeminiTransientError) as exc:
        exc.file_info = dict(file_info)
        raise

    parsed = _parse_json_object(_extract_output_text(payload))
    raw_fields = parsed.get("fields")
    if not isinstance(raw_fields, list):
        raise ValueError("Gemini extraction response must contain a fields array")

    by_name: dict[str, dict[str, Any]] = {}
    requested = set(sample.fields)
    for item in raw_fields:
        if not isinstance(item, dict):
            continue
        name = str(item.get("field_name") or "").strip()
        if name not in requested or name in by_name:
            continue
        state = str(item.get("predicted_state") or "ABSENT").strip().upper()
        raw = str(item.get("raw_value") or "").strip()
        norm = str(item.get("normalized_value") or "").strip()
        if state != "PRESENT" or not raw:
            state, raw, norm = "ABSENT", "", ""
        page = item.get("page_number")
        try:
            page = int(page) if page is not None else None
            if page is not None and page < 1:
                page = None
        except (TypeError, ValueError):
            page = None
        try:
            confidence = max(0.0, min(1.0, float(item.get("confidence", 0.0))))
        except (TypeError, ValueError):
            confidence = 0.0
        by_name[name] = {
            "document_id": sample.document_id,
            "document_type": sample.document_type,
            "field_name": name,
            "predicted_state": state,
            "raw_value": raw,
            "normalized_value": norm,
            "page_number": page,
            "evidence_text": str(item.get("evidence_text") or "").strip(),
            "confidence": confidence,
        }

    predictions = []
    for name in sample.fields:
        predictions.append(by_name.get(name) or {
            "document_id": sample.document_id,
            "document_type": sample.document_type,
            "field_name": name,
            "predicted_state": "ABSENT",
            "raw_value": "",
            "normalized_value": "",
            "page_number": None,
            "evidence_text": "",
            "confidence": 0.0,
        })

    usage = payload.get("usageMetadata") or payload.get("usage_metadata") or {}
    _debug("extraction_result", filename=sample.filename, model=model, field_count=len(predictions), usage=usage)
    _delete_gemini_file(file_info["name"], api_key)
    return {"predictions": predictions, "usage": usage}


def run_multimodal_extraction(samples: list[MultimodalExtractionSample], configuration: dict[str, Any] | None = None) -> \
dict[str, Any]:
    if not samples:
        raise ValueError("evaluation split has no samples")
    cfg = dict(configuration or {})
    model = str(cfg.get("model") or os.environ.get("GEMINI_MODEL") or "gemini-3.5-flash-lite")
    api_key = os.environ.get("GEMINI_API_KEY", "").strip()
    timeout_seconds = int(cfg.get("request_timeout_seconds", 240))
    predictions: list[dict[str, Any]] = []
    usage_total: dict[str, float] = {}
    for sample in samples:
        prompt_version = str(cfg.get("prompt_version") or PROMPT_VERSION_V1)
        result = extract_pdf_with_gemini(sample, model, api_key, timeout_seconds, prompt_version)
        predictions.extend(result["predictions"])
        usage = result.get("usage") or {}
        if isinstance(usage, dict):
            for k, v in usage.items():
                if isinstance(v, (int, float)):
                    usage_total[k] = usage_total.get(k, 0.0) + float(v)
    return {
        "pipeline": {
            "name": "multimodal_structured_extraction",
            "version": "v2" if str(cfg.get("prompt_version") or PROMPT_VERSION_V1) == PROMPT_VERSION_V2 else "v1",
            "provider": "Google Gemini API",
            "model": model,
            "prompt_version": str(cfg.get("prompt_version") or PROMPT_VERSION_V1),
            "mode": "zero-shot multimodal PDF structured extraction",
            "uses_layout": True,
            "uses_images": True,
            "uses_llm": True,
            "configuration": {k: v for k, v in cfg.items() if k != "api_key"},
            "usage": usage_total,
        },
        "predictions": predictions,
    }
