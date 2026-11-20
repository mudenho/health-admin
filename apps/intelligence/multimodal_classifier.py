from __future__ import annotations

import hashlib
import json
import logging
import os
import re
import socket
import time
import urllib.error
import urllib.request
from dataclasses import dataclass
from sklearn.metrics import accuracy_score, classification_report, confusion_matrix, precision_recall_fscore_support
from typing import Any

LABELS = ["CLAIM_DENIAL", "EOB", "MEDICAL_BILL", "OTHER"]

PROMPT_VERSION = "health-admin-doc-classification-v1"

logger = logging.getLogger("health_admin.gemini")


class GeminiQuotaError(RuntimeError):
    def __init__(self, message: str, retry_after_seconds: int | None = None, status_code: int = 429,
                 file_info: dict[str, str] | None = None):
        super().__init__(message)
        self.retry_after_seconds = retry_after_seconds
        self.status_code = status_code
        self.file_info = file_info or {}


class GeminiTransientError(RuntimeError):
    def __init__(self, message: str, retry_after_seconds: int | None = None, status_code: int = 503,
                 file_info: dict[str, str] | None = None):
        super().__init__(message)
        self.retry_after_seconds = retry_after_seconds
        self.status_code = status_code
        self.file_info = file_info or {}


def _quota_retry_seconds(body: str) -> int | None:
    try:
        payload = json.loads(body)
    except Exception:
        return None
    details = ((payload.get("error") or {}).get("details") or []) if isinstance(payload, dict) else []
    for detail in details:
        if not isinstance(detail, dict):
            continue
        retry = detail.get("retryDelay")
        if isinstance(retry, str) and retry.endswith("s"):
            try:
                return max(1, int(float(retry[:-1])))
            except ValueError:
                pass
    return None


def _debug_enabled() -> bool:
    return os.environ.get("GEMINI_DEBUG_LOG", "false").strip().lower() in {"1", "true", "yes", "on"}


def _safe_json(value: Any, limit: int = 12000) -> str:
    try:
        rendered = json.dumps(value, ensure_ascii=False, separators=(",", ":"))
    except Exception:
        rendered = repr(value)
    if len(rendered) > limit:
        return rendered[:limit] + f"...<truncated {len(rendered) - limit} chars>"
    return rendered


def _debug(event: str, **fields: Any) -> None:
    if not _debug_enabled():
        return
    # Never include API keys or raw PDF/base64 data in fields passed here.
    logger.warning("gemini_debug event=%s data=%s", event, _safe_json(fields))


def _pdf_fingerprint(pdf_bytes: bytes) -> str:
    return hashlib.sha256(pdf_bytes).hexdigest()[:16]


CLASSIFICATION_PROMPT = """You are classifying one U.S. healthcare administrative PDF for a research study.
Use the entire document, including visual layout, headings, tables, and text.
Choose exactly one class based on the document's PRIMARY communicative purpose:

EOB
- Issued by an insurer/health plan to explain how a claim was processed.
- Commonly shows billed/allowed amounts, plan payment, adjustments, and patient responsibility.
- An EOB is not itself a provider bill.
- If an EOB contains a denied line item but is primarily an adjudication summary, classify EOB.

MEDICAL_BILL
- Issued by a healthcare provider/facility to request payment or account for a patient balance.
- Common signals include statement, amount/balance due, payment options, provider charges, adjustments, and prior payments.

CLAIM_DENIAL
- Issued by an insurer/health plan/benefit administrator whose primary purpose is to communicate an adverse benefit, coverage, authorization, medical-necessity, service, prescription, or claim denial.
- Often gives a denial reason and/or appeal/grievance rights or instructions.

OTHER
- Healthcare-related administrative/clinical document that is none of the above, such as a Good Faith Estimate, claim form, prior-authorization request form, consent form, clinical/visit summary, receipt, questionnaire, insurance card, or a member/patient appeal letter written in response to a denial.

Important rules:
1. Classify the document type, not merely whether the word 'denied' appears.
2. Distinguish insurer adjudication/explanation (EOB) from provider collection/request for payment (MEDICAL_BILL).
3. A member appeal letter is OTHER; an insurer denial notice is CLAIM_DENIAL.
4. Use visual relationships such as table headers/values and section headings when they clarify meaning.
5. Do not infer facts that are not present in the PDF.

Return ONLY valid JSON with exactly these keys:
{"document_type":"EOB|MEDICAL_BILL|CLAIM_DENIAL|OTHER","confidence":0.0,"reason":"brief reason grounded in the document"}
Confidence must be a number from 0 to 1. Do not use markdown fences.
"""


@dataclass(frozen=True)
class MultimodalSample:
    document_id: str
    filename: str
    pdf_bytes: bytes
    label: str
    gemini_file_name: str = ""
    gemini_file_uri: str = ""
    gemini_file_expires_at: str = ""


def _extract_output_text(payload: dict[str, Any]) -> str:
    for candidate in payload.get("candidates") or []:
        content = candidate.get("content") or {}
        for part in content.get("parts") or []:
            text = part.get("text")
            if isinstance(text, str) and text.strip():
                return text.strip()
    for key in ("output_text", "text"):
        value = payload.get(key)
        if isinstance(value, str) and value.strip():
            return value.strip()
    raise ValueError("Gemini response did not contain text output")


def _parse_json_object(text: str) -> dict[str, Any]:
    cleaned = text.strip()
    cleaned = re.sub(r"^```(?:json)?\s*", "", cleaned, flags=re.IGNORECASE)
    cleaned = re.sub(r"\s*```$", "", cleaned)
    try:
        value = json.loads(cleaned)
    except json.JSONDecodeError:
        match = re.search(r"\{.*\}", cleaned, flags=re.DOTALL)
        if not match:
            raise ValueError(f"model output was not JSON: {text[:300]}")
        value = json.loads(match.group(0))
    if not isinstance(value, dict):
        raise ValueError("model output JSON must be an object")
    return value


def _upstream_error(prefix: str, exc: Exception) -> RuntimeError:
    if isinstance(exc, urllib.error.HTTPError):
        try:
            body = exc.read().decode("utf-8", errors="replace")[:12000]
        except Exception:
            body = ""
        _debug("upstream_http_error", phase=prefix, status=exc.code, reason=str(exc.reason), body=body)
        if exc.code == 429:
            retry_after = _quota_retry_seconds(body)
            message = f"{prefix} quota exhausted"
            try:
                parsed = json.loads(body)
                upstream_message = ((parsed.get("error") or {}).get("message") or "").strip()
                if upstream_message:
                    message = upstream_message
            except Exception:
                pass
            return GeminiQuotaError(message, retry_after_seconds=retry_after, status_code=429)
        if exc.code == 503:
            retry_after = None
            try:
                raw_retry = exc.headers.get("Retry-After") if exc.headers else None
                if raw_retry:
                    retry_after = max(1, int(float(raw_retry)))
            except Exception:
                retry_after = None
            message = f"{prefix} temporarily unavailable"
            try:
                parsed = json.loads(body)
                upstream_message = ((parsed.get("error") or {}).get("message") or "").strip()
                if upstream_message:
                    message = upstream_message
            except Exception:
                pass
            return GeminiTransientError(message, retry_after_seconds=retry_after, status_code=503)
        return RuntimeError(f"{prefix} returned HTTP {exc.code}: {body or exc.reason}")
    if isinstance(exc, urllib.error.URLError):
        _debug("upstream_url_error", phase=prefix, reason=str(exc.reason))
        return GeminiTransientError(f"{prefix} request failed: {exc.reason}", retry_after_seconds=30, status_code=503)
    if isinstance(exc, (TimeoutError, socket.timeout)):
        _debug("upstream_timeout", phase=prefix)
        return GeminiTransientError(f"{prefix} request timed out", retry_after_seconds=30, status_code=503)
    _debug("upstream_error", phase=prefix, error=repr(exc))
    return RuntimeError(f"{prefix} request failed: {exc}")


def _request_json(req: urllib.request.Request, timeout_seconds: int, prefix: str) -> tuple[dict[str, Any], Any]:
    _debug("http_request", phase=prefix, method=req.get_method(), url=req.full_url, timeout_seconds=timeout_seconds)
    try:
        with urllib.request.urlopen(req, timeout=timeout_seconds) as response:
            raw = response.read().decode("utf-8")
            _debug("http_response", phase=prefix, status=getattr(response, "status", None), body=raw[:12000])
            payload = json.loads(raw) if raw.strip() else {}
            return payload, response.headers
    except (urllib.error.HTTPError, urllib.error.URLError, TimeoutError, socket.timeout) as exc:
        raise _upstream_error(prefix, exc) from exc


def _upload_pdf_to_gemini(pdf_bytes: bytes, filename: str, api_key: str, timeout_seconds: int) -> dict[str, str]:
    upload_base = os.environ.get(
        "GEMINI_UPLOAD_URL", "https://generativelanguage.googleapis.com/upload/v1beta/files"
    ).rstrip("/")
    safe_name = (filename or "health-admin-document.pdf")[:200]
    start_req = urllib.request.Request(
        upload_base,
        data=json.dumps({"file": {"display_name": safe_name}}).encode("utf-8"),
        headers={
            "Content-Type": "application/json",
            "x-goog-api-key": api_key,
            "X-Goog-Upload-Protocol": "resumable",
            "X-Goog-Upload-Command": "start",
            "X-Goog-Upload-Header-Content-Length": str(len(pdf_bytes)),
            "X-Goog-Upload-Header-Content-Type": "application/pdf",
        },
        method="POST",
    )
    _debug(
        "upload_init_request",
        url=upload_base,
        filename=safe_name,
        pdf_size_bytes=len(pdf_bytes),
        pdf_sha256_prefix=_pdf_fingerprint(pdf_bytes),
        mime_type="application/pdf",
        timeout_seconds=timeout_seconds,
    )
    try:
        with urllib.request.urlopen(start_req, timeout=timeout_seconds) as response:
            upload_url = response.headers.get("X-Goog-Upload-URL") or response.headers.get("x-goog-upload-url")
            _debug(
                "upload_init_response",
                status=getattr(response, "status", None),
                upload_url_present=bool(upload_url),
            )
    except (urllib.error.HTTPError, urllib.error.URLError, TimeoutError, socket.timeout) as exc:
        raise _upstream_error("Gemini file upload initialization", exc) from exc
    if not upload_url:
        raise RuntimeError("Gemini file upload initialization did not return X-Goog-Upload-URL")

    upload_req = urllib.request.Request(
        upload_url,
        data=pdf_bytes,
        headers={
            "Content-Length": str(len(pdf_bytes)),
            "Content-Type": "application/pdf",
            "X-Goog-Upload-Offset": "0",
            "X-Goog-Upload-Command": "upload, finalize",
        },
        method="POST",
    )
    _debug(
        "upload_bytes_request",
        pdf_size_bytes=len(pdf_bytes),
        pdf_sha256_prefix=_pdf_fingerprint(pdf_bytes),
        timeout_seconds=timeout_seconds,
    )
    payload, _ = _request_json(upload_req, timeout_seconds, "Gemini file upload")
    file_info = payload.get("file") or payload
    if not isinstance(file_info, dict):
        raise RuntimeError("Gemini file upload returned invalid metadata")
    name = str(file_info.get("name") or "").strip()
    uri = str(file_info.get("uri") or "").strip()
    mime_type = str(file_info.get("mimeType") or file_info.get("mime_type") or "application/pdf").strip()
    if not name or not uri:
        raise RuntimeError(f"Gemini file upload response missing name/uri: {str(payload)[:1000]}")
    expires_at = str(file_info.get("expirationTime") or file_info.get("expiration_time") or "").strip()
    _debug("upload_complete", file_name=name, file_uri=uri, mime_type=mime_type, expires_at=expires_at,
           response=payload)
    return {"name": name, "uri": uri, "mime_type": mime_type, "expires_at": expires_at}


def _file_state_name(payload: dict[str, Any]) -> str:
    state = payload.get("state")
    if isinstance(state, str):
        return state.upper()
    if isinstance(state, dict):
        return str(state.get("name") or "").upper()
    return ""


def _wait_for_gemini_file(name: str, api_key: str, timeout_seconds: int) -> None:
    api_base = os.environ.get("GEMINI_API_URL", "https://generativelanguage.googleapis.com/v1beta").rstrip("/")
    deadline = time.monotonic() + max(10, timeout_seconds)
    while True:
        req = urllib.request.Request(
            f"{api_base}/{name}",
            headers={"x-goog-api-key": api_key},
            method="GET",
        )
        payload, _ = _request_json(req, min(30, timeout_seconds), "Gemini file status")
        state = _file_state_name(payload)
        _debug("file_status", file_name=name, state=state or "UNKNOWN", response=payload)
        if state in ("", "ACTIVE"):
            return
        if state == "FAILED":
            raise RuntimeError(f"Gemini file processing failed: {str(payload)[:2000]}")
        if time.monotonic() >= deadline:
            raise RuntimeError(f"Gemini file processing timed out while state={state or 'UNKNOWN'}")
        time.sleep(1.5)


def _delete_gemini_file(name: str, api_key: str) -> None:
    api_base = os.environ.get("GEMINI_API_URL", "https://generativelanguage.googleapis.com/v1beta").rstrip("/")
    req = urllib.request.Request(
        f"{api_base}/{name}",
        headers={"x-goog-api-key": api_key},
        method="DELETE",
    )
    try:
        with urllib.request.urlopen(req, timeout=20):
            pass
    except Exception:
        # Files expire automatically; cleanup failure must not invalidate an experiment result.
        pass


def classify_pdf_with_gemini(
        pdf_bytes: bytes,
        filename: str,
        model: str,
        api_key: str,
        timeout_seconds: int = 240,
        existing_file: dict[str, str] | None = None,
) -> dict[str, Any]:
    if not api_key:
        raise ValueError("GEMINI_API_KEY is not configured")
    if not pdf_bytes.startswith(b"%PDF-"):
        raise ValueError("multimodal classifier requires a PDF")

    _debug(
        "classification_start",
        filename=filename,
        model=model,
        pdf_size_bytes=len(pdf_bytes),
        pdf_sha256_prefix=_pdf_fingerprint(pdf_bytes),
        timeout_seconds=timeout_seconds,
        existing_file_present=bool(existing_file and existing_file.get("name") and existing_file.get("uri")),
    )

    file_info = dict(existing_file or {})
    if file_info.get("name") and file_info.get("uri"):
        _debug("reuse_file", file_name=file_info.get("name"), file_uri=file_info.get("uri"),
               expires_at=file_info.get("expires_at"))
    else:
        file_info = _upload_pdf_to_gemini(pdf_bytes, filename, api_key, min(timeout_seconds, 120))

    try:
        _wait_for_gemini_file(file_info["name"], api_key, min(timeout_seconds, 120))
        request_payload = {
            "contents": [
                {
                    "role": "user",
                    "parts": [
                        {"text": CLASSIFICATION_PROMPT},
                        {
                            "file_data": {
                                "mime_type": file_info.get("mime_type") or "application/pdf",
                                "file_uri": file_info["uri"],
                            }
                        },
                    ],
                }
            ],
            "generationConfig": {"responseMimeType": "application/json"},
        }
        api_base = os.environ.get("GEMINI_API_URL", "https://generativelanguage.googleapis.com/v1beta").rstrip("/")
        api_url = f"{api_base}/models/{model}:generateContent"
        _debug(
            "generate_content_request",
            url=api_url,
            model=model,
            filename=filename,
            payload=request_payload,
            timeout_seconds=timeout_seconds,
        )
        req = urllib.request.Request(
            api_url,
            data=json.dumps(request_payload).encode("utf-8"),
            headers={"Content-Type": "application/json", "x-goog-api-key": api_key},
            method="POST",
        )
        payload, _ = _request_json(req, timeout_seconds, "Gemini generateContent")
        _debug("generate_content_parsed_response", filename=filename, model=model, response=payload)
    except (GeminiQuotaError, GeminiTransientError) as exc:
        exc.file_info = dict(file_info)
        raise

    parsed = _parse_json_object(_extract_output_text(payload))
    label = str(parsed.get("document_type", "")).strip().upper()
    if label not in LABELS:
        raise ValueError(f"Gemini returned invalid document_type {label!r}")
    try:
        confidence = float(parsed.get("confidence", 0.0))
    except (TypeError, ValueError):
        confidence = 0.0
    confidence = max(0.0, min(1.0, confidence))
    reason = str(parsed.get("reason", "")).strip()
    usage = payload.get("usageMetadata") or payload.get("usage_metadata") or {}
    _debug(
        "classification_result",
        filename=filename,
        model=model,
        document_type=label,
        confidence=confidence,
        reason=reason,
        usage=usage,
    )
    # Successful classifications no longer need the temporary Gemini file.
    _delete_gemini_file(file_info["name"], api_key)
    return {
        "document_type": label,
        "confidence": confidence,
        "reason": reason,
        "usage": usage,
    }


def run_multimodal_zero_shot(
        eval_samples: list[MultimodalSample],
        configuration: dict[str, Any] | None = None,
) -> dict[str, Any]:
    if not eval_samples:
        raise ValueError("evaluation split has no samples")

    cfg = dict(configuration or {})
    model = str(cfg.get("model") or os.environ.get("GEMINI_MODEL") or "gemini-3.8-flash")
    api_key = os.environ.get("GEMINI_API_KEY", "").strip()
    timeout_seconds = int(cfg.get("request_timeout_seconds", 240))

    predictions: list[dict[str, Any]] = []
    y_true: list[str] = []
    y_pred: list[str] = []
    total_usage: dict[str, float] = {}

    for sample in eval_samples:
        existing_file = None
        if sample.gemini_file_name and sample.gemini_file_uri:
            existing_file = {
                "name": sample.gemini_file_name,
                "uri": sample.gemini_file_uri,
                "mime_type": "application/pdf",
                "expires_at": sample.gemini_file_expires_at,
            }
        result = classify_pdf_with_gemini(
            sample.pdf_bytes, sample.filename, model, api_key, timeout_seconds, existing_file=existing_file
        )
        pred = result["document_type"]
        y_true.append(sample.label)
        y_pred.append(pred)
        predictions.append(
            {
                "document_id": sample.document_id,
                "actual_class": sample.label,
                "predicted_class": pred,
                "confidence": result["confidence"],
                "correct": pred == sample.label,
                "reason": result["reason"],
            }
        )
        usage = result.get("usage") or {}
        if isinstance(usage, dict):
            for key, value in usage.items():
                if isinstance(value, (int, float)):
                    total_usage[key] = total_usage.get(key, 0.0) + float(value)

    label_order = sorted(set(LABELS) | set(y_true) | set(y_pred))
    cm = confusion_matrix(y_true, y_pred, labels=label_order).tolist()
    accuracy = float(accuracy_score(y_true, y_pred))
    macro_precision, macro_recall, macro_f1, _ = precision_recall_fscore_support(
        y_true, y_pred, labels=label_order, average="macro", zero_division=0
    )
    report = classification_report(
        y_true, y_pred, labels=label_order, output_dict=True, zero_division=0
    )
    per_class: dict[str, Any] = {}
    for label in label_order:
        row = report.get(label, {})
        per_class[label] = {
            "precision": float(row.get("precision", 0.0)),
            "recall": float(row.get("recall", 0.0)),
            "f1": float(row.get("f1-score", 0.0)),
            "support": int(row.get("support", 0)),
        }

    eval_counts: dict[str, int] = {}
    for sample in eval_samples:
        eval_counts[sample.label] = eval_counts.get(sample.label, 0) + 1

    return {
        "model": {
            "name": model,
            "provider": "Google Gemini API",
            "mode": "zero-shot multimodal PDF classification via Gemini Files API",
            "prompt_version": PROMPT_VERSION,
            "training_documents_used": 0,
            "configuration": {k: v for k, v in cfg.items() if k != "api_key"},
            "usage": total_usage,
            "confidence_note": "Confidence is model-reported and is not probability-calibrated.",
        },
        "training": {"sample_count": 0, "class_counts": {}},
        "evaluation": {
            "sample_count": len(eval_samples),
            "class_counts": dict(sorted(eval_counts.items())),
            "accuracy": accuracy,
            "macro_precision": float(macro_precision),
            "macro_recall": float(macro_recall),
            "macro_f1": float(macro_f1),
            "label_order": label_order,
            "confusion_matrix": cm,
            "per_class": per_class,
        },
        "predictions": predictions,
    }
