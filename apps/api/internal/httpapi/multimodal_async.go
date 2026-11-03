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

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"health-admin/apps/api/internal/intelligence"
)

var (
	errExperimentNotFound = errors.New("experiment not found")
	errWrongPipeline      = errors.New("experiment pipeline must be multimodal_zero_shot")
	errExperimentBusy     = errors.New("experiment is already queued or running")
	errNoEvalSamples      = errors.New("no ready evaluation documents")
)

type multimodalJobRow struct {
	ID          string
	DocumentID  string
	Filename    string
	StorageKey  string
	ActualClass string
	Split       string
}

func writeMultimodalQueueError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errExperimentNotFound):
		c.JSON(404, gin.H{"error": err.Error()})
	case errors.Is(err, errWrongPipeline), errors.Is(err, errNoEvalSamples):
		c.JSON(422, gin.H{"error": err.Error()})
	case errors.Is(err, errExperimentBusy):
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
	if !retryOnly && (status == "QUEUED" || status == "RUNNING" || status == "WAITING_FOR_QUOTA") {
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
		if _, err = tx.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PENDING',last_error=NULL,next_retry_at=NULL,started_at=NULL,completed_at=NULL WHERE experiment_id=? AND status IN ('FAILED','PROCESSING')`, experimentID); err != nil {
			return nil, err
		}
	} else {
		for _, sample := range samples {
			if _, err = tx.ExecContext(ctx, `INSERT INTO multimodal_experiment_jobs (id,experiment_id,document_id,split,actual_class,status) VALUES (?,?,?,?,?,'PENDING') ON DUPLICATE KEY UPDATE split=VALUES(split),actual_class=VALUES(actual_class),status=CASE WHEN status='COMPLETED' THEN 'COMPLETED' WHEN status='RATE_LIMITED' THEN 'RATE_LIMITED' ELSE 'PENDING' END,last_error=CASE WHEN status IN ('COMPLETED','RATE_LIMITED') THEN last_error ELSE NULL END,next_retry_at=IF(status='RATE_LIMITED',next_retry_at,NULL),started_at=IF(status='COMPLETED',started_at,NULL),completed_at=IF(status='COMPLETED',completed_at,NULL)`, uuid.NewString(), experimentID, sample.DocumentID, split, sample.Label); err != nil {
				return nil, err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE experiments SET status='QUEUED',started_at=COALESCE(started_at,NOW(6)),completed_at=NULL WHERE id=?`, experimentID); err != nil {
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

func (s *Server) multimodalProgress(ctx context.Context, experimentID string) (gin.H, error) {
	var experimentStatus string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM experiments WHERE id=?`, experimentID).Scan(&experimentStatus); err != nil {
		if err == sql.ErrNoRows {
			return nil, errExperimentNotFound
		}
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT j.document_id,d.original_filename,j.status,j.attempt_count,COALESCE(j.predicted_class,''),j.confidence,COALESCE(j.last_error,''),j.next_retry_at FROM multimodal_experiment_jobs j JOIN documents d ON d.id=j.document_id WHERE j.experiment_id=? ORDER BY d.original_filename`, experimentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{"PENDING": 0, "PROCESSING": 0, "RATE_LIMITED": 0, "COMPLETED": 0, "FAILED": 0}
	jobs := []gin.H{}
	for rows.Next() {
		var docID, filename, status, pred, errorMsg string
		var attempts int
		var conf sql.NullFloat64
		var nextRetry sql.NullTime
		if err := rows.Scan(&docID, &filename, &status, &attempts, &pred, &conf, &errorMsg, &nextRetry); err != nil {
			return nil, err
		}
		counts[status]++
		item := gin.H{"document_id": docID, "filename": filename, "status": status, "attempt_count": attempts}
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
		jobs = append(jobs, item)
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	return gin.H{"experiment_id": experimentID, "status": experimentStatus, "total": total, "pending": counts["PENDING"], "processing": counts["PROCESSING"], "rate_limited": counts["RATE_LIMITED"], "completed": counts["COMPLETED"], "failed": counts["FAILED"], "jobs": jobs}, rows.Err()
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

	rows, err := s.db.QueryContext(ctx, `SELECT j.id,j.document_id,d.original_filename,d.storage_key,j.actual_class,j.split FROM multimodal_experiment_jobs j JOIN documents d ON d.id=j.document_id WHERE j.experiment_id=? AND j.status='PENDING' ORDER BY d.original_filename`, experimentID)
	if err != nil {
		s.markMultimodalExperimentFailed(ctx, experimentID, err)
		return
	}
	var jobs []multimodalJobRow
	for rows.Next() {
		var j multimodalJobRow
		if err := rows.Scan(&j.ID, &j.DocumentID, &j.Filename, &j.StorageKey, &j.ActualClass, &j.Split); err == nil {
			jobs = append(jobs, j)
		}
	}
	rows.Close()

	for _, job := range jobs {
		quotaPause, retryAt := s.processOneMultimodalJob(ctx, experimentID, job, cfg)
		if quotaPause {
			_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='WAITING_FOR_QUOTA',completed_at=NULL WHERE id=?`, experimentID)
			s.scheduleMultimodalQuotaResume(experimentID, retryAt)
			return
		}
	}
	s.finalizeMultimodalExperiment(ctx, experimentID, cfg)
}

func (s *Server) processOneMultimodalJob(ctx context.Context, experimentID string, job multimodalJobRow, cfg map[string]any) (bool, time.Time) {
	const maxAttempts = 3
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PROCESSING',attempt_count=attempt_count+1,started_at=COALESCE(started_at,NOW(6)),last_error=NULL,next_retry_at=NULL WHERE id=?`, job.ID)
		r, err := s.store.Get(ctx, job.StorageKey)
		if err != nil {
			s.recordMultimodalJobError(ctx, job.ID, err, attempt == maxAttempts)
			if attempt < maxAttempts {
				time.Sleep(time.Duration(attempt*2) * time.Second)
			}
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(r, s.cfg.MaxUploadBytes+1))
		_ = r.Close()
		if readErr != nil {
			err = readErr
		} else if int64(len(data)) > s.cfg.MaxUploadBytes {
			err = fmt.Errorf("document exceeds configured upload limit")
		}
		if err == nil {
			req := intelligence.MultimodalClassificationRequest{Configuration: cfg, EvalSamples: []intelligence.MultimodalSample{{DocumentID: job.DocumentID, Filename: job.Filename, PDFBase64: base64.StdEncoding.EncodeToString(data), Label: job.ActualClass}}}
			callCtx, cancel := context.WithTimeout(ctx, 360*time.Second)
			result, callErr := s.intel.RunMultimodalZeroShot(callCtx, req)
			cancel()
			err = callErr
			if retryAfter, message, ok := multimodalQuotaRetry(err); ok {
				retryAt := time.Now().UTC().Add(retryAfter)
				if retryAfter < 5*time.Second {
					retryAt = time.Now().UTC().Add(5 * time.Second)
				}
				if len(message) > 2000 {
					message = message[:2000]
				}
				// Quota is not a model attempt failure. Undo the increment so the
				// document keeps its retry budget when quota becomes available.
				_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='RATE_LIMITED',attempt_count=IF(attempt_count>0,attempt_count-1,0),last_error=?,next_retry_at=?,completed_at=NULL WHERE id=?`, message, retryAt, job.ID)
				return true, retryAt
			}
			if err == nil && len(result.Predictions) > 0 {
				p := result.Predictions[0]
				_, err = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='COMPLETED',predicted_class=?,confidence=?,last_error=NULL,next_retry_at=NULL,completed_at=NOW(6) WHERE id=?`, p.PredictedClass, p.Confidence, job.ID)
				if err == nil {
					_, err = s.db.ExecContext(ctx, `INSERT INTO classification_results (id,experiment_id,document_id,split,actual_class,predicted_class,confidence,correct) VALUES (?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE split=VALUES(split),actual_class=VALUES(actual_class),predicted_class=VALUES(predicted_class),confidence=VALUES(confidence),correct=VALUES(correct),created_at=CURRENT_TIMESTAMP(6)`, uuid.NewString(), experimentID, job.DocumentID, job.Split, p.ActualClass, p.PredictedClass, p.Confidence, p.Correct)
				}
				if err == nil {
					return false, time.Time{}
				}
			}
			if err == nil {
				err = fmt.Errorf("multimodal classifier returned no prediction")
			}
		}
		s.recordMultimodalJobError(ctx, job.ID, err, attempt == maxAttempts)
		if attempt < maxAttempts {
			time.Sleep(time.Duration(attempt*2) * time.Second)
		}
	}
	return false, time.Time{}
}

func multimodalQuotaRetry(err error) (time.Duration, string, bool) {
	if err == nil {
		return 0, "", false
	}
	var httpErr *intelligence.HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusTooManyRequests {
		return 0, "", false
	}
	var payload struct {
		Detail struct {
			Code              string `json:"code"`
			Message           string `json:"message"`
			RetryAfterSeconds *int   `json:"retry_after_seconds"`
		} `json:"detail"`
	}
	if json.Unmarshal(httpErr.Body, &payload) != nil || payload.Detail.Code != "GEMINI_QUOTA_EXHAUSTED" {
		return 0, "", false
	}
	seconds := 300
	if payload.Detail.RetryAfterSeconds != nil && *payload.Detail.RetryAfterSeconds > 0 {
		seconds = *payload.Detail.RetryAfterSeconds
	}
	message := payload.Detail.Message
	if message == "" {
		message = "Gemini quota exhausted"
	}
	return time.Duration(seconds) * time.Second, message, true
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
	var pending, processing, rateLimited, failed, completed int
	_ = s.db.QueryRowContext(ctx, `SELECT SUM(status='PENDING'),SUM(status='PROCESSING'),SUM(status='RATE_LIMITED'),SUM(status='FAILED'),SUM(status='COMPLETED') FROM multimodal_experiment_jobs WHERE experiment_id=?`, experimentID).Scan(&pending, &processing, &rateLimited, &failed, &completed)
	if rateLimited > 0 {
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='WAITING_FOR_QUOTA',completed_at=NULL WHERE id=?`, experimentID)
		s.scheduleMultimodalQuotaResume(experimentID, time.Time{})
		return
	}
	if pending > 0 || processing > 0 {
		return
	}
	if failed > 0 {
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='PARTIAL_FAILURE',completed_at=NOW(6) WHERE id=?`, experimentID)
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

func (s *Server) scheduleMultimodalQuotaResume(experimentID string, knownRetryAt time.Time) {
	if knownRetryAt.IsZero() {
		var retry sql.NullTime
		if err := s.db.QueryRow(`SELECT MIN(next_retry_at) FROM multimodal_experiment_jobs WHERE experiment_id=? AND status='RATE_LIMITED'`, experimentID).Scan(&retry); err != nil || !retry.Valid {
			return
		}
		knownRetryAt = retry.Time
	}
	go func(retryAt time.Time) {
		delay := time.Until(retryAt)
		if delay > 0 {
			time.Sleep(delay + 500*time.Millisecond)
		}
		s.resumeQuotaLimitedExperiment(experimentID)
	}(knownRetryAt)
}

func (s *Server) resumeQuotaLimitedExperiment(experimentID string) {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE experiments SET status='QUEUED' WHERE id=? AND status='WAITING_FOR_QUOTA' AND EXISTS (SELECT 1 FROM multimodal_experiment_jobs WHERE experiment_id=? AND status='RATE_LIMITED' AND next_retry_at<=NOW(6))`, experimentID, experimentID)
	if err != nil {
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PENDING',next_retry_at=NULL,last_error=NULL WHERE experiment_id=? AND status='RATE_LIMITED' AND next_retry_at<=NOW(6)`, experimentID); err != nil {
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
	rows, err := s.db.QueryContext(ctx, `SELECT id,status FROM experiments WHERE pipeline_name='multimodal_zero_shot' AND status IN ('QUEUED','RUNNING','WAITING_FOR_QUOTA')`)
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
		if item.status == "WAITING_FOR_QUOTA" {
			var due int
			_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM multimodal_experiment_jobs WHERE experiment_id=? AND status='RATE_LIMITED' AND next_retry_at<=NOW(6)`, item.id).Scan(&due)
			if due > 0 {
				s.resumeQuotaLimitedExperiment(item.id)
			} else {
				s.scheduleMultimodalQuotaResume(item.id, time.Time{})
			}
			continue
		}
		_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PENDING',last_error=CONCAT(COALESCE(last_error,''),' Resumed after API restart.') WHERE experiment_id=? AND status='PROCESSING'`, item.id)
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='QUEUED' WHERE id=?`, item.id)
		go s.processMultimodalExperiment(context.Background(), item.id)
	}
}

var _ = http.StatusAccepted
