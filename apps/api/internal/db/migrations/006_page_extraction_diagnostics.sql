CREATE TABLE IF NOT EXISTS document_page_diagnostics (
    document_id CHAR(36) NOT NULL,
    page_number INT UNSIGNED NOT NULL,
    extraction_source ENUM('NATIVE_TEXT','OCR','HYBRID') NOT NULL,
    native_word_count INT UNSIGNED NOT NULL DEFAULT 0,
    ocr_word_count INT UNSIGNED NOT NULL DEFAULT 0,
    ocr_confidence DECIMAL(8,6) NULL,
    image_area_ratio DECIMAL(8,6) NOT NULL DEFAULT 0,
    created_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (document_id, page_number),
    CONSTRAINT fk_page_diagnostics_document FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE CASCADE
);
