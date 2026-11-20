import fitz
import pytesseract
import re
from PIL import Image
from fastapi import FastAPI, File, HTTPException, UploadFile
from io import BytesIO
from pydantic import BaseModel, Field
from pytesseract import Output
from typing import Any

from baseline import TextSample, run_text_baseline
from layout_baseline import LayoutElement, LayoutSample, run_layout_baseline
from multimodal_classifier import GeminiQuotaError, GeminiTransientError, MultimodalSample, run_multimodal_zero_shot

app = FastAPI(title="Health Admin Document Intelligence", version="0.4.0")

# A PDF page can contain a tiny native text layer (headers/page numbers) while
# the actual page content lives in a large embedded image. The earlier parser
# treated >=20 native characters as "digital", which silently skipped OCR on
# those hybrid pages. These thresholds intentionally favor OCR when native
# content is sparse or clearly incomplete.
MIN_NATIVE_WORDS = 40
LARGE_IMAGE_AREA_RATIO = 0.50
MIN_NATIVE_WORDS_WITH_LARGE_IMAGE = 100
OCR_RENDER_SCALE = 2.0


@app.get("/health")
def health():
    return {"status": "ok", "parser_version": "v3-hybrid-ocr"}


def normalize_box(x1: float, y1: float, x2: float, y2: float, width: float, height: float):
    if width <= 0 or height <= 0:
        return 0.0, 0.0, 0.0, 0.0
    return (
        max(0.0, min(1.0, x1 / width)),
        max(0.0, min(1.0, y1 / height)),
        max(0.0, min(1.0, x2 / width)),
        max(0.0, min(1.0, y2 / height)),
    )


def native_words(page, width: float, height: float):
    elements = []
    # PyMuPDF words: x0, y0, x1, y1, word, block_no, line_no, word_no
    for order, item in enumerate(page.get_text("words", sort=True)):
        x1, y1, x2, y2, text, block_no, line_no, word_no = item[:8]
        text = str(text).strip()
        if not text:
            continue
        nx1, ny1, nx2, ny2 = normalize_box(x1, y1, x2, y2, width, height)
        elements.append({
            "order": order,
            "element_type": "WORD",
            "extraction_source": "NATIVE_TEXT",
            "text": text,
            "x1": float(x1), "y1": float(y1), "x2": float(x2), "y2": float(y2),
            "x1_normalized": nx1, "y1_normalized": ny1,
            "x2_normalized": nx2, "y2_normalized": ny2,
            "confidence": 1.0,
            "block_number": int(block_no),
            "line_number": int(line_no),
            "word_number": int(word_no),
        })
    return elements


def page_image_area_ratio(page) -> float:
    """Approximate how much of the page is covered by embedded raster images.

    Sum is capped at 1.0. This deliberately errs on the side of flagging pages
    containing a large page-sized scan; exact union geometry is unnecessary for
    the hybrid-page heuristic.
    """
    page_area = float(page.rect.width * page.rect.height)
    if page_area <= 0:
        return 0.0
    image_area = 0.0
    seen = set()
    for image_info in page.get_images(full=True):
        xref = image_info[0]
        try:
            rects = page.get_image_rects(xref)
        except Exception:
            rects = []
        for rect in rects:
            clipped = rect & page.rect
            if clipped.is_empty:
                continue
            key = (round(clipped.x0, 2), round(clipped.y0, 2), round(clipped.x1, 2), round(clipped.y1, 2))
            if key in seen:
                continue
            seen.add(key)
            image_area += float(clipped.width * clipped.height)
    return max(0.0, min(1.0, image_area / page_area))


def ocr_page(page, width: float, height: float):
    # A 2x raster gives OCR enough resolution while coordinates are mapped back
    # into the original PDF coordinate system below.
    pix = page.get_pixmap(matrix=fitz.Matrix(OCR_RENDER_SCALE, OCR_RENDER_SCALE), alpha=False)
    image = Image.open(BytesIO(pix.tobytes("png")))
    data = pytesseract.image_to_data(image, output_type=Output.DICT)

    elements = []
    words = []
    confidences = []
    order = 0
    for i, raw_text in enumerate(data.get("text", [])):
        text = (raw_text or "").strip()
        if not text:
            continue
        try:
            conf_raw = float(data["conf"][i])
        except (ValueError, TypeError):
            conf_raw = -1.0
        if conf_raw < 0:
            continue

        left = float(data["left"][i])
        top = float(data["top"][i])
        box_w = float(data["width"][i])
        box_h = float(data["height"][i])
        x1 = left / image.width * width
        y1 = top / image.height * height
        x2 = (left + box_w) / image.width * width
        y2 = (top + box_h) / image.height * height
        nx1, ny1, nx2, ny2 = normalize_box(x1, y1, x2, y2, width, height)

        elements.append({
            "order": order,
            "element_type": "WORD",
            "extraction_source": "OCR",
            "text": text,
            "x1": x1, "y1": y1, "x2": x2, "y2": y2,
            "x1_normalized": nx1, "y1_normalized": ny1,
            "x2_normalized": nx2, "y2_normalized": ny2,
            "confidence": max(0.0, min(1.0, conf_raw / 100.0)),
            "block_number": int(data.get("block_num", [0])[i]),
            "line_number": int(data.get("line_num", [0])[i]),
            "word_number": int(data.get("word_num", [0])[i]),
        })
        words.append(text)
        confidences.append(max(0.0, min(1.0, conf_raw / 100.0)))
        order += 1

    text = pytesseract.image_to_string(image).strip()
    if not text and words:
        text = " ".join(words)
    avg_confidence = sum(confidences) / len(confidences) if confidences else 0.0
    return text, elements, avg_confidence


def normalize_line_for_compare(value: str) -> str:
    return re.sub(r"\W+", " ", value.lower()).strip()


def merge_hybrid_text(native_text: str, ocr_text: str) -> str:
    """Prefer the reconstructed OCR page, preserving native-only lines if OCR missed them."""
    if not ocr_text.strip():
        return native_text.strip()
    if not native_text.strip():
        return ocr_text.strip()

    ocr_norm = normalize_line_for_compare(ocr_text)
    extras = []
    for line in native_text.splitlines():
        line = line.strip()
        if not line:
            continue
        norm = normalize_line_for_compare(line)
        if norm and norm not in ocr_norm:
            extras.append(line)
    if not extras:
        return ocr_text.strip()
    return (ocr_text.strip() + "\n\n[NATIVE TEXT NOT RECOVERED BY OCR]\n" + "\n".join(extras)).strip()


def boxes_overlap(a: dict, b: dict) -> bool:
    ax1, ay1, ax2, ay2 = a["x1_normalized"], a["y1_normalized"], a["x2_normalized"], a["y2_normalized"]
    bx1, by1, bx2, by2 = b["x1_normalized"], b["y1_normalized"], b["x2_normalized"], b["y2_normalized"]
    ix1, iy1 = max(ax1, bx1), max(ay1, by1)
    ix2, iy2 = min(ax2, bx2), min(ay2, by2)
    if ix2 <= ix1 or iy2 <= iy1:
        return False
    inter = (ix2 - ix1) * (iy2 - iy1)
    a_area = max(1e-9, (ax2 - ax1) * (ay2 - ay1))
    b_area = max(1e-9, (bx2 - bx1) * (by2 - by1))
    return inter / min(a_area, b_area) >= 0.40


def merge_hybrid_elements(native_elements: list[dict], ocr_elements: list[dict]):
    """Keep OCR as the reconstructed page and add only native words OCR missed.

    This prevents a hybrid page from storing duplicate words at almost identical
    coordinates while still preserving exact native words that OCR failed to see.
    """
    merged = list(ocr_elements)
    for native in native_elements:
        ntext = normalize_line_for_compare(native["text"])
        duplicate = False
        for ocr in ocr_elements:
            if ntext == normalize_line_for_compare(ocr["text"]) and boxes_overlap(native, ocr):
                duplicate = True
                break
        if not duplicate:
            merged.append(native)

    merged.sort(key=lambda e: (round(e["y1_normalized"], 4), round(e["x1_normalized"], 4)))
    for order, element in enumerate(merged):
        element["order"] = order
    return merged


def should_run_ocr(native_word_count: int, image_area_ratio: float) -> bool:
    if native_word_count < MIN_NATIVE_WORDS:
        return True
    if image_area_ratio >= LARGE_IMAGE_AREA_RATIO and native_word_count < MIN_NATIVE_WORDS_WITH_LARGE_IMAGE:
        return True
    return False


@app.post("/v1/process")
async def process(file: UploadFile = File(...)):
    data = await file.read()
    if not data.startswith(b"%PDF-"):
        raise HTTPException(status_code=400, detail="Only valid PDF files are accepted")

    try:
        doc = fitz.open(stream=data, filetype="pdf")
    except Exception as exc:
        raise HTTPException(status_code=400, detail=f"Invalid PDF: {exc}")

    pages = []
    page_sources = []

    for idx, page in enumerate(doc):
        rect = page.rect
        width = float(rect.width)
        height = float(rect.height)
        native_text = page.get_text("text").strip()
        native_elements = native_words(page, width, height)
        native_word_count = len(native_elements)
        image_ratio = page_image_area_ratio(page)

        if should_run_ocr(native_word_count, image_ratio):
            ocr_text, ocr_elements, ocr_confidence = ocr_page(page, width, height)
            if native_word_count > 0:
                text = merge_hybrid_text(native_text, ocr_text)
                elements = merge_hybrid_elements(native_elements, ocr_elements)
                page_source = "HYBRID"
            else:
                text = ocr_text
                elements = ocr_elements
                page_source = "OCR"
            ocr_word_count = len(ocr_elements)
        else:
            text = native_text
            elements = native_elements
            page_source = "NATIVE_TEXT"
            ocr_word_count = 0
            ocr_confidence = None

        page_sources.append(page_source)
        pages.append({
            "page_number": idx + 1,
            "text": text,
            "width": width,
            "height": height,
            "extraction_source": page_source,
            "native_word_count": native_word_count,
            "ocr_word_count": ocr_word_count,
            "ocr_confidence": ocr_confidence,
            "image_area_ratio": image_ratio,
            "elements": elements,
        })

    unique_sources = set(page_sources)
    if unique_sources == {"NATIVE_TEXT"}:
        source_type = "DIGITAL_PDF"
    elif unique_sources == {"OCR"}:
        source_type = "SCANNED_PDF"
    else:
        source_type = "MIXED_PDF"

    return {
        "page_count": len(pages),
        "source_type": source_type,
        "layout_version": "v2-hybrid-ocr",
        "pages": pages,
    }


class BaselineSampleInput(BaseModel):
    document_id: str
    text: str
    label: str


class TextBaselineRequest(BaseModel):
    train_samples: list[BaselineSampleInput] = Field(min_length=1)
    eval_samples: list[BaselineSampleInput] = Field(min_length=1)
    configuration: dict[str, Any] = Field(default_factory=dict)


@app.post("/v1/classify/text-baseline")
def classify_text_baseline(request: TextBaselineRequest):
    try:
        result = run_text_baseline(
            [TextSample(document_id=s.document_id, text=s.text, label=s.label) for s in request.train_samples],
            [TextSample(document_id=s.document_id, text=s.text, label=s.label) for s in request.eval_samples],
            request.configuration,
        )
        return result
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc


class LayoutElementInput(BaseModel):
    page_number: int
    text: str
    x1_normalized: float
    y1_normalized: float
    x2_normalized: float
    y2_normalized: float


class LayoutSampleInput(BaseModel):
    document_id: str
    text: str
    label: str
    elements: list[LayoutElementInput] = Field(min_length=1)


class LayoutBaselineRequest(BaseModel):
    train_samples: list[LayoutSampleInput] = Field(min_length=1)
    eval_samples: list[LayoutSampleInput] = Field(min_length=1)
    configuration: dict[str, Any] = Field(default_factory=dict)


def _layout_sample(sample: LayoutSampleInput) -> LayoutSample:
    return LayoutSample(
        document_id=sample.document_id,
        text=sample.text,
        label=sample.label,
        elements=[
            LayoutElement(
                page_number=e.page_number,
                text=e.text,
                x1_normalized=e.x1_normalized,
                y1_normalized=e.y1_normalized,
                x2_normalized=e.x2_normalized,
                y2_normalized=e.y2_normalized,
            )
            for e in sample.elements
        ],
    )


@app.post("/v1/classify/layout-baseline")
def classify_layout_baseline(request: LayoutBaselineRequest):
    try:
        return run_layout_baseline(
            [_layout_sample(s) for s in request.train_samples],
            [_layout_sample(s) for s in request.eval_samples],
            request.configuration,
        )
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc


class MultimodalSampleInput(BaseModel):
    document_id: str
    filename: str
    pdf_base64: str
    label: str
    gemini_file_name: str = ""
    gemini_file_uri: str = ""
    gemini_file_expires_at: str = ""


class MultimodalClassificationRequest(BaseModel):
    eval_samples: list[MultimodalSampleInput] = Field(min_length=1)
    configuration: dict[str, Any] = Field(default_factory=dict)


@app.post("/v1/classify/multimodal-zero-shot")
def classify_multimodal_zero_shot(request: MultimodalClassificationRequest):
    import base64
    try:
        samples = [
            MultimodalSample(
                document_id=s.document_id,
                filename=s.filename,
                pdf_bytes=base64.b64decode(s.pdf_base64, validate=True),
                label=s.label,
                gemini_file_name=s.gemini_file_name,
                gemini_file_uri=s.gemini_file_uri,
                gemini_file_expires_at=s.gemini_file_expires_at,
            )
            for s in request.eval_samples
        ]
        return run_multimodal_zero_shot(samples, request.configuration)
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc
    except GeminiQuotaError as exc:
        raise HTTPException(
            status_code=429,
            detail={
                "code": "GEMINI_QUOTA_EXHAUSTED",
                "message": str(exc),
                "retry_after_seconds": exc.retry_after_seconds,
                "gemini_file": exc.file_info,
            },
        ) from exc
    except GeminiTransientError as exc:
        raise HTTPException(
            status_code=503,
            detail={
                "code": "GEMINI_TEMPORARILY_UNAVAILABLE",
                "message": str(exc),
                "retry_after_seconds": exc.retry_after_seconds,
                "gemini_file": exc.file_info,
            },
        ) from exc
    except RuntimeError as exc:
        raise HTTPException(status_code=502, detail=str(exc)) from exc


# EXP-004: deterministic text-only structured extraction baseline.
from text_extraction_baseline import ExtractionPage, ExtractionSample, run_text_extraction_baseline


class TextExtractionPageInput(BaseModel):
    page_number: int
    text: str


class TextExtractionSampleInput(BaseModel):
    document_id: str
    document_type: str
    pages: list[TextExtractionPageInput] = Field(min_length=1)
    fields: list[str] = Field(min_length=1)


class TextExtractionBaselineRequest(BaseModel):
    eval_samples: list[TextExtractionSampleInput] = Field(min_length=1)
    configuration: dict[str, Any] = Field(default_factory=dict)


@app.post("/v1/extract/text-baseline")
def extract_text_baseline(request: TextExtractionBaselineRequest):
    samples = [
        ExtractionSample(
            document_id=s.document_id,
            document_type=s.document_type,
            pages=[ExtractionPage(page_number=p.page_number, text=p.text) for p in s.pages],
            fields=s.fields,
        )
        for s in request.eval_samples
    ]
    return run_text_extraction_baseline(samples, request.configuration)


# EXP-005: deterministic layout-aware structured extraction baseline.
from layout_extraction_baseline import LayoutExtractionElement, LayoutExtractionSample, run_layout_extraction_baseline


class LayoutExtractionElementInput(BaseModel):
    page_number: int
    text: str
    x1_normalized: float
    y1_normalized: float
    x2_normalized: float
    y2_normalized: float
    block_number: int | None = None
    line_number: int | None = None
    word_number: int | None = None


class LayoutExtractionSampleInput(BaseModel):
    document_id: str
    document_type: str
    elements: list[LayoutExtractionElementInput] = Field(min_length=1)
    fields: list[str] = Field(min_length=1)


class LayoutExtractionBaselineRequest(BaseModel):
    eval_samples: list[LayoutExtractionSampleInput] = Field(min_length=1)
    configuration: dict[str, Any] = Field(default_factory=dict)


@app.post("/v1/extract/layout-baseline")
def extract_layout_baseline(request: LayoutExtractionBaselineRequest):
    samples = [
        LayoutExtractionSample(
            document_id=s.document_id,
            document_type=s.document_type,
            elements=[LayoutExtractionElement(**e.model_dump()) for e in s.elements],
            fields=s.fields,
        )
        for s in request.eval_samples
    ]
    return run_layout_extraction_baseline(samples, request.configuration)


# EXP-006: zero-shot multimodal structured extraction.
from multimodal_extraction import MultimodalExtractionSample, run_multimodal_extraction


class MultimodalExtractionSampleInput(BaseModel):
    document_id: str
    filename: str
    document_type: str
    fields: list[str] = Field(min_length=1)
    pdf_base64: str
    gemini_file_name: str = ""
    gemini_file_uri: str = ""
    gemini_file_expires_at: str = ""


class MultimodalExtractionRequest(BaseModel):
    eval_samples: list[MultimodalExtractionSampleInput] = Field(min_length=1)
    configuration: dict[str, Any] = Field(default_factory=dict)


@app.post("/v1/extract/multimodal-zero-shot")
def extract_multimodal_zero_shot(request: MultimodalExtractionRequest):
    import base64
    try:
        samples = [MultimodalExtractionSample(
            document_id=s.document_id,
            filename=s.filename,
            document_type=s.document_type,
            fields=s.fields,
            pdf_bytes=base64.b64decode(s.pdf_base64, validate=True),
            gemini_file_name=s.gemini_file_name,
            gemini_file_uri=s.gemini_file_uri,
            gemini_file_expires_at=s.gemini_file_expires_at,
        ) for s in request.eval_samples]
        return run_multimodal_extraction(samples, request.configuration)
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc
    except GeminiQuotaError as exc:
        raise HTTPException(status_code=429, detail={
            "code": "GEMINI_QUOTA_EXHAUSTED", "message": str(exc),
            "retry_after_seconds": exc.retry_after_seconds, "gemini_file": exc.file_info,
        }) from exc
    except GeminiTransientError as exc:
        raise HTTPException(status_code=503, detail={
            "code": "GEMINI_TEMPORARILY_UNAVAILABLE", "message": str(exc),
            "retry_after_seconds": exc.retry_after_seconds, "gemini_file": exc.file_info,
        }) from exc
    except RuntimeError as exc:
        raise HTTPException(status_code=502, detail=str(exc)) from exc


# Plain-language explanation experiment: grounded generation over frozen structured evidence.
from grounded_explanation import GroundedExplanationCase, run_grounded_explanations


class GroundedExplanationCaseInput(BaseModel):
    case_id: str
    scope: str
    title: str
    context: dict[str, Any]
    required_fact_ids: list[str] = Field(default_factory=list)
    allowed_action_ids: list[str] = Field(default_factory=list)


class GroundedExplanationRequest(BaseModel):
    cases: list[GroundedExplanationCaseInput] = Field(min_length=1)
    configuration: dict[str, Any] = Field(default_factory=dict)


@app.post("/v1/explain/grounded")
def explain_grounded(request: GroundedExplanationRequest):
    try:
        cases = [GroundedExplanationCase(
            case_id=c.case_id,
            scope=c.scope,
            title=c.title,
            context=c.context,
            required_fact_ids=c.required_fact_ids,
            allowed_action_ids=c.allowed_action_ids,
        ) for c in request.cases]
        return run_grounded_explanations(cases, request.configuration)
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc
    except GeminiQuotaError as exc:
        raise HTTPException(status_code=429, detail={
            "code": "GEMINI_QUOTA_EXHAUSTED", "message": str(exc),
            "retry_after_seconds": exc.retry_after_seconds,
        }) from exc
    except GeminiTransientError as exc:
        raise HTTPException(status_code=503, detail={
            "code": "GEMINI_TEMPORARILY_UNAVAILABLE", "message": str(exc),
            "retry_after_seconds": exc.retry_after_seconds,
        }) from exc
    except RuntimeError as exc:
        raise HTTPException(status_code=502, detail=str(exc)) from exc
