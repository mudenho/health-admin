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

type HTTPError struct {
	StatusCode int
	Body       []byte
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("intelligence service returned HTTP %d: %s", e.StatusCode, string(e.Body))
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
	NativeWordCount  int       `json:"native_word_count"`
	OCRWordCount     int       `json:"ocr_word_count"`
	OCRConfidence    *float64  `json:"ocr_confidence"`
	ImageAreaRatio   float64   `json:"image_area_ratio"`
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
	return &Client{baseURL: baseURL, http: &http.Client{Timeout: 30 * time.Minute}}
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

type BaselineSample struct {
	DocumentID string `json:"document_id"`
	Text       string `json:"text"`
	Label      string `json:"label"`
}

type TextBaselineRequest struct {
	TrainSamples  []BaselineSample `json:"train_samples"`
	EvalSamples   []BaselineSample `json:"eval_samples"`
	Configuration map[string]any   `json:"configuration"`
}

type TextBaselinePrediction struct {
	DocumentID     string  `json:"document_id"`
	ActualClass    string  `json:"actual_class"`
	PredictedClass string  `json:"predicted_class"`
	Confidence     float64 `json:"confidence"`
	Correct        bool    `json:"correct"`
	Reason         string  `json:"reason"`
}

type TextBaselineEvaluation struct {
	SampleCount     int                       `json:"sample_count"`
	ClassCounts     map[string]int            `json:"class_counts"`
	Accuracy        float64                   `json:"accuracy"`
	MacroPrecision  float64                   `json:"macro_precision"`
	MacroRecall     float64                   `json:"macro_recall"`
	MacroF1         float64                   `json:"macro_f1"`
	LabelOrder      []string                  `json:"label_order"`
	ConfusionMatrix [][]int                   `json:"confusion_matrix"`
	PerClass        map[string]map[string]any `json:"per_class"`
}

type TextBaselineResponse struct {
	Model    map[string]any `json:"model"`
	Training struct {
		SampleCount int            `json:"sample_count"`
		ClassCounts map[string]int `json:"class_counts"`
	} `json:"training"`
	Evaluation  TextBaselineEvaluation   `json:"evaluation"`
	Predictions []TextBaselinePrediction `json:"predictions"`
}

func (c *Client) RunTextBaseline(ctx context.Context, in TextBaselineRequest) (*TextBaselineResponse, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/classify/text-baseline", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("intelligence baseline returned %s: %s", resp.Status, string(b))
	}
	var out TextBaselineResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

type LayoutElement struct {
	PageNumber   int     `json:"page_number"`
	Text         string  `json:"text"`
	X1Normalized float64 `json:"x1_normalized"`
	Y1Normalized float64 `json:"y1_normalized"`
	X2Normalized float64 `json:"x2_normalized"`
	Y2Normalized float64 `json:"y2_normalized"`
}

type LayoutBaselineSample struct {
	DocumentID string          `json:"document_id"`
	Text       string          `json:"text"`
	Label      string          `json:"label"`
	Elements   []LayoutElement `json:"elements"`
}

type LayoutBaselineRequest struct {
	TrainSamples  []LayoutBaselineSample `json:"train_samples"`
	EvalSamples   []LayoutBaselineSample `json:"eval_samples"`
	Configuration map[string]any         `json:"configuration"`
}

func (c *Client) RunLayoutBaseline(ctx context.Context, in LayoutBaselineRequest) (*TextBaselineResponse, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/classify/layout-baseline", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("intelligence layout baseline returned %s: %s", resp.Status, string(b))
	}
	var out TextBaselineResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

type MultimodalSample struct {
	DocumentID          string `json:"document_id"`
	Filename            string `json:"filename"`
	PDFBase64           string `json:"pdf_base64"`
	Label               string `json:"label"`
	GeminiFileName      string `json:"gemini_file_name,omitempty"`
	GeminiFileURI       string `json:"gemini_file_uri,omitempty"`
	GeminiFileExpiresAt string `json:"gemini_file_expires_at,omitempty"`
}

type MultimodalClassificationRequest struct {
	EvalSamples   []MultimodalSample `json:"eval_samples"`
	Configuration map[string]any     `json:"configuration"`
}

func (c *Client) RunMultimodalZeroShot(ctx context.Context, in MultimodalClassificationRequest) (*TextBaselineResponse, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/classify/multimodal-zero-shot", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
		return nil, &HTTPError{StatusCode: resp.StatusCode, Body: b}
	}
	var out TextBaselineResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

type TextExtractionPage struct {
	PageNumber int    `json:"page_number"`
	Text       string `json:"text"`
}

type TextExtractionSample struct {
	DocumentID   string               `json:"document_id"`
	DocumentType string               `json:"document_type"`
	Pages        []TextExtractionPage `json:"pages"`
	Fields       []string             `json:"fields"`
}

type TextExtractionRequest struct {
	EvalSamples   []TextExtractionSample `json:"eval_samples"`
	Configuration map[string]any         `json:"configuration"`
}

type TextExtractionPrediction struct {
	DocumentID      string   `json:"document_id"`
	DocumentType    string   `json:"document_type"`
	FieldName       string   `json:"field_name"`
	PredictedState  string   `json:"predicted_state"`
	RawValue        string   `json:"raw_value"`
	NormalizedValue string   `json:"normalized_value"`
	PageNumber      *int     `json:"page_number"`
	EvidenceText    string   `json:"evidence_text"`
	Confidence      *float64 `json:"confidence"`
}

type TextExtractionResponse struct {
	Pipeline    map[string]any             `json:"pipeline"`
	Predictions []TextExtractionPrediction `json:"predictions"`
}

func (c *Client) RunTextExtractionBaseline(ctx context.Context, in TextExtractionRequest) (*TextExtractionResponse, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/extract/text-baseline", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
		return nil, fmt.Errorf("intelligence text extraction baseline returned %s: %s", resp.Status, string(b))
	}
	var out TextExtractionResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

type LayoutExtractionElement struct {
	PageNumber   int     `json:"page_number"`
	Text         string  `json:"text"`
	X1Normalized float64 `json:"x1_normalized"`
	Y1Normalized float64 `json:"y1_normalized"`
	X2Normalized float64 `json:"x2_normalized"`
	Y2Normalized float64 `json:"y2_normalized"`
	BlockNumber  *int    `json:"block_number"`
	LineNumber   *int    `json:"line_number"`
	WordNumber   *int    `json:"word_number"`
}

type LayoutExtractionSample struct {
	DocumentID   string                    `json:"document_id"`
	DocumentType string                    `json:"document_type"`
	Elements     []LayoutExtractionElement `json:"elements"`
	Fields       []string                  `json:"fields"`
}

type LayoutExtractionRequest struct {
	EvalSamples   []LayoutExtractionSample `json:"eval_samples"`
	Configuration map[string]any           `json:"configuration"`
}

func (c *Client) RunLayoutExtractionBaseline(ctx context.Context, in LayoutExtractionRequest) (*TextExtractionResponse, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/extract/layout-baseline", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
		return nil, fmt.Errorf("intelligence layout extraction baseline returned %s: %s", resp.Status, string(b))
	}
	var out TextExtractionResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

type MultimodalExtractionSample struct {
	DocumentID          string   `json:"document_id"`
	Filename            string   `json:"filename"`
	DocumentType        string   `json:"document_type"`
	Fields              []string `json:"fields"`
	PDFBase64           string   `json:"pdf_base64"`
	GeminiFileName      string   `json:"gemini_file_name,omitempty"`
	GeminiFileURI       string   `json:"gemini_file_uri,omitempty"`
	GeminiFileExpiresAt string   `json:"gemini_file_expires_at,omitempty"`
}

type MultimodalExtractionRequest struct {
	EvalSamples   []MultimodalExtractionSample `json:"eval_samples"`
	Configuration map[string]any               `json:"configuration"`
}

func (c *Client) RunMultimodalExtraction(ctx context.Context, in MultimodalExtractionRequest) (*TextExtractionResponse, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/extract/multimodal-zero-shot", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
		return nil, &HTTPError{StatusCode: resp.StatusCode, Body: b}
	}
	var out TextExtractionResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

type GroundedExplanationCase struct {
	CaseID           string         `json:"case_id"`
	Scope            string         `json:"scope"`
	Title            string         `json:"title"`
	Context          map[string]any `json:"context"`
	RequiredFactIDs  []string       `json:"required_fact_ids"`
	AllowedActionIDs []string       `json:"allowed_action_ids"`
}

type GroundedExplanationRequest struct {
	Cases         []GroundedExplanationCase `json:"cases"`
	Configuration map[string]any            `json:"configuration"`
}

type GroundedExplanationResult struct {
	CaseID        string         `json:"case_id"`
	Model         string         `json:"model"`
	PromptVersion string         `json:"prompt_version"`
	Output        map[string]any `json:"output"`
	Usage         map[string]any `json:"usage"`
}

type GroundedExplanationResponse struct {
	Method        string                      `json:"method"`
	PromptVersion string                      `json:"prompt_version"`
	Model         string                      `json:"model"`
	Results       []GroundedExplanationResult `json:"results"`
}

func (c *Client) RunGroundedExplanations(ctx context.Context, in GroundedExplanationRequest) (*GroundedExplanationResponse, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/explain/grounded", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
		return nil, &HTTPError{StatusCode: resp.StatusCode, Body: b}
	}
	var out GroundedExplanationResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}
