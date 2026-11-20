package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"health-admin/apps/api/internal/intelligence"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (s *Server) runExtractionFinalTest(c *gin.Context) {
	experimentID := c.Param("id")
	var pipeline, version, model, prompt, status, datasetID string
	if err := s.db.QueryRowContext(c, `SELECT pipeline_name,pipeline_version,COALESCE(model_version,''),COALESCE(prompt_version,''),status,dataset_id FROM experiments WHERE id=?`, experimentID).Scan(&pipeline, &version, &model, &prompt, &status, &datasetID); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "experiment not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to read experiment", "detail": err.Error()})
		return
	}
	if pipeline != "multimodal_extraction" || version != "v2" || model != "gemini-3.5-flash-lite" || prompt != "health-admin-structured-extraction-v2-schema-constrained" {
		c.JSON(409, gin.H{"error": "final extraction TEST is locked to selected EXP-006B configuration"})
		return
	}
	if status != "COMPLETED" {
		c.JSON(409, gin.H{"error": "EXP-006B validation must be completed before final TEST"})
		return
	}
	var valRuns int
	_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM extraction_experiment_runs WHERE experiment_id=? AND evaluation_split='VALIDATION' AND status='COMPLETED'`, experimentID).Scan(&valRuns)
	if valRuns == 0 {
		c.JSON(409, gin.H{"error": "completed EXP-006B validation result is required before final TEST"})
		return
	}
	var testRuns int
	_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM extraction_experiment_runs WHERE experiment_id=? AND evaluation_split='TEST'`, experimentID).Scan(&testRuns)
	if testRuns > 0 {
		c.JSON(409, gin.H{"error": "final extraction TEST is already complete and permanently locked"})
		return
	}
	var benchmarkID string
	if err := s.db.QueryRowContext(c, `SELECT id FROM extraction_benchmarks WHERE dataset_id=? AND name='health-admin-extraction' AND version='v1' AND status='FROZEN'`, datasetID).Scan(&benchmarkID); err != nil {
		c.JSON(409, gin.H{"error": "frozen health-admin-extraction-v1 benchmark is required"})
		return
	}

	var stateStatus string
	err := s.db.QueryRowContext(c, `SELECT status FROM extraction_final_test_state WHERE experiment_id=?`, experimentID).Scan(&stateStatus)
	if err == nil {
		p, _ := s.extractionFinalTestProgress(c, experimentID)
		if stateStatus == "COMPLETED" {
			c.JSON(409, gin.H{"error": "final extraction TEST is already complete and permanently locked"})
			return
		}
		c.JSON(http.StatusAccepted, p)
		return
	} else if err != sql.ErrNoRows {
		c.JSON(500, gin.H{"error": "failed to read final TEST state", "detail": err.Error()})
		return
	}

	rows, err := s.db.QueryContext(c, `SELECT document_id,document_type FROM extraction_benchmark_documents WHERE benchmark_id=? AND split='TEST' AND scope='PRIMARY_EXTRACTION' ORDER BY document_id`, benchmarkID)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load frozen TEST documents", "detail": err.Error()})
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
	if len(refs) == 0 {
		c.JSON(409, gin.H{"error": "frozen benchmark contains no primary TEST documents"})
		return
	}
	tx, err := s.db.BeginTx(c, nil)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(c, `INSERT INTO extraction_final_test_state (experiment_id,benchmark_id,status,started_at) VALUES (?,?,'QUEUED',NOW(6))`, experimentID, benchmarkID); err != nil {
		c.JSON(500, gin.H{"error": "failed to create final TEST state", "detail": err.Error()})
		return
	}
	for _, r := range refs {
		if _, err = tx.ExecContext(c, `INSERT INTO multimodal_extraction_jobs (id,experiment_id,benchmark_id,document_id,document_type,split) VALUES (?,?,?,?,?,'TEST')`, uuid.NewString(), experimentID, benchmarkID, r.id, r.dt); err != nil {
			c.JSON(500, gin.H{"error": "failed to create final TEST jobs", "detail": err.Error()})
			return
		}
	}
	if err = tx.Commit(); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	go s.processExtractionFinalTest(context.Background(), experimentID)
	p, _ := s.extractionFinalTestProgress(context.Background(), experimentID)
	c.JSON(http.StatusAccepted, p)
}

func (s *Server) getExtractionFinalTestProgress(c *gin.Context) {
	p, err := s.extractionFinalTestProgress(c, c.Param("id"))
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "final extraction TEST has not been started"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, p)
}

func (s *Server) extractionFinalTestProgress(ctx context.Context, experimentID string) (gin.H, error) {
	var st string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM extraction_final_test_state WHERE experiment_id=?`, experimentID).Scan(&st); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT j.document_id,d.original_filename,j.status,j.attempt_count,COALESCE(j.last_error,''),j.next_retry_at FROM multimodal_extraction_jobs j JOIN documents d ON d.id=j.document_id WHERE j.experiment_id=? AND j.split='TEST' ORDER BY d.original_filename`, experimentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{"PENDING": 0, "PROCESSING": 0, "RATE_LIMITED": 0, "RETRY_SCHEDULED": 0, "COMPLETED": 0, "FAILED": 0, "CANCELLED": 0}
	jobs := []gin.H{}
	for rows.Next() {
		var id, fn, js, msg string
		var attempts int
		var next sql.NullTime
		if err := rows.Scan(&id, &fn, &js, &attempts, &msg, &next); err != nil {
			return nil, err
		}
		counts[js]++
		item := gin.H{"document_id": id, "filename": fn, "status": js, "attempt_count": attempts}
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
	return gin.H{"experiment_id": experimentID, "evaluation_split": "TEST", "status": st, "total": total, "pending": counts["PENDING"], "processing": counts["PROCESSING"], "rate_limited": counts["RATE_LIMITED"], "retry_scheduled": counts["RETRY_SCHEDULED"], "completed": counts["COMPLETED"], "failed": counts["FAILED"], "cancelled": counts["CANCELLED"], "jobs": jobs}, rows.Err()
}

func (s *Server) processExtractionFinalTest(ctx context.Context, experimentID string) {
	res, err := s.db.ExecContext(ctx, `UPDATE extraction_final_test_state SET status='RUNNING' WHERE experiment_id=? AND status='QUEUED'`, experimentID)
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
	rows, err := s.db.QueryContext(ctx, `SELECT j.id,j.document_id,j.document_type,d.original_filename,d.storage_key,j.attempt_count,COALESCE(j.gemini_file_name,''),COALESCE(j.gemini_file_uri,''),j.gemini_file_expires_at FROM multimodal_extraction_jobs j JOIN documents d ON d.id=j.document_id WHERE j.experiment_id=? AND j.split='TEST' AND j.status='PENDING' ORDER BY d.original_filename`, experimentID)
	if err != nil {
		return
	}
	jobs := []multimodalExtractionJob{}
	for rows.Next() {
		var j multimodalExtractionJob
		if rows.Scan(&j.ID, &j.DocumentID, &j.DocumentType, &j.Filename, &j.StorageKey, &j.AttemptCount, &j.GeminiFileName, &j.GeminiFileURI, &j.GeminiFileExpiresAt) == nil {
			jobs = append(jobs, j)
		}
	}
	rows.Close()
	for _, job := range jobs {
		pause, retryAt := s.processOneMultimodalExtractionJob(ctx, experimentID, job, cfg)
		if pause != "" {
			_, _ = s.db.ExecContext(ctx, `UPDATE extraction_final_test_state SET status=? WHERE experiment_id=?`, pause, experimentID)
			s.scheduleExtractionFinalTestResume(experimentID, retryAt)
			return
		}
	}
	s.finalizeExtractionFinalTest(ctx, experimentID, cfg)
}

func (s *Server) finalizeExtractionFinalTest(ctx context.Context, experimentID string, cfg map[string]any) {
	var pending, processing, rate, retry, failed int
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(status='PENDING'),0),COALESCE(SUM(status='PROCESSING'),0),COALESCE(SUM(status='RATE_LIMITED'),0),COALESCE(SUM(status='RETRY_SCHEDULED'),0),COALESCE(SUM(status='FAILED'),0) FROM multimodal_extraction_jobs WHERE experiment_id=? AND split='TEST'`, experimentID).Scan(&pending, &processing, &rate, &retry, &failed)
	if rate > 0 {
		_, _ = s.db.ExecContext(ctx, `UPDATE extraction_final_test_state SET status='WAITING_FOR_QUOTA' WHERE experiment_id=?`, experimentID)
		return
	}
	if retry > 0 {
		_, _ = s.db.ExecContext(ctx, `UPDATE extraction_final_test_state SET status='WAITING_FOR_PROVIDER' WHERE experiment_id=?`, experimentID)
		return
	}
	if pending > 0 || processing > 0 {
		return
	}
	if failed > 0 {
		_, _ = s.db.ExecContext(ctx, `UPDATE extraction_final_test_state SET status='PARTIAL_FAILURE',completed_at=NOW(6) WHERE experiment_id=?`, experimentID)
		return
	}
	var benchmarkID string
	if err := s.db.QueryRowContext(ctx, `SELECT benchmark_id FROM extraction_final_test_state WHERE experiment_id=?`, experimentID).Scan(&benchmarkID); err != nil {
		return
	}
	_, truth, err := s.loadFrozenTextExtractionValidation(ctx, benchmarkID, "TEST")
	if err != nil {
		log.Printf("extraction_final_test_finalize experiment_id=%s step=load_truth error=%v", experimentID, err)
		_, _ = s.db.ExecContext(ctx, `UPDATE extraction_final_test_state SET status='FAILED',completed_at=NOW(6) WHERE experiment_id=?`, experimentID)
		return
	}
	rows, err := s.db.QueryContext(ctx, `SELECT predictions_json,pipeline_json FROM multimodal_extraction_jobs WHERE experiment_id=? AND split='TEST' AND status='COMPLETED' ORDER BY document_id`, experimentID)
	if err != nil {
		log.Printf("extraction_final_test_finalize experiment_id=%s step=load_predictions error=%v", experimentID, err)
		_, _ = s.db.ExecContext(ctx, `UPDATE extraction_final_test_state SET status='FAILED',completed_at=NOW(6) WHERE experiment_id=?`, experimentID)
		return
	}
	preds := []intelligence.TextExtractionPrediction{}
	model := map[string]any{"name": "multimodal_structured_extraction", "model": "gemini-3.5-flash-lite", "prompt_version": "health-admin-structured-extraction-v2-schema-constrained"}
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
		log.Printf("extraction_final_test_finalize experiment_id=%s step=score error=%v", experimentID, err)
		_, _ = s.db.ExecContext(ctx, `UPDATE extraction_final_test_state SET status='FAILED',completed_at=NOW(6) WHERE experiment_id=?`, experimentID)
		return
	}
	if err := s.persistTextExtractionExperiment(ctx, experimentID, benchmarkID, "TEST", metrics, model, scored); err != nil {
		log.Printf("extraction_final_test_finalize experiment_id=%s step=persist_results error=%v", experimentID, err)
		_, _ = s.db.ExecContext(ctx, `UPDATE extraction_final_test_state SET status='FAILED',completed_at=NOW(6) WHERE experiment_id=?`, experimentID)
		return
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE extraction_final_test_state SET status='COMPLETED',completed_at=NOW(6) WHERE experiment_id=?`, experimentID)
}

func (s *Server) scheduleExtractionFinalTestResume(experimentID string, retryAt time.Time) {
	go func() {
		d := time.Until(retryAt)
		if d > 0 {
			time.Sleep(d + 500*time.Millisecond)
		}
		s.resumeExtractionFinalTest(experimentID)
	}()
}
func (s *Server) resumeExtractionFinalTest(experimentID string) {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE extraction_final_test_state SET status='QUEUED' WHERE experiment_id=? AND status IN ('WAITING_FOR_QUOTA','WAITING_FOR_PROVIDER') AND EXISTS(SELECT 1 FROM multimodal_extraction_jobs WHERE experiment_id=? AND split='TEST' AND status IN ('RATE_LIMITED','RETRY_SCHEDULED') AND next_retry_at<=UTC_TIMESTAMP(6))`, experimentID, experimentID)
	if err != nil {
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE multimodal_extraction_jobs SET status='PENDING',next_retry_at=NULL,last_error=NULL WHERE experiment_id=? AND split='TEST' AND status IN ('RATE_LIMITED','RETRY_SCHEDULED') AND next_retry_at<=UTC_TIMESTAMP(6)`, experimentID); err != nil {
		return
	}
	if tx.Commit() != nil {
		return
	}
	go s.processExtractionFinalTest(context.Background(), experimentID)
}

func (s *Server) finalizeExtractionFinalTestFromStoredJobs(c *gin.Context) {
	experimentID := c.Param("id")
	var state string
	if err := s.db.QueryRowContext(c, `SELECT status FROM extraction_final_test_state WHERE experiment_id=?`, experimentID).Scan(&state); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "final extraction TEST has not been run"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to read final TEST state", "detail": err.Error()})
		return
	}
	if state == "COMPLETED" {
		c.JSON(409, gin.H{"error": "final extraction TEST is already complete and locked"})
		return
	}
	var total, completed, unfinished int
	if err := s.db.QueryRowContext(c, `SELECT COUNT(*),COALESCE(SUM(status='COMPLETED'),0),COALESCE(SUM(status<>'COMPLETED'),0) FROM multimodal_extraction_jobs WHERE experiment_id=? AND split='TEST'`, experimentID).Scan(&total, &completed, &unfinished); err != nil {
		c.JSON(500, gin.H{"error": "failed to inspect stored TEST jobs", "detail": err.Error()})
		return
	}
	if total == 0 || unfinished != 0 || completed != total {
		c.JSON(409, gin.H{"error": "all final TEST document jobs must be completed before finalization", "total": total, "completed": completed, "unfinished": unfinished})
		return
	}
	var existing int
	_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM extraction_experiment_runs WHERE experiment_id=? AND evaluation_split='TEST'`, experimentID).Scan(&existing)
	if existing > 0 {
		c.JSON(409, gin.H{"error": "final TEST result already exists and is locked"})
		return
	}
	_, _ = s.db.ExecContext(c, `UPDATE extraction_final_test_state SET status='RUNNING',completed_at=NULL WHERE experiment_id=?`, experimentID)
	go s.finalizeExtractionFinalTest(context.Background(), experimentID, map[string]any{})
	c.JSON(http.StatusAccepted, gin.H{"status": "FINALIZING", "message": "Recomputing final TEST metrics from the 8 stored completed document predictions; Gemini will not be called again."})
}

func (s *Server) getExtractionFinalTestResults(c *gin.Context) {
	experimentID := c.Param("id")
	var state string
	if err := s.db.QueryRowContext(c, `SELECT status FROM extraction_final_test_state WHERE experiment_id=?`, experimentID).Scan(&state); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "final extraction TEST has not been run"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to read final TEST state"})
		return
	}
	if state != "COMPLETED" {
		c.JSON(409, gin.H{"error": "final extraction TEST is not complete", "status": state})
		return
	}
	s.getExtractionExperimentResultsForSplit(c, experimentID, "TEST")
}

func (s *Server) resumeExtractionFinalTests() {
	rows, err := s.db.Query(`SELECT experiment_id,status FROM extraction_final_test_state WHERE status IN ('QUEUED','RUNNING')`)
	if err != nil {
		return
	}
	type item struct{ id, status string }
	items := []item{}
	for rows.Next() {
		var x item
		if rows.Scan(&x.id, &x.status) == nil {
			items = append(items, x)
		}
	}
	rows.Close()
	for _, x := range items {
		_, _ = s.db.Exec(`UPDATE multimodal_extraction_jobs SET status='PENDING',last_error=CONCAT(COALESCE(last_error,''),' Recovered after API restart.'),next_retry_at=NULL WHERE experiment_id=? AND split='TEST' AND status='PROCESSING'`, x.id)
		_, _ = s.db.Exec(`UPDATE extraction_final_test_state SET status='QUEUED' WHERE experiment_id=?`, x.id)
		go s.processExtractionFinalTest(context.Background(), x.id)
	}
}
