package httpapi

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"health-admin/apps/api/internal/intelligence"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type multimodalExtractionJob struct {
	ID, DocumentID, DocumentType, Filename, StorageKey string
	AttemptCount                                       int
	GeminiFileName, GeminiFileURI                      string
	GeminiFileExpiresAt                                sql.NullTime
}

func (s *Server) registerExp006Preset(c *gin.Context) {
	datasetID := c.Param("id")
	var benchmarkID string
	if err := s.db.QueryRowContext(c, `SELECT id FROM extraction_benchmarks WHERE dataset_id=? AND name='health-admin-extraction' AND version='v1' AND status='FROZEN'`, datasetID).Scan(&benchmarkID); err != nil {
		c.JSON(409, gin.H{"error": "freeze health-admin-extraction-v1 before registering EXP-006"})
		return
	}
	var existing string
	if err := s.db.QueryRowContext(c, `SELECT id FROM experiments WHERE name='EXP-006 Multimodal Structured Extraction' AND dataset_id=? LIMIT 1`, datasetID).Scan(&existing); err == nil {
		c.JSON(200, gin.H{"id": existing, "already_exists": true})
		return
	}
	cfg, _ := json.Marshal(map[string]any{
		"benchmark_id": benchmarkID, "field_tier": "CORE", "input": "original_pdf",
		"uses_layout": true, "uses_images": true, "uses_llm": true,
		"evaluation_split": "VALIDATION", "test_locked": true,
		"model": "gemini-3.5-flash-lite", "request_timeout_seconds": 240,
		"prompt_version": "health-admin-structured-extraction-v1",
	})
	id := uuid.NewString()
	_, err := s.db.ExecContext(c, `INSERT INTO experiments (id,name,description,pipeline_name,pipeline_version,model_name,model_version,prompt_version,schema_version,dataset_id,configuration_json) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		id, "EXP-006 Multimodal Structured Extraction", "Zero-shot multimodal CORE-field extraction on frozen health-admin-extraction-v1.", "multimodal_extraction", "v1", "Gemini 3.5 Flash-Lite", "gemini-3.5-flash-lite", "health-admin-structured-extraction-v1", "health-admin-extraction-v1", datasetID, string(cfg))
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to register EXP-006", "detail": err.Error()})
		return
	}
	c.JSON(201, gin.H{"id": id, "name": "EXP-006 Multimodal Structured Extraction", "benchmark_id": benchmarkID, "status": "CREATED"})
}

func (s *Server) registerExp006BPreset(c *gin.Context) {
	datasetID := c.Param("id")
	var benchmarkID string
	if err := s.db.QueryRowContext(c, `SELECT id FROM extraction_benchmarks WHERE dataset_id=? AND name='health-admin-extraction' AND version='v1' AND status='FROZEN'`, datasetID).Scan(&benchmarkID); err != nil {
		c.JSON(409, gin.H{"error": "freeze health-admin-extraction-v1 before registering EXP-006B"})
		return
	}
	var existing string
	if err := s.db.QueryRowContext(c, `SELECT id FROM experiments WHERE name='EXP-006B Schema-Constrained Multimodal Extraction' AND dataset_id=? LIMIT 1`, datasetID).Scan(&existing); err == nil {
		c.JSON(200, gin.H{"id": existing, "already_exists": true})
		return
	}
	cfg, _ := json.Marshal(map[string]any{
		"benchmark_id": benchmarkID, "field_tier": "CORE", "input": "original_pdf",
		"uses_layout": true, "uses_images": true, "uses_llm": true,
		"evaluation_split": "VALIDATION", "test_locked": true,
		"model": "gemini-3.5-flash-lite", "request_timeout_seconds": 240,
		"prompt_version":     "health-admin-structured-extraction-v2-schema-constrained",
		"schema_constrained": true,
	})
	id := uuid.NewString()
	_, err := s.db.ExecContext(c, `INSERT INTO experiments (id,name,description,pipeline_name,pipeline_version,model_name,model_version,prompt_version,schema_version,dataset_id,configuration_json) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		id, "EXP-006B Schema-Constrained Multimodal Extraction", "Schema-constrained multimodal CORE-field extraction on frozen health-admin-extraction-v1. Same Gemini 3.5 Flash-Lite model as EXP-006; only the output contract and normalization prompt are tightened.", "multimodal_extraction", "v2", "Gemini 3.5 Flash-Lite", "gemini-3.5-flash-lite", "health-admin-structured-extraction-v2-schema-constrained", "health-admin-extraction-v1", datasetID, string(cfg))
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to register EXP-006B", "detail": err.Error()})
		return
	}
	c.JSON(201, gin.H{"id": id, "name": "EXP-006B Schema-Constrained Multimodal Extraction", "benchmark_id": benchmarkID, "status": "CREATED"})
}

func (s *Server) runMultimodalExtractionExperiment(c *gin.Context) {
	experimentID := c.Param("id")
	var pipeline, status, datasetID string
	if err := s.db.QueryRowContext(c, `SELECT pipeline_name,status,dataset_id FROM experiments WHERE id=?`, experimentID).Scan(&pipeline, &status, &datasetID); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "experiment not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to read experiment", "detail": err.Error()})
		return
	}
	if pipeline != "multimodal_extraction" {
		c.JSON(409, gin.H{"error": "experiment pipeline must be multimodal_extraction"})
		return
	}
	if status == "COMPLETED" {
		c.JSON(409, gin.H{"error": "EXP-006 validation is already complete and immutable"})
		return
	}
	if status == "RUNNING" || status == "QUEUED" || status == "WAITING_FOR_QUOTA" || status == "WAITING_FOR_RETRY" || status == "WAITING_FOR_PROVIDER" {
		progress, _ := s.multimodalExtractionProgress(c, experimentID)
		c.JSON(http.StatusAccepted, progress)
		return
	}
	var benchmarkID string
	if err := s.db.QueryRowContext(c, `SELECT id FROM extraction_benchmarks WHERE dataset_id=? AND name='health-admin-extraction' AND version='v1' AND status='FROZEN'`, datasetID).Scan(&benchmarkID); err != nil {
		c.JSON(409, gin.H{"error": "health-admin-extraction-v1 must be frozen before EXP-006 can run"})
		return
	}
	var existingRun int
	_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM extraction_experiment_runs WHERE experiment_id=? AND evaluation_split='VALIDATION'`, experimentID).Scan(&existingRun)
	if existingRun > 0 {
		c.JSON(409, gin.H{"error": "EXP-006 validation results already exist and are immutable"})
		return
	}

	var jobs int
	_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM multimodal_extraction_jobs WHERE experiment_id=? AND split='VALIDATION'`, experimentID).Scan(&jobs)
	if jobs == 0 {
		rows, err := s.db.QueryContext(c, `SELECT b.document_id,b.document_type FROM extraction_benchmark_documents b WHERE b.benchmark_id=? AND b.split='VALIDATION' AND b.scope='PRIMARY_EXTRACTION' ORDER BY b.document_id`, benchmarkID)
		if err != nil {
			c.JSON(500, gin.H{"error": "failed to load validation documents", "detail": err.Error()})
			return
		}
		type ref struct{ id, dt string }
		refs := []ref{}
		for rows.Next() {
			var r ref
			if err := rows.Scan(&r.id, &r.dt); err != nil {
				rows.Close()
				c.JSON(500, gin.H{"error": err.Error()})
				return
			}
			refs = append(refs, r)
		}
		rows.Close()
		tx, err := s.db.BeginTx(c, nil)
		if err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
		defer tx.Rollback()
		for _, r := range refs {
			if _, err := tx.ExecContext(c, `INSERT INTO multimodal_extraction_jobs (id,experiment_id,benchmark_id,document_id,document_type,split) VALUES (?,?,?,?,?,'VALIDATION')`, uuid.NewString(), experimentID, benchmarkID, r.id, r.dt); err != nil {
				c.JSON(500, gin.H{"error": "failed to create EXP-006 jobs", "detail": err.Error()})
				return
			}
		}
		if err := tx.Commit(); err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
	}
	_, _ = s.db.ExecContext(c, `UPDATE experiments SET status='QUEUED',started_at=COALESCE(started_at,NOW(6)),completed_at=NULL WHERE id=?`, experimentID)
	go s.processMultimodalExtractionExperiment(context.Background(), experimentID)
	progress, _ := s.multimodalExtractionProgress(context.Background(), experimentID)
	c.JSON(http.StatusAccepted, progress)
}

func (s *Server) getMultimodalExtractionProgress(c *gin.Context) {
	p, err := s.multimodalExtractionProgress(c, c.Param("id"))
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "experiment not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, p)
}

func (s *Server) multimodalExtractionProgress(ctx context.Context, experimentID string) (gin.H, error) {
	var status string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM experiments WHERE id=?`, experimentID).Scan(&status); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT j.document_id,d.original_filename,j.status,j.attempt_count,COALESCE(j.last_error,''),j.next_retry_at FROM multimodal_extraction_jobs j JOIN documents d ON d.id=j.document_id WHERE j.experiment_id=? AND j.split='VALIDATION' ORDER BY d.original_filename`, experimentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{"PENDING": 0, "PROCESSING": 0, "RATE_LIMITED": 0, "RETRY_SCHEDULED": 0, "COMPLETED": 0, "FAILED": 0, "CANCELLED": 0}
	jobs := []gin.H{}
	for rows.Next() {
		var id, fn, st, msg string
		var attempts int
		var next sql.NullTime
		if err := rows.Scan(&id, &fn, &st, &attempts, &msg, &next); err != nil {
			return nil, err
		}
		counts[st]++
		item := gin.H{"document_id": id, "filename": fn, "status": st, "attempt_count": attempts}
		if msg != "" {
			item["error"] = msg
		}
		if next.Valid {
			item["next_retry_at"] = next.Time.UTC().Format(time.RFC3339)
		}
		jobs = append(jobs, item)
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	return gin.H{"experiment_id": experimentID, "evaluation_split": "VALIDATION", "status": status, "total": total, "pending": counts["PENDING"], "processing": counts["PROCESSING"], "rate_limited": counts["RATE_LIMITED"], "retry_scheduled": counts["RETRY_SCHEDULED"], "completed": counts["COMPLETED"], "failed": counts["FAILED"], "cancelled": counts["CANCELLED"], "jobs": jobs}, rows.Err()
}

func (s *Server) processMultimodalExtractionExperiment(ctx context.Context, experimentID string) {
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
		return
	}
	cfg := map[string]any{}
	_ = json.Unmarshal(cfgBytes, &cfg)
	rows, err := s.db.QueryContext(ctx, `SELECT j.id,j.document_id,j.document_type,d.original_filename,d.storage_key,j.attempt_count,COALESCE(j.gemini_file_name,''),COALESCE(j.gemini_file_uri,''),j.gemini_file_expires_at FROM multimodal_extraction_jobs j JOIN documents d ON d.id=j.document_id WHERE j.experiment_id=? AND j.split='VALIDATION' AND j.status='PENDING' ORDER BY d.original_filename`, experimentID)
	if err != nil {
		return
	}
	jobs := []multimodalExtractionJob{}
	for rows.Next() {
		var j multimodalExtractionJob
		if err := rows.Scan(&j.ID, &j.DocumentID, &j.DocumentType, &j.Filename, &j.StorageKey, &j.AttemptCount, &j.GeminiFileName, &j.GeminiFileURI, &j.GeminiFileExpiresAt); err == nil {
			jobs = append(jobs, j)
		}
	}
	rows.Close()
	for _, job := range jobs {
		pause, retryAt := s.processOneMultimodalExtractionJob(ctx, experimentID, job, cfg)
		if pause != "" {
			_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status=? WHERE id=?`, pause, experimentID)
			s.scheduleMultimodalExtractionResume(experimentID, retryAt)
			return
		}
	}
	s.finalizeMultimodalExtractionExperiment(ctx, experimentID, cfg)
}

func (s *Server) processOneMultimodalExtractionJob(ctx context.Context, experimentID string, job multimodalExtractionJob, cfg map[string]any) (string, time.Time) {
	const maxAttempts = 4
	attempt := job.AttemptCount + 1
	if attempt > maxAttempts {
		_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_extraction_jobs SET status='FAILED',last_error='retry budget exhausted',completed_at=NOW(6) WHERE id=?`, job.ID)
		return "", time.Time{}
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_extraction_jobs SET status='PROCESSING',attempt_count=attempt_count+1,started_at=COALESCE(started_at,NOW(6)),last_error=NULL,next_retry_at=NULL WHERE id=?`, job.ID)
	fieldRows, err := s.db.QueryContext(ctx, `SELECT field_name FROM extraction_benchmark_fields WHERE benchmark_id=(SELECT benchmark_id FROM multimodal_extraction_jobs WHERE id=?) AND document_type=? AND tier='CORE' ORDER BY field_name`, job.ID, job.DocumentType)
	if err != nil {
		return s.failExtractionJob(ctx, job.ID, err, attempt >= maxAttempts)
	}
	fields := []string{}
	for fieldRows.Next() {
		var f string
		_ = fieldRows.Scan(&f)
		fields = append(fields, f)
	}
	fieldRows.Close()
	r, err := s.store.Get(ctx, job.StorageKey)
	if err != nil {
		return s.failExtractionJob(ctx, job.ID, err, attempt >= maxAttempts)
	}
	data, err := io.ReadAll(io.LimitReader(r, s.cfg.MaxUploadBytes+1))
	_ = r.Close()
	if err != nil {
		return s.failExtractionJob(ctx, job.ID, err, attempt >= maxAttempts)
	}
	expires := ""
	if job.GeminiFileExpiresAt.Valid {
		expires = job.GeminiFileExpiresAt.Time.UTC().Format(time.RFC3339Nano)
	}
	req := intelligence.MultimodalExtractionRequest{Configuration: cfg, EvalSamples: []intelligence.MultimodalExtractionSample{{DocumentID: job.DocumentID, Filename: job.Filename, DocumentType: job.DocumentType, Fields: fields, PDFBase64: base64.StdEncoding.EncodeToString(data), GeminiFileName: job.GeminiFileName, GeminiFileURI: job.GeminiFileURI, GeminiFileExpiresAt: expires}}}
	callCtx, cancel := context.WithTimeout(ctx, 360*time.Second)
	result, callErr := s.intel.RunMultimodalExtraction(callCtx, req)
	cancel()
	if retryAfter, msg, fileMeta, ok := multimodalQuotaRetry(callErr); ok {
		retryAt := time.Now().UTC().Add(maxDuration(retryAfter, 5*time.Second))
		_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_extraction_jobs SET status='RATE_LIMITED',last_error=?,next_retry_at=?,gemini_file_name=?,gemini_file_uri=?,gemini_file_expires_at=? WHERE id=?`, msg, retryAt, fileMeta.Name, fileMeta.URI, fileMeta.ExpiresAt, job.ID)
		return "WAITING_FOR_QUOTA", retryAt
	}
	if retryAfter, msg, fileMeta, ok := multimodalTransientRetry(callErr, attempt); ok {
		retryAt := time.Now().UTC().Add(maxDuration(retryAfter, 10*time.Minute))
		_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_extraction_jobs SET status='RETRY_SCHEDULED',last_error=?,next_retry_at=?,gemini_file_name=?,gemini_file_uri=?,gemini_file_expires_at=? WHERE id=?`, msg, retryAt, fileMeta.Name, fileMeta.URI, fileMeta.ExpiresAt, job.ID)
		return "WAITING_FOR_PROVIDER", retryAt
	}
	if callErr != nil {
		return s.failExtractionJob(ctx, job.ID, callErr, attempt >= maxAttempts)
	}
	predJSON, _ := json.Marshal(result.Predictions)
	pipeJSON, _ := json.Marshal(result.Pipeline)
	_, err = s.db.ExecContext(ctx, `UPDATE multimodal_extraction_jobs SET status='COMPLETED',predictions_json=?,pipeline_json=?,last_error=NULL,next_retry_at=NULL,gemini_file_name=NULL,gemini_file_uri=NULL,gemini_file_expires_at=NULL,completed_at=NOW(6) WHERE id=?`, predJSON, pipeJSON, job.ID)
	if err != nil {
		return s.failExtractionJob(ctx, job.ID, err, true)
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET provider_failure_streak=0,provider_pause_count=0,provider_next_retry_at=NULL WHERE id=?`, experimentID)
	return "", time.Time{}
}

func (s *Server) failExtractionJob(ctx context.Context, jobID string, err error, terminal bool) (string, time.Time) {
	st := "PENDING"
	if terminal {
		st = "FAILED"
	}
	msg := err.Error()
	if len(msg) > 2000 {
		msg = msg[:2000]
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE multimodal_extraction_jobs SET status=?,last_error=?,completed_at=IF(?='FAILED',NOW(6),NULL) WHERE id=?`, st, msg, st, jobID)
	return "", time.Time{}
}

func (s *Server) finalizeMultimodalExtractionExperiment(ctx context.Context, experimentID string, cfg map[string]any) {
	var pending, processing, rate, retry, failed, completed int
	_ = s.db.QueryRowContext(ctx, `SELECT SUM(status='PENDING'),SUM(status='PROCESSING'),SUM(status='RATE_LIMITED'),SUM(status='RETRY_SCHEDULED'),SUM(status='FAILED'),SUM(status='COMPLETED') FROM multimodal_extraction_jobs WHERE experiment_id=? AND split='VALIDATION'`, experimentID).Scan(&pending, &processing, &rate, &retry, &failed, &completed)
	if rate > 0 {
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='WAITING_FOR_QUOTA' WHERE id=?`, experimentID)
		return
	}
	if retry > 0 {
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='WAITING_FOR_PROVIDER' WHERE id=?`, experimentID)
		return
	}
	if pending > 0 || processing > 0 {
		return
	}
	if failed > 0 {
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='PARTIAL_FAILURE',completed_at=NOW(6) WHERE id=?`, experimentID)
		return
	}
	var benchmarkID string
	_ = s.db.QueryRowContext(ctx, `SELECT benchmark_id FROM multimodal_extraction_jobs WHERE experiment_id=? AND split='VALIDATION' LIMIT 1`, experimentID).Scan(&benchmarkID)
	_, truth, err := s.loadFrozenTextExtractionValidation(ctx, benchmarkID, "VALIDATION")
	if err != nil {
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='FAILED' WHERE id=?`, experimentID)
		return
	}
	rows, err := s.db.QueryContext(ctx, `SELECT predictions_json,pipeline_json FROM multimodal_extraction_jobs WHERE experiment_id=? AND split='VALIDATION' AND status='COMPLETED' ORDER BY document_id`, experimentID)
	if err != nil {
		return
	}
	preds := []intelligence.TextExtractionPrediction{}
	model := map[string]any{"name": "multimodal_structured_extraction", "model": "gemini-3.5-flash-lite", "prompt_version": "health-admin-structured-extraction-v1"}
	for rows.Next() {
		var pb, mb []byte
		if rows.Scan(&pb, &mb) == nil {
			var p []intelligence.TextExtractionPrediction
			_ = json.Unmarshal(pb, &p)
			preds = append(preds, p...)
			var mm map[string]any
			if json.Unmarshal(mb, &mm) == nil {
				model = mm
			}
		}
	}
	rows.Close()
	metrics, scored, err := scoreFrozenExtraction(truth, preds)
	if err != nil {
		return
	}
	if err := s.persistTextExtractionExperiment(ctx, experimentID, benchmarkID, "VALIDATION", metrics, model, scored); err != nil {
		_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='FAILED' WHERE id=?`, experimentID)
		return
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='COMPLETED',completed_at=NOW(6) WHERE id=?`, experimentID)
}

func (s *Server) scheduleMultimodalExtractionResume(experimentID string, retryAt time.Time) {
	go func() {
		d := time.Until(retryAt)
		if d > 0 {
			time.Sleep(d + 500*time.Millisecond)
		}
		s.resumeMultimodalExtractionExperiment(experimentID)
	}()
}
func (s *Server) resumeMultimodalExtractionExperiment(experimentID string) {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE experiments SET status='QUEUED' WHERE id=? AND pipeline_name='multimodal_extraction' AND status IN ('WAITING_FOR_QUOTA','WAITING_FOR_PROVIDER','WAITING_FOR_RETRY') AND EXISTS(SELECT 1 FROM multimodal_extraction_jobs WHERE experiment_id=? AND split='VALIDATION' AND status IN ('RATE_LIMITED','RETRY_SCHEDULED') AND next_retry_at<=UTC_TIMESTAMP(6))`, experimentID, experimentID)
	if err != nil {
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE multimodal_extraction_jobs SET status='PENDING',next_retry_at=NULL,last_error=NULL WHERE experiment_id=? AND split='VALIDATION' AND status IN ('RATE_LIMITED','RETRY_SCHEDULED') AND next_retry_at<=UTC_TIMESTAMP(6)`, experimentID); err != nil {
		return
	}
	if tx.Commit() != nil {
		return
	}
	go s.processMultimodalExtractionExperiment(context.Background(), experimentID)
}
func (s *Server) runMultimodalExtractionScheduler() {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		rows, err := s.db.Query(`SELECT DISTINCT experiment_id,split FROM multimodal_extraction_jobs WHERE status IN ('RATE_LIMITED','RETRY_SCHEDULED') AND next_retry_at<=UTC_TIMESTAMP(6)`)
		if err != nil {
			continue
		}
		type due struct{ id, split string }
		items := []due{}
		for rows.Next() {
			var item due
			if rows.Scan(&item.id, &item.split) == nil {
				items = append(items, item)
			}
		}
		rows.Close()
		for _, item := range items {
			if item.split == "TEST" {
				s.resumeExtractionFinalTest(item.id)
			} else {
				s.resumeMultimodalExtractionExperiment(item.id)
			}
		}
	}
}
func (s *Server) resumeMultimodalExtractionExperiments() {
	rows, err := s.db.Query(`SELECT id FROM experiments WHERE pipeline_name='multimodal_extraction' AND status IN ('QUEUED','RUNNING')`)
	if err == nil {
		ids := []string{}
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			_, _ = s.db.Exec(`UPDATE multimodal_extraction_jobs SET status='PENDING',last_error=CONCAT(COALESCE(last_error,''),' Recovered after API restart.'),next_retry_at=NULL WHERE experiment_id=? AND split='VALIDATION' AND status='PROCESSING'`, id)
			_, _ = s.db.Exec(`UPDATE experiments SET status='QUEUED' WHERE id=?`, id)
			go s.processMultimodalExtractionExperiment(context.Background(), id)
		}
	}
}

var _ = fmt.Sprintf
