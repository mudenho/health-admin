from io import BytesIO
from fastapi import FastAPI, File, HTTPException, UploadFile
import fitz
import pytesseract
from pytesseract import Output
from PIL import Image
from pydantic import BaseModel, Field
from typing import Any

from baseline import TextSample, run_text_baseline

app = FastAPI(title="Health Admin Document Intelligence", version="0.3.0")


@app.get("/health")
def health():
    return {"status": "ok"}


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


def ocr_page(page, width: float, height: float):
    # A 2x raster gives OCR enough resolution while coordinates are mapped back
    # into the original PDF coordinate system below.
    pix = page.get_pixmap(matrix=fitz.Matrix(2, 2), alpha=False)
    image = Image.open(BytesIO(pix.tobytes("png")))
    data = pytesseract.image_to_data(image, output_type=Output.DICT)

    elements = []
    words = []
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
        order += 1

    # Keep pytesseract's normal textual reconstruction for the existing text baseline.
    text = pytesseract.image_to_string(image).strip()
    if not text and words:
        text = " ".join(words)
    return text, elements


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
    native_pages = 0
    ocr_pages = 0

    for idx, page in enumerate(doc):
        rect = page.rect
        width = float(rect.width)
        height = float(rect.height)
        native_text = page.get_text("text").strip()

        if len(native_text) >= 20:
            text = native_text
            elements = native_words(page, width, height)
            page_source = "NATIVE_TEXT"
            native_pages += 1
        else:
            text, elements = ocr_page(page, width, height)
            page_source = "OCR"
            ocr_pages += 1

        pages.append({
            "page_number": idx + 1,
            "text": text,
            "width": width,
            "height": height,
            "extraction_source": page_source,
            "elements": elements,
        })

    if native_pages and ocr_pages:
        source_type = "MIXED_PDF"
    elif native_pages:
        source_type = "DIGITAL_PDF"
    else:
        source_type = "SCANNED_PDF"

    return {
        "page_count": len(pages),
        "source_type": source_type,
        "layout_version": "v1",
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
