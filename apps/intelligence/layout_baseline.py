from __future__ import annotations

import numpy as np
import re
from dataclasses import dataclass
from sklearn.feature_extraction.text import TfidfVectorizer
from sklearn.linear_model import LogisticRegression
from sklearn.metrics import (
    accuracy_score,
    classification_report,
    confusion_matrix,
    precision_recall_fscore_support,
)
from sklearn.pipeline import Pipeline
from typing import Any


@dataclass(frozen=True)
class LayoutElement:
    page_number: int
    text: str
    x1_normalized: float
    y1_normalized: float
    x2_normalized: float
    y2_normalized: float


@dataclass(frozen=True)
class LayoutSample:
    document_id: str
    text: str
    label: str
    elements: list[LayoutElement]


DEFAULT_LAYOUT_CONFIG = {
    # Keep the lexical configuration aligned with EXP-001B so the controlled
    # change is the representation, not the classifier family.
    "ngram_min": 1,
    "ngram_max": 2,
    "max_features": 30000,
    "min_df": 1,
    "sublinear_tf": True,
    "class_weight": "balanced",
    "random_state": 42,
    "max_iter": 2000,
    # Spatial representation.
    "layout_rows": 4,
    "layout_columns": 3,
    "include_plain_text": True,
    "include_row_tokens": True,
    "include_column_tokens": True,
    "include_cell_tokens": True,
    "include_page_tokens": True,
}

_TOKEN_RE = re.compile(r"[a-z0-9]+", re.IGNORECASE)


def _validated_config(config: dict[str, Any] | None) -> dict[str, Any]:
    out = dict(DEFAULT_LAYOUT_CONFIG)
    if config:
        for key in DEFAULT_LAYOUT_CONFIG:
            if key in config:
                out[key] = config[key]

    for key in ("ngram_min", "ngram_max", "max_features", "min_df", "random_state", "max_iter", "layout_rows",
                "layout_columns"):
        out[key] = int(out[key])
    for key in ("sublinear_tf", "include_plain_text", "include_row_tokens", "include_column_tokens",
                "include_cell_tokens", "include_page_tokens"):
        out[key] = bool(out[key])

    if out["ngram_min"] < 1 or out["ngram_max"] < out["ngram_min"]:
        raise ValueError("invalid n-gram range")
    if out["max_features"] < 100:
        raise ValueError("max_features must be at least 100")
    if out["min_df"] < 1:
        raise ValueError("min_df must be at least 1")
    if out["layout_rows"] < 2 or out["layout_rows"] > 10:
        raise ValueError("layout_rows must be between 2 and 10")
    if out["layout_columns"] < 2 or out["layout_columns"] > 10:
        raise ValueError("layout_columns must be between 2 and 10")
    if out["class_weight"] not in ("balanced", None):
        raise ValueError("class_weight must be 'balanced' or null")
    return out


def _clean_tokens(text: str) -> list[str]:
    return [m.group(0).lower() for m in _TOKEN_RE.finditer(text or "")]


def _spatial_document(sample: LayoutSample, cfg: dict[str, Any]) -> str:
    """Build a lexical representation that explicitly preserves page position.

    EXP-001B sees only flattened text. EXP-002 keeps that text but adds tokens
    such as ``row0_denied``, ``col2_amount`` and ``cell0_2_notice`` derived
    from normalized PDF coordinates. This lets a linear classifier learn that
    the same word carries different evidence depending on where it appears.

    This is intentionally a small-data layout baseline, not LayoutLM. It keeps
    the classifier family fixed so any change relative to EXP-001B can be
    attributed primarily to spatial information.
    """
    parts: list[str] = []
    if cfg["include_plain_text"]:
        parts.append(sample.text)

    rows = cfg["layout_rows"]
    cols = cfg["layout_columns"]
    page_numbers = sorted({max(1, int(e.page_number)) for e in sample.elements})
    max_page = max(page_numbers, default=1)

    spatial: list[str] = []
    if cfg["include_page_tokens"]:
        bucket = "1" if max_page == 1 else ("2_4" if max_page <= 4 else "5plus")
        spatial.append(f"docpages_{bucket}")

    for element in sample.elements:
        words = _clean_tokens(element.text)
        if not words:
            continue
        cx = max(0.0, min(0.999999, (element.x1_normalized + element.x2_normalized) / 2.0))
        cy = max(0.0, min(0.999999, (element.y1_normalized + element.y2_normalized) / 2.0))
        row = min(rows - 1, int(cy * rows))
        col = min(cols - 1, int(cx * cols))
        page = max(1, int(element.page_number))
        page_bucket = "first" if page == 1 else ("last" if page == max_page else "middle")

        for word in words:
            if cfg["include_row_tokens"]:
                spatial.append(f"row{row}_{word}")
            if cfg["include_column_tokens"]:
                spatial.append(f"col{col}_{word}")
            if cfg["include_cell_tokens"]:
                spatial.append(f"cell{row}_{col}_{word}")
            if cfg["include_page_tokens"]:
                spatial.append(f"page_{page_bucket}_{word}")

    if spatial:
        parts.append(" ".join(spatial))
    return "\n".join(parts).strip()


def run_layout_baseline(
        train_samples: list[LayoutSample],
        eval_samples: list[LayoutSample],
        config: dict[str, Any] | None = None,
) -> dict[str, Any]:
    if not train_samples:
        raise ValueError("development split has no training samples")
    if not eval_samples:
        raise ValueError("evaluation split has no samples")
    if any(not s.elements for s in train_samples):
        raise ValueError("one or more development documents have no stored layout elements")
    if any(not s.elements for s in eval_samples):
        raise ValueError("one or more evaluation documents have no stored layout elements")

    train_labels = sorted({s.label for s in train_samples})
    if len(train_labels) < 2:
        raise ValueError("development split must contain at least two document classes")

    cfg = _validated_config(config)
    x_train = [_spatial_document(s, cfg) for s in train_samples]
    x_eval = [_spatial_document(s, cfg) for s in eval_samples]

    model = Pipeline(
        [
            (
                "tfidf",
                TfidfVectorizer(
                    lowercase=True,
                    strip_accents="unicode",
                    ngram_range=(cfg["ngram_min"], cfg["ngram_max"]),
                    max_features=cfg["max_features"],
                    min_df=cfg["min_df"],
                    sublinear_tf=cfg["sublinear_tf"],
                ),
            ),
            (
                "classifier",
                LogisticRegression(
                    max_iter=cfg["max_iter"],
                    class_weight=cfg["class_weight"],
                    random_state=cfg["random_state"],
                    solver="lbfgs",
                ),
            ),
        ]
    )

    model.fit(x_train, [s.label for s in train_samples])
    y_true = [s.label for s in eval_samples]
    y_pred = model.predict(x_eval).tolist()
    probabilities = model.predict_proba(x_eval)
    classifier = model.named_steps["classifier"]
    classes = classifier.classes_.tolist()

    label_order = sorted(set(y_true) | set(y_pred) | set(train_labels))
    cm = confusion_matrix(y_true, y_pred, labels=label_order).tolist()
    accuracy = float(accuracy_score(y_true, y_pred))
    macro_precision, macro_recall, macro_f1, _ = precision_recall_fscore_support(
        y_true, y_pred, labels=label_order, average="macro", zero_division=0
    )
    report = classification_report(
        y_true, y_pred, labels=label_order, output_dict=True, zero_division=0
    )

    class_to_index = {label: i for i, label in enumerate(classes)}
    predictions: list[dict[str, Any]] = []
    for idx, sample in enumerate(eval_samples):
        pred = y_pred[idx]
        confidence = float(probabilities[idx][class_to_index[pred]])
        predictions.append(
            {
                "document_id": sample.document_id,
                "actual_class": sample.label,
                "predicted_class": pred,
                "confidence": confidence,
                "correct": sample.label == pred,
            }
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

    return {
        "model": {
            "name": "Spatial TF-IDF + Logistic Regression",
            "implementation": "scikit-learn",
            "representation": "plain text plus word-level normalized PDF position tokens",
            "config": cfg,
        },
        "training": {
            "sample_count": len(train_samples),
            "class_counts": _class_counts(train_samples),
            "layout_element_count": sum(len(s.elements) for s in train_samples),
        },
        "evaluation": {
            "sample_count": len(eval_samples),
            "class_counts": _class_counts(eval_samples),
            "layout_element_count": sum(len(s.elements) for s in eval_samples),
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


def _class_counts(samples: list[LayoutSample]) -> dict[str, int]:
    counts: dict[str, int] = {}
    for sample in samples:
        counts[sample.label] = counts.get(sample.label, 0) + 1
    return dict(sorted(counts.items()))
