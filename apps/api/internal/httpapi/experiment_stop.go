package httpapi

import (
	"database/sql"
	"net/http"

	"github.com/gin-gonic/gin"
)

func (s *Server) stopMultimodalExperiment(c *gin.Context) {
	experimentID := c.Param("id")
	ctx := c.Request.Context()

	var pipeline, status string
	if err := s.db.QueryRowContext(ctx, `SELECT pipeline_name,status FROM experiments WHERE id=?`, experimentID).Scan(&pipeline, &status); err != nil {
		if err == sql.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "experiment not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database query failed", "detail": err.Error()})
		return
	}
	if pipeline != "multimodal_zero_shot" {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "experiment pipeline must be multimodal_zero_shot"})
		return
	}
	if status == "COMPLETED" {
		c.JSON(http.StatusConflict, gin.H{"error": "completed experiment cannot be stopped"})
		return
	}
	if status == "STOPPED" {
		progress, _ := s.multimodalProgress(ctx, experimentID)
		c.JSON(http.StatusOK, progress)
		return
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to start stop transaction", "detail": err.Error()})
		return
	}
	defer tx.Rollback()

	if _, err = tx.ExecContext(ctx, `
        UPDATE multimodal_experiment_jobs
        SET status='CANCELLED', next_retry_at=NULL, last_error='Experiment stopped by user.', completed_at=NOW(6)
        WHERE experiment_id=? AND status<>'COMPLETED'`, experimentID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to cancel multimodal jobs", "detail": err.Error()})
		return
	}
	if _, err = tx.ExecContext(ctx, `
        UPDATE experiments
        SET status='STOPPED', provider_failure_streak=0, provider_pause_count=0, provider_next_retry_at=NULL, completed_at=NOW(6)
        WHERE id=?`, experimentID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to stop experiment", "detail": err.Error()})
		return
	}
	if err = tx.Commit(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to commit experiment stop", "detail": err.Error()})
		return
	}

	progress, err := s.multimodalProgress(ctx, experimentID)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"experiment_id": experimentID, "status": "STOPPED"})
		return
	}
	c.JSON(http.StatusOK, progress)
}
