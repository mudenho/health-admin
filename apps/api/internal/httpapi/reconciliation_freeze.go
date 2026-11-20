package httpapi

import (
	"database/sql"
	"time"

	"github.com/gin-gonic/gin"
)

func (s *Server) getReconciliationMethodFreeze(c *gin.Context) {
	var id, freezeKey, status, schemaVersion, pairingVersion, reconciliationVersion string
	var modelName, classificationPrompt, extractionPrompt, canonicalBenchmarkID, developmentBenchmarkID, notes string
	var canonicalRunID, developmentRunID sql.NullString
	var frozenAt time.Time
	err := s.db.QueryRowContext(c, `SELECT id,freeze_key,status,schema_version,pairing_version,reconciliation_version,model_name,classification_prompt_version,extraction_prompt_version,canonical_benchmark_id,canonical_run_id,development_e2e_benchmark_id,development_e2e_run_id,notes,frozen_at
		FROM reconciliation_method_freezes ORDER BY frozen_at DESC LIMIT 1`).Scan(
		&id, &freezeKey, &status, &schemaVersion, &pairingVersion, &reconciliationVersion, &modelName, &classificationPrompt, &extractionPrompt,
		&canonicalBenchmarkID, &canonicalRunID, &developmentBenchmarkID, &developmentRunID, &notes, &frozenAt,
	)
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "no reconciliation method freeze has been recorded"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load reconciliation method freeze", "detail": err.Error()})
		return
	}
	out := gin.H{
		"id": id, "freeze_key": freezeKey, "status": status, "schema_version": schemaVersion,
		"pairing_version": pairingVersion, "reconciliation_version": reconciliationVersion, "model_name": modelName,
		"classification_prompt_version": classificationPrompt, "extraction_prompt_version": extractionPrompt,
		"canonical_benchmark_id": canonicalBenchmarkID, "development_e2e_benchmark_id": developmentBenchmarkID,
		"notes": notes, "frozen_at": frozenAt,
	}
	if canonicalRunID.Valid {
		out["canonical_run_id"] = canonicalRunID.String
	}
	if developmentRunID.Valid {
		out["development_e2e_run_id"] = developmentRunID.String
	}
	c.JSON(200, out)
}
