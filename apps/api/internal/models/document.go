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
	PageNumber int     `json:"page_number"`
	Text       string  `json:"text"`
	Width      float64 `json:"width,omitempty"`
	Height     float64 `json:"height,omitempty"`
}
