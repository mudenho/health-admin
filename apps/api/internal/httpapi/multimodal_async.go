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
	"sync"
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
	if !retryOnly && (status == "QUEUED" || status == "RUNNING") {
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
		if _, err = tx.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PENDING',last_error=NULL,started_at=NULL,completed_at=NULL WHERE experiment_id=? AND status IN ('FAILED','PROCESSING')`, experimentID); err != nil {
			return nil, err
		}
	} else {
		for _, sample := range samples {
			if _, err = tx.ExecContext(ctx, `INSERT INTO multimodal_experiment_jobs (id,experiment_id,document_id,split,actual_class,status) VALUES (?,?,?,?,?,'PENDING') ON DUPLICATE KEY UPDATE split=VALUES(split),actual_class=VALUES(actual_class),status=IF(status='COMPLETED','COMPLETED','PENDING'),last_error=IF(status='COMPLETED',last_error,NULL),started_at=IF(status='COMPLETED',started_at,NULL),completed_at=IF(status='COMPLETED',completed_at,NULL)`, uuid.NewString(), experimentID, sample.DocumentID, split, sample.Label); err != nil {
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
	rows, err := s.db.QueryContext(ctx, `SELECT j.document_id,d.original_filename,j.status,j.attempt_count,COALESCE(j.predicted_class,''),j.confidence,COALESCE(j.last_error,'') FROM multimodal_experiment_jobs j JOIN documents d ON d.id=j.document_id WHERE j.experiment_id=? ORDER BY d.original_filename`, experimentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{"PENDING": 0, "PROCESSING": 0, "COMPLETED": 0, "FAILED": 0}
	jobs := []gin.H{}
	for rows.Next() {
		var docID, filename, status, pred, errorMsg string
		var attempts int
		var conf sql.NullFloat64
		if err := rows.Scan(&docID, &filename, &status, &attempts, &pred, &conf, &errorMsg); err != nil {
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
		jobs = append(jobs, item)
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	return gin.H{"experiment_id": experimentID, "status": experimentStatus, "total": total, "pending": counts["PENDING"], "processing": counts["PROCESSING"], "completed": counts["COMPLETED"], "failed": counts["FAILED"], "jobs": jobs}, rows.Err()
}

func (s *Server) processMultimodalExperiment(ctx context.Context, experimentID string) {
	// Prevent duplicate workers from claiming the same pending jobs.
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
	maxWorkers := 1
	if v, ok := cfg["max_workers"].(float64); ok && int(v) > 0 && int(v) <= 4 {
		maxWorkers = int(v)
	}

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

	ch := make(chan multimodalJobRow)
	var wg sync.WaitGroup
	for i := 0; i < maxWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range ch {
				s.processOneMultimodalJob(ctx, experimentID, job, cfg)
			}
		}()
	}
	for _, job := range jobs {
		ch <- job
	}
	close(ch)
	wg.Wait()
	s.finalizeMultimodalExperiment(ctx, experimentID, cfg)
}

func (s *Server) processOneMultimodalJob(ctx context.Context, experimentID string, job multimodalJobRow, cfg map[string]any) {
	const maxAttempts = 3
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PROCESSING',attempt_count=attempt_count+1,started_at=COALESCE(started_at,NOW(6)),last_error=NULL WHERE id=?`, job.ID)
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
			if err == nil && len(result.Predictions) > 0 {
				p := result.Predictions[0]
				_, err = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='COMPLETED',predicted_class=?,confidence=?,last_error=NULL,completed_at=NOW(6) WHERE id=?`, p.PredictedClass, p.Confidence, job.ID)
				if err == nil {
					_, err = s.db.ExecContext(ctx, `INSERT INTO classification_results (id,experiment_id,document_id,split,actual_class,predicted_class,confidence,correct) VALUES (?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE split=VALUES(split),actual_class=VALUES(actual_class),predicted_class=VALUES(predicted_class),confidence=VALUES(confidence),correct=VALUES(correct),created_at=CURRENT_TIMESTAMP(6)`, uuid.NewString(), experimentID, job.DocumentID, job.Split, p.ActualClass, p.PredictedClass, p.Confidence, p.Correct)
				}
				if err == nil {
					return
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
	_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status=?,last_error=?,completed_at=IF(?='FAILED',NOW(6),NULL) WHERE id=?`, status, msg, status, jobID)
}

func (s *Server) finalizeMultimodalExperiment(ctx context.Context, experimentID string, cfg map[string]any) {
	var pending, processing, failed, completed int
	_ = s.db.QueryRowContext(ctx, `SELECT SUM(status='PENDING'),SUM(status='PROCESSING'),SUM(status='FAILED'),SUM(status='COMPLETED') FROM multimodal_experiment_jobs WHERE experiment_id=?`, experimentID).Scan(&pending, &processing, &failed, &completed)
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

func (s *Server) resumeMultimodalExperiments() {
	time.Sleep(750 * time.Millisecond)
	ctx := context.Background()
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM experiments WHERE pipeline_name='multimodal_zero_shot' AND status IN ('QUEUED','RUNNING')`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_experiment_jobs SET status='PENDING',last_error=CONCAT(COALESCE(last_error,''),' Resumed after API restart.') WHERE experiment_id=? AND status='PROCESSING'`, id)
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='QUEUED' WHERE id=?`, id)
		go s.processMultimodalExperiment(context.Background(), id)
	}
}

var _ = http.StatusAccepted
