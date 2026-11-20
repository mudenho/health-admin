FROM python:3.12-slim
RUN apt-get update && apt-get install -y --no-install-recommends tesseract-ocr && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt
COPY main.py baseline.py layout_baseline.py multimodal_classifier.py text_extraction_baseline.py layout_extraction_baseline.py multimodal_extraction.py grounded_explanation.py ./
EXPOSE 7002
CMD ["uvicorn", "main:app", "--host", "0.0.0.0", "--port", "7002"]
