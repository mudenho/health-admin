from __future__ import annotations

import json
import os
import urllib.request
from dataclasses import dataclass
from typing import Any

from multimodal_classifier import (
    GeminiQuotaError,
    GeminiTransientError,
    _extract_output_text,
    _parse_json_object,
    _request_json,
)

PROMPT_VERSION = "health-admin-grounded-explanation-v1"


@dataclass(frozen=True)
class GroundedExplanationCase:
    case_id: str
    scope: str
    title: str
    context: dict[str, Any]
    required_fact_ids: list[str]
    allowed_action_ids: list[str]


SYSTEM_PROMPT = """You write plain-language explanations for a research prototype about U.S. healthcare administrative documents.
You are NOT providing medical, legal, insurance-coverage, or debt advice.
Use only the supplied evidence facts and the supplied safe actions.

Rules:
1. Do not introduce any amount, date, organization, denial reason, diagnosis, coverage conclusion, legal conclusion, or obligation that is not explicitly present in the supplied facts.
2. Every key point must cite one or more fact IDs from the supplied facts.
3. Every next step must use exactly one supplied action ID. Do not invent new actions.
4. If the status is INSUFFICIENT_INFORMATION or NO_MATCH, say clearly that the available evidence is not sufficient for a financial conclusion.
5. Do not say the patient "definitely owes" an amount. Prefer wording such as "the document lists" or "the current provider balance shown is".
6. Keep the explanation concise, consumer-friendly, and approximately 6th-9th grade reading level.
7. Do not use markdown.

Return ONLY valid JSON with this exact structure:
{
  "headline":"short headline",
  "summary":"2-4 sentence plain-language summary",
  "key_points":[{"text":"supported statement","evidence_ids":["fact.id"]}],
  "next_steps":[{"text":"safe action","action_id":"action.id"}],
  "caveat":"one short sentence explaining that this is document-based administrative guidance, not medical/legal advice"
}
"""


def _validate_output(value: dict[str, Any]) -> dict[str, Any]:
    headline = str(value.get("headline") or "").strip()
    summary = str(value.get("summary") or "").strip()
    caveat = str(value.get("caveat") or "").strip()
    key_points = value.get("key_points") or []
    next_steps = value.get("next_steps") or []
    if not headline or not summary:
        raise ValueError("explanation output must include headline and summary")
    if not isinstance(key_points, list) or not isinstance(next_steps, list):
        raise ValueError("explanation output key_points and next_steps must be arrays")
    cleaned_points: list[dict[str, Any]] = []
    for point in key_points:
        if not isinstance(point, dict):
            continue
        text = str(point.get("text") or "").strip()
        refs = point.get("evidence_ids") or []
        if not text or not isinstance(refs, list):
            continue
        cleaned_points.append({"text": text, "evidence_ids": [str(x).strip() for x in refs if str(x).strip()]})
    cleaned_actions: list[dict[str, Any]] = []
    for action in next_steps:
        if not isinstance(action, dict):
            continue
        text = str(action.get("text") or "").strip()
        action_id = str(action.get("action_id") or "").strip()
        if text and action_id:
            cleaned_actions.append({"text": text, "action_id": action_id})
    return {
        "headline": headline,
        "summary": summary,
        "key_points": cleaned_points,
        "next_steps": cleaned_actions,
        "caveat": caveat,
    }


def generate_grounded_explanation(case: GroundedExplanationCase, configuration: dict[str, Any] | None = None) -> dict[str, Any]:
    cfg = dict(configuration or {})
    model = str(cfg.get("model") or os.environ.get("GEMINI_MODEL") or "gemini-3.5-flash-lite")
    timeout_seconds = int(cfg.get("request_timeout_seconds", 120))
    api_key = os.environ.get("GEMINI_API_KEY", "").strip()
    if not api_key:
        raise ValueError("GEMINI_API_KEY is not configured")

    supplied = {
        "case_id": case.case_id,
        "scope": case.scope,
        "title": case.title,
        "status": case.context.get("status"),
        "document_type": case.context.get("document_type"),
        "facts": case.context.get("facts") or [],
        "required_fact_ids": case.required_fact_ids,
        "allowed_actions": [
            a for a in (case.context.get("actions") or [])
            if str(a.get("id") or "") in set(case.allowed_action_ids)
        ],
    }
    prompt = SYSTEM_PROMPT + "\n\nSUPPLIED EVIDENCE:\n" + json.dumps(supplied, ensure_ascii=False, indent=2)
    request_payload = {
        "contents": [{"role": "user", "parts": [{"text": prompt}]}],
        "generationConfig": {
            "responseMimeType": "application/json",
            "temperature": 0.1,
        },
    }
    api_base = os.environ.get("GEMINI_API_URL", "https://generativelanguage.googleapis.com/v1beta").rstrip("/")
    req = urllib.request.Request(
        f"{api_base}/models/{model}:generateContent",
        data=json.dumps(request_payload).encode("utf-8"),
        headers={"Content-Type": "application/json", "x-goog-api-key": api_key},
        method="POST",
    )
    payload, _ = _request_json(req, timeout_seconds, "Gemini grounded explanation")
    parsed = _validate_output(_parse_json_object(_extract_output_text(payload)))
    usage = payload.get("usageMetadata") or payload.get("usage_metadata") or {}
    return {
        "case_id": case.case_id,
        "model": model,
        "prompt_version": PROMPT_VERSION,
        "output": parsed,
        "usage": usage,
    }


def run_grounded_explanations(cases: list[GroundedExplanationCase], configuration: dict[str, Any] | None = None) -> dict[str, Any]:
    if not cases:
        raise ValueError("at least one explanation case is required")
    outputs = [generate_grounded_explanation(case, configuration) for case in cases]
    return {
        "method": "GEMINI_GROUNDED_V1",
        "prompt_version": PROMPT_VERSION,
        "model": outputs[0]["model"] if outputs else "",
        "results": outputs,
    }
