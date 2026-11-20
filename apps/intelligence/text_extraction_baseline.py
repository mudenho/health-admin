from __future__ import annotations

import re
from dataclasses import dataclass
from datetime import datetime
from typing import Any


@dataclass
class ExtractionPage:
    page_number: int
    text: str


@dataclass
class ExtractionSample:
    document_id: str
    document_type: str
    pages: list[ExtractionPage]
    fields: list[str]


ALIASES: dict[str, list[str]] = {
    "amount_billed": ["amount billed", "billed amount", "total charges", "charges"],
    "allowed_amount": ["allowed amount", "amount allowed", "allowed"],
    "plan_paid": ["plan paid", "plan payment", "amount paid by plan", "insurance paid", "insurer paid"],
    "patient_responsibility": ["patient responsibility", "amount you owe", "you owe", "patient owes"],
    "deductible": ["deductible"],
    "copay": ["copay", "co-pay"],
    "coinsurance": ["coinsurance", "co-insurance"],
    "provider_name": ["provider name", "provider", "facility name"],
    "insurer_name": ["insurer name", "insurance company", "health plan", "plan name"],
    "member_name": ["member name", "patient name"],
    "subscriber_name": ["subscriber name"],
    "claim_number": ["claim number", "claim no", "claim #"],
    "denial_date": ["denial date", "date of denial", "notice date"],
    "denial_reason": ["denial reason", "reason for denial", "reason denied"],
    "denied_service": ["denied service", "service denied", "service or support in question"],
    "notice_type": ["notice type"],
    "service_date": ["service date", "date of service"],
    "appeal_deadline": ["appeal deadline", "deadline to appeal", "appeal by"],
    "standard_appeal_timeline": ["standard appeal timeline", "standard appeal"],
    "fast_appeal_timeline": ["fast appeal timeline", "expedited appeal", "fast appeal"],
    "appeal_available": ["appeal available", "right to appeal", "you may appeal", "you can appeal"],
    "review_type": ["review type"],
    "revision_date": ["revision date"],
}

MONEY_HINTS = ("amount", "paid", "payment", "charge", "copay", "coinsurance", "deductible", "responsibility", "balance",
               "cost")
DATE_HINTS = ("date", "deadline")


def _field_aliases(field: str) -> list[str]:
    base = field.replace("_", " ").strip()
    aliases = [base]
    aliases.extend(ALIASES.get(field, []))
    # Common concise label variants without changing the benchmark schema.
    if base.endswith(" name"):
        aliases.append(base[:-5])
    seen = set()
    out = []
    for value in aliases:
        value = re.sub(r"\s+", " ", value.lower()).strip()
        if value and value not in seen:
            seen.add(value)
            out.append(value)
    return sorted(out, key=len, reverse=True)


def _clean_candidate(value: str) -> str:
    value = value.strip(" \t:|-–—")
    value = re.sub(r"\s+", " ", value).strip()
    return value


def _looks_like_label_only(value: str) -> bool:
    if not value:
        return True
    if value.endswith(":") and len(value.split()) <= 8:
        return True
    return False


def _find_value(pages: list[ExtractionPage], field: str) -> tuple[str, int | None, str]:
    aliases = _field_aliases(field)
    for page in pages:
        lines = [re.sub(r"\s+", " ", x).strip() for x in page.text.splitlines() if x.strip()]
        for idx, line in enumerate(lines):
            lower = line.lower()
            for alias in aliases:
                m = re.search(r"(?<!\w)" + re.escape(alias) + r"(?!\w)", lower)
                if not m:
                    continue
                # Prefer text to the right of the matched label on the same line.
                candidate = _clean_candidate(line[m.end():])
                candidate = re.sub(r"^[\s:=#.-]+", "", candidate).strip()
                if candidate and len(candidate) <= 180 and not _looks_like_label_only(candidate):
                    return candidate, page.page_number, line
                # Otherwise use the next nearby non-empty text line.
                for nxt in lines[idx + 1: idx + 3]:
                    nxt_clean = _clean_candidate(nxt)
                    if nxt_clean and len(nxt_clean) <= 180 and not _looks_like_label_only(nxt_clean):
                        return nxt_clean, page.page_number, line + " | " + nxt
    return "", None, ""


def _normalize_money(value: str) -> str:
    m = re.search(r"(?:\$\s*)?(-?\d[\d,]*\.\d{2})(?!\d)", value)
    if not m:
        m = re.search(r"(?:\$\s*)?(-?\d[\d,]*)(?![\d.])", value)
    if not m:
        return ""
    raw = m.group(1).replace(",", "")
    try:
        return f"{float(raw):.2f}"
    except ValueError:
        return ""


def _normalize_date(value: str) -> str:
    candidates = [value]
    for pattern in [r"\b\d{1,2}/\d{1,2}/\d{2,4}\b", r"\b\d{4}-\d{1,2}-\d{1,2}\b", r"\b[A-Za-z]+\s+\d{1,2},\s+\d{4}\b"]:
        m = re.search(pattern, value)
        if m:
            candidates.insert(0, m.group(0))
    formats = ["%m/%d/%Y", "%m/%d/%y", "%Y-%m-%d", "%B %d, %Y", "%b %d, %Y"]
    for candidate in candidates:
        candidate = candidate.strip()
        for fmt in formats:
            try:
                return datetime.strptime(candidate, fmt).strftime("%Y-%m-%d")
            except ValueError:
                pass
    return ""


def _normalize(field: str, raw: str) -> str:
    if not raw:
        return ""
    lower_field = field.lower()
    if any(h in lower_field for h in DATE_HINTS):
        date = _normalize_date(raw)
        if date:
            return date
    if any(h in lower_field for h in MONEY_HINTS):
        money = _normalize_money(raw)
        if money:
            return money
    if raw.lower() in {"yes", "no", "true", "false"}:
        return raw.lower()
    return re.sub(r"\s+", " ", raw).strip()


def run_text_extraction_baseline(samples: list[ExtractionSample], configuration: dict[str, Any] | None = None) -> dict[
    str, Any]:
    predictions = []
    for sample in samples:
        for field in sample.fields:
            raw, page_number, evidence = _find_value(sample.pages, field)
            state = "PRESENT" if raw else "ABSENT"
            predictions.append({
                "document_id": sample.document_id,
                "document_type": sample.document_type,
                "field_name": field,
                "predicted_state": state,
                "raw_value": raw,
                "normalized_value": _normalize(field, raw),
                "page_number": page_number,
                "evidence_text": evidence,
                "confidence": 0.65 if raw else 0.35,
            })
    return {
        "pipeline": {
            "name": "text_rule_extraction",
            "version": "v1",
            "method": "case-insensitive label proximity with type-aware normalization",
            "uses_layout": False,
            "uses_images": False,
            "uses_llm": False,
        },
        "predictions": predictions,
    }
