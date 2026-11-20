package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"health-admin/apps/api/internal/intelligence"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const reconciliationE2EModel = "gemini-3.5-flash-lite"
const reconciliationE2EExtractionPrompt = "health-admin-structured-extraction-v2-schema-constrained"

//go:embed reconciliation_v2_fixtures/*.pdf reconciliation_final_test_v1_fixtures/*.pdf
var reconciliationV2PDFs embed.FS

var reconciliationE2EActive sync.Map

type reconciliationE2EDoc struct {
	ID                   string
	BenchmarkID          string
	DocumentKey          string
	EpisodeKey           sql.NullString
	Role                 string
	Filename             string
	FixturePath          string
	FixtureSHA256        sql.NullString
	ExpectedDocumentType string
	ExpectedFields       map[string]*string
}

type reconciliationE2EJob struct {
	ID, RunID, DocumentID, DocumentKey, Role, Filename, FixturePath, ExpectedDocumentType string
	Status, Stage, PredictedDocumentType                                                  string
	AttemptCount                                                                          int
	ClassificationConfidence                                                              sql.NullFloat64
	ClassificationReason                                                                  sql.NullString
	ClassificationCorrect                                                                 sql.NullBool
	ParserSourceType, ParserLayoutVersion                                                 sql.NullString
	ParserPageCount                                                                       sql.NullInt64
	ExtractionPredictionsJSON                                                             []byte
	CanonicalFieldsJSON                                                                   []byte
	ClassificationFileName, ClassificationFileURI                                         sql.NullString
	ClassificationFileExpiresAt                                                           sql.NullTime
	ExtractionFileName, ExtractionFileURI                                                 sql.NullString
	ExtractionFileExpiresAt                                                               sql.NullTime
}

type reconciliationE2ERunMetrics struct {
	ClassificationAccuracy            float64 `json:"classification_accuracy"`
	ExtractionPresenceF1              float64 `json:"extraction_presence_f1"`
	ExtractionNormalizedValueAccuracy float64 `json:"extraction_normalized_value_accuracy"`
	ExtractionFieldExactAccuracy      float64 `json:"extraction_field_exact_accuracy"`
	PairingTop1Accuracy               float64 `json:"pairing_top1_accuracy"`
	NoMatchAbstentionAccuracy         float64 `json:"no_match_abstention_accuracy"`
	ReconciliationAccuracy            float64 `json:"reconciliation_accuracy"`
	EndToEndScenarioAccuracy          float64 `json:"end_to_end_scenario_accuracy"`
}

type reconciliationE2EScenarioResult struct {
	ScenarioKey              string                     `json:"scenario_key"`
	ExpectedBillDocumentKey  *string                    `json:"expected_bill_document_key"`
	ActualTopBillDocumentKey *string                    `json:"actual_top_bill_document_key"`
	ExpectedPairStatus       string                     `json:"expected_pair_status"`
	ActualPairStatus         string                     `json:"actual_pair_status"`
	ExpectedOverallStatus    string                     `json:"expected_overall_status"`
	ActualOverallStatus      string                     `json:"actual_overall_status"`
	EpisodeScore             float64                    `json:"episode_score"`
	EvidenceCoverage         float64                    `json:"evidence_coverage"`
	RankingCorrect           bool                       `json:"ranking_correct"`
	PairStatusCorrect        bool                       `json:"pair_status_correct"`
	ReconciliationCorrect    bool                       `json:"reconciliation_correct"`
	EndToEndCorrect          bool                       `json:"end_to_end_correct"`
	Comparisons              []reconciliationComparison `json:"comparisons"`
}

func reconciliationFieldsForType(documentType string) []string {
	if documentType == "EOB" {
		return []string{"provider_name", "patient_name", "member_id", "service_date", "claim_number", "billed_amount", "allowed_amount", "plan_paid", "patient_responsibility"}
	}
	if documentType == "MEDICAL_BILL" {
		return []string{"provider_name", "patient_name", "member_id", "service_date", "claim_number", "billed_amount", "insurance_payment", "adjustments", "balance_due"}
	}
	return nil
}

func (s *Server) listReconciliationE2EBenchmarks(c *gin.Context) {
	rows, err := s.db.QueryContext(c, `SELECT b.id,b.name,b.version,b.description,b.status,b.evaluation_role,b.run_limit,b.method_freeze_key,b.expectations_frozen_at,b.model_name,b.classification_prompt_version,b.extraction_prompt_version,b.schema_version,b.pairing_version,b.reconciliation_version,b.created_at,
        (SELECT COUNT(*) FROM reconciliation_e2e_documents d WHERE d.benchmark_id=b.id),
        (SELECT COUNT(*) FROM reconciliation_e2e_scenarios sc WHERE sc.benchmark_id=b.id),
        (SELECT r.id FROM reconciliation_e2e_runs r WHERE r.benchmark_id=b.id ORDER BY r.created_at DESC LIMIT 1),
        (SELECT r.status FROM reconciliation_e2e_runs r WHERE r.benchmark_id=b.id ORDER BY r.created_at DESC LIMIT 1)
        FROM reconciliation_e2e_benchmarks b ORDER BY b.created_at DESC`)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to list end-to-end reconciliation benchmarks", "detail": err.Error()})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id, name, version, description, status, evaluationRole, model, classPrompt, extractionPrompt, schemaVersion, pairingVersion, reconciliationVersion string
		var runLimit sql.NullInt64
		var methodFreezeKey sql.NullString
		var expectationsFrozen sql.NullTime
		var created time.Time
		var docCount, scenarioCount int
		var latest, latestStatus sql.NullString
		if err := rows.Scan(&id, &name, &version, &description, &status, &evaluationRole, &runLimit, &methodFreezeKey, &expectationsFrozen, &model, &classPrompt, &extractionPrompt, &schemaVersion, &pairingVersion, &reconciliationVersion, &created, &docCount, &scenarioCount, &latest, &latestStatus); err != nil {
			c.JSON(500, gin.H{"error": "failed to read end-to-end benchmark", "detail": err.Error()})
			return
		}
		row := gin.H{"id": id, "name": name, "version": version, "description": description, "status": status, "evaluation_role": evaluationRole, "model_name": model, "classification_prompt_version": classPrompt, "extraction_prompt_version": extractionPrompt, "schema_version": schemaVersion, "pairing_version": pairingVersion, "reconciliation_version": reconciliationVersion, "document_count": docCount, "scenario_count": scenarioCount, "created_at": created}
		if runLimit.Valid {
			row["run_limit"] = runLimit.Int64
		}
		if methodFreezeKey.Valid {
			row["method_freeze_key"] = methodFreezeKey.String
		}
		if expectationsFrozen.Valid {
			row["expectations_frozen_at"] = expectationsFrozen.Time
		}
		if latest.Valid {
			row["latest_run_id"] = latest.String
		}
		if latestStatus.Valid {
			row["latest_run_status"] = latestStatus.String
		}
		out = append(out, row)
	}
	c.JSON(200, gin.H{"benchmarks": out})
}

func (s *Server) getReconciliationE2EBenchmark(c *gin.Context) {
	benchmarkID := c.Param("id")
	var id, name, version, description, status, evaluationRole, model, classPrompt, extractionPrompt, schemaVersion, pairingVersion, reconciliationVersion string
	var runLimit sql.NullInt64
	var methodFreezeKey sql.NullString
	var expectationsFrozen sql.NullTime
	var created time.Time
	if err := s.db.QueryRowContext(c, `SELECT id,name,version,description,status,evaluation_role,run_limit,method_freeze_key,expectations_frozen_at,model_name,classification_prompt_version,extraction_prompt_version,schema_version,pairing_version,reconciliation_version,created_at FROM reconciliation_e2e_benchmarks WHERE id=?`, benchmarkID).Scan(&id, &name, &version, &description, &status, &evaluationRole, &runLimit, &methodFreezeKey, &expectationsFrozen, &model, &classPrompt, &extractionPrompt, &schemaVersion, &pairingVersion, &reconciliationVersion, &created); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "end-to-end reconciliation benchmark not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to load end-to-end benchmark", "detail": err.Error()})
		return
	}

	var latestRunID, latestRunStatus sql.NullString
	_ = s.db.QueryRowContext(c, `SELECT id,status FROM reconciliation_e2e_runs WHERE benchmark_id=? ORDER BY created_at DESC LIMIT 1`, benchmarkID).Scan(&latestRunID, &latestRunStatus)
	sealed := evaluationRole == "FINAL_TEST" && (!latestRunStatus.Valid || latestRunStatus.String != "COMPLETED")
	var docCount, scenarioCount int
	_ = s.db.QueryRowContext(c, `SELECT (SELECT COUNT(*) FROM reconciliation_e2e_documents WHERE benchmark_id=?),(SELECT COUNT(*) FROM reconciliation_e2e_scenarios WHERE benchmark_id=?)`, benchmarkID, benchmarkID).Scan(&docCount, &scenarioCount)

	docItems := []gin.H{}
	scenarioItems := []gin.H{}
	if !sealed {
		docs, err := s.loadReconciliationE2EDocuments(c, benchmarkID)
		if err != nil {
			c.JSON(500, gin.H{"error": "failed to load benchmark documents", "detail": err.Error()})
			return
		}
		scenarios, err := s.loadReconciliationE2EScenarios(c, benchmarkID)
		if err != nil {
			c.JSON(500, gin.H{"error": "failed to load benchmark scenarios", "detail": err.Error()})
			return
		}
		docItems = make([]gin.H, 0, len(docs))
		for _, d := range docs {
			item := gin.H{"id": d.ID, "document_key": d.DocumentKey, "role": d.Role, "filename": d.Filename, "expected_document_type": d.ExpectedDocumentType, "expected_fields": d.ExpectedFields}
			if d.EpisodeKey.Valid && strings.TrimSpace(d.EpisodeKey.String) != "" {
				item["episode_key"] = d.EpisodeKey.String
			}
			docItems = append(docItems, item)
		}
		scenarioItems = make([]gin.H, 0, len(scenarios))
		for _, sc := range scenarios {
			item := gin.H{"scenario_key": sc.ScenarioKey, "eob_document_key": sc.EOBDocumentKey, "expected_pair_status": sc.ExpectedPairStatus, "expected_overall_status": sc.ExpectedOverallStatus, "notes": sc.Notes}
			if sc.ExpectedBillDocumentKey != nil {
				item["expected_bill_document_key"] = *sc.ExpectedBillDocumentKey
			}
			scenarioItems = append(scenarioItems, item)
		}
	}
	out := gin.H{"id": id, "name": name, "version": version, "description": description, "status": status, "evaluation_role": evaluationRole, "sealed": sealed, "document_count": docCount, "scenario_count": scenarioCount, "model_name": model, "classification_prompt_version": classPrompt, "extraction_prompt_version": extractionPrompt, "schema_version": schemaVersion, "pairing_version": pairingVersion, "reconciliation_version": reconciliationVersion, "created_at": created, "documents": docItems, "scenarios": scenarioItems}
	if runLimit.Valid {
		out["run_limit"] = runLimit.Int64
	}
	if methodFreezeKey.Valid {
		out["method_freeze_key"] = methodFreezeKey.String
	}
	if expectationsFrozen.Valid {
		out["expectations_frozen_at"] = expectationsFrozen.Time
	}
	if latestRunID.Valid {
		out["latest_run_id"] = latestRunID.String
	}
	if latestRunStatus.Valid {
		out["latest_run_status"] = latestRunStatus.String
	}
	c.JSON(200, out)
}

func (s *Server) getReconciliationE2EFixturePDF(c *gin.Context) {
	benchmarkID := c.Param("id")
	documentKey := c.Param("document_key")
	var filename, fixturePath, evaluationRole string
	if err := s.db.QueryRowContext(c, `SELECT d.filename,d.fixture_path,b.evaluation_role FROM reconciliation_e2e_documents d JOIN reconciliation_e2e_benchmarks b ON b.id=d.benchmark_id WHERE d.benchmark_id=? AND d.document_key=?`, benchmarkID, documentKey).Scan(&filename, &fixturePath, &evaluationRole); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "benchmark PDF fixture not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to read benchmark PDF fixture", "detail": err.Error()})
		return
	}
	if evaluationRole == "FINAL_TEST" {
		var completed int
		_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM reconciliation_e2e_runs WHERE benchmark_id=? AND status='COMPLETED'`, benchmarkID).Scan(&completed)
		if completed == 0 {
			c.JSON(http.StatusLocked, gin.H{"error": "held-out final TEST fixtures remain sealed until the final evaluation completes"})
			return
		}
	}
	data, err := reconciliationV2PDFs.ReadFile(fixturePath)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load embedded benchmark PDF", "detail": err.Error()})
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`inline; filename=%q`, filename))
	c.Data(http.StatusOK, "application/pdf", data)
}

func (s *Server) runReconciliationE2EBenchmark(c *gin.Context) {
	benchmarkID := c.Param("id")
	var status, evaluationRole, schemaVersion, pairingVersion, reconciliationVersion string
	var runLimit sql.NullInt64
	if err := s.db.QueryRowContext(c, `SELECT status,evaluation_role,run_limit,schema_version,pairing_version,reconciliation_version FROM reconciliation_e2e_benchmarks WHERE id=?`, benchmarkID).Scan(&status, &evaluationRole, &runLimit, &schemaVersion, &pairingVersion, &reconciliationVersion); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "end-to-end reconciliation benchmark not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to read benchmark", "detail": err.Error()})
		return
	}
	if status != "FROZEN" {
		c.JSON(409, gin.H{"error": "end-to-end benchmark must be frozen before running"})
		return
	}

	if schemaVersion != reconciliationSchemaVersion || pairingVersion != episodePairingVersion || reconciliationVersion != reconciliationRulesVersion {
		c.JSON(409, gin.H{"error": "benchmark versions do not match the active reconciliation engine", "benchmark_schema": schemaVersion, "active_schema": reconciliationSchemaVersion, "benchmark_pairing": pairingVersion, "active_pairing": episodePairingVersion, "benchmark_reconciliation": reconciliationVersion, "active_reconciliation": reconciliationRulesVersion})
		return
	}

	if evaluationRole == "FINAL_TEST" {
		var existingID, existingStatus string
		err := s.db.QueryRowContext(c, `SELECT id,status FROM reconciliation_e2e_runs WHERE benchmark_id=? ORDER BY created_at ASC LIMIT 1`, benchmarkID).Scan(&existingID, &existingStatus)
		if err == nil {
			if existingStatus == "QUEUED" || existingStatus == "RUNNING" || existingStatus == "WAITING_FOR_QUOTA" || existingStatus == "WAITING_FOR_PROVIDER" {
				c.JSON(http.StatusAccepted, gin.H{"run_id": existingID, "status": existingStatus, "already_running": true, "final_test_locked": true})
				if existingStatus == "QUEUED" || existingStatus == "RUNNING" {
					go s.processReconciliationE2ERun(context.Background(), existingID)
				}
				return
			}
			c.JSON(409, gin.H{"error": "the held-out final TEST has already consumed its single run record; create no second run and do not tune v4 from this result", "run_id": existingID, "status": existingStatus, "final_test_locked": true})
			return
		}
		if err != sql.ErrNoRows {
			c.JSON(500, gin.H{"error": "failed to verify final TEST run lock", "detail": err.Error()})
			return
		}
		if runLimit.Valid && runLimit.Int64 != 1 {
			c.JSON(409, gin.H{"error": "invalid final TEST run-limit configuration", "run_limit": runLimit.Int64})
			return
		}
	}

	var completedID string
	if err := s.db.QueryRowContext(c, `SELECT id FROM reconciliation_e2e_runs WHERE benchmark_id=? AND status='COMPLETED' ORDER BY created_at DESC LIMIT 1`, benchmarkID).Scan(&completedID); err == nil {
		c.JSON(409, gin.H{"error": "this frozen benchmark already has a completed immutable run", "run_id": completedID})
		return
	}
	var activeID, activeStatus string
	if err := s.db.QueryRowContext(c, `SELECT id,status FROM reconciliation_e2e_runs WHERE benchmark_id=? AND status IN ('QUEUED','RUNNING','WAITING_FOR_QUOTA','WAITING_FOR_PROVIDER') ORDER BY created_at DESC LIMIT 1`, benchmarkID).Scan(&activeID, &activeStatus); err == nil {
		c.JSON(http.StatusAccepted, gin.H{"run_id": activeID, "status": activeStatus, "already_running": true})
		if activeStatus == "QUEUED" || activeStatus == "RUNNING" {
			go s.processReconciliationE2ERun(context.Background(), activeID)
		}
		return
	}

	docs, err := s.loadReconciliationE2EDocuments(c, benchmarkID)
	if err != nil || len(docs) == 0 {
		c.JSON(500, gin.H{"error": "benchmark has no document fixtures", "detail": fmt.Sprint(err)})
		return
	}
	if evaluationRole == "FINAL_TEST" {
		for _, d := range docs {
			expectedHash := strings.ToLower(strings.TrimSpace(d.FixtureSHA256.String))
			if !d.FixtureSHA256.Valid || len(expectedHash) != 64 {
				c.JSON(500, gin.H{"error": "final TEST fixture checksum is missing; refusing an unverifiable evaluation", "document_key": d.DocumentKey})
				return
			}
			data, readErr := reconciliationV2PDFs.ReadFile(d.FixturePath)
			if readErr != nil {
				c.JSON(500, gin.H{"error": "failed to read frozen final TEST fixture for checksum verification", "document_key": d.DocumentKey, "detail": readErr.Error()})
				return
			}
			actualHash := fmt.Sprintf("%x", sha256.Sum256(data))
			if actualHash != expectedHash {
				c.JSON(409, gin.H{"error": "frozen final TEST fixture checksum mismatch; refusing to execute altered test material", "document_key": d.DocumentKey})
				return
			}
		}
	}
	runID := uuid.NewString()
	tx, err := s.db.BeginTx(c, nil)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to start end-to-end benchmark run", "detail": err.Error()})
		return
	}
	defer tx.Rollback()

	// FINAL_TEST uses a dedicated row lock in addition to the friendly checks
	// above. The SELECT ... FOR UPDATE serializes concurrent start requests so
	// exactly one transaction can ever bind a run record to this benchmark.
	if evaluationRole == "FINAL_TEST" {
		var lockedRunID sql.NullString
		err = tx.QueryRowContext(c, `SELECT run_id FROM reconciliation_e2e_final_test_locks WHERE benchmark_id=? FOR UPDATE`, benchmarkID).Scan(&lockedRunID)
		if err == sql.ErrNoRows {
			c.JSON(500, gin.H{"error": "final TEST run-lock row is missing; refusing to execute an unlocked final evaluation"})
			return
		}
		if err != nil {
			c.JSON(500, gin.H{"error": "failed to acquire final TEST run lock", "detail": err.Error()})
			return
		}
		if lockedRunID.Valid {
			var lockedStatus string
			if err = tx.QueryRowContext(c, `SELECT status FROM reconciliation_e2e_runs WHERE id=?`, lockedRunID.String).Scan(&lockedStatus); err != nil {
				c.JSON(500, gin.H{"error": "final TEST lock references an unreadable run", "run_id": lockedRunID.String, "detail": err.Error()})
				return
			}
			_ = tx.Rollback()
			if lockedStatus == "QUEUED" || lockedStatus == "RUNNING" || lockedStatus == "WAITING_FOR_QUOTA" || lockedStatus == "WAITING_FOR_PROVIDER" {
				c.JSON(http.StatusAccepted, gin.H{"run_id": lockedRunID.String, "status": lockedStatus, "already_running": true, "final_test_locked": true})
				if lockedStatus == "QUEUED" || lockedStatus == "RUNNING" {
					go s.processReconciliationE2ERun(context.Background(), lockedRunID.String)
				}
				return
			}
			c.JSON(409, gin.H{"error": "the held-out final TEST has already consumed its single run record; create no second run and do not tune v4 from this result", "run_id": lockedRunID.String, "status": lockedStatus, "final_test_locked": true})
			return
		}
	}

	if _, err = tx.ExecContext(c, `INSERT INTO reconciliation_e2e_runs (id,benchmark_id,status,total_documents) VALUES (?,?,'QUEUED',?)`, runID, benchmarkID, len(docs)); err != nil {
		c.JSON(500, gin.H{"error": "failed to create end-to-end benchmark run", "detail": err.Error()})
		return
	}
	if evaluationRole == "FINAL_TEST" {
		res, lockErr := tx.ExecContext(c, `UPDATE reconciliation_e2e_final_test_locks SET run_id=?,locked_at=UTC_TIMESTAMP(6) WHERE benchmark_id=? AND run_id IS NULL`, runID, benchmarkID)
		if lockErr != nil {
			c.JSON(500, gin.H{"error": "failed to bind final TEST run lock", "detail": lockErr.Error()})
			return
		}
		affected, affectedErr := res.RowsAffected()
		if affectedErr != nil || affected != 1 {
			detail := "final TEST lock was not claimed"
			if affectedErr != nil {
				detail = affectedErr.Error()
			}
			c.JSON(409, gin.H{"error": "final TEST single-run lock could not be claimed; no run was committed", "detail": detail})
			return
		}
	}
	evaluationMode := "FULL_PIPELINE"
	if evaluationRole == "FINAL_TEST" {
		evaluationMode = "FINAL_TEST_FULL_PIPELINE"
	}
	if _, err = tx.ExecContext(c, `INSERT INTO reconciliation_e2e_run_provenance (run_id,evaluation_mode) VALUES (?,?)`, runID, evaluationMode); err != nil {
		c.JSON(500, gin.H{"error": "failed to record end-to-end run provenance", "detail": err.Error()})
		return
	}
	for _, d := range docs {
		if _, err = tx.ExecContext(c, `INSERT INTO reconciliation_e2e_document_jobs (id,run_id,document_id,status,stage) VALUES (?,?,?,'PENDING','INGESTION')`, uuid.NewString(), runID, d.ID); err != nil {
			c.JSON(500, gin.H{"error": "failed to create document job", "detail": err.Error()})
			return
		}
	}
	if err = tx.Commit(); err != nil {
		c.JSON(500, gin.H{"error": "failed to commit benchmark run", "detail": err.Error()})
		return
	}
	go s.processReconciliationE2ERun(context.Background(), runID)
	c.JSON(http.StatusAccepted, gin.H{"run_id": runID, "status": "QUEUED", "document_count": len(docs)})
}

func (s *Server) reuseReconciliationE2EUpstreamOutputs(c *gin.Context) {
	benchmarkID := c.Param("id")
	var name, status, evaluationRole, model, classPrompt, extractionPrompt, schemaVersion, pairingVersion, reconciliationVersion string
	if err := s.db.QueryRowContext(c, `SELECT name,status,evaluation_role,model_name,classification_prompt_version,extraction_prompt_version,schema_version,pairing_version,reconciliation_version FROM reconciliation_e2e_benchmarks WHERE id=?`, benchmarkID).Scan(&name, &status, &evaluationRole, &model, &classPrompt, &extractionPrompt, &schemaVersion, &pairingVersion, &reconciliationVersion); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "end-to-end reconciliation benchmark not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to read target benchmark", "detail": err.Error()})
		return
	}
	if status != "FROZEN" {
		c.JSON(409, gin.H{"error": "end-to-end benchmark must be frozen before reuse evaluation"})
		return
	}
	if evaluationRole == "FINAL_TEST" {
		c.JSON(409, gin.H{"error": "held-out final TEST forbids reuse of prior model outputs; it must execute the frozen full pipeline exactly once"})
		return
	}
	if reconciliationVersion != reconciliationRulesVersion {
		c.JSON(409, gin.H{"error": "target benchmark does not use the active reconciliation rules", "benchmark_reconciliation_version": reconciliationVersion, "active_reconciliation_version": reconciliationRulesVersion})
		return
	}
	var existingID string
	if err := s.db.QueryRowContext(c, `SELECT id FROM reconciliation_e2e_runs WHERE benchmark_id=? AND status='COMPLETED' ORDER BY created_at DESC LIMIT 1`, benchmarkID).Scan(&existingID); err == nil {
		c.JSON(409, gin.H{"error": "this frozen benchmark already has a completed immutable run", "run_id": existingID})
		return
	}

	var sourceRunID, sourceBenchmarkID string
	err := s.db.QueryRowContext(c, `SELECT r.id,b.id
		FROM reconciliation_e2e_runs r
		JOIN reconciliation_e2e_benchmarks b ON b.id=r.benchmark_id
		WHERE r.status='COMPLETED' AND b.id<>? AND b.name=?
		  AND b.model_name=? AND b.classification_prompt_version=? AND b.extraction_prompt_version=?
		  AND b.schema_version=? AND b.pairing_version=?
		ORDER BY r.completed_at DESC,r.created_at DESC LIMIT 1`, benchmarkID, name, model, classPrompt, extractionPrompt, schemaVersion, pairingVersion).Scan(&sourceRunID, &sourceBenchmarkID)
	if err == sql.ErrNoRows {
		c.JSON(409, gin.H{"error": "no compatible completed upstream run is available to reuse"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to locate a compatible upstream run", "detail": err.Error()})
		return
	}

	targetDocs, err := s.loadReconciliationE2EDocuments(c, benchmarkID)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load target benchmark documents", "detail": err.Error()})
		return
	}
	sourceDocs, err := s.loadReconciliationE2EDocuments(c, sourceBenchmarkID)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load source benchmark documents", "detail": err.Error()})
		return
	}
	if len(targetDocs) != len(sourceDocs) {
		c.JSON(409, gin.H{"error": "source and target benchmarks do not contain the same document set"})
		return
	}
	sourceDocByKey := map[string]reconciliationE2EDoc{}
	for _, d := range sourceDocs {
		sourceDocByKey[d.DocumentKey] = d
	}
	for _, target := range targetDocs {
		source, ok := sourceDocByKey[target.DocumentKey]
		if !ok || source.Role != target.Role || source.Filename != target.Filename || source.ExpectedDocumentType != target.ExpectedDocumentType {
			c.JSON(409, gin.H{"error": "source and target benchmark document contracts differ", "document_key": target.DocumentKey})
			return
		}
		sourceExpected, _ := json.Marshal(source.ExpectedFields)
		targetExpected, _ := json.Marshal(target.ExpectedFields)
		if string(sourceExpected) != string(targetExpected) {
			c.JSON(409, gin.H{"error": "source and target expected-field contracts differ", "document_key": target.DocumentKey})
			return
		}
	}

	type reusedJob struct {
		documentKey                               string
		parserSource, parserLayout, predictedType sql.NullString
		parserPages                               sql.NullInt64
		confidence                                sql.NullFloat64
		reason                                    sql.NullString
		correct                                   sql.NullBool
		predictionsJSON, canonicalJSON            []byte
		startedAt, completedAt                    sql.NullTime
	}
	rows, err := s.db.QueryContext(c, `SELECT d.document_key,j.parser_source_type,j.parser_page_count,j.parser_layout_version,j.predicted_document_type,j.classification_confidence,j.classification_reason,j.classification_correct,j.extraction_predictions_json,j.canonical_fields_json,j.started_at,j.completed_at
		FROM reconciliation_e2e_document_jobs j JOIN reconciliation_e2e_documents d ON d.id=j.document_id
		WHERE j.run_id=? AND j.status='COMPLETED' ORDER BY d.document_key`, sourceRunID)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to read reusable upstream document outputs", "detail": err.Error()})
		return
	}
	reused := map[string]reusedJob{}
	for rows.Next() {
		var j reusedJob
		if err := rows.Scan(&j.documentKey, &j.parserSource, &j.parserPages, &j.parserLayout, &j.predictedType, &j.confidence, &j.reason, &j.correct, &j.predictionsJSON, &j.canonicalJSON, &j.startedAt, &j.completedAt); err != nil {
			rows.Close()
			c.JSON(500, gin.H{"error": "failed to read reusable upstream document output", "detail": err.Error()})
			return
		}
		reused[j.documentKey] = j
	}
	rows.Close()
	if len(reused) != len(targetDocs) {
		c.JSON(409, gin.H{"error": "compatible source run does not have all completed document outputs", "completed_outputs": len(reused), "required_outputs": len(targetDocs)})
		return
	}

	runID := uuid.NewString()
	tx, err := s.db.BeginTx(c, nil)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to start reuse evaluation transaction", "detail": err.Error()})
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(c, `INSERT INTO reconciliation_e2e_runs (id,benchmark_id,status,total_documents,completed_documents,started_at) VALUES (?,?,'RUNNING',?,?,NOW(6))`, runID, benchmarkID, len(targetDocs), len(targetDocs)); err != nil {
		c.JSON(500, gin.H{"error": "failed to create reuse evaluation run", "detail": err.Error()})
		return
	}
	if _, err = tx.ExecContext(c, `INSERT INTO reconciliation_e2e_run_provenance (run_id,evaluation_mode,source_run_id) VALUES (?,'REUSED_UPSTREAM_OUTPUTS',?)`, runID, sourceRunID); err != nil {
		c.JSON(500, gin.H{"error": "failed to record reuse evaluation provenance", "detail": err.Error()})
		return
	}
	for _, target := range targetDocs {
		j := reused[target.DocumentKey]
		if _, err = tx.ExecContext(c, `INSERT INTO reconciliation_e2e_document_jobs
			(id,run_id,document_id,status,stage,parser_source_type,parser_page_count,parser_layout_version,predicted_document_type,classification_confidence,classification_reason,classification_correct,extraction_predictions_json,canonical_fields_json,started_at,completed_at)
			VALUES (?,?,?,'COMPLETED','COMPLETED',?,?,?,?,?,?,?,?,?,?,?)`, uuid.NewString(), runID, target.ID, j.parserSource, j.parserPages, j.parserLayout, j.predictedType, j.confidence, j.reason, j.correct, j.predictionsJSON, j.canonicalJSON, j.startedAt, j.completedAt); err != nil {
			c.JSON(500, gin.H{"error": "failed to copy reusable document output", "document_key": target.DocumentKey, "detail": err.Error()})
			return
		}
	}
	if err = tx.Commit(); err != nil {
		c.JSON(500, gin.H{"error": "failed to commit reuse evaluation run", "detail": err.Error()})
		return
	}

	s.finalizeReconciliationE2ERun(c, runID)
	var finalStatus string
	if err := s.db.QueryRowContext(c, `SELECT status FROM reconciliation_e2e_runs WHERE id=?`, runID).Scan(&finalStatus); err != nil {
		c.JSON(500, gin.H{"error": "reuse evaluation was created but final status could not be read", "run_id": runID, "detail": err.Error()})
		return
	}
	if finalStatus != "COMPLETED" {
		var lastError sql.NullString
		_ = s.db.QueryRowContext(c, `SELECT last_error FROM reconciliation_e2e_runs WHERE id=?`, runID).Scan(&lastError)
		c.JSON(500, gin.H{"error": "reuse evaluation failed during reconciliation finalization", "run_id": runID, "detail": lastError.String})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"run_id": runID, "status": finalStatus, "evaluation_mode": "REUSED_UPSTREAM_OUTPUTS", "source_run_id": sourceRunID, "model_calls": 0})
}

func (s *Server) getReconciliationE2EProgress(c *gin.Context) {
	runID := c.Param("id")
	out, err := s.reconciliationE2EProgress(c, runID)
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "end-to-end run not found"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load end-to-end progress", "detail": err.Error()})
		return
	}
	c.JSON(200, out)
}

func (s *Server) reconciliationE2EProgress(ctx context.Context, runID string) (gin.H, error) {
	var benchmarkID, status string
	var total, completed int
	var current, lastError sql.NullString
	var nextRetry sql.NullTime
	var created time.Time
	if err := s.db.QueryRowContext(ctx, `SELECT benchmark_id,status,total_documents,completed_documents,current_document_key,next_retry_at,last_error,created_at FROM reconciliation_e2e_runs WHERE id=?`, runID).Scan(&benchmarkID, &status, &total, &completed, &current, &nextRetry, &lastError, &created); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT j.id,d.document_key,d.filename,j.status,j.stage,j.parser_source_type,j.parser_page_count,j.predicted_document_type,j.classification_confidence,j.classification_correct,j.last_error FROM reconciliation_e2e_document_jobs j JOIN reconciliation_e2e_documents d ON d.id=j.document_id WHERE j.run_id=? ORDER BY d.document_key`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []gin.H{}
	for rows.Next() {
		var id, key, filename, js, stage string
		var parserSource, pred, jobErr sql.NullString
		var parserPages sql.NullInt64
		var conf sql.NullFloat64
		var correct sql.NullBool
		if err := rows.Scan(&id, &key, &filename, &js, &stage, &parserSource, &parserPages, &pred, &conf, &correct, &jobErr); err != nil {
			return nil, err
		}
		item := gin.H{"id": id, "document_key": key, "filename": filename, "status": js, "stage": stage}
		if parserSource.Valid {
			item["parser_source_type"] = parserSource.String
		}
		if parserPages.Valid {
			item["parser_page_count"] = parserPages.Int64
		}
		if pred.Valid {
			item["predicted_document_type"] = pred.String
		}
		if conf.Valid {
			item["classification_confidence"] = conf.Float64
		}
		if correct.Valid {
			item["classification_correct"] = correct.Bool
		}
		if jobErr.Valid {
			item["last_error"] = jobErr.String
		}
		jobs = append(jobs, item)
	}
	out := gin.H{"run_id": runID, "benchmark_id": benchmarkID, "status": status, "total_documents": total, "completed_documents": completed, "jobs": jobs, "created_at": created}
	if current.Valid {
		out["current_document_key"] = current.String
	}
	if nextRetry.Valid {
		out["next_retry_at"] = nextRetry.Time
	}
	if lastError.Valid {
		out["last_error"] = lastError.String
	}
	return out, nil
}

func (s *Server) ensureReconciliationFinalTestAttestation(ctx context.Context, benchmarkID, runID string) error {
	_, err := s.db.ExecContext(ctx, `INSERT IGNORE INTO reconciliation_final_test_attestations
        (benchmark_id,run_id,freeze_key,evaluation_mode,total_documents,scenario_count,scenario_pass_count,
         classification_accuracy,extraction_presence_f1,extraction_normalized_value_accuracy,extraction_field_exact_accuracy,
         pairing_top1_accuracy,no_match_abstention_accuracy,reconciliation_accuracy,end_to_end_scenario_accuracy,result_sha256)
        SELECT b.id,r.id,b.method_freeze_key,COALESCE(p.evaluation_mode,'FINAL_TEST_FULL_PIPELINE'),r.total_documents,
               (SELECT COUNT(*) FROM reconciliation_e2e_scenario_results sc WHERE sc.run_id=r.id),
               (SELECT COUNT(*) FROM reconciliation_e2e_scenario_results sc WHERE sc.run_id=r.id AND sc.end_to_end_correct=1),
               r.classification_accuracy,r.extraction_presence_f1,r.extraction_normalized_value_accuracy,r.extraction_field_exact_accuracy,
               r.pairing_top1_accuracy,r.no_match_abstention_accuracy,r.reconciliation_accuracy,r.end_to_end_scenario_accuracy,
               SHA2(CONCAT_WS('|',r.id,b.method_freeze_key,COALESCE(p.evaluation_mode,'FINAL_TEST_FULL_PIPELINE'),r.total_documents,
                 CAST(r.classification_accuracy AS CHAR),CAST(r.extraction_presence_f1 AS CHAR),CAST(r.extraction_normalized_value_accuracy AS CHAR),
                 CAST(r.extraction_field_exact_accuracy AS CHAR),CAST(r.pairing_top1_accuracy AS CHAR),CAST(r.no_match_abstention_accuracy AS CHAR),
                 CAST(r.reconciliation_accuracy AS CHAR),CAST(r.end_to_end_scenario_accuracy AS CHAR),
                 (SELECT COUNT(*) FROM reconciliation_e2e_scenario_results sc WHERE sc.run_id=r.id),
                 (SELECT COUNT(*) FROM reconciliation_e2e_scenario_results sc WHERE sc.run_id=r.id AND sc.end_to_end_correct=1)),256)
        FROM reconciliation_e2e_benchmarks b
        JOIN reconciliation_e2e_runs r ON r.benchmark_id=b.id AND r.id=? AND r.status='COMPLETED'
        LEFT JOIN reconciliation_e2e_run_provenance p ON p.run_id=r.id
        WHERE b.id=? AND b.evaluation_role='FINAL_TEST'`, runID, benchmarkID)
	return err
}

func (s *Server) getReconciliationE2EResults(c *gin.Context) {
	runID := c.Param("id")
	var benchmarkID, status string
	var metrics reconciliationE2ERunMetrics
	var total, completed int
	var started, finished sql.NullTime
	var created time.Time
	var evaluationMode string
	var sourceRunID sql.NullString
	err := s.db.QueryRowContext(c, `SELECT r.benchmark_id,r.status,r.total_documents,r.completed_documents,r.classification_accuracy,r.extraction_presence_f1,r.extraction_normalized_value_accuracy,r.extraction_field_exact_accuracy,r.pairing_top1_accuracy,r.no_match_abstention_accuracy,r.reconciliation_accuracy,r.end_to_end_scenario_accuracy,r.started_at,r.completed_at,r.created_at,COALESCE(p.evaluation_mode,'FULL_PIPELINE'),p.source_run_id FROM reconciliation_e2e_runs r LEFT JOIN reconciliation_e2e_run_provenance p ON p.run_id=r.id WHERE r.id=?`, runID).Scan(&benchmarkID, &status, &total, &completed, &metrics.ClassificationAccuracy, &metrics.ExtractionPresenceF1, &metrics.ExtractionNormalizedValueAccuracy, &metrics.ExtractionFieldExactAccuracy, &metrics.PairingTop1Accuracy, &metrics.NoMatchAbstentionAccuracy, &metrics.ReconciliationAccuracy, &metrics.EndToEndScenarioAccuracy, &started, &finished, &created, &evaluationMode, &sourceRunID)
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "end-to-end run not found"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load end-to-end results", "detail": err.Error()})
		return
	}
	if status != "COMPLETED" {
		c.JSON(409, gin.H{"error": "end-to-end benchmark is not complete", "status": status})
		return
	}
	if err := s.ensureReconciliationFinalTestAttestation(c, benchmarkID, runID); err != nil {
		c.JSON(500, gin.H{"error": "failed to lock final TEST attestation", "detail": err.Error()})
		return
	}
	scenarios, err := s.loadReconciliationE2EScenarioResults(c, runID)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load scenario results", "detail": err.Error()})
		return
	}
	docs, err := s.loadReconciliationE2EDocumentResults(c, runID)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load document results", "detail": err.Error()})
		return
	}
	out := gin.H{"run_id": runID, "benchmark_id": benchmarkID, "status": status, "total_documents": total, "completed_documents": completed, "metrics": metrics, "documents": docs, "scenarios": scenarios, "started_at": started.Time, "completed_at": finished.Time, "created_at": created, "evaluation_mode": evaluationMode}
	if sourceRunID.Valid {
		out["source_run_id"] = sourceRunID.String
	}
	var freezeKey, attestationMode, resultSHA, conclusion string
	var attTotal, attScenarios, attPassed int
	var lockedAt time.Time
	if err := s.db.QueryRowContext(c, `SELECT freeze_key,evaluation_mode,total_documents,scenario_count,scenario_pass_count,result_sha256,conclusion,locked_at FROM reconciliation_final_test_attestations WHERE benchmark_id=? AND run_id=?`, benchmarkID, runID).Scan(&freezeKey, &attestationMode, &attTotal, &attScenarios, &attPassed, &resultSHA, &conclusion, &lockedAt); err == nil {
		out["final_test_attestation"] = gin.H{"freeze_key": freezeKey, "evaluation_mode": attestationMode, "total_documents": attTotal, "scenario_count": attScenarios, "scenario_pass_count": attPassed, "result_sha256": resultSHA, "conclusion": conclusion, "locked_at": lockedAt}
	}
	c.JSON(200, out)
}

func (s *Server) processReconciliationE2ERun(ctx context.Context, runID string) {
	if _, loaded := reconciliationE2EActive.LoadOrStore(runID, struct{}{}); loaded {
		return
	}
	defer reconciliationE2EActive.Delete(runID)
	var status string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM reconciliation_e2e_runs WHERE id=?`, runID).Scan(&status); err != nil || status == "COMPLETED" || status == "FAILED" {
		return
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_runs SET status='RUNNING',started_at=COALESCE(started_at,NOW(6)),next_retry_at=NULL WHERE id=?`, runID)
	for {
		job, err := s.nextReconciliationE2EJob(ctx, runID)
		if err != nil {
			s.failReconciliationE2ERun(ctx, runID, err)
			return
		}
		if job == nil {
			s.finalizeReconciliationE2ERun(ctx, runID)
			return
		}
		pause, err := s.processOneReconciliationE2EJob(ctx, *job)
		if err != nil {
			s.failReconciliationE2ERun(ctx, runID, err)
			return
		}
		if pause {
			return
		}
	}
}

func (s *Server) nextReconciliationE2EJob(ctx context.Context, runID string) (*reconciliationE2EJob, error) {
	var j reconciliationE2EJob
	err := s.db.QueryRowContext(ctx, `SELECT j.id,j.run_id,j.document_id,d.document_key,d.role,d.filename,d.fixture_path,d.expected_document_type,j.status,j.stage,j.attempt_count,j.parser_source_type,j.parser_page_count,j.parser_layout_version,COALESCE(j.predicted_document_type,''),j.classification_confidence,j.classification_reason,j.classification_correct,j.extraction_predictions_json,j.canonical_fields_json,j.classification_gemini_file_name,j.classification_gemini_file_uri,j.classification_gemini_file_expires_at,j.extraction_gemini_file_name,j.extraction_gemini_file_uri,j.extraction_gemini_file_expires_at
        FROM reconciliation_e2e_document_jobs j JOIN reconciliation_e2e_documents d ON d.id=j.document_id
        WHERE j.run_id=? AND j.status IN ('PENDING','WAITING_FOR_QUOTA','WAITING_FOR_PROVIDER') AND (j.next_retry_at IS NULL OR j.next_retry_at<=UTC_TIMESTAMP(6))
        ORDER BY d.document_key LIMIT 1`, runID).Scan(&j.ID, &j.RunID, &j.DocumentID, &j.DocumentKey, &j.Role, &j.Filename, &j.FixturePath, &j.ExpectedDocumentType, &j.Status, &j.Stage, &j.AttemptCount, &j.ParserSourceType, &j.ParserPageCount, &j.ParserLayoutVersion, &j.PredictedDocumentType, &j.ClassificationConfidence, &j.ClassificationReason, &j.ClassificationCorrect, &j.ExtractionPredictionsJSON, &j.CanonicalFieldsJSON, &j.ClassificationFileName, &j.ClassificationFileURI, &j.ClassificationFileExpiresAt, &j.ExtractionFileName, &j.ExtractionFileURI, &j.ExtractionFileExpiresAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &j, nil
}

func (s *Server) processOneReconciliationE2EJob(ctx context.Context, job reconciliationE2EJob) (bool, error) {
	pdfBytes, err := reconciliationV2PDFs.ReadFile(job.FixturePath)
	if err != nil {
		return false, fmt.Errorf("read fixture %s: %w", job.FixturePath, err)
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_runs SET current_document_key=? WHERE id=?`, job.DocumentKey, job.RunID)

	if job.Stage == "INGESTION" {
		_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_document_jobs SET status='INGESTING',started_at=COALESCE(started_at,NOW(6)),next_retry_at=NULL,last_error=NULL WHERE id=?`, job.ID)
		parsed, parseErr := s.intel.Process(ctx, job.Filename, bytes.NewReader(pdfBytes))
		if parseErr != nil {
			return s.pauseReconciliationE2EJob(ctx, job, "INGESTION", fmt.Errorf("ingest %s: %w", job.DocumentKey, parseErr))
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_document_jobs SET status='PENDING',stage='CLASSIFICATION',parser_source_type=?,parser_page_count=?,parser_layout_version=?,last_error=NULL WHERE id=?`, parsed.SourceType, parsed.PageCount, parsed.LayoutVersion, job.ID); err != nil {
			return false, err
		}
		return false, nil
	}

	if job.Stage == "CLASSIFICATION" {
		_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_document_jobs SET status='CLASSIFYING',attempt_count=attempt_count+1,started_at=COALESCE(started_at,NOW(6)),next_retry_at=NULL,last_error=NULL WHERE id=?`, job.ID)
		sample := intelligence.MultimodalSample{DocumentID: job.DocumentID, Filename: job.Filename, PDFBase64: base64.StdEncoding.EncodeToString(pdfBytes), Label: job.ExpectedDocumentType}
		if job.ClassificationFileName.Valid && job.ClassificationFileURI.Valid {
			sample.GeminiFileName = job.ClassificationFileName.String
			sample.GeminiFileURI = job.ClassificationFileURI.String
			if job.ClassificationFileExpiresAt.Valid {
				sample.GeminiFileExpiresAt = job.ClassificationFileExpiresAt.Time.Format(time.RFC3339Nano)
			}
		}
		resp, callErr := s.intel.RunMultimodalZeroShot(ctx, intelligence.MultimodalClassificationRequest{EvalSamples: []intelligence.MultimodalSample{sample}, Configuration: map[string]any{"model": reconciliationE2EModel, "request_timeout_seconds": 240}})
		if callErr != nil {
			return s.pauseReconciliationE2EJob(ctx, job, "CLASSIFICATION", callErr)
		}
		if len(resp.Predictions) != 1 {
			return false, fmt.Errorf("classification returned %d predictions for %s", len(resp.Predictions), job.DocumentKey)
		}
		p := resp.Predictions[0]
		correct := p.PredictedClass == job.ExpectedDocumentType
		nextStage := "EXTRACTION"
		nextStatus := "PENDING"
		if len(reconciliationFieldsForType(p.PredictedClass)) == 0 {
			nextStage = "COMPLETED"
			nextStatus = "COMPLETED"
		}
		_, err = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_document_jobs SET status=?,stage=?,predicted_document_type=?,classification_confidence=?,classification_reason=?,classification_correct=?,classification_gemini_file_name=NULL,classification_gemini_file_uri=NULL,classification_gemini_file_expires_at=NULL,last_error=NULL,completed_at=CASE WHEN ?='COMPLETED' THEN NOW(6) ELSE NULL END WHERE id=?`, nextStatus, nextStage, p.PredictedClass, p.Confidence, p.Reason, correct, nextStage, job.ID)
		if err != nil {
			return false, err
		}
		s.updateReconciliationE2ECompletedCount(ctx, job.RunID)
		return false, nil
	}

	if job.Stage == "EXTRACTION" {
		fields := reconciliationFieldsForType(job.PredictedDocumentType)
		if len(fields) == 0 {
			_, err = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_document_jobs SET status='COMPLETED',stage='COMPLETED',canonical_fields_json=JSON_OBJECT(),completed_at=NOW(6) WHERE id=?`, job.ID)
			s.updateReconciliationE2ECompletedCount(ctx, job.RunID)
			return false, err
		}
		_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_document_jobs SET status='EXTRACTING',attempt_count=attempt_count+1,next_retry_at=NULL,last_error=NULL WHERE id=?`, job.ID)
		sample := intelligence.MultimodalExtractionSample{DocumentID: job.DocumentID, Filename: job.Filename, DocumentType: job.PredictedDocumentType, Fields: fields, PDFBase64: base64.StdEncoding.EncodeToString(pdfBytes)}
		if job.ExtractionFileName.Valid && job.ExtractionFileURI.Valid {
			sample.GeminiFileName = job.ExtractionFileName.String
			sample.GeminiFileURI = job.ExtractionFileURI.String
			if job.ExtractionFileExpiresAt.Valid {
				sample.GeminiFileExpiresAt = job.ExtractionFileExpiresAt.Time.Format(time.RFC3339Nano)
			}
		}
		resp, callErr := s.intel.RunMultimodalExtraction(ctx, intelligence.MultimodalExtractionRequest{EvalSamples: []intelligence.MultimodalExtractionSample{sample}, Configuration: map[string]any{"model": reconciliationE2EModel, "request_timeout_seconds": 240, "prompt_version": reconciliationE2EExtractionPrompt, "schema_constrained": true}})
		if callErr != nil {
			return s.pauseReconciliationE2EJob(ctx, job, "EXTRACTION", callErr)
		}
		predictionsJSON, _ := json.Marshal(resp.Predictions)
		canonical := canonicalFieldsFromPredictions(resp.Predictions)
		canonicalJSON, _ := json.Marshal(canonical)
		_, err = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_document_jobs SET status='COMPLETED',stage='COMPLETED',extraction_predictions_json=?,canonical_fields_json=?,extraction_gemini_file_name=NULL,extraction_gemini_file_uri=NULL,extraction_gemini_file_expires_at=NULL,last_error=NULL,completed_at=NOW(6) WHERE id=?`, predictionsJSON, canonicalJSON, job.ID)
		if err != nil {
			return false, err
		}
		s.updateReconciliationE2ECompletedCount(ctx, job.RunID)
		return false, nil
	}
	return false, fmt.Errorf("unsupported end-to-end job stage %q", job.Stage)
}

func canonicalFieldsFromPredictions(predictions []intelligence.TextExtractionPrediction) map[string]reconciliationField {
	fields := map[string]reconciliationField{}
	for _, p := range predictions {
		if p.PredictedState != "PRESENT" || strings.TrimSpace(p.RawValue) == "" {
			continue
		}
		value := strings.TrimSpace(p.NormalizedValue)
		if value == "" {
			value = strings.TrimSpace(p.RawValue)
		}
		fields[p.FieldName] = reconciliationField{Name: p.FieldName, Value: value, RawValue: p.RawValue, PageNumber: p.PageNumber, Evidence: p.EvidenceText}
	}
	return fields
}

func reconciliationE2EIntelligenceTransportError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) {
		return true
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		var opErr *net.OpError
		if errors.As(urlErr.Err, &opErr) && (opErr.Op == "dial" || errors.Is(opErr.Err, syscall.ECONNREFUSED) || errors.Is(opErr.Err, syscall.ECONNRESET)) {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "intelligence:7002") && (strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "no such host"))
}

func (s *Server) pauseReconciliationE2EJob(ctx context.Context, job reconciliationE2EJob, stage string, cause error) (bool, error) {
	// The API container can become ready before the local intelligence container.
	// That is a local infrastructure condition, not a Gemini/model failure. Park the
	// exact stage briefly and retry without increasing provider backoff counters.
	if reconciliationE2EIntelligenceTransportError(cause) {
		retryAt := time.Now().UTC().Add(5 * time.Second)
		msg := truncateMultimodalError("intelligence service temporarily unavailable: " + cause.Error())
		_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_document_jobs SET status='WAITING_FOR_PROVIDER',stage=?,attempt_count=GREATEST(attempt_count-1,0),next_retry_at=?,last_error=? WHERE id=?`, stage, retryAt, msg, job.ID)
		_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_runs SET status='WAITING_FOR_PROVIDER',next_retry_at=?,last_error=?,completed_at=NULL WHERE id=?`, retryAt, msg, job.RunID)
		s.scheduleReconciliationE2EResume(job.RunID, retryAt)
		return true, nil
	}
	if d, msg, fileMeta, ok := multimodalQuotaRetry(cause); ok {
		// If Gemini does not provide a meaningful retry delay, preserve scarce
		// free-tier RPD by parking the benchmark until the next UTC quota day.
		if d <= 5*time.Minute {
			nextDay := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour).Add(time.Minute)
			d = time.Until(nextDay)
		}
		retryAt := time.Now().Add(d)
		if stage == "CLASSIFICATION" {
			_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_document_jobs SET status='WAITING_FOR_QUOTA',stage='CLASSIFICATION',next_retry_at=?,last_error=?,classification_gemini_file_name=?,classification_gemini_file_uri=?,classification_gemini_file_expires_at=? WHERE id=?`, retryAt, msg, fileMeta.Name, fileMeta.URI, fileMeta.ExpiresAt, job.ID)
		} else {
			_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_document_jobs SET status='WAITING_FOR_QUOTA',stage='EXTRACTION',next_retry_at=?,last_error=?,extraction_gemini_file_name=?,extraction_gemini_file_uri=?,extraction_gemini_file_expires_at=? WHERE id=?`, retryAt, msg, fileMeta.Name, fileMeta.URI, fileMeta.ExpiresAt, job.ID)
		}
		_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_runs SET status='WAITING_FOR_QUOTA',next_retry_at=?,last_error=? WHERE id=?`, retryAt, msg, job.RunID)
		s.scheduleReconciliationE2EResume(job.RunID, retryAt)
		return true, nil
	}
	if d, msg, fileMeta, ok := multimodalTransientRetry(cause, max(1, job.AttemptCount+1)); ok {
		// 503s counted against free-tier daily requests during the classification
		// study. Use a run-level circuit-breaker style pause instead of rapid retries.
		var cooldown time.Duration
		switch {
		case job.AttemptCount <= 0:
			cooldown = 10 * time.Minute
		case job.AttemptCount == 1:
			cooldown = time.Hour
		default:
			cooldown = 4 * time.Hour
		}
		if d < cooldown {
			d = cooldown
		}
		retryAt := time.Now().Add(d)
		if stage == "CLASSIFICATION" {
			_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_document_jobs SET status='WAITING_FOR_PROVIDER',stage='CLASSIFICATION',next_retry_at=?,last_error=?,classification_gemini_file_name=?,classification_gemini_file_uri=?,classification_gemini_file_expires_at=? WHERE id=?`, retryAt, msg, fileMeta.Name, fileMeta.URI, fileMeta.ExpiresAt, job.ID)
		} else {
			_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_document_jobs SET status='WAITING_FOR_PROVIDER',stage='EXTRACTION',next_retry_at=?,last_error=?,extraction_gemini_file_name=?,extraction_gemini_file_uri=?,extraction_gemini_file_expires_at=? WHERE id=?`, retryAt, msg, fileMeta.Name, fileMeta.URI, fileMeta.ExpiresAt, job.ID)
		}
		_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_runs SET status='WAITING_FOR_PROVIDER',next_retry_at=?,last_error=? WHERE id=?`, retryAt, msg, job.RunID)
		s.scheduleReconciliationE2EResume(job.RunID, retryAt)
		return true, nil
	}
	return false, cause
}

func (s *Server) updateReconciliationE2ECompletedCount(ctx context.Context, runID string) {
	_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_runs SET completed_documents=(SELECT COUNT(*) FROM reconciliation_e2e_document_jobs WHERE run_id=? AND status='COMPLETED') WHERE id=?`, runID, runID)
}

func (s *Server) failReconciliationE2ERun(ctx context.Context, runID string, cause error) {
	_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_runs SET status='FAILED',last_error=?,completed_at=NOW(6) WHERE id=?`, truncateMultimodalError(cause.Error()), runID)
}

func (s *Server) finalizeReconciliationE2ERun(ctx context.Context, runID string) {
	metrics, scenarioResults, err := s.computeReconciliationE2EResults(ctx, runID)
	if err != nil {
		s.failReconciliationE2ERun(ctx, runID, fmt.Errorf("finalize end-to-end benchmark: %w", err))
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.failReconciliationE2ERun(ctx, runID, err)
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM reconciliation_e2e_scenario_results WHERE run_id=?`, runID); err != nil {
		_ = tx.Rollback()
		s.failReconciliationE2ERun(ctx, runID, fmt.Errorf("clear prior scenario results: %w", err))
		return
	}
	for _, r := range scenarioResults {
		compJSON, _ := json.Marshal(r.Comparisons)
		var expectedBill, actualBill any
		if r.ExpectedBillDocumentKey != nil {
			expectedBill = *r.ExpectedBillDocumentKey
		}
		if r.ActualTopBillDocumentKey != nil {
			actualBill = *r.ActualTopBillDocumentKey
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO reconciliation_e2e_scenario_results (id,run_id,scenario_key,expected_bill_document_key,actual_top_bill_document_key,expected_pair_status,actual_pair_status,expected_overall_status,actual_overall_status,episode_score,evidence_coverage,ranking_correct,pair_status_correct,reconciliation_correct,end_to_end_correct,comparisons_json) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, uuid.NewString(), runID, r.ScenarioKey, expectedBill, actualBill, r.ExpectedPairStatus, r.ActualPairStatus, r.ExpectedOverallStatus, r.ActualOverallStatus, r.EpisodeScore, r.EvidenceCoverage, r.RankingCorrect, r.PairStatusCorrect, r.ReconciliationCorrect, r.EndToEndCorrect, compJSON); err != nil {
			_ = tx.Rollback()
			s.failReconciliationE2ERun(ctx, runID, fmt.Errorf("persist scenario %s: %w", r.ScenarioKey, err))
			return
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE reconciliation_e2e_runs SET status='COMPLETED',completed_documents=total_documents,current_document_key=NULL,classification_accuracy=?,extraction_presence_f1=?,extraction_normalized_value_accuracy=?,extraction_field_exact_accuracy=?,pairing_top1_accuracy=?,no_match_abstention_accuracy=?,reconciliation_accuracy=?,end_to_end_scenario_accuracy=?,next_retry_at=NULL,last_error=NULL,completed_at=NOW(6) WHERE id=?`, metrics.ClassificationAccuracy, metrics.ExtractionPresenceF1, metrics.ExtractionNormalizedValueAccuracy, metrics.ExtractionFieldExactAccuracy, metrics.PairingTop1Accuracy, metrics.NoMatchAbstentionAccuracy, metrics.ReconciliationAccuracy, metrics.EndToEndScenarioAccuracy, runID); err != nil {
		_ = tx.Rollback()
		s.failReconciliationE2ERun(ctx, runID, fmt.Errorf("persist final run metrics: %w", err))
		return
	}
	if err = tx.Commit(); err != nil {
		s.failReconciliationE2ERun(ctx, runID, err)
	}
}

func (s *Server) computeReconciliationE2EResults(ctx context.Context, runID string) (reconciliationE2ERunMetrics, []reconciliationE2EScenarioResult, error) {
	metrics := reconciliationE2ERunMetrics{}
	var benchmarkID string
	if err := s.db.QueryRowContext(ctx, `SELECT benchmark_id FROM reconciliation_e2e_runs WHERE id=?`, runID).Scan(&benchmarkID); err != nil {
		return metrics, nil, err
	}
	docs, err := s.loadReconciliationE2EDocuments(ctx, benchmarkID)
	if err != nil {
		return metrics, nil, err
	}
	jobRows, err := s.db.QueryContext(ctx, `SELECT j.document_id,COALESCE(j.predicted_document_type,''),COALESCE(j.classification_correct,FALSE),j.extraction_predictions_json,j.canonical_fields_json FROM reconciliation_e2e_document_jobs j WHERE j.run_id=? AND j.status='COMPLETED'`, runID)
	if err != nil {
		return metrics, nil, err
	}
	type jr struct {
		pred        string
		correct     bool
		predictions []intelligence.TextExtractionPrediction
		fields      map[string]reconciliationField
	}
	byDoc := map[string]jr{}
	for jobRows.Next() {
		var id, pred string
		var correct bool
		var pjson, fjson []byte
		if err := jobRows.Scan(&id, &pred, &correct, &pjson, &fjson); err != nil {
			jobRows.Close()
			return metrics, nil, err
		}
		item := jr{pred: pred, correct: correct, fields: map[string]reconciliationField{}}
		_ = json.Unmarshal(pjson, &item.predictions)
		_ = json.Unmarshal(fjson, &item.fields)
		byDoc[id] = item
	}
	jobRows.Close()
	if len(byDoc) != len(docs) {
		return metrics, nil, fmt.Errorf("only %d/%d document jobs completed", len(byDoc), len(docs))
	}
	classCorrect := 0
	tp, fp, fn := 0, 0, 0
	presentCount, valueCorrect, totalRows, totalCorrect := 0, 0, 0, 0
	docsByKey := map[string]reconciliationDocument{}
	docClassificationCorrect := map[string]bool{}
	for _, d := range docs {
		j := byDoc[d.ID]
		if j.correct {
			classCorrect++
		}
		docClassificationCorrect[d.DocumentKey] = j.correct
		predMap := map[string]intelligence.TextExtractionPrediction{}
		for _, p := range j.predictions {
			predMap[p.FieldName] = p
		}
		for field, expected := range d.ExpectedFields {
			totalRows++
			p, ok := predMap[field]
			predPresent := ok && p.PredictedState == "PRESENT" && strings.TrimSpace(p.RawValue) != ""
			actualPresent := expected != nil
			if actualPresent {
				presentCount++
			}
			valueOK := false
			if actualPresent && predPresent {
				tp++
				v := p.NormalizedValue
				if strings.TrimSpace(v) == "" {
					v = p.RawValue
				}
				valueOK = canonicalExtractionValue(*expected) == canonicalExtractionValue(v)
				if valueOK {
					valueCorrect++
				}
			} else if !actualPresent && predPresent {
				fp++
			} else if actualPresent && !predPresent {
				fn++
			}
			if (!actualPresent && !predPresent) || (actualPresent && predPresent && valueOK) {
				totalCorrect++
			}
		}
		docsByKey[d.DocumentKey] = applyCanonicalReconciliationFields(reconciliationDocument{ID: d.ID, Filename: d.Filename, Type: d.Role, Fields: j.fields})
	}
	metrics.ClassificationAccuracy = ratio(classCorrect, len(docs))
	precision, recall := 0.0, 0.0
	if tp+fp > 0 {
		precision = float64(tp) / float64(tp+fp)
	}
	if tp+fn > 0 {
		recall = float64(tp) / float64(tp+fn)
	}
	if precision+recall > 0 {
		metrics.ExtractionPresenceF1 = 2 * precision * recall / (precision + recall)
	}
	metrics.ExtractionNormalizedValueAccuracy = ratio(valueCorrect, presentCount)
	metrics.ExtractionFieldExactAccuracy = ratio(totalCorrect, totalRows)
	scenarios, err := s.loadReconciliationE2EScenarios(ctx, benchmarkID)
	if err != nil {
		return metrics, nil, err
	}
	billDocs := []reconciliationDocument{}
	billKeyByID := map[string]string{}
	for _, d := range docs {
		if d.Role == "MEDICAL_BILL" {
			billDocs = append(billDocs, docsByKey[d.DocumentKey])
			billKeyByID[d.ID] = d.DocumentKey
		}
	}
	top1Correct, positiveScenarios, noMatchCorrect, noMatchScenarios, reconCorrect, e2eCorrect := 0, 0, 0, 0, 0, 0
	results := []reconciliationE2EScenarioResult{}
	for _, sc := range scenarios {
		eob := docsByKey[sc.EOBDocumentKey]
		ranked := make([]episodeCandidate, 0, len(billDocs))
		for _, b := range billDocs {
			ranked = append(ranked, scoreEpisodeCandidate(eob, b))
		}
		sort.SliceStable(ranked, func(i, j int) bool { return episodeCandidateLess(ranked[i], ranked[j]) })
		if len(ranked) == 0 {
			return metrics, nil, fmt.Errorf("scenario %s has no bill candidates", sc.ScenarioKey)
		}
		top := ranked[0]
		actualBillKey := billKeyByID[top.BillDocumentID]
		actualPair := top.PairStatus
		comparisons := buildEOBBillComparisons(eob, docsByKey[actualBillKey])
		actualOutcome, _ := determineReconciliationOutcome(actualPair, comparisons)
		rankingCorrect := false
		if sc.ExpectedBillDocumentKey != nil {
			positiveScenarios++
			rankingCorrect = actualBillKey == *sc.ExpectedBillDocumentKey
			if rankingCorrect {
				top1Correct++
			}
		} else {
			noMatchScenarios++
			rankingCorrect = actualPair != "LIKELY_SAME_EPISODE"
			if rankingCorrect {
				noMatchCorrect++
			}
		}
		pairCorrect := actualPair == sc.ExpectedPairStatus
		reconciliationCorrect := actualOutcome == sc.ExpectedOverallStatus
		if reconciliationCorrect {
			reconCorrect++
		}
		relevantClassCorrect := docClassificationCorrect[sc.EOBDocumentKey]
		if sc.ExpectedBillDocumentKey != nil {
			relevantClassCorrect = relevantClassCorrect && docClassificationCorrect[*sc.ExpectedBillDocumentKey]
		}
		endCorrect := rankingCorrect && pairCorrect && reconciliationCorrect && relevantClassCorrect
		if endCorrect {
			e2eCorrect++
		}
		var expectedPtr *string
		if sc.ExpectedBillDocumentKey != nil {
			x := *sc.ExpectedBillDocumentKey
			expectedPtr = &x
		}
		actualPtr := actualBillKey
		results = append(results, reconciliationE2EScenarioResult{ScenarioKey: sc.ScenarioKey, ExpectedBillDocumentKey: expectedPtr, ActualTopBillDocumentKey: &actualPtr, ExpectedPairStatus: sc.ExpectedPairStatus, ActualPairStatus: actualPair, ExpectedOverallStatus: sc.ExpectedOverallStatus, ActualOverallStatus: actualOutcome, EpisodeScore: top.Score, EvidenceCoverage: top.Coverage, RankingCorrect: rankingCorrect, PairStatusCorrect: pairCorrect, ReconciliationCorrect: reconciliationCorrect, EndToEndCorrect: endCorrect, Comparisons: comparisons})
	}
	metrics.PairingTop1Accuracy = ratio(top1Correct, positiveScenarios)
	metrics.NoMatchAbstentionAccuracy = ratio(noMatchCorrect, noMatchScenarios)
	metrics.ReconciliationAccuracy = ratio(reconCorrect, len(scenarios))
	metrics.EndToEndScenarioAccuracy = ratio(e2eCorrect, len(scenarios))
	return metrics, results, nil
}

type reconciliationE2EScenario struct {
	ScenarioKey, EOBDocumentKey, ExpectedPairStatus, ExpectedOverallStatus string
	ExpectedBillDocumentKey                                                *string
	Notes                                                                  string
}

func (s *Server) loadReconciliationE2EDocuments(ctx context.Context, benchmarkID string) ([]reconciliationE2EDoc, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,benchmark_id,document_key,episode_key,role,filename,fixture_path,fixture_sha256,expected_document_type,expected_fields_json FROM reconciliation_e2e_documents WHERE benchmark_id=? ORDER BY document_key`, benchmarkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []reconciliationE2EDoc{}
	for rows.Next() {
		var d reconciliationE2EDoc
		var raw []byte
		if err := rows.Scan(&d.ID, &d.BenchmarkID, &d.DocumentKey, &d.EpisodeKey, &d.Role, &d.Filename, &d.FixturePath, &d.FixtureSHA256, &d.ExpectedDocumentType, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &d.ExpectedFields); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Server) loadReconciliationE2EScenarios(ctx context.Context, benchmarkID string) ([]reconciliationE2EScenario, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT scenario_key,eob_document_key,expected_bill_document_key,expected_pair_status,expected_overall_status,COALESCE(notes,'') FROM reconciliation_e2e_scenarios WHERE benchmark_id=? ORDER BY scenario_key`, benchmarkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []reconciliationE2EScenario{}
	for rows.Next() {
		var sc reconciliationE2EScenario
		var bill sql.NullString
		if err := rows.Scan(&sc.ScenarioKey, &sc.EOBDocumentKey, &bill, &sc.ExpectedPairStatus, &sc.ExpectedOverallStatus, &sc.Notes); err != nil {
			return nil, err
		}
		if bill.Valid {
			x := bill.String
			sc.ExpectedBillDocumentKey = &x
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

func (s *Server) loadReconciliationE2EScenarioResults(ctx context.Context, runID string) ([]reconciliationE2EScenarioResult, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT scenario_key,expected_bill_document_key,actual_top_bill_document_key,expected_pair_status,actual_pair_status,expected_overall_status,actual_overall_status,episode_score,evidence_coverage,ranking_correct,pair_status_correct,reconciliation_correct,end_to_end_correct,comparisons_json FROM reconciliation_e2e_scenario_results WHERE run_id=? ORDER BY scenario_key`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []reconciliationE2EScenarioResult{}
	for rows.Next() {
		var r reconciliationE2EScenarioResult
		var expected, actual sql.NullString
		var comp []byte
		if err := rows.Scan(&r.ScenarioKey, &expected, &actual, &r.ExpectedPairStatus, &r.ActualPairStatus, &r.ExpectedOverallStatus, &r.ActualOverallStatus, &r.EpisodeScore, &r.EvidenceCoverage, &r.RankingCorrect, &r.PairStatusCorrect, &r.ReconciliationCorrect, &r.EndToEndCorrect, &comp); err != nil {
			return nil, err
		}
		if expected.Valid {
			x := expected.String
			r.ExpectedBillDocumentKey = &x
		}
		if actual.Valid {
			x := actual.String
			r.ActualTopBillDocumentKey = &x
		}
		_ = json.Unmarshal(comp, &r.Comparisons)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Server) loadReconciliationE2EDocumentResults(ctx context.Context, runID string) ([]gin.H, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT d.document_key,d.filename,d.role,d.expected_document_type,j.parser_source_type,j.parser_page_count,j.parser_layout_version,j.predicted_document_type,j.classification_confidence,j.classification_correct,j.extraction_predictions_json,j.canonical_fields_json FROM reconciliation_e2e_document_jobs j JOIN reconciliation_e2e_documents d ON d.id=j.document_id WHERE j.run_id=? ORDER BY d.document_key`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var key, filename, role, expected, pred string
		var parserSource, parserLayout sql.NullString
		var parserPages sql.NullInt64
		var conf sql.NullFloat64
		var correct sql.NullBool
		var pjson, fjson []byte
		if err := rows.Scan(&key, &filename, &role, &expected, &parserSource, &parserPages, &parserLayout, &pred, &conf, &correct, &pjson, &fjson); err != nil {
			return nil, err
		}
		var preds []intelligence.TextExtractionPrediction
		var fields map[string]reconciliationField
		_ = json.Unmarshal(pjson, &preds)
		_ = json.Unmarshal(fjson, &fields)
		item := gin.H{"document_key": key, "filename": filename, "role": role, "expected_document_type": expected, "predicted_document_type": pred, "predictions": preds, "canonical_fields": fields}
		if parserSource.Valid {
			item["parser_source_type"] = parserSource.String
		}
		if parserPages.Valid {
			item["parser_page_count"] = parserPages.Int64
		}
		if parserLayout.Valid {
			item["parser_layout_version"] = parserLayout.String
		}
		if conf.Valid {
			item["classification_confidence"] = conf.Float64
		}
		if correct.Valid {
			item["classification_correct"] = correct.Bool
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Server) scheduleReconciliationE2EResume(runID string, retryAt time.Time) {
	go func() {
		delay := time.Until(retryAt)
		if delay > 0 {
			time.Sleep(delay + 500*time.Millisecond)
		}
		s.resumeDueReconciliationE2ERun(runID)
	}()
}

// resumeDueReconciliationE2ERun atomically reclaims an overdue paused run.
// The stage column is intentionally preserved, so a classification/extraction
// retry resumes exactly where it stopped and completed documents are untouched.
func (s *Server) resumeDueReconciliationE2ERun(runID string) {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `
UPDATE reconciliation_e2e_runs
SET status='QUEUED',next_retry_at=NULL
WHERE id=?
  AND status IN ('WAITING_FOR_QUOTA','WAITING_FOR_PROVIDER')
  AND next_retry_at IS NOT NULL
  AND next_retry_at<=UTC_TIMESTAMP(6)`, runID)
	if err != nil {
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return
	}

	if _, err = tx.ExecContext(ctx, `
UPDATE reconciliation_e2e_document_jobs
SET status='PENDING',next_retry_at=NULL
WHERE run_id=?
  AND status IN ('WAITING_FOR_QUOTA','WAITING_FOR_PROVIDER')
  AND next_retry_at IS NOT NULL
  AND next_retry_at<=UTC_TIMESTAMP(6)`, runID); err != nil {
		return
	}
	if err = tx.Commit(); err != nil {
		return
	}
	go s.processReconciliationE2ERun(context.Background(), runID)
}

func (s *Server) resumeReconciliationE2ERuns() {
	// Let startup migrations/connections settle, matching the durable multimodal
	// recovery path used elsewhere in the research workbench.
	time.Sleep(750 * time.Millisecond)
	ctx := context.Background()

	// A process restart can strand a local in-flight stage. Returning it to
	// PENDING preserves the stage itself, so work resumes at the same boundary.
	_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_document_jobs SET status='PENDING' WHERE status IN ('INGESTING','CLASSIFYING','EXTRACTING')`)

	// Compatibility recovery for runs failed by the pre-fix startup race: the API
	// resumed before the intelligence container accepted connections, then marked
	// the run terminal. Only this narrow local-transport signature is resurrected.
	_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_runs SET status='QUEUED',completed_at=NULL,next_retry_at=NULL WHERE status='FAILED' AND completed_documents<total_documents AND LOWER(COALESCE(last_error,'')) LIKE '%intelligence:7002%' AND LOWER(COALESCE(last_error,'')) LIKE '%connection refused%'`)
	_, _ = s.db.ExecContext(ctx, `UPDATE reconciliation_e2e_runs SET status='QUEUED' WHERE status='RUNNING'`)

	rows, err := s.db.QueryContext(ctx, `SELECT id,status,next_retry_at FROM reconciliation_e2e_runs WHERE status IN ('QUEUED','WAITING_FOR_QUOTA','WAITING_FOR_PROVIDER')`)
	if err != nil {
		return
	}
	type resumable struct {
		id      string
		status  string
		retryAt sql.NullTime
	}
	var items []resumable
	for rows.Next() {
		var item resumable
		if rows.Scan(&item.id, &item.status, &item.retryAt) == nil {
			items = append(items, item)
		}
	}
	rows.Close()

	for _, item := range items {
		if item.status == "QUEUED" {
			go s.processReconciliationE2ERun(context.Background(), item.id)
			continue
		}
		var due int
		_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM reconciliation_e2e_runs WHERE id=? AND next_retry_at IS NOT NULL AND next_retry_at<=UTC_TIMESTAMP(6)`, item.id).Scan(&due)
		if due > 0 {
			s.resumeDueReconciliationE2ERun(item.id)
			continue
		}
		if item.retryAt.Valid {
			s.scheduleReconciliationE2EResume(item.id, item.retryAt.Time)
		}
	}
}

func (s *Server) runReconciliationE2EScheduler() {
	// Per-run timers provide prompt wake-ups. This sweep is the durable safety
	// net for lost timers, API restarts, and overdue waits.
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		s.sweepDueReconciliationE2ERuns()
		<-ticker.C
	}
}

func (s *Server) sweepDueReconciliationE2ERuns() {
	ctx := context.Background()
	rows, err := s.db.QueryContext(ctx, `
SELECT id
FROM reconciliation_e2e_runs
WHERE status IN ('WAITING_FOR_QUOTA','WAITING_FOR_PROVIDER')
  AND next_retry_at IS NOT NULL
  AND next_retry_at<=UTC_TIMESTAMP(6)`)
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
		s.resumeDueReconciliationE2ERun(id)
	}

	// QUEUED is also swept as a restart safety net. processReconciliationE2ERun
	// has an in-memory single-flight guard, so duplicate launches are harmless.
	queuedRows, err := s.db.QueryContext(ctx, `SELECT id FROM reconciliation_e2e_runs WHERE status='QUEUED'`)
	if err != nil {
		return
	}
	ids = ids[:0]
	for queuedRows.Next() {
		var id string
		if queuedRows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	queuedRows.Close()
	for _, id := range ids {
		go s.processReconciliationE2ERun(context.Background(), id)
	}
}
