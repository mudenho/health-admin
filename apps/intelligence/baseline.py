from __future__ import annotations

import numpy as np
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
class TextSample:
    document_id: str
    text: str
    label: str


DEFAULT_CONFIG = {
    "ngram_min": 1,
    "ngram_max": 2,
    "max_features": 20000,
    "min_df": 1,
    "sublinear_tf": True,
    "class_weight": "balanced",
    "random_state": 42,
    "max_iter": 2000,
}


def _validated_config(config: dict[str, Any] | None) -> dict[str, Any]:
    out = dict(DEFAULT_CONFIG)
    if config:
        for key in DEFAULT_CONFIG:
            if key in config:
                out[key] = config[key]

    out["ngram_min"] = int(out["ngram_min"])
    out["ngram_max"] = int(out["ngram_max"])
    out["max_features"] = int(out["max_features"])
    out["min_df"] = int(out["min_df"])
    out["random_state"] = int(out["random_state"])
    out["max_iter"] = int(out["max_iter"])
    out["sublinear_tf"] = bool(out["sublinear_tf"])
    if out["ngram_min"] < 1 or out["ngram_max"] < out["ngram_min"]:
        raise ValueError("invalid n-gram range")
    if out["max_features"] < 100:
        raise ValueError("max_features must be at least 100")
    if out["min_df"] < 1:
        raise ValueError("min_df must be at least 1")
    if out["max_iter"] < 100:
        raise ValueError("max_iter must be at least 100")
    if out["class_weight"] not in ("balanced", None):
        raise ValueError("class_weight must be 'balanced' or null")
    return out


def run_text_baseline(
        train_samples: list[TextSample],
        eval_samples: list[TextSample],
        config: dict[str, Any] | None = None,
) -> dict[str, Any]:
    if not train_samples:
        raise ValueError("development split has no training samples")
    if not eval_samples:
        raise ValueError("evaluation split has no samples")

    train_labels = sorted({s.label for s in train_samples})
    if len(train_labels) < 2:
        raise ValueError("development split must contain at least two document classes")

    cfg = _validated_config(config)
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

    model.fit([s.text for s in train_samples], [s.label for s in train_samples])

    x_eval = [s.text for s in eval_samples]
    y_true = [s.label for s in eval_samples]
    y_pred = model.predict(x_eval).tolist()

    classifier = model.named_steps["classifier"]
    classes = classifier.classes_.tolist()
    probabilities = model.predict_proba(x_eval)

    # Include every known research class that appears in either ground truth or
    # predictions so the confusion matrix remains interpretable when a class is
    # absent from one split.
    label_order = sorted(set(y_true) | set(y_pred) | set(train_labels))
    cm = confusion_matrix(y_true, y_pred, labels=label_order).tolist()

    accuracy = float(accuracy_score(y_true, y_pred))
    macro_precision, macro_recall, macro_f1, _ = precision_recall_fscore_support(
        y_true,
        y_pred,
        labels=label_order,
        average="macro",
        zero_division=0,
    )
    report = classification_report(
        y_true,
        y_pred,
        labels=label_order,
        output_dict=True,
        zero_division=0,
    )

    predictions: list[dict[str, Any]] = []
    class_to_index = {label: i for i, label in enumerate(classes)}
    for idx, sample in enumerate(eval_samples):
        pred = y_pred[idx]
        pred_idx = class_to_index[pred]
        confidence = float(probabilities[idx][pred_idx])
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
            "name": "TF-IDF + Logistic Regression",
            "implementation": "scikit-learn",
            "config": cfg,
        },
        "training": {
            "sample_count": len(train_samples),
            "class_counts": _class_counts(train_samples),
        },
        "evaluation": {
            "sample_count": len(eval_samples),
            "class_counts": _class_counts(eval_samples),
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


def _class_counts(samples: list[TextSample]) -> dict[str, int]:
    counts: dict[str, int] = {}
    for sample in samples:
        counts[sample.label] = counts.get(sample.label, 0) + 1
    return dict(sorted(counts.items()))
