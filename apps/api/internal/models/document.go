package models

import "time"

type Document struct {
	ID               string    `json:"id"`
	OriginalFilename string    `json:"original_filename"`
	StorageKey       string    `json:"-"`
	MimeType         string    `json:"mime_type"`
	FileSize         int64     `json:"file_size"`
	SHA256           string    `json:"sha256"`
	PageCount        *int      `json:"page_count,omitempty"`
	SourceType       string    `json:"source_type"`
	ProcessingStatus string    `json:"processing_status"`
	ErrorMessage     *string   `json:"error_message,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type DocumentPage struct {
	PageNumber       int      `json:"page_number"`
	Text             string   `json:"text"`
	Width            float64  `json:"width,omitempty"`
	Height           float64  `json:"height,omitempty"`
	ExtractionSource *string  `json:"extraction_source,omitempty"`
	NativeWordCount  *int     `json:"native_word_count,omitempty"`
	OCRWordCount     *int     `json:"ocr_word_count,omitempty"`
	OCRConfidence    *float64 `json:"ocr_confidence,omitempty"`
	ImageAreaRatio   *float64 `json:"image_area_ratio,omitempty"`
}

type DocumentElement struct {
	ID               string   `json:"id"`
	PageNumber       int      `json:"page_number"`
	Order            int      `json:"order"`
	ElementType      string   `json:"element_type"`
	ExtractionSource string   `json:"extraction_source"`
	Text             string   `json:"text"`
	X1               float64  `json:"x1"`
	Y1               float64  `json:"y1"`
	X2               float64  `json:"x2"`
	Y2               float64  `json:"y2"`
	X1Normalized     float64  `json:"x1_normalized"`
	Y1Normalized     float64  `json:"y1_normalized"`
	X2Normalized     float64  `json:"x2_normalized"`
	Y2Normalized     float64  `json:"y2_normalized"`
	Confidence       *float64 `json:"confidence,omitempty"`
	BlockNumber      *int     `json:"block_number,omitempty"`
	LineNumber       *int     `json:"line_number,omitempty"`
	WordNumber       *int     `json:"word_number,omitempty"`
}
