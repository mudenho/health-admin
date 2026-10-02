from io import BytesIO
from fastapi import FastAPI, File, HTTPException, UploadFile
import fitz
import pytesseract
from PIL import Image

app = FastAPI(title="Health Admin Document Intelligence", version="0.1.0")

@app.get("/health")
def health():
    return {"status": "ok"}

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
        text = page.get_text("text").strip()
        if len(text) >= 20:
            native_pages += 1
        else:
            # OCR fallback for scanned/image-only pages.
            pix = page.get_pixmap(matrix=fitz.Matrix(2, 2), alpha=False)
            image = Image.open(BytesIO(pix.tobytes("png")))
            text = pytesseract.image_to_string(image).strip()
            ocr_pages += 1

        rect = page.rect
        pages.append({
            "page_number": idx + 1,
            "text": text,
            "width": float(rect.width),
            "height": float(rect.height),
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
        "pages": pages,
    }
