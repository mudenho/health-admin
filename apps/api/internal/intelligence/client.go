package intelligence

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"time"
)

type Client struct {
	baseURL string
	http    *http.Client
}

type ProcessResponse struct {
	PageCount     int    `json:"page_count"`
	SourceType    string `json:"source_type"`
	LayoutVersion string `json:"layout_version"`
	Pages         []Page `json:"pages"`
}

type Page struct {
	PageNumber       int       `json:"page_number"`
	Text             string    `json:"text"`
	Width            float64   `json:"width"`
	Height           float64   `json:"height"`
	ExtractionSource string    `json:"extraction_source"`
	Elements         []Element `json:"elements"`
}

type Element struct {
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
	Confidence       *float64 `json:"confidence"`
	BlockNumber      *int     `json:"block_number"`
	LineNumber       *int     `json:"line_number"`
	WordNumber       *int     `json:"word_number"`
}

func New(baseURL string) *Client {
	return &Client{baseURL: baseURL, http: &http.Client{Timeout: 90 * time.Second}}
}

func (c *Client) Process(ctx context.Context, filename string, r io.Reader) (*ProcessResponse, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(part, r); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/process", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("intelligence returned %s", resp.Status)
	}

	var out ProcessResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}
