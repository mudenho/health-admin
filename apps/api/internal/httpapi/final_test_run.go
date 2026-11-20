package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"health-admin/apps/api/internal/intelligence"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (s *Server) runFinalTestExperiment(c *gin.Context) {
	experimentID := c.Param("id")
	ctx := c.Request.Context()

	var pipeline, status string
	if err := s.db.QueryRowContext(ctx, `SELECT pipeline_name,status FROM experiments WHERE id=?`, experimentID).Scan(&pipeline, &status); err != nil {
		if err == sql.ErrNoRows {
			c.JSON(404, gin.H{"error": "experiment not found"})
			return
		}
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	if pipeline != "multimodal_zero_shot" {
		c.JSON(422, gin.H{"error": "final TEST evaluation is enabled for the selected multimodal experiment"})
		return
	}
	if status != "COMPLETED" {
		c.JSON(409, gin.H{"error": "validation must be completed before the final TEST evaluation"})
		return
	}

	var validationCount int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM experiment_metrics WHERE experiment_id=? AND evaluation_split='VALIDATION'`, experimentID).Scan(&validationCount); err != nil {
		c.JSON(500, gin.H{"error": "could not verify validation results"})
		return
	}
	if validationCount == 0 {
		c.JSON(422, gin.H{"error": "completed VALIDATION metrics are required before TEST may be opened"})
		return
	}

	var finalCount int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM final_test_metrics WHERE experiment_id=?`, experimentID).Scan(&finalCount); err != nil {
		c.JSON(500, gin.H{"error": "could not verify final test status"})
		return
	}
	if finalCount > 0 {
		c.JSON(409, gin.H{"error": "final TEST has already been completed for this experiment and is locked"})
		return
	}

	// Validation jobs are execution scratch state. Validation predictions/metrics
	// are already frozen in classification_results + experiment_metrics.
	if _, err := s.db.ExecContext(ctx, `DELETE FROM multimodal_experiment_jobs WHERE experiment_id=?`, experimentID); err != nil {
		c.JSON(500, gin.H{"error": "could not prepare final test jobs"})
		return
	}

	progress, err := s.queueMultimodalExperiment(ctx, experimentID, "TEST", false)
	if err != nil {
		writeMultimodalQueueError(c, err)
		return
	}
	go s.processMultimodalExperiment(context.Background(), experimentID)
	c.JSON(202, progress)
}

func (s *Server) persistFinalTestExperiment(ctx context.Context, experimentID string, result *intelligence.TextBaselineResponse) error {
	labelOrder, _ := json.Marshal(result.Evaluation.LabelOrder)
	matrix, _ := json.Marshal(result.Evaluation.ConfusionMatrix)
	perClass, _ := json.Marshal(result.Evaluation.PerClass)
	evalCounts, _ := json.Marshal(result.Evaluation.ClassCounts)
	modelJSON, _ := json.Marshal(result.Model)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var existing int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM final_test_metrics WHERE experiment_id=?`, experimentID).Scan(&existing); err != nil {
		return err
	}
	if existing > 0 {
		return errors.New("final TEST metrics already exist; evaluation is locked")
	}

	for _, pred := range result.Predictions {
		if _, err = tx.ExecContext(ctx, `
            INSERT INTO final_test_classification_results
            (id,experiment_id,document_id,actual_class,predicted_class,confidence,correct)
            VALUES (?,?,?,?,?,?,?)
            ON DUPLICATE KEY UPDATE actual_class=VALUES(actual_class),predicted_class=VALUES(predicted_class),confidence=VALUES(confidence),correct=VALUES(correct)`,
			uuid.NewString(), experimentID, pred.DocumentID, pred.ActualClass, pred.PredictedClass, pred.Confidence, pred.Correct); err != nil {
			return err
		}
	}

	if _, err = tx.ExecContext(ctx, `
        INSERT INTO final_test_metrics
        (id,experiment_id,evaluation_split,training_sample_count,evaluation_sample_count,accuracy,macro_precision,macro_recall,macro_f1,label_order_json,confusion_matrix_json,per_class_json,evaluation_class_counts_json,model_json)
        VALUES (?,?,'TEST',?,?,?,?,?,?,?,?,?,?,?)`,
		uuid.NewString(), experimentID, result.Training.SampleCount, result.Evaluation.SampleCount,
		result.Evaluation.Accuracy, result.Evaluation.MacroPrecision, result.Evaluation.MacroRecall, result.Evaluation.MacroF1,
		string(labelOrder), string(matrix), string(perClass), string(evalCounts), string(modelJSON)); err != nil {
		return err
	}

	if _, err = tx.ExecContext(ctx, `UPDATE experiments SET status='COMPLETED',completed_at=NOW(6),provider_failure_streak=0,provider_pause_count=0,provider_next_retry_at=NULL WHERE id=?`, experimentID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Server) getFinalTestResults(c *gin.Context) {
	experimentID := c.Param("id")
	var split string
	var trainCount, evalCount int
	var accuracy, precision, recall, f1 float64
	var labelJSON, matrixJSON, perClassJSON, evalCountsJSON, modelJSON []byte
	err := s.db.QueryRowContext(c, `
        SELECT evaluation_split,training_sample_count,evaluation_sample_count,accuracy,macro_precision,macro_recall,macro_f1,
               label_order_json,confusion_matrix_json,per_class_json,evaluation_class_counts_json,COALESCE(model_json,JSON_OBJECT())
        FROM final_test_metrics WHERE experiment_id=?`, experimentID).Scan(
		&split, &trainCount, &evalCount, &accuracy, &precision, &recall, &f1,
		&labelJSON, &matrixJSON, &perClassJSON, &evalCountsJSON, &modelJSON,
	)
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "final TEST has not been completed"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}

	decode := func(raw []byte) any {
		var v any
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &v)
		}
		return v
	}

	rows, err := s.db.QueryContext(c, `
        SELECT r.document_id,d.original_filename,r.actual_class,r.predicted_class,r.confidence,r.correct
        FROM final_test_classification_results r
        JOIN documents d ON d.id=r.document_id
        WHERE r.experiment_id=?
        ORDER BY d.original_filename`, experimentID)
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	defer rows.Close()
	predictions := []gin.H{}
	for rows.Next() {
		var docID, filename, actual, predicted string
		var confidence float64
		var correct bool
		if err := rows.Scan(&docID, &filename, &actual, &predicted, &confidence, &correct); err != nil {
			c.JSON(500, gin.H{"error": "database read failed"})
			return
		}
		predictions = append(predictions, gin.H{
			"document_id": docID, "filename": filename, "split": "TEST", "actual_class": actual,
			"predicted_class": predicted, "confidence": confidence, "correct": correct,
		})
	}

	c.JSON(200, gin.H{
		"experiment_id":           experimentID,
		"evaluation_split":        split,
		"training_sample_count":   trainCount,
		"evaluation_sample_count": evalCount,
		"metrics":                 gin.H{"accuracy": accuracy, "macro_precision": precision, "macro_recall": recall, "macro_f1": f1},
		"label_order":             decode(labelJSON),
		"confusion_matrix":        decode(matrixJSON),
		"per_class":               decode(perClassJSON),
		"training_class_counts":   map[string]int{},
		"evaluation_class_counts": decode(evalCountsJSON),
		"model":                   decode(modelJSON),
		"predictions":             predictions,
		"locked":                  true,
	})
}
