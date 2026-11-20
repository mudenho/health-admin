from __future__ import annotations

import re
from dataclasses import dataclass
from typing import Any

from text_extraction_baseline import _field_aliases, _normalize


@dataclass
class LayoutExtractionElement:
    page_number: int
    text: str
    x1_normalized: float
    y1_normalized: float
    x2_normalized: float
    y2_normalized: float
    block_number: int | None = None
    line_number: int | None = None
    word_number: int | None = None


@dataclass
class LayoutExtractionSample:
    document_id: str
    document_type: str
    elements: list[LayoutExtractionElement]
    fields: list[str]


MONEY_HINTS = ("amount", "paid", "payment", "charge", "copay", "coinsurance", "deductible", "responsibility", "balance",
               "cost")
DATE_HINTS = ("date", "deadline")
MONEY_RE = re.compile(r"(?:\$\s*)?-?\d[\d,]*(?:\.\d{2})")
DATE_RE = re.compile(r"\b(?:\d{1,2}/\d{1,2}/\d{2,4}|\d{4}-\d{1,2}-\d{1,2}|[A-Za-z]{3,9}\s+\d{1,2},\s+\d{4})\b")


def _norm_token(v: str) -> str:
    return re.sub(r"[^a-z0-9]+", "", v.lower())


def _alias_tokens(alias: str) -> list[str]:
    return [t for t in (_norm_token(x) for x in alias.split()) if t]


def _group_lines(elements: list[LayoutExtractionElement]) -> list[list[LayoutExtractionElement]]:
    by_key: dict[tuple[int, int | None, int | None], list[LayoutExtractionElement]] = {}
    floating: dict[int, list[LayoutExtractionElement]] = {}
    for e in elements:
        if e.block_number is not None and e.line_number is not None:
            by_key.setdefault((e.page_number, e.block_number, e.line_number), []).append(e)
        else:
            floating.setdefault(e.page_number, []).append(e)

    lines: list[list[LayoutExtractionElement]] = []
    for words in by_key.values():
        words.sort(key=lambda w: (w.x1_normalized, w.word_number if w.word_number is not None else 999999))
        lines.append(words)

    # OCR/native elements occasionally lack line metadata. Cluster them by y-center.
    for page, words in floating.items():
        words = sorted(words, key=lambda w: ((w.y1_normalized + w.y2_normalized) / 2, w.x1_normalized))
        clusters: list[list[LayoutExtractionElement]] = []
        for w in words:
            cy = (w.y1_normalized + w.y2_normalized) / 2
            if not clusters:
                clusters.append([w])
                continue
            last = clusters[-1]
            lcy = sum((x.y1_normalized + x.y2_normalized) / 2 for x in last) / len(last)
            if abs(cy - lcy) <= 0.012:
                last.append(w)
            else:
                clusters.append([w])
        for cluster in clusters:
            cluster.sort(key=lambda w: w.x1_normalized)
            lines.append(cluster)

    lines.sort(key=lambda ws: (ws[0].page_number, min(w.y1_normalized for w in ws), min(w.x1_normalized for w in ws)))
    return lines


def _line_text(line: list[LayoutExtractionElement]) -> str:
    return " ".join(w.text for w in line).strip()


def _find_alias_span(line: list[LayoutExtractionElement], alias: str) -> tuple[int, int] | None:
    target = _alias_tokens(alias)
    if not target:
        return None
    tokens = [_norm_token(w.text) for w in line]
    compact = [(i, t) for i, t in enumerate(tokens) if t]
    vals = [t for _, t in compact]
    for start in range(0, len(vals) - len(target) + 1):
        if vals[start:start + len(target)] == target:
            return compact[start][0], compact[start + len(target) - 1][0]
    return None


def _typed_fragment(field: str, text: str) -> str:
    text = re.sub(r"\s+", " ", text).strip(" \t:|–—-")
    if not text:
        return ""
    lf = field.lower()
    if any(h in lf for h in DATE_HINTS):
        m = DATE_RE.search(text)
        return m.group(0) if m else ""
    if any(h in lf for h in MONEY_HINTS):
        m = MONEY_RE.search(text)
        return m.group(0) if m else ""
    # identifiers: preserve concise token rather than a whole paragraph
    if any(h in lf for h in ("number", "code", "id")):
        m = re.search(r"\b[A-Z0-9][A-Z0-9\-_/]{2,}\b", text, re.I)
        if m:
            return m.group(0)
    words = text.split()
    if len(words) > 16:
        return ""
    return text[:180]


def _candidate_score(field: str, label: tuple[float, float, float, float], cand_line: list[LayoutExtractionElement],
                     relation: str) -> float:
    lx1, ly1, lx2, ly2 = label
    cx1 = min(w.x1_normalized for w in cand_line)
    cy1 = min(w.y1_normalized for w in cand_line)
    cx2 = max(w.x2_normalized for w in cand_line)
    cy2 = max(w.y2_normalized for w in cand_line)
    lcy = (ly1 + ly2) / 2
    ccy = (cy1 + cy2) / 2
    score = 0.0
    if relation == "right":
        score += 5.0
        score -= max(0.0, cx1 - lx2) * 8.0
        score -= abs(ccy - lcy) * 20.0
    elif relation == "below":
        score += 3.5
        score -= max(0.0, cy1 - ly2) * 12.0
        # Prefer same column / overlap beneath label.
        overlap = max(0.0, min(lx2, cx2) - max(lx1, cx1))
        score += overlap * 6.0
        score -= abs(cx1 - lx1) * 2.0
    return score


def _find_value(sample: LayoutExtractionSample, field: str) -> tuple[str, int | None, str, float]:
    lines = _group_lines(sample.elements)
    aliases = _field_aliases(field)
    best: tuple[float, str, int, str] | None = None

    for li, line in enumerate(lines):
        page = line[0].page_number
        for alias in aliases:
            span = _find_alias_span(line, alias)
            if not span:
                continue
            start, end = span
            label_words = line[start:end + 1]
            label_box = (
                min(w.x1_normalized for w in label_words),
                min(w.y1_normalized for w in label_words),
                max(w.x2_normalized for w in label_words),
                max(w.y2_normalized for w in label_words),
            )

            # 1) Same row, immediately to the right of the label.
            right_words = [w for w in line[end + 1:] if w.x1_normalized >= label_box[2] - 0.003]
            if right_words:
                # stop after a conspicuous horizontal gap so we do not swallow another column
                segment = [right_words[0]]
                for w in right_words[1:]:
                    if w.x1_normalized - segment[-1].x2_normalized > 0.09:
                        break
                    segment.append(w)
                text = _typed_fragment(field, _line_text(segment))
                if text:
                    score = _candidate_score(field, label_box, segment, "right") + 1.0
                    evidence = _line_text(line)
                    if best is None or score > best[0]:
                        best = (score, text, page, evidence)

            # 2) Lines directly below the label. This is important for tables/stacked forms.
            for next_line in lines[li + 1:]:
                if next_line[0].page_number != page:
                    if next_line[0].page_number > page:
                        break
                    continue
                ny1 = min(w.y1_normalized for w in next_line)
                if ny1 - label_box[3] > 0.09:
                    break
                # Candidate words in/near label's horizontal column.
                near = [w for w in next_line if
                        w.x2_normalized >= label_box[0] - 0.035 and w.x1_normalized <= label_box[2] + 0.10]
                if not near:
                    continue
                text = _typed_fragment(field, _line_text(near))
                if not text:
                    # Monetary/date values may be a little farther to the right in a column.
                    text = _typed_fragment(field, _line_text(next_line))
                    near = next_line
                if text:
                    score = _candidate_score(field, label_box, near, "below")
                    evidence = _line_text(line) + " | " + _line_text(next_line)
                    if best is None or score > best[0]:
                        best = (score, text, page, evidence)

    if best is None:
        return "", None, "", 0.25
    score, raw, page, evidence = best
    confidence = max(0.40, min(0.92, 0.48 + score * 0.055))
    return raw, page, evidence, confidence


def run_layout_extraction_baseline(samples: list[LayoutExtractionSample],
                                   configuration: dict[str, Any] | None = None) -> dict[str, Any]:
    predictions = []
    for sample in samples:
        for field in sample.fields:
            raw, page_number, evidence, confidence = _find_value(sample, field)
            predictions.append({
                "document_id": sample.document_id,
                "document_type": sample.document_type,
                "field_name": field,
                "predicted_state": "PRESENT" if raw else "ABSENT",
                "raw_value": raw,
                "normalized_value": _normalize(field, raw),
                "page_number": page_number,
                "evidence_text": evidence,
                "confidence": confidence,
            })
    return {
        "pipeline": {
            "name": "layout_rule_extraction",
            "version": "v1",
            "method": "spatial label-value association using word boxes, row/column alignment, and type-aware normalization",
            "uses_layout": True,
            "uses_images": False,
            "uses_llm": False,
        },
        "predictions": predictions,
    }
