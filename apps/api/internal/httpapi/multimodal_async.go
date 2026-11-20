package httpapi

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"time"

	"health-admin/apps/api/internal/intelligence"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

var (
	errExperimentNotFound = errors.New("experiment not found")
	errWrongPipeline      = errors.New("experiment pipeline must be multimodal_zero_shot")
	errExperimentBusy     = errors.New("experiment is already queued or running")
	errExperimentStopped  = errors.New("experiment has been stopped")
	errNoEvalSamples      = errors.New("no ready evaluation documents")
)

type multimodalJobRow struct {
	ID                   string
	DocumentID           string
	Filename             string
	StorageKey           string
	ActualClass          string
	Split                string
	AttemptCount         int
	ProviderAttemptCount int
	ProviderAttemptDay   sql.NullTime
	GeminiFileName       string
	GeminiFileURI        string
	GeminiFileExpiresAt  sql.NullTime
}

type multimodalPauseKind string

const (
	pauseNone      multimodalPauseKind = ""
	pauseQuota     multimodalPauseKind = "quota"
	pauseTransient multimodalPauseKind = "transient"
	pauseProvider  multimodalPauseKind = "provider"
)

func writeMultimodalQueueError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errExperimentNotFound):
		c.JSON(404, gin.H{"error": err.Error()})
	case errors.Is(err, errWrongPipeline), errors.Is(err, errNoEvalSamples):
		c.JSON(422, gin.H{"error": err.Error()})
	case errors.Is(err, errExperimentBusy), errors.Is(err, errExperimentStopped):
		c.JSON(409, gin.H{"error": err.Error()})
	default:
		c.JSON(500, gin.H{"error": err.Error()})
	}
}

func (s *Server) queueMultimodalExperiment(ctx context.Context, experimentID, split string, retryOnly bool) (gin.H, error) {
	var datasetID, status, pipeline string
	if err := s.db.QueryRowContext(ctx, `SELECT dataset_id,status,pipeline_name FROM experiments WHERE id=?`, experimentID).Scan(&datasetID, &status, &pipeline); err != nil {
		if err == sql.ErrNoRows {
			return nil, errExperimentNotFound
		}
		return nil, fmt.Errorf("database query failed: %w", err)
	}
	if pipeline != "multimodal_zero_shot" {
		return nil, errWrongPipeline
	}
	if status == "STOPPED" {
		return nil, errExperimentStopped
	}
	if !retryOnly && (status == "QUEUED" || status == "RUNNING" || status == "WAITING_FOR_QUOTA" || status == "WAITING_FOR_RETRY" || status == "WAITING_FOR_PROVIDER") {
		return nil, errExperimentBusy
	}

	samples, err := s.loadMultimodalClassificationSamples(ctx, datasetID, split)
	if err != nil {
		return nil, fmt.Errorf("failed to load evaluation samples: %w", err)
	}
	if len(samples) == 0 {
		return nil, errNoEvalSamples
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if retryOnly {
		if _, err = tx.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PENDING',attempt_count=0,last_error=NULL,next_retry_at=NULL,started_at=NULL,completed_at=NULL WHERE experiment_id=? AND status IN ('FAILED','PROCESSING','RETRY_SCHEDULED','DEFERRED_PROVIDER_ERROR')`, experimentID); err != nil {
			return nil, err
		}
	} else {
		for _, sample := range samples {
			if _, err = tx.ExecContext(ctx, `INSERT INTO multimodal_experiment_jobs (id,experiment_id,document_id,split,actual_class,status) VALUES (?,?,?,?,?,'PENDING') ON DUPLICATE KEY UPDATE split=VALUES(split),actual_class=VALUES(actual_class),status=CASE WHEN status='COMPLETED' THEN 'COMPLETED' WHEN status='RATE_LIMITED' THEN 'RATE_LIMITED' WHEN status='RETRY_SCHEDULED' THEN 'RETRY_SCHEDULED' WHEN status='DEFERRED_PROVIDER_ERROR' THEN 'DEFERRED_PROVIDER_ERROR' ELSE 'PENDING' END,last_error=CASE WHEN status IN ('COMPLETED','RATE_LIMITED','RETRY_SCHEDULED','DEFERRED_PROVIDER_ERROR') THEN last_error ELSE NULL END,next_retry_at=IF(status IN ('RATE_LIMITED','RETRY_SCHEDULED'),next_retry_at,NULL),attempt_count=CASE WHEN status IN ('COMPLETED','RATE_LIMITED','RETRY_SCHEDULED','DEFERRED_PROVIDER_ERROR') THEN attempt_count ELSE 0 END,started_at=IF(status='COMPLETED',started_at,NULL),completed_at=IF(status='COMPLETED',completed_at,NULL)`, uuid.NewString(), experimentID, sample.DocumentID, split, sample.Label); err != nil {
				return nil, err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE experiments SET status='QUEUED',started_at=COALESCE(started_at,NOW(6)),completed_at=NULL,provider_failure_streak=0,provider_pause_count=0,provider_next_retry_at=NULL WHERE id=?`, experimentID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return s.multimodalProgress(ctx, experimentID)
}

func (s *Server) getMultimodalProgress(c *gin.Context) {
	progress, err := s.multimodalProgress(c.Request.Context(), c.Param("id"))
	if err != nil {
		if errors.Is(err, errExperimentNotFound) {
			c.JSON(404, gin.H{"error": err.Error()})
		} else {
			c.JSON(500, gin.H{"error": err.Error()})
		}
		return
	}
	c.JSON(200, progress)
}

func (s *Server) retryMultimodalFailures(c *gin.Context) {
	var split string
	err := s.db.QueryRowContext(c, `SELECT split FROM multimodal_experiment_jobs WHERE experiment_id=? ORDER BY created_at LIMIT 1`, c.Param("id")).Scan(&split)
	if err == sql.ErrNoRows {
		c.JSON(422, gin.H{"error": "experiment has no multimodal jobs to retry"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	progress, err := s.queueMultimodalExperiment(c.Request.Context(), c.Param("id"), split, true)
	if err != nil {
		writeMultimodalQueueError(c, err)
		return
	}
	go s.processMultimodalExperiment(context.Background(), c.Param("id"))
	c.JSON(202, progress)
}

func (s *Server) resetMultimodalProviderSession(c *gin.Context) {
	experimentID := c.Param("id")
	ctx := c.Request.Context()
	var pipeline, experimentStatus string
	if err := s.db.QueryRowContext(ctx, `SELECT pipeline_name,status FROM experiments WHERE id=?`, experimentID).Scan(&pipeline, &experimentStatus); err != nil {
		if err == sql.ErrNoRows {
			c.JSON(404, gin.H{"error": "experiment not found"})
			return
		}
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	if pipeline != "multimodal_zero_shot" {
		c.JSON(422, gin.H{"error": "experiment pipeline must be multimodal_zero_shot"})
		return
	}
	if experimentStatus == "STOPPED" {
		c.JSON(409, gin.H{"error": "stopped experiment cannot be reset"})
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	defer tx.Rollback()
	// A different API key/project cannot safely reuse Files API resources created
	// under the previous credentials. Preserve COMPLETED predictions only.
	if _, err = tx.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PENDING',attempt_count=0,provider_attempt_count=0,provider_attempt_day=UTC_DATE(),last_error=NULL,next_retry_at=NULL,gemini_file_name=NULL,gemini_file_uri=NULL,gemini_file_expires_at=NULL,started_at=NULL,completed_at=NULL WHERE experiment_id=? AND status<>'COMPLETED'`, experimentID); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE experiments SET status='QUEUED',completed_at=NULL,provider_failure_streak=0,provider_pause_count=0,provider_next_retry_at=NULL WHERE id=?`, experimentID); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	if err = tx.Commit(); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	go s.processMultimodalExperiment(context.Background(), experimentID)
	progress, _ := s.multimodalProgress(context.Background(), experimentID)
	c.JSON(http.StatusAccepted, progress)
}

func (s *Server) multimodalProgress(ctx context.Context, experimentID string) (gin.H, error) {
	var experimentStatus string
	var providerNextRetry sql.NullTime
	var providerPauseCount int
	if err := s.db.QueryRowContext(ctx, `SELECT status,provider_next_retry_at,provider_pause_count FROM experiments WHERE id=?`, experimentID).Scan(&experimentStatus, &providerNextRetry, &providerPauseCount); err != nil {
		if err == sql.ErrNoRows {
			return nil, errExperimentNotFound
		}
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT j.document_id,d.original_filename,j.status,j.attempt_count,COALESCE(j.predicted_class,''),j.confidence,COALESCE(j.last_error,''),j.next_retry_at,j.provider_attempt_count,j.provider_attempt_day FROM multimodal_experiment_jobs j JOIN documents d ON d.id=j.document_id WHERE j.experiment_id=? ORDER BY d.original_filename`, experimentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{"PENDING": 0, "PROCESSING": 0, "RATE_LIMITED": 0, "RETRY_SCHEDULED": 0, "DEFERRED_PROVIDER_ERROR": 0, "COMPLETED": 0, "FAILED": 0, "CANCELLED": 0}
	jobs := []gin.H{}
	for rows.Next() {
		var docID, filename, status, pred, errorMsg string
		var attempts int
		var conf sql.NullFloat64
		var nextRetry, providerAttemptDay sql.NullTime
		var providerAttempts int
		if err := rows.Scan(&docID, &filename, &status, &attempts, &pred, &conf, &errorMsg, &nextRetry, &providerAttempts, &providerAttemptDay); err != nil {
			return nil, err
		}
		counts[status]++
		item := gin.H{"document_id": docID, "filename": filename, "status": status, "attempt_count": attempts, "provider_attempt_count": providerAttempts}
		if pred != "" {
			item["predicted_class"] = pred
		}
		if conf.Valid {
			item["confidence"] = conf.Float64
		}
		if errorMsg != "" {
			item["error"] = errorMsg
		}
		if nextRetry.Valid {
			item["next_retry_at"] = nextRetry.Time.UTC().Format(time.RFC3339)
		}
		if providerAttemptDay.Valid {
			item["provider_attempt_day"] = providerAttemptDay.Time.UTC().Format("2006-01-02")
		}
		jobs = append(jobs, item)
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	evaluationSplit := ""
	_ = s.db.QueryRowContext(ctx, `SELECT split FROM multimodal_experiment_jobs WHERE experiment_id=? LIMIT 1`, experimentID).Scan(&evaluationSplit)
	out := gin.H{"experiment_id": experimentID, "evaluation_split": evaluationSplit, "status": experimentStatus, "total": total, "pending": counts["PENDING"], "processing": counts["PROCESSING"], "rate_limited": counts["RATE_LIMITED"], "retry_scheduled": counts["RETRY_SCHEDULED"], "deferred_provider": counts["DEFERRED_PROVIDER_ERROR"], "completed": counts["COMPLETED"], "failed": counts["FAILED"], "cancelled": counts["CANCELLED"], "provider_pause_count": providerPauseCount, "jobs": jobs}
	if providerNextRetry.Valid {
		out["provider_next_retry_at"] = providerNextRetry.Time.UTC().Format(time.RFC3339)
	}
	return out, rows.Err()
}

func (s *Server) processMultimodalExperiment(ctx context.Context, experimentID string) {
	// Claim the experiment. Quota-aware multimodal execution is intentionally
	// single-worker: quota is shared at the project/model level, so once one
	// document is rate-limited there is no value in sending the rest.
	res, err := s.db.ExecContext(ctx, `UPDATE experiments SET status='RUNNING' WHERE id=? AND status='QUEUED'`, experimentID)
	if err != nil {
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return
	}
	var cfgBytes []byte
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(configuration_json,JSON_OBJECT()) FROM experiments WHERE id=?`, experimentID).Scan(&cfgBytes); err != nil {
		s.markMultimodalExperimentFailed(ctx, experimentID, err)
		return
	}
	cfg := map[string]any{}
	_ = json.Unmarshal(cfgBytes, &cfg)

	// Prefer never-attempted/pending documents before provider-deferred ones. If no
	// pending work remains, promote one eligible deferred document so a single PDF
	// can never monopolize the daily request budget.
	var pendingCount int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM multimodal_experiment_jobs WHERE experiment_id=? AND status='PENDING'`, experimentID).Scan(&pendingCount)
	if pendingCount == 0 {
		_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET provider_attempt_count=0,provider_attempt_day=UTC_DATE() WHERE experiment_id=? AND status='DEFERRED_PROVIDER_ERROR' AND (provider_attempt_day IS NULL OR provider_attempt_day<UTC_DATE())`, experimentID)
		_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PENDING',last_error=CONCAT(COALESCE(last_error,''),' Retrying after other pending documents.'),next_retry_at=NULL WHERE experiment_id=? AND status='DEFERRED_PROVIDER_ERROR' AND provider_attempt_count<3 ORDER BY provider_attempt_count ASC, created_at ASC LIMIT 1`, experimentID)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT j.id,j.document_id,d.original_filename,d.storage_key,j.actual_class,j.split,j.attempt_count,j.provider_attempt_count,j.provider_attempt_day,COALESCE(j.gemini_file_name,''),COALESCE(j.gemini_file_uri,''),j.gemini_file_expires_at FROM multimodal_experiment_jobs j JOIN documents d ON d.id=j.document_id WHERE j.experiment_id=? AND j.status='PENDING' ORDER BY j.provider_attempt_count ASC,d.original_filename`, experimentID)
	if err != nil {
		s.markMultimodalExperimentFailed(ctx, experimentID, err)
		return
	}
	var jobs []multimodalJobRow
	for rows.Next() {
		var j multimodalJobRow
		if err := rows.Scan(&j.ID, &j.DocumentID, &j.Filename, &j.StorageKey, &j.ActualClass, &j.Split, &j.AttemptCount, &j.ProviderAttemptCount, &j.ProviderAttemptDay, &j.GeminiFileName, &j.GeminiFileURI, &j.GeminiFileExpiresAt); err == nil {
			jobs = append(jobs, j)
		}
	}
	rows.Close()

	for _, job := range jobs {
		pause, retryAt := s.processOneMultimodalJob(ctx, experimentID, job, cfg)
		switch pause {
		case pauseQuota:
			_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='WAITING_FOR_QUOTA',completed_at=NULL WHERE id=?`, experimentID)
			s.scheduleMultimodalResume(experimentID, retryAt, "RATE_LIMITED", "WAITING_FOR_QUOTA")
			return
		case pauseTransient:
			_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='WAITING_FOR_RETRY',completed_at=NULL WHERE id=?`, experimentID)
			s.scheduleMultimodalResume(experimentID, retryAt, "RETRY_SCHEDULED", "WAITING_FOR_RETRY")
			return
		case pauseProvider:
			_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='WAITING_FOR_PROVIDER',completed_at=NULL WHERE id=?`, experimentID)
			s.scheduleProviderResume(experimentID, retryAt)
			return
		}
	}
	s.finalizeMultimodalExperiment(ctx, experimentID, cfg)
}

func (s *Server) processOneMultimodalJob(ctx context.Context, experimentID string, job multimodalJobRow, cfg map[string]any) (multimodalPauseKind, time.Time) {
	const maxAttempts = 4
	attempt := job.AttemptCount + 1
	if attempt > maxAttempts {
		s.recordMultimodalJobError(ctx, job.ID, fmt.Errorf("multimodal retry budget exhausted"), true)
		return pauseNone, time.Time{}
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PROCESSING',attempt_count=attempt_count+1,started_at=COALESCE(started_at,NOW(6)),last_error=NULL,next_retry_at=NULL WHERE id=?`, job.ID)

	r, err := s.store.Get(ctx, job.StorageKey)
	if err != nil {
		s.recordMultimodalJobError(ctx, job.ID, err, attempt >= maxAttempts)
		return pauseNone, time.Time{}
	}
	data, readErr := io.ReadAll(io.LimitReader(r, s.cfg.MaxUploadBytes+1))
	_ = r.Close()
	if readErr != nil {
		err = readErr
	} else if int64(len(data)) > s.cfg.MaxUploadBytes {
		err = fmt.Errorf("document exceeds configured upload limit")
	}
	if err != nil {
		s.recordMultimodalJobError(ctx, job.ID, err, attempt >= maxAttempts)
		return pauseNone, time.Time{}
	}

	expiresAt := ""
	if job.GeminiFileExpiresAt.Valid {
		expiresAt = job.GeminiFileExpiresAt.Time.UTC().Format(time.RFC3339Nano)
		// Do not reuse an expired/near-expired Gemini file.
		if time.Until(job.GeminiFileExpiresAt.Time) < time.Minute {
			job.GeminiFileName, job.GeminiFileURI, expiresAt = "", "", ""
		}
	}
	req := intelligence.MultimodalClassificationRequest{Configuration: cfg, EvalSamples: []intelligence.MultimodalSample{{
		DocumentID: job.DocumentID, Filename: job.Filename, PDFBase64: base64.StdEncoding.EncodeToString(data), Label: job.ActualClass,
		GeminiFileName: job.GeminiFileName, GeminiFileURI: job.GeminiFileURI, GeminiFileExpiresAt: expiresAt,
	}}}
	callCtx, cancel := context.WithTimeout(ctx, 360*time.Second)
	result, callErr := s.intel.RunMultimodalZeroShot(callCtx, req)
	cancel()
	err = callErr

	if retryAfter, message, fileMeta, ok := multimodalQuotaRetry(err); ok {
		retryAt := time.Now().UTC().Add(maxDuration(retryAfter, 5*time.Second))
		message = truncateMultimodalError(message)
		_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='RATE_LIMITED',attempt_count=IF(attempt_count>0,attempt_count-1,0),last_error=?,next_retry_at=?,gemini_file_name=?,gemini_file_uri=?,gemini_file_expires_at=?,completed_at=NULL WHERE id=?`, message, retryAt, fileMeta.Name, fileMeta.URI, fileMeta.ExpiresAt, job.ID)
		return pauseQuota, retryAt
	}
	if _, message, fileMeta, ok := multimodalTransientRetry(err, attempt); ok {
		message = truncateMultimodalError(message)
		providerAttempts := s.recordProviderDocumentFailure(ctx, job.ID, message, fileMeta)
		providerPause, providerRetryAt := s.recordProviderTransientFailure(ctx, experimentID)
		// Always rotate this document out of the active queue after a provider
		// transient. It may be retried only after other PENDING documents have
		// had a chance, and at most three provider attempts per UTC quota day.
		if providerAttempts >= 3 {
			_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET last_error=CONCAT(COALESCE(last_error,''),' Provider attempt cap reached for this UTC quota day.') WHERE id=?`, job.ID)
		}
		if providerPause {
			return pauseProvider, providerRetryAt
		}
		return pauseNone, time.Time{}
	}

	if err == nil && len(result.Predictions) > 0 {
		p := result.Predictions[0]
		_, err = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='COMPLETED',predicted_class=?,confidence=?,last_error=NULL,next_retry_at=NULL,gemini_file_name=NULL,gemini_file_uri=NULL,gemini_file_expires_at=NULL,completed_at=NOW(6) WHERE id=?`, p.PredictedClass, p.Confidence, job.ID)
		if err == nil {
			if job.Split == "TEST" {
				_, err = s.db.ExecContext(ctx, `INSERT INTO final_test_classification_results (id,experiment_id,document_id,actual_class,predicted_class,confidence,correct) VALUES (?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE actual_class=VALUES(actual_class),predicted_class=VALUES(predicted_class),confidence=VALUES(confidence),correct=VALUES(correct),created_at=CURRENT_TIMESTAMP(6)`, uuid.NewString(), experimentID, job.DocumentID, p.ActualClass, p.PredictedClass, p.Confidence, p.Correct)
			} else {
				_, err = s.db.ExecContext(ctx, `INSERT INTO classification_results (id,experiment_id,document_id,split,actual_class,predicted_class,confidence,correct) VALUES (?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE split=VALUES(split),actual_class=VALUES(actual_class),predicted_class=VALUES(predicted_class),confidence=VALUES(confidence),correct=VALUES(correct),created_at=CURRENT_TIMESTAMP(6)`, uuid.NewString(), experimentID, job.DocumentID, job.Split, p.ActualClass, p.PredictedClass, p.Confidence, p.Correct)
			}
		}
		if err == nil {
			_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET provider_failure_streak=0,provider_pause_count=0,provider_next_retry_at=NULL WHERE id=?`, experimentID)
			return pauseNone, time.Time{}
		}
	}
	if err == nil {
		err = fmt.Errorf("multimodal classifier returned no prediction")
	}
	s.recordMultimodalJobError(ctx, job.ID, err, attempt >= maxAttempts)
	return pauseNone, time.Time{}
}

type geminiFileMeta struct {
	Name      string
	URI       string
	ExpiresAt any
}

func truncateMultimodalError(message string) string {
	if len(message) > 2000 {
		return message[:2000]
	}
	return message
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}

func decodeMultimodalHTTPDetail(err error) (*intelligence.HTTPError, struct {
	Detail struct {
		Code              string `json:"code"`
		Message           string `json:"message"`
		RetryAfterSeconds *int   `json:"retry_after_seconds"`
		GeminiFile        struct {
			Name      string `json:"name"`
			URI       string `json:"uri"`
			ExpiresAt string `json:"expires_at"`
		} `json:"gemini_file"`
	} `json:"detail"`
}, bool) {
	var payload struct {
		Detail struct {
			Code              string `json:"code"`
			Message           string `json:"message"`
			RetryAfterSeconds *int   `json:"retry_after_seconds"`
			GeminiFile        struct {
				Name      string `json:"name"`
				URI       string `json:"uri"`
				ExpiresAt string `json:"expires_at"`
			} `json:"gemini_file"`
		} `json:"detail"`
	}
	var httpErr *intelligence.HTTPError
	if !errors.As(err, &httpErr) || json.Unmarshal(httpErr.Body, &payload) != nil {
		return nil, payload, false
	}
	return httpErr, payload, true
}

func parseGeminiFileMeta(payload struct {
	Detail struct {
		Code              string `json:"code"`
		Message           string `json:"message"`
		RetryAfterSeconds *int   `json:"retry_after_seconds"`
		GeminiFile        struct {
			Name      string `json:"name"`
			URI       string `json:"uri"`
			ExpiresAt string `json:"expires_at"`
		} `json:"gemini_file"`
	} `json:"detail"`
}) geminiFileMeta {
	m := geminiFileMeta{Name: payload.Detail.GeminiFile.Name, URI: payload.Detail.GeminiFile.URI}
	if payload.Detail.GeminiFile.ExpiresAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, payload.Detail.GeminiFile.ExpiresAt); err == nil {
			m.ExpiresAt = t
		}
	}
	return m
}

func multimodalQuotaRetry(err error) (time.Duration, string, geminiFileMeta, bool) {
	if err == nil {
		return 0, "", geminiFileMeta{}, false
	}
	httpErr, payload, ok := decodeMultimodalHTTPDetail(err)
	if !ok || httpErr.StatusCode != http.StatusTooManyRequests || payload.Detail.Code != "GEMINI_QUOTA_EXHAUSTED" {
		return 0, "", geminiFileMeta{}, false
	}
	seconds := 300
	if payload.Detail.RetryAfterSeconds != nil && *payload.Detail.RetryAfterSeconds > 0 {
		seconds = *payload.Detail.RetryAfterSeconds
	}
	message := payload.Detail.Message
	if message == "" {
		message = "Gemini quota exhausted"
	}
	return time.Duration(seconds) * time.Second, message, parseGeminiFileMeta(payload), true
}

func multimodalTransientRetry(err error, attempt int) (time.Duration, string, geminiFileMeta, bool) {
	if err == nil {
		return 0, "", geminiFileMeta{}, false
	}
	httpErr, payload, ok := decodeMultimodalHTTPDetail(err)
	if !ok || httpErr.StatusCode != http.StatusServiceUnavailable || payload.Detail.Code != "GEMINI_TEMPORARILY_UNAVAILABLE" {
		return 0, "", geminiFileMeta{}, false
	}
	// Three retries after the initial call: 30s, 60s, 120s, unless Gemini provides a longer Retry-After.
	seconds := 30 * (1 << max(0, attempt-1))
	if payload.Detail.RetryAfterSeconds != nil && *payload.Detail.RetryAfterSeconds > seconds {
		seconds = *payload.Detail.RetryAfterSeconds
	}
	message := payload.Detail.Message
	if message == "" {
		message = "Gemini temporarily unavailable"
	}
	return time.Duration(seconds) * time.Second, message, parseGeminiFileMeta(payload), true
}

func (s *Server) recordProviderDocumentFailure(ctx context.Context, jobID, message string, fileMeta geminiFileMeta) int {
	// Provider attempts are counted per UTC quota day, independently of generic
	// job attempt_count. This prevents one document from consuming the full RPD.
	_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET provider_attempt_count=CASE WHEN provider_attempt_day=UTC_DATE() THEN provider_attempt_count+1 ELSE 1 END,provider_attempt_day=UTC_DATE(),status='DEFERRED_PROVIDER_ERROR',last_error=?,next_retry_at=NULL,gemini_file_name=?,gemini_file_uri=?,gemini_file_expires_at=?,completed_at=NULL WHERE id=?`, message, fileMeta.Name, fileMeta.URI, fileMeta.ExpiresAt, jobID)
	var attempts int
	_ = s.db.QueryRowContext(ctx, `SELECT provider_attempt_count FROM multimodal_experiment_jobs WHERE id=?`, jobID).Scan(&attempts)
	return attempts
}

func (s *Server) recordProviderTransientFailure(ctx context.Context, experimentID string) (bool, time.Time) {
	// Free-tier quota is scarce and 503s count against RPD in practice. Pause the
	// entire experiment on every provider transient: 10m, then 1h, then 4h,
	// capped at 4h until a successful classification resets the circuit.
	var streak, pauseCount int
	if err := s.db.QueryRowContext(ctx, `SELECT provider_failure_streak,provider_pause_count FROM experiments WHERE id=?`, experimentID).Scan(&streak, &pauseCount); err != nil {
		return false, time.Time{}
	}
	streak++
	pauseCount++
	var cooldown time.Duration
	switch pauseCount {
	case 1:
		cooldown = 10 * time.Minute
	case 2:
		cooldown = time.Hour
	default:
		cooldown = 4 * time.Hour
	}
	retryAt := time.Now().UTC().Add(cooldown)
	_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET provider_failure_streak=?,provider_pause_count=?,provider_next_retry_at=?,status='WAITING_FOR_PROVIDER',completed_at=NULL WHERE id=?`, streak, pauseCount, retryAt, experimentID)
	return true, retryAt
}

func (s *Server) recordMultimodalJobError(ctx context.Context, jobID string, cause error, terminal bool) {
	status := "PENDING"
	if terminal {
		status = "FAILED"
	}
	msg := cause.Error()
	if len(msg) > 2000 {
		msg = msg[:2000]
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status=?,last_error=?,next_retry_at=NULL,completed_at=IF(?='FAILED',NOW(6),NULL) WHERE id=?`, status, msg, status, jobID)
}

func (s *Server) finalizeMultimodalExperiment(ctx context.Context, experimentID string, cfg map[string]any) {
	var pending, processing, rateLimited, retryScheduled, deferredProvider, failed, completed int
	_ = s.db.QueryRowContext(ctx, `SELECT SUM(status='PENDING'),SUM(status='PROCESSING'),SUM(status='RATE_LIMITED'),SUM(status='RETRY_SCHEDULED'),SUM(status='DEFERRED_PROVIDER_ERROR'),SUM(status='FAILED'),SUM(status='COMPLETED') FROM multimodal_experiment_jobs WHERE experiment_id=?`, experimentID).Scan(&pending, &processing, &rateLimited, &retryScheduled, &deferredProvider, &failed, &completed)
	if rateLimited > 0 {
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='WAITING_FOR_QUOTA',completed_at=NULL WHERE id=?`, experimentID)
		s.scheduleMultimodalResume(experimentID, time.Time{}, "RATE_LIMITED", "WAITING_FOR_QUOTA")
		return
	}
	if retryScheduled > 0 {
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='WAITING_FOR_RETRY',completed_at=NULL WHERE id=?`, experimentID)
		s.scheduleMultimodalResume(experimentID, time.Time{}, "RETRY_SCHEDULED", "WAITING_FOR_RETRY")
		return
	}
	if pending > 0 || processing > 0 {
		return
	}
	if deferredProvider > 0 {
		// All remaining documents have hit their provider-attempt cap for today.
		// Park until the next UTC quota day instead of marking research samples failed.
		nextDay := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour).Add(time.Minute)
		_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='RATE_LIMITED',next_retry_at=? WHERE experiment_id=? AND status='DEFERRED_PROVIDER_ERROR'`, nextDay, experimentID)
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='WAITING_FOR_QUOTA',completed_at=NULL WHERE id=?`, experimentID)
		s.scheduleMultimodalResume(experimentID, nextDay, "RATE_LIMITED", "WAITING_FOR_QUOTA")
		return
	}
	if failed > 0 {
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='PARTIAL_FAILURE',completed_at=NOW(6),provider_failure_streak=0,provider_next_retry_at=NULL WHERE id=?`, experimentID)
		return
	}
	rows, err := s.db.QueryContext(ctx, `SELECT document_id,actual_class,predicted_class,COALESCE(confidence,0) FROM multimodal_experiment_jobs WHERE experiment_id=? AND status='COMPLETED' ORDER BY document_id`, experimentID)
	if err != nil {
		s.markMultimodalExperimentFailed(ctx, experimentID, err)
		return
	}
	defer rows.Close()
	var preds []intelligence.TextBaselinePrediction
	for rows.Next() {
		var p intelligence.TextBaselinePrediction
		if err := rows.Scan(&p.DocumentID, &p.ActualClass, &p.PredictedClass, &p.Confidence); err != nil {
			s.markMultimodalExperimentFailed(ctx, experimentID, err)
			return
		}
		p.Correct = p.ActualClass == p.PredictedClass
		preds = append(preds, p)
	}
	result := buildZeroShotResult(preds, cfg)
	split := "VALIDATION"
	_ = s.db.QueryRowContext(ctx, `SELECT split FROM multimodal_experiment_jobs WHERE experiment_id=? LIMIT 1`, experimentID).Scan(&split)
	if split == "TEST" {
		if err := s.persistFinalTestExperiment(ctx, experimentID, result); err != nil {
			s.markMultimodalExperimentFailed(ctx, experimentID, err)
		}
		return
	}
	if err := s.persistClassificationExperiment(ctx, experimentID, split, result); err != nil {
		s.markMultimodalExperimentFailed(ctx, experimentID, err)
	}
}

func buildZeroShotResult(preds []intelligence.TextBaselinePrediction, cfg map[string]any) *intelligence.TextBaselineResponse {
	labels := []string{"CLAIM_DENIAL", "EOB", "MEDICAL_BILL", "OTHER"}
	idx := map[string]int{}
	for i, l := range labels {
		idx[l] = i
	}
	matrix := make([][]int, len(labels))
	for i := range matrix {
		matrix[i] = make([]int, len(labels))
	}
	counts := map[string]int{}
	correct := 0
	for _, p := range preds {
		counts[p.ActualClass]++
		matrix[idx[p.ActualClass]][idx[p.PredictedClass]]++
		if p.Correct {
			correct++
		}
	}
	per := map[string]map[string]any{}
	sumP, sumR, sumF := 0.0, 0.0, 0.0
	for i, l := range labels {
		tp := matrix[i][i]
		actual, pred := 0, 0
		for j := range labels {
			actual += matrix[i][j]
			pred += matrix[j][i]
		}
		precision, recall := 0.0, 0.0
		if pred > 0 {
			precision = float64(tp) / float64(pred)
		}
		if actual > 0 {
			recall = float64(tp) / float64(actual)
		}
		f1 := 0.0
		if precision+recall > 0 {
			f1 = 2 * precision * recall / (precision + recall)
		}
		per[l] = map[string]any{"precision": precision, "recall": recall, "f1": f1, "support": actual}
		sumP += precision
		sumR += recall
		sumF += f1
	}
	out := &intelligence.TextBaselineResponse{Model: map[string]any{"type": "multimodal_zero_shot", "configuration": cfg}, Predictions: preds}
	out.Training.SampleCount = 0
	out.Training.ClassCounts = map[string]int{}
	out.Evaluation.SampleCount = len(preds)
	out.Evaluation.ClassCounts = counts
	out.Evaluation.LabelOrder = labels
	out.Evaluation.ConfusionMatrix = matrix
	out.Evaluation.PerClass = per
	if len(preds) > 0 {
		out.Evaluation.Accuracy = float64(correct) / float64(len(preds))
	}
	out.Evaluation.MacroPrecision = sumP / float64(len(labels))
	out.Evaluation.MacroRecall = sumR / float64(len(labels))
	out.Evaluation.MacroF1 = sumF / float64(len(labels))
	if math.IsNaN(out.Evaluation.MacroF1) {
		out.Evaluation.MacroF1 = 0
	}
	return out
}

func (s *Server) markMultimodalExperimentFailed(ctx context.Context, experimentID string, cause error) {
	_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='FAILED',completed_at=NOW(6) WHERE id=?`, experimentID)
	_ = cause
}

func (s *Server) scheduleMultimodalResume(experimentID string, knownRetryAt time.Time, jobStatus, experimentStatus string) {
	if knownRetryAt.IsZero() {
		var retry sql.NullTime
		if err := s.db.QueryRow(`SELECT MIN(next_retry_at) FROM multimodal_experiment_jobs WHERE experiment_id=? AND status=?`, experimentID, jobStatus).Scan(&retry); err != nil || !retry.Valid {
			return
		}
		knownRetryAt = retry.Time
	}
	go func(retryAt time.Time) {
		delay := time.Until(retryAt)
		if delay > 0 {
			time.Sleep(delay + 500*time.Millisecond)
		}
		s.resumeScheduledMultimodalExperiment(experimentID, jobStatus, experimentStatus)
	}(knownRetryAt)
}

func (s *Server) resumeScheduledMultimodalExperiment(experimentID, jobStatus, experimentStatus string) {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE experiments SET status='QUEUED' WHERE id=? AND status=? AND EXISTS (SELECT 1 FROM multimodal_experiment_jobs WHERE experiment_id=? AND status=? AND next_retry_at<=UTC_TIMESTAMP(6))`, experimentID, experimentStatus, experimentID, jobStatus)
	if err != nil {
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return
	}
	if experimentStatus == "WAITING_FOR_QUOTA" {
		if _, err = tx.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PENDING',next_retry_at=NULL,last_error=NULL,provider_attempt_count=0,provider_attempt_day=UTC_DATE() WHERE experiment_id=? AND status IN ('RATE_LIMITED','DEFERRED_PROVIDER_ERROR')`, experimentID); err != nil {
			return
		}
	} else {
		if _, err = tx.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PENDING',next_retry_at=NULL,last_error=NULL WHERE experiment_id=? AND status=? AND next_retry_at<=UTC_TIMESTAMP(6)`, experimentID, jobStatus); err != nil {
			return
		}
	}
	if err = tx.Commit(); err != nil {
		return
	}
	go s.processMultimodalExperiment(context.Background(), experimentID)
}

func (s *Server) scheduleProviderResume(experimentID string, knownRetryAt time.Time) {
	if knownRetryAt.IsZero() {
		var retry sql.NullTime
		if err := s.db.QueryRow(`SELECT provider_next_retry_at FROM experiments WHERE id=? AND status='WAITING_FOR_PROVIDER'`, experimentID).Scan(&retry); err != nil || !retry.Valid {
			return
		}
		knownRetryAt = retry.Time
	}
	go func(retryAt time.Time) {
		delay := time.Until(retryAt)
		if delay > 0 {
			time.Sleep(delay + 500*time.Millisecond)
		}
		s.resumeProviderExperiment(experimentID)
	}(knownRetryAt)
}

func (s *Server) resumeProviderExperiment(experimentID string) {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE experiments SET status='QUEUED',provider_next_retry_at=NULL WHERE id=? AND status='WAITING_FOR_PROVIDER' AND provider_next_retry_at IS NOT NULL AND provider_next_retry_at<=UTC_TIMESTAMP(6)`, experimentID)
	if err != nil {
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PENDING',next_retry_at=NULL WHERE experiment_id=? AND status='RETRY_SCHEDULED'`, experimentID); err != nil {
		return
	}
	if err = tx.Commit(); err != nil {
		return
	}
	go s.processMultimodalExperiment(context.Background(), experimentID)
}

func (s *Server) resumeMultimodalExperiments() {
	time.Sleep(750 * time.Millisecond)
	ctx := context.Background()
	rows, err := s.db.QueryContext(ctx, `SELECT id,status FROM experiments WHERE pipeline_name='multimodal_zero_shot' AND status IN ('QUEUED','RUNNING','WAITING_FOR_QUOTA','WAITING_FOR_RETRY','WAITING_FOR_PROVIDER')`)
	if err != nil {
		return
	}
	type resumable struct{ id, status string }
	var items []resumable
	for rows.Next() {
		var item resumable
		if rows.Scan(&item.id, &item.status) == nil {
			items = append(items, item)
		}
	}
	rows.Close()
	for _, item := range items {
		if item.status == "WAITING_FOR_PROVIDER" {
			var due int
			_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM experiments WHERE id=? AND provider_next_retry_at IS NOT NULL AND provider_next_retry_at<=UTC_TIMESTAMP(6)`, item.id).Scan(&due)
			if due > 0 {
				s.resumeProviderExperiment(item.id)
			} else {
				s.scheduleProviderResume(item.id, time.Time{})
			}
			continue
		}
		if item.status == "WAITING_FOR_QUOTA" || item.status == "WAITING_FOR_RETRY" {
			jobStatus, expStatus := "RATE_LIMITED", "WAITING_FOR_QUOTA"
			if item.status == "WAITING_FOR_RETRY" {
				jobStatus, expStatus = "RETRY_SCHEDULED", "WAITING_FOR_RETRY"
			}
			var due int
			_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM multimodal_experiment_jobs WHERE experiment_id=? AND status=? AND next_retry_at<=UTC_TIMESTAMP(6)`, item.id, jobStatus).Scan(&due)
			if due > 0 {
				s.resumeScheduledMultimodalExperiment(item.id, jobStatus, expStatus)
			} else {
				s.scheduleMultimodalResume(item.id, time.Time{}, jobStatus, expStatus)
			}
			continue
		}
		_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PENDING',last_error=CONCAT(COALESCE(last_error,''),' Resumed after API restart.') WHERE experiment_id=? AND status='PROCESSING'`, item.id)
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='QUEUED' WHERE id=?`, item.id)
		go s.processMultimodalExperiment(context.Background(), item.id)
	}
}

func (s *Server) runMultimodalScheduler() {
	// Durable safety net for retry/quota jobs. Per-job timers are still used for
	// prompt wake-ups, but this sweep guarantees overdue jobs cannot remain stuck
	// indefinitely if a timer is lost or the API restarts.
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		s.sweepDueMultimodalJobs()
		<-ticker.C
	}
}

func (s *Server) sweepDueMultimodalJobs() {
	ctx := context.Background()
	rows, err := s.db.QueryContext(ctx, `
SELECT DISTINCT e.id,e.status
FROM experiments e
JOIN multimodal_experiment_jobs j ON j.experiment_id=e.id
WHERE e.pipeline_name='multimodal_zero_shot'
  AND ((e.status='WAITING_FOR_RETRY' AND j.status='RETRY_SCHEDULED')
    OR (e.status='WAITING_FOR_QUOTA' AND j.status='RATE_LIMITED'))
  AND j.next_retry_at IS NOT NULL
  AND j.next_retry_at<=UTC_TIMESTAMP(6)`)
	if err != nil {
		return
	}
	type dueItem struct{ id, status string }
	var items []dueItem
	for rows.Next() {
		var item dueItem
		if rows.Scan(&item.id, &item.status) == nil {
			items = append(items, item)
		}
	}
	rows.Close()
	for _, item := range items {
		if item.status == "WAITING_FOR_RETRY" {
			s.resumeScheduledMultimodalExperiment(item.id, "RETRY_SCHEDULED", "WAITING_FOR_RETRY")
		} else if item.status == "WAITING_FOR_QUOTA" {
			s.resumeScheduledMultimodalExperiment(item.id, "RATE_LIMITED", "WAITING_FOR_QUOTA")
		}
	}

	providerRows, err := s.db.QueryContext(ctx, `SELECT id FROM experiments WHERE pipeline_name='multimodal_zero_shot' AND status='WAITING_FOR_PROVIDER' AND provider_next_retry_at IS NOT NULL AND provider_next_retry_at<=UTC_TIMESTAMP(6)`)
	if err != nil {
		return
	}
	var providerIDs []string
	for providerRows.Next() {
		var id string
		if providerRows.Scan(&id) == nil {
			providerIDs = append(providerIDs, id)
		}
	}
	providerRows.Close()
	for _, id := range providerIDs {
		s.resumeProviderExperiment(id)
	}
}

var _ = http.StatusAccepted
