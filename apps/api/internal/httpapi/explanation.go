package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"health-admin/apps/api/internal/intelligence"
)

const (
	explanationBenchmarkName = "health-admin-plain-language-explanation"
	explanationPromptVersion = "health-admin-grounded-explanation-v1"
	explanationModelName     = "gemini-3.5-flash-lite"
)

type explanationFact struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Value  string `json:"value"`
	Source string `json:"source"`
}

type explanationAction struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type explanationContext struct {
	DocumentType string              `json:"document_type"`
	Status       string              `json:"status"`
	Facts        []explanationFact   `json:"facts"`
	Actions      []explanationAction `json:"actions"`
}

type explanationCase struct {
	ID               string
	CaseKey          string
	Split            string
	Scope            string
	Title            string
	Context          explanationContext
	RequiredFactIDs  []string
	AllowedActionIDs []string
	Notes            string
}

type explanationClaim struct {
	Text        string   `json:"text"`
	EvidenceIDs []string `json:"evidence_ids"`
}

type explanationStep struct {
	Text     string `json:"text"`
	ActionID string `json:"action_id"`
}

type explanationOutput struct {
	Headline  string             `json:"headline"`
	Summary   string             `json:"summary"`
	KeyPoints []explanationClaim `json:"key_points"`
	NextSteps []explanationStep  `json:"next_steps"`
	Caveat    string             `json:"caveat"`
}

type explanationMetrics struct {
	EvidenceSupportRate  float64
	RequiredFactCoverage float64
	UnsupportedClaimRate float64
	NumericGroundingRate float64
	ReadabilityGrade     float64
}

func (s *Server) listExplanationBenchmarks(c *gin.Context) {
	rows, err := s.db.QueryContext(c, `SELECT b.id,b.name,b.version,b.description,b.status,b.model_name,b.prompt_version,b.final_test_run_id,b.final_test_locked_at,b.created_at,
		(SELECT COUNT(*) FROM explanation_benchmark_cases x WHERE x.benchmark_id=b.id AND x.split='VALIDATION'),
		(SELECT COUNT(*) FROM explanation_benchmark_cases x WHERE x.benchmark_id=b.id AND x.split='TEST'),
		(SELECT selected_method FROM explanation_method_selection ms WHERE ms.benchmark_id=b.id),
		(SELECT validation_run_id FROM explanation_method_selection ms WHERE ms.benchmark_id=b.id)
		FROM explanation_benchmarks b ORDER BY b.created_at DESC`)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to list explanation benchmarks", "detail": err.Error()})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id, name, version, description, status, model, prompt string
		var finalRun, selectedMethod, validationRun sql.NullString
		var locked sql.NullTime
		var created time.Time
		var valCount, testCount int
		if err := rows.Scan(&id, &name, &version, &description, &status, &model, &prompt, &finalRun, &locked, &created, &valCount, &testCount, &selectedMethod, &validationRun); err != nil {
			c.JSON(500, gin.H{"error": "failed to read explanation benchmark", "detail": err.Error()})
			return
		}
		item := gin.H{"id": id, "name": name, "version": version, "description": description, "status": status, "model_name": model, "prompt_version": prompt, "validation_case_count": valCount, "test_case_count": testCount, "created_at": created, "test_locked": finalRun.Valid}
		if selectedMethod.Valid {
			item["selected_method"] = selectedMethod.String
			item["selected_validation_run_id"] = validationRun.String
		}
		if finalRun.Valid {
			item["final_test_run_id"] = finalRun.String
		}
		if locked.Valid {
			item["final_test_locked_at"] = locked.Time
		}
		out = append(out, item)
	}
	c.JSON(200, gin.H{"benchmarks": out})
}

func (s *Server) getExplanationBenchmark(c *gin.Context) {
	id := c.Param("id")
	var name, version, description, status, model, prompt string
	var finalRun sql.NullString
	var locked sql.NullTime
	if err := s.db.QueryRowContext(c, `SELECT name,version,description,status,model_name,prompt_version,final_test_run_id,final_test_locked_at FROM explanation_benchmarks WHERE id=?`, id).Scan(&name, &version, &description, &status, &model, &prompt, &finalRun, &locked); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "explanation benchmark not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to load explanation benchmark", "detail": err.Error()})
		return
	}
	selection := gin.H{}
	var selected, validationRun, selectionFinalRun sql.NullString
	var selectedAt sql.NullTime
	var selectionRationale sql.NullString
	if err := s.db.QueryRowContext(c, `SELECT selected_method,validation_run_id,final_test_run_id,selected_at,rationale FROM explanation_method_selection WHERE benchmark_id=?`, id).Scan(&selected, &validationRun, &selectionFinalRun, &selectedAt, &selectionRationale); err == nil {
		selection["selected_method"] = selected.String
		selection["validation_run_id"] = validationRun.String
		selection["selected_at"] = selectedAt.Time
		selection["rationale"] = selectionRationale.String
		if selectionFinalRun.Valid {
			selection["final_test_run_id"] = selectionFinalRun.String
		}
	}
	cases, err := s.loadExplanationCases(c, id, "VALIDATION")
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load explanation cases", "detail": err.Error()})
		return
	}
	caseJSON := make([]gin.H, 0, len(cases))
	for _, x := range cases {
		caseJSON = append(caseJSON, explanationCaseJSON(x, true))
	}
	var testCount int
	_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM explanation_benchmark_cases WHERE benchmark_id=? AND split='TEST'`, id).Scan(&testCount)
	out := gin.H{"id": id, "name": name, "version": version, "description": description, "status": status, "model_name": model, "prompt_version": prompt, "validation_cases": caseJSON, "test_case_count": testCount, "test_sealed": !finalRun.Valid, "selection": selection}
	if finalRun.Valid {
		testCases, _ := s.loadExplanationCases(c, id, "TEST")
		items := []gin.H{}
		for _, x := range testCases {
			items = append(items, explanationCaseJSON(x, true))
		}
		out["test_cases"] = items
		out["final_test_run_id"] = finalRun.String
	}
	if locked.Valid {
		out["final_test_locked_at"] = locked.Time
	}
	if attestation, ok := s.loadExplanationFinalTestAttestation(c, id); ok {
		out["attestation"] = attestation
	}
	c.JSON(200, out)
}

func (s *Server) loadExplanationFinalTestAttestation(ctx context.Context, benchmarkID string) (gin.H, bool) {
	var runID, selectedMethod, validationRunID, modelName, promptVersion, resultSHA, conclusion string
	var caseCount, humanReviewCount, humanUnsupportedCount int
	var support, coverage, unsupported, numeric, readability float64
	var humanFactual, humanCompleteness, humanReadability float64
	var lockedAt time.Time
	err := s.db.QueryRowContext(ctx, `SELECT run_id,selected_method,validation_run_id,model_name,prompt_version,case_count,
		evidence_support_rate,required_fact_coverage,unsupported_claim_rate,numeric_grounding_rate,avg_readability_grade,
		human_review_count,human_avg_factual_correctness,human_avg_completeness,human_avg_readability,
		human_unsupported_claim_count,result_sha256,conclusion,locked_at
		FROM explanation_final_test_attestations WHERE benchmark_id=?`, benchmarkID).Scan(
		&runID, &selectedMethod, &validationRunID, &modelName, &promptVersion, &caseCount,
		&support, &coverage, &unsupported, &numeric, &readability,
		&humanReviewCount, &humanFactual, &humanCompleteness, &humanReadability,
		&humanUnsupportedCount, &resultSHA, &conclusion, &lockedAt,
	)
	if err != nil {
		return nil, false
	}
	currentSHA, verifyErr := s.computeExplanationFinalTestFingerprint(ctx, benchmarkID)
	integrityVerified := verifyErr == nil && strings.EqualFold(currentSHA, resultSHA)
	return gin.H{
		"run_id": runID, "selected_method": selectedMethod, "validation_run_id": validationRunID,
		"model_name": modelName, "prompt_version": promptVersion, "case_count": caseCount,
		"evidence_support_rate": support, "required_fact_coverage": coverage,
		"unsupported_claim_rate": unsupported, "numeric_grounding_rate": numeric,
		"avg_readability_grade": readability, "human_review_count": humanReviewCount,
		"human_avg_factual_correctness": humanFactual, "human_avg_completeness": humanCompleteness,
		"human_avg_readability": humanReadability, "human_unsupported_claim_count": humanUnsupportedCount,
		"result_sha256": resultSHA, "conclusion": conclusion, "locked_at": lockedAt,
		"integrity_verified": integrityVerified,
	}, true
}

func (s *Server) computeExplanationFinalTestFingerprint(ctx context.Context, benchmarkID string) (string, error) {
	var fingerprint string
	err := s.db.QueryRowContext(ctx, `SELECT SHA2(CONCAT_WS('|',
	         b.id,r.id,ms.selected_method,ms.validation_run_id,r.model_name,r.prompt_version,r.case_count,
	         CAST(r.evidence_support_rate AS CHAR),CAST(r.required_fact_coverage AS CHAR),CAST(r.unsupported_claim_rate AS CHAR),
	         CAST(r.numeric_grounding_rate AS CHAR),CAST(r.avg_readability_grade AS CHAR),
	         (SELECT COUNT(*) FROM explanation_experiment_results er WHERE er.run_id=r.id AND er.reviewed_at IS NOT NULL),
	         (SELECT CAST(AVG(er.human_factual_correctness) AS CHAR) FROM explanation_experiment_results er WHERE er.run_id=r.id),
	         (SELECT CAST(AVG(er.human_completeness) AS CHAR) FROM explanation_experiment_results er WHERE er.run_id=r.id),
	         (SELECT CAST(AVG(er.human_readability) AS CHAR) FROM explanation_experiment_results er WHERE er.run_id=r.id),
	         (SELECT COUNT(*) FROM explanation_experiment_results er WHERE er.run_id=r.id AND er.human_unsupported_claims=1),
	         (SELECT GROUP_CONCAT(CONCAT_WS('~',er.case_id,SHA2(CAST(er.output_json AS CHAR),256),er.human_factual_correctness,er.human_completeness,er.human_readability,er.human_unsupported_claims) ORDER BY er.case_id SEPARATOR '||') FROM explanation_experiment_results er WHERE er.run_id=r.id)
	       ),256)
	FROM explanation_benchmarks b
	JOIN explanation_method_selection ms ON ms.benchmark_id=b.id
	JOIN explanation_experiment_runs r ON r.id=b.final_test_run_id AND r.benchmark_id=b.id
	WHERE b.id=? AND r.evaluation_split='TEST' AND r.status='COMPLETED'`, benchmarkID).Scan(&fingerprint)
	return fingerprint, err
}

func (s *Server) ensureExplanationFinalTestAttestation(ctx context.Context, benchmarkID string) error {
	_, err := s.db.ExecContext(ctx, `INSERT IGNORE INTO explanation_final_test_attestations
		(benchmark_id,run_id,selected_method,validation_run_id,model_name,prompt_version,case_count,
		 evidence_support_rate,required_fact_coverage,unsupported_claim_rate,numeric_grounding_rate,avg_readability_grade,
		 human_review_count,human_avg_factual_correctness,human_avg_completeness,human_avg_readability,
		 human_unsupported_claim_count,result_sha256)
		SELECT b.id,r.id,ms.selected_method,ms.validation_run_id,r.model_name,r.prompt_version,r.case_count,
		       r.evidence_support_rate,r.required_fact_coverage,r.unsupported_claim_rate,r.numeric_grounding_rate,r.avg_readability_grade,
		       (SELECT COUNT(*) FROM explanation_experiment_results er WHERE er.run_id=r.id AND er.reviewed_at IS NOT NULL),
		       (SELECT AVG(er.human_factual_correctness) FROM explanation_experiment_results er WHERE er.run_id=r.id),
		       (SELECT AVG(er.human_completeness) FROM explanation_experiment_results er WHERE er.run_id=r.id),
		       (SELECT AVG(er.human_readability) FROM explanation_experiment_results er WHERE er.run_id=r.id),
		       (SELECT COUNT(*) FROM explanation_experiment_results er WHERE er.run_id=r.id AND er.human_unsupported_claims=1),
		       SHA2(CONCAT_WS('|',
		         b.id,r.id,ms.selected_method,ms.validation_run_id,r.model_name,r.prompt_version,r.case_count,
		         CAST(r.evidence_support_rate AS CHAR),CAST(r.required_fact_coverage AS CHAR),CAST(r.unsupported_claim_rate AS CHAR),
		         CAST(r.numeric_grounding_rate AS CHAR),CAST(r.avg_readability_grade AS CHAR),
		         (SELECT COUNT(*) FROM explanation_experiment_results er WHERE er.run_id=r.id AND er.reviewed_at IS NOT NULL),
		         (SELECT CAST(AVG(er.human_factual_correctness) AS CHAR) FROM explanation_experiment_results er WHERE er.run_id=r.id),
		         (SELECT CAST(AVG(er.human_completeness) AS CHAR) FROM explanation_experiment_results er WHERE er.run_id=r.id),
		         (SELECT CAST(AVG(er.human_readability) AS CHAR) FROM explanation_experiment_results er WHERE er.run_id=r.id),
		         (SELECT COUNT(*) FROM explanation_experiment_results er WHERE er.run_id=r.id AND er.human_unsupported_claims=1),
		         (SELECT GROUP_CONCAT(CONCAT_WS('~',er.case_id,SHA2(CAST(er.output_json AS CHAR),256),er.human_factual_correctness,er.human_completeness,er.human_readability,er.human_unsupported_claims) ORDER BY er.case_id SEPARATOR '||') FROM explanation_experiment_results er WHERE er.run_id=r.id)
		       ),256)
		FROM explanation_benchmarks b
		JOIN explanation_method_selection ms ON ms.benchmark_id=b.id
		JOIN explanation_experiment_runs r ON r.id=b.final_test_run_id AND r.benchmark_id=b.id
		WHERE b.id=? AND r.evaluation_split='TEST' AND r.status='COMPLETED' AND r.case_count > 0
		  AND (SELECT COUNT(*) FROM explanation_experiment_results er WHERE er.run_id=r.id)=r.case_count
		  AND (SELECT COUNT(*) FROM explanation_experiment_results er WHERE er.run_id=r.id AND er.reviewed_at IS NOT NULL)=r.case_count
		  AND NOT EXISTS (SELECT 1 FROM explanation_final_test_attestations a WHERE a.benchmark_id=b.id)`, benchmarkID)
	return err
}

func explanationCaseJSON(x explanationCase, includeContext bool) gin.H {
	out := gin.H{"id": x.ID, "case_key": x.CaseKey, "split": x.Split, "scope": x.Scope, "title": x.Title, "notes": x.Notes}
	if includeContext {
		out["context"] = x.Context
		out["required_fact_ids"] = x.RequiredFactIDs
		out["allowed_action_ids"] = x.AllowedActionIDs
	}
	return out
}

func (s *Server) loadExplanationCases(ctx context.Context, benchmarkID, split string) ([]explanationCase, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,case_key,split,scope,title,context_json,required_fact_ids_json,allowed_action_ids_json,notes FROM explanation_benchmark_cases WHERE benchmark_id=? AND split=? ORDER BY case_key`, benchmarkID, split)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []explanationCase{}
	for rows.Next() {
		var x explanationCase
		var contextBytes, requiredBytes, actionsBytes []byte
		if err := rows.Scan(&x.ID, &x.CaseKey, &x.Split, &x.Scope, &x.Title, &contextBytes, &requiredBytes, &actionsBytes, &x.Notes); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(contextBytes, &x.Context); err != nil {
			return nil, fmt.Errorf("decode %s context: %w", x.CaseKey, err)
		}
		_ = json.Unmarshal(requiredBytes, &x.RequiredFactIDs)
		_ = json.Unmarshal(actionsBytes, &x.AllowedActionIDs)
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Server) runExplanationBenchmark(c *gin.Context) {
	benchmarkID := c.Param("id")
	var in struct {
		Method string `json:"method" binding:"required"`
		Split  string `json:"split"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "method is required"})
		return
	}
	method := strings.ToUpper(strings.TrimSpace(in.Method))
	if method != "DETERMINISTIC_V1" && method != "GEMINI_GROUNDED_V1" {
		c.JSON(400, gin.H{"error": "method must be DETERMINISTIC_V1 or GEMINI_GROUNDED_V1"})
		return
	}
	split := strings.ToUpper(strings.TrimSpace(in.Split))
	if split == "" {
		split = "VALIDATION"
	}
	if split != "VALIDATION" && split != "TEST" {
		c.JSON(400, gin.H{"error": "split must be VALIDATION or TEST"})
		return
	}
	var exists int
	if err := s.db.QueryRowContext(c, `SELECT COUNT(*) FROM explanation_benchmarks WHERE id=? AND status='FROZEN'`, benchmarkID).Scan(&exists); err != nil || exists == 0 {
		c.JSON(404, gin.H{"error": "frozen explanation benchmark not found"})
		return
	}

	if split == "VALIDATION" {
		var prior string
		if err := s.db.QueryRowContext(c, `SELECT id FROM explanation_experiment_runs WHERE benchmark_id=? AND method=? AND evaluation_split='VALIDATION' AND status='COMPLETED' ORDER BY created_at DESC LIMIT 1`, benchmarkID, method).Scan(&prior); err == nil {
			c.JSON(200, gin.H{"run_id": prior, "already_complete": true})
			return
		}
		runID := uuid.NewString()
		model := "deterministic-template"
		if method == "GEMINI_GROUNDED_V1" {
			model = explanationModelName
		}
		if _, err := s.db.ExecContext(c, `INSERT INTO explanation_experiment_runs (id,benchmark_id,method,evaluation_split,status,model_name,prompt_version) VALUES (?,?,?,'VALIDATION','RUNNING',?,?)`, runID, benchmarkID, method, model, explanationPromptVersion); err != nil {
			c.JSON(500, gin.H{"error": "failed to create explanation run", "detail": err.Error()})
			return
		}
		go s.processExplanationRun(context.Background(), runID)
		c.JSON(202, gin.H{"run_id": runID, "status": "RUNNING"})
		return
	}

	// TEST: only the selected method can run, and only one TEST run record is permitted.
	tx, err := s.db.BeginTx(c, nil)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to start TEST lock transaction"})
		return
	}
	defer tx.Rollback()
	var selected string
	if err := tx.QueryRowContext(c, `SELECT selected_method FROM explanation_method_selection WHERE benchmark_id=? FOR UPDATE`, benchmarkID).Scan(&selected); err != nil {
		c.JSON(409, gin.H{"error": "select an explanation method from reviewed VALIDATION results before TEST"})
		return
	}
	if method != selected {
		c.JSON(409, gin.H{"error": "TEST must use the selected frozen explanation method", "selected_method": selected})
		return
	}
	var finalRun sql.NullString
	var finalLocked sql.NullTime
	if err := tx.QueryRowContext(c, `SELECT final_test_run_id,final_test_locked_at FROM explanation_benchmarks WHERE id=? FOR UPDATE`, benchmarkID).Scan(&finalRun, &finalLocked); err != nil {
		c.JSON(500, gin.H{"error": "failed to lock explanation benchmark"})
		return
	}
	if finalLocked.Valid {
		c.JSON(409, gin.H{"error": "final explanation TEST is already locked and cannot be rerun", "run_id": finalRun.String})
		return
	}
	var existingID, existingStatus sql.NullString
	_ = tx.QueryRowContext(c, `SELECT id,status FROM explanation_experiment_runs WHERE benchmark_id=? AND evaluation_split='TEST' ORDER BY created_at LIMIT 1`, benchmarkID).Scan(&existingID, &existingStatus)
	runID := existingID.String
	if existingID.Valid {
		if existingStatus.String == "RUNNING" {
			c.JSON(202, gin.H{"run_id": runID, "status": "RUNNING"})
			return
		}
		if existingStatus.String == "COMPLETED" {
			c.JSON(409, gin.H{"error": "final explanation TEST has already completed", "run_id": runID})
			return
		}
		// Infrastructure failure resumes the same TEST run record; no second attempt record is created.
		if _, err := tx.ExecContext(c, `DELETE FROM explanation_experiment_results WHERE run_id=?`, runID); err != nil {
			c.JSON(500, gin.H{"error": "failed to reset failed TEST run"})
			return
		}
		if _, err := tx.ExecContext(c, `UPDATE explanation_experiment_runs SET status='RUNNING',error_message=NULL,started_at=NOW(6),completed_at=NULL WHERE id=?`, runID); err != nil {
			c.JSON(500, gin.H{"error": "failed to resume TEST run"})
			return
		}
	} else {
		runID = uuid.NewString()
		model := "deterministic-template"
		if method == "GEMINI_GROUNDED_V1" {
			model = explanationModelName
		}
		if _, err := tx.ExecContext(c, `INSERT INTO explanation_experiment_runs (id,benchmark_id,method,evaluation_split,status,model_name,prompt_version) VALUES (?,?,?,'TEST','RUNNING',?,?)`, runID, benchmarkID, method, model, explanationPromptVersion); err != nil {
			c.JSON(500, gin.H{"error": "failed to create final explanation TEST", "detail": err.Error()})
			return
		}
	}
	if err := tx.Commit(); err != nil {
		c.JSON(500, gin.H{"error": "failed to commit final TEST lock"})
		return
	}
	go s.processExplanationRun(context.Background(), runID)
	c.JSON(202, gin.H{"run_id": runID, "status": "RUNNING"})
}

func (s *Server) processExplanationRun(ctx context.Context, runID string) {
	var benchmarkID, method, split string
	if err := s.db.QueryRowContext(ctx, `SELECT benchmark_id,method,evaluation_split FROM explanation_experiment_runs WHERE id=?`, runID).Scan(&benchmarkID, &method, &split); err != nil {
		return
	}
	cases, err := s.loadExplanationCases(ctx, benchmarkID, split)
	if err != nil {
		s.failExplanationRun(ctx, runID, err)
		return
	}
	metrics := make([]explanationMetrics, 0, len(cases))
	for _, x := range cases {
		var output explanationOutput
		if method == "DETERMINISTIC_V1" {
			output = deterministicExplanation(x)
		} else {
			resp, callErr := s.intel.RunGroundedExplanations(ctx, intelligence.GroundedExplanationRequest{
				Cases:         []intelligence.GroundedExplanationCase{{CaseID: x.ID, Scope: x.Scope, Title: x.Title, Context: explanationContextMap(x.Context), RequiredFactIDs: x.RequiredFactIDs, AllowedActionIDs: x.AllowedActionIDs}},
				Configuration: map[string]any{"model": explanationModelName, "request_timeout_seconds": 120, "prompt_version": explanationPromptVersion},
			})
			if callErr != nil {
				s.failExplanationRun(ctx, runID, callErr)
				return
			}
			if len(resp.Results) != 1 {
				s.failExplanationRun(ctx, runID, fmt.Errorf("grounded explanation returned %d results", len(resp.Results)))
				return
			}
			b, _ := json.Marshal(resp.Results[0].Output)
			if err := json.Unmarshal(b, &output); err != nil {
				s.failExplanationRun(ctx, runID, fmt.Errorf("decode grounded explanation: %w", err))
				return
			}
			// Safe actions are canonical research artifacts. Gemini selects an action ID;
			// the API renders the frozen action text so the model cannot invent a new workflow.
			actionText := map[string]string{}
			for _, a := range x.Context.Actions {
				actionText[a.ID] = a.Text
			}
			for i := range output.NextSteps {
				if txt, ok := actionText[output.NextSteps[i].ActionID]; ok {
					output.NextSteps[i].Text = txt
				}
			}
		}
		m := evaluateExplanation(x, output)
		metrics = append(metrics, m)
		outJSON, _ := json.Marshal(output)
		rendered := renderExplanation(output)
		_, err := s.db.ExecContext(ctx, `INSERT INTO explanation_experiment_results (id,run_id,case_id,output_json,rendered_text,evidence_support_rate,required_fact_coverage,unsupported_claim_rate,numeric_grounding_rate,readability_grade) VALUES (?,?,?,?,?,?,?,?,?,?)`, uuid.NewString(), runID, x.ID, outJSON, rendered, m.EvidenceSupportRate, m.RequiredFactCoverage, m.UnsupportedClaimRate, m.NumericGroundingRate, m.ReadabilityGrade)
		if err != nil {
			s.failExplanationRun(ctx, runID, err)
			return
		}
	}
	avg := aggregateExplanationMetrics(metrics)
	_, err = s.db.ExecContext(ctx, `UPDATE explanation_experiment_runs SET status='COMPLETED',case_count=?,evidence_support_rate=?,required_fact_coverage=?,unsupported_claim_rate=?,numeric_grounding_rate=?,avg_readability_grade=?,completed_at=NOW(6),error_message=NULL WHERE id=?`, len(cases), avg.EvidenceSupportRate, avg.RequiredFactCoverage, avg.UnsupportedClaimRate, avg.NumericGroundingRate, avg.ReadabilityGrade, runID)
	if err != nil {
		return
	}
	if split == "TEST" {
		_, _ = s.db.ExecContext(ctx, `UPDATE explanation_benchmarks SET final_test_run_id=?,final_test_locked_at=NOW(6) WHERE id=? AND final_test_locked_at IS NULL`, runID, benchmarkID)
		_, _ = s.db.ExecContext(ctx, `UPDATE explanation_method_selection SET final_test_run_id=? WHERE benchmark_id=?`, runID, benchmarkID)
	}
}

func explanationContextMap(ctx explanationContext) map[string]any {
	b, _ := json.Marshal(ctx)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

func (s *Server) failExplanationRun(ctx context.Context, runID string, err error) {
	_, _ = s.db.ExecContext(ctx, `UPDATE explanation_experiment_runs SET status='FAILED',error_message=?,completed_at=NOW(6) WHERE id=?`, err.Error(), runID)
}

func deterministicExplanation(x explanationCase) explanationOutput {
	facts := map[string]explanationFact{}
	for _, f := range x.Context.Facts {
		facts[f.ID] = f
	}
	claimFor := func(id string) explanationClaim {
		f := facts[id]
		return explanationClaim{Text: fmt.Sprintf("%s: %s", f.Label, f.Value), EvidenceIDs: []string{id}}
	}
	points := []explanationClaim{}
	seen := map[string]bool{}
	for _, id := range x.RequiredFactIDs {
		if _, ok := facts[id]; ok && !seen[id] {
			points = append(points, claimFor(id))
			seen[id] = true
		}
	}
	// Add a few useful financial facts beyond the minimum coverage target.
	for _, id := range []string{"financial.billed", "financial.allowed", "financial.plan_paid", "financial.patient_responsibility", "financial.charges", "financial.insurance_payment", "financial.adjustments", "financial.balance_due"} {
		if _, ok := facts[id]; ok && !seen[id] {
			points = append(points, claimFor(id))
			seen[id] = true
		}
	}
	actions := map[string]explanationAction{}
	for _, a := range x.Context.Actions {
		actions[a.ID] = a
	}
	steps := []explanationStep{}
	for _, id := range x.AllowedActionIDs {
		if a, ok := actions[id]; ok {
			steps = append(steps, explanationStep{Text: a.Text, ActionID: a.ID})
		}
	}

	headline := "What this document says"
	summary := "This explanation uses only the structured facts supported by the document."
	switch x.Context.DocumentType {
	case "EOB":
		headline = "What this EOB says"
		summary = "This is an Explanation of Benefits. It summarizes how the health plan processed the claim; it is not itself a provider bill."
	case "MEDICAL_BILL":
		headline = "What this medical bill says"
		summary = "This provider statement shows charges, credits or insurance payments, and the current balance listed on the bill."
	case "CLAIM_DENIAL":
		headline = "What this denial notice says"
		summary = "This notice reports an adverse claim decision and includes the document's stated denial and appeal information."
	case "EOB_BILL_CASE":
		switch x.Context.Status {
		case "CONSISTENT":
			headline = "The EOB and bill appear consistent"
			summary = "The available evidence supports that these documents refer to the same episode, and the compared financial values agree."
		case "MISMATCH":
			headline = "A billing difference needs review"
			summary = "The documents appear to refer to the same episode, but at least one compared financial value does not agree."
		case "INSUFFICIENT_INFORMATION":
			headline = "There is not enough information to reconcile this case"
			summary = "The documents may belong to the same episode, but the available financial fields are not sufficient for a reliable consistency decision."
		case "NO_MATCH":
			headline = "These records should not be reconciled together"
			summary = "The available evidence does not support treating this bill as the matching record for the EOB, so a financial comparison would be misleading."
		}
	}
	return explanationOutput{Headline: headline, Summary: summary, KeyPoints: points, NextSteps: steps, Caveat: "This is document-based administrative guidance, not medical, legal, or insurance-coverage advice."}
}

func renderExplanation(out explanationOutput) string {
	parts := []string{out.Headline, out.Summary}
	for _, p := range out.KeyPoints {
		parts = append(parts, p.Text)
	}
	for _, a := range out.NextSteps {
		parts = append(parts, a.Text)
	}
	if strings.TrimSpace(out.Caveat) != "" {
		parts = append(parts, out.Caveat)
	}
	return strings.Join(parts, "\n")
}

func evaluateExplanation(x explanationCase, out explanationOutput) explanationMetrics {
	validFacts := map[string]bool{}
	allowedNumbers := map[string]bool{}
	for _, f := range x.Context.Facts {
		validFacts[f.ID] = true
		for _, n := range numericTokens(f.Value) {
			allowedNumbers[n] = true
		}
	}
	validActions := map[string]bool{}
	for _, id := range x.AllowedActionIDs {
		validActions[id] = true
	}
	referenced := map[string]bool{}
	totalStatements := len(out.KeyPoints) + len(out.NextSteps)
	supported := 0
	unsupported := 0
	for _, p := range out.KeyPoints {
		ok := len(p.EvidenceIDs) > 0
		for _, id := range p.EvidenceIDs {
			if !validFacts[id] {
				ok = false
			} else {
				referenced[id] = true
			}
		}
		if ok {
			supported++
		} else {
			unsupported++
		}
	}
	for _, a := range out.NextSteps {
		if validActions[a.ActionID] {
			supported++
		} else {
			unsupported++
		}
	}
	supportRate := 1.0
	unsupportedRate := 0.0
	if totalStatements > 0 {
		supportRate = float64(supported) / float64(totalStatements)
		unsupportedRate = float64(unsupported) / float64(totalStatements)
	}
	covered := 0
	for _, id := range x.RequiredFactIDs {
		if referenced[id] {
			covered++
		}
	}
	coverage := 1.0
	if len(x.RequiredFactIDs) > 0 {
		coverage = float64(covered) / float64(len(x.RequiredFactIDs))
	}
	rendered := renderExplanation(out)
	numbers := numericTokens(rendered)
	grounded := 0
	for _, n := range numbers {
		if allowedNumbers[n] {
			grounded++
		}
	}
	numericRate := 1.0
	if len(numbers) > 0 {
		numericRate = float64(grounded) / float64(len(numbers))
	}
	return explanationMetrics{EvidenceSupportRate: supportRate, RequiredFactCoverage: coverage, UnsupportedClaimRate: unsupportedRate, NumericGroundingRate: numericRate, ReadabilityGrade: fleschKincaidGrade(rendered)}
}

var numericPattern = regexp.MustCompile(`(?i)(?:\$\s*)?[+-]?\d[\d,]*(?:\.\d+)?%?`)

func numericTokens(s string) []string {
	matches := numericPattern.FindAllString(s, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		n := strings.ToLower(strings.TrimSpace(m))
		n = strings.ReplaceAll(n, "$", "")
		n = strings.ReplaceAll(n, ",", "")
		n = strings.TrimSpace(n)
		if n != "" {
			out = append(out, n)
		}
	}
	return out
}

func fleschKincaidGrade(text string) float64 {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return 0
	}
	sentences := 0
	for _, r := range clean {
		if r == '.' || r == '!' || r == '?' {
			sentences++
		}
	}
	if sentences == 0 {
		sentences = 1
	}
	wordRE := regexp.MustCompile(`[A-Za-z]+`)
	words := wordRE.FindAllString(clean, -1)
	if len(words) == 0 {
		return 0
	}
	syllables := 0
	for _, w := range words {
		syllables += estimateSyllables(w)
	}
	grade := 0.39*(float64(len(words))/float64(sentences)) + 11.8*(float64(syllables)/float64(len(words))) - 15.59
	if grade < 0 {
		grade = 0
	}
	return math.Round(grade*100) / 100
}

func estimateSyllables(word string) int {
	w := strings.ToLower(strings.TrimFunc(word, func(r rune) bool { return !unicode.IsLetter(r) }))
	if w == "" {
		return 1
	}
	vowel := func(r byte) bool { return strings.ContainsRune("aeiouy", rune(r)) }
	count := 0
	prev := false
	for i := 0; i < len(w); i++ {
		cur := vowel(w[i])
		if cur && !prev {
			count++
		}
		prev = cur
	}
	if len(w) > 2 && strings.HasSuffix(w, "e") && !strings.HasSuffix(w, "le") && count > 1 {
		count--
	}
	if count < 1 {
		count = 1
	}
	return count
}

func aggregateExplanationMetrics(items []explanationMetrics) explanationMetrics {
	if len(items) == 0 {
		return explanationMetrics{}
	}
	var out explanationMetrics
	for _, m := range items {
		out.EvidenceSupportRate += m.EvidenceSupportRate
		out.RequiredFactCoverage += m.RequiredFactCoverage
		out.UnsupportedClaimRate += m.UnsupportedClaimRate
		out.NumericGroundingRate += m.NumericGroundingRate
		out.ReadabilityGrade += m.ReadabilityGrade
	}
	n := float64(len(items))
	out.EvidenceSupportRate /= n
	out.RequiredFactCoverage /= n
	out.UnsupportedClaimRate /= n
	out.NumericGroundingRate /= n
	out.ReadabilityGrade /= n
	return out
}

func (s *Server) getExplanationRun(c *gin.Context) {
	runID := c.Param("id")
	var benchmarkID, method, split, status, model, prompt string
	var support, coverage, unsupported, numeric, readability sql.NullFloat64
	var caseCount int
	var errMsg sql.NullString
	var started time.Time
	var completed sql.NullTime
	if err := s.db.QueryRowContext(c, `SELECT benchmark_id,method,evaluation_split,status,model_name,prompt_version,case_count,evidence_support_rate,required_fact_coverage,unsupported_claim_rate,numeric_grounding_rate,avg_readability_grade,error_message,started_at,completed_at FROM explanation_experiment_runs WHERE id=?`, runID).Scan(&benchmarkID, &method, &split, &status, &model, &prompt, &caseCount, &support, &coverage, &unsupported, &numeric, &readability, &errMsg, &started, &completed); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "explanation run not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to load explanation run", "detail": err.Error()})
		return
	}
	out := gin.H{"id": runID, "benchmark_id": benchmarkID, "method": method, "evaluation_split": split, "status": status, "model_name": model, "prompt_version": prompt, "case_count": caseCount, "started_at": started}
	if support.Valid {
		out["metrics"] = gin.H{"evidence_support_rate": support.Float64, "required_fact_coverage": coverage.Float64, "unsupported_claim_rate": unsupported.Float64, "numeric_grounding_rate": numeric.Float64, "avg_readability_grade": readability.Float64}
	}
	if errMsg.Valid {
		out["error"] = errMsg.String
	}
	if completed.Valid {
		out["completed_at"] = completed.Time
	}
	if attestation, ok := s.loadExplanationFinalTestAttestation(c, benchmarkID); ok && attestation["run_id"] == runID {
		out["attested"] = true
		out["attestation"] = attestation
	}
	if status == "COMPLETED" {
		rows, err := s.db.QueryContext(c, `SELECT r.id,c.case_key,c.scope,c.title,r.output_json,r.rendered_text,r.evidence_support_rate,r.required_fact_coverage,r.unsupported_claim_rate,r.numeric_grounding_rate,r.readability_grade,r.human_factual_correctness,r.human_completeness,r.human_readability,r.human_unsupported_claims,COALESCE(r.review_notes,''),r.reviewed_at FROM explanation_experiment_results r JOIN explanation_benchmark_cases c ON c.id=r.case_id WHERE r.run_id=? ORDER BY c.case_key`, runID)
		if err != nil {
			c.JSON(500, gin.H{"error": "failed to load explanation results", "detail": err.Error()})
			return
		}
		defer rows.Close()
		results := []gin.H{}
		for rows.Next() {
			var id, key, scope, title, rendered, notes string
			var outputBytes []byte
			var es, rc, uc, ng, rg float64
			var hf, hc, hr sql.NullInt64
			var hu sql.NullBool
			var reviewed sql.NullTime
			if err := rows.Scan(&id, &key, &scope, &title, &outputBytes, &rendered, &es, &rc, &uc, &ng, &rg, &hf, &hc, &hr, &hu, &notes, &reviewed); err != nil {
				c.JSON(500, gin.H{"error": "failed to read explanation result", "detail": err.Error()})
				return
			}
			var output map[string]any
			_ = json.Unmarshal(outputBytes, &output)
			item := gin.H{"id": id, "case_key": key, "scope": scope, "title": title, "output": output, "rendered_text": rendered, "evidence_support_rate": es, "required_fact_coverage": rc, "unsupported_claim_rate": uc, "numeric_grounding_rate": ng, "readability_grade": rg, "review_notes": notes, "reviewed": reviewed.Valid}
			if hf.Valid {
				item["human_factual_correctness"] = hf.Int64
				item["human_completeness"] = hc.Int64
				item["human_readability"] = hr.Int64
				item["human_unsupported_claims"] = hu.Bool
			}
			results = append(results, item)
		}
		out["results"] = results
	}
	c.JSON(200, out)
}

func (s *Server) reviewExplanationResult(c *gin.Context) {
	resultID := c.Param("id")
	var in struct {
		FactualCorrectness int    `json:"factual_correctness"`
		Completeness       int    `json:"completeness"`
		Readability        int    `json:"readability"`
		UnsupportedClaims  bool   `json:"unsupported_claims"`
		Notes              string `json:"notes"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "invalid review payload"})
		return
	}
	for _, score := range []int{in.FactualCorrectness, in.Completeness, in.Readability} {
		if score < 1 || score > 5 {
			c.JSON(400, gin.H{"error": "factual_correctness, completeness, and readability must be 1-5"})
			return
		}
	}
	var benchmarkID, runID, split string
	if err := s.db.QueryRowContext(c, `SELECT er.benchmark_id,r.run_id,er.evaluation_split FROM explanation_experiment_results r JOIN explanation_experiment_runs er ON er.id=r.run_id WHERE r.id=?`, resultID).Scan(&benchmarkID, &runID, &split); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "explanation result not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to load explanation result", "detail": err.Error()})
		return
	}
	if split == "TEST" {
		var attested int
		_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM explanation_final_test_attestations WHERE run_id=?`, runID).Scan(&attested)
		if attested > 0 {
			c.JSON(409, gin.H{"error": "final explanation TEST is attested and human reviews are immutable"})
			return
		}
	}
	res, err := s.db.ExecContext(c, `UPDATE explanation_experiment_results SET human_factual_correctness=?,human_completeness=?,human_readability=?,human_unsupported_claims=?,review_notes=?,reviewed_at=NOW(6) WHERE id=?`, in.FactualCorrectness, in.Completeness, in.Readability, in.UnsupportedClaims, strings.TrimSpace(in.Notes), resultID)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to save explanation review", "detail": err.Error()})
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		c.JSON(404, gin.H{"error": "explanation result not found"})
		return
	}
	if split == "TEST" {
		if err := s.ensureExplanationFinalTestAttestation(c, benchmarkID); err != nil {
			c.JSON(500, gin.H{"error": "review saved but final TEST attestation could not be created", "detail": err.Error()})
			return
		}
	}
	c.JSON(200, gin.H{"id": resultID, "reviewed": true})
}

func (s *Server) selectExplanationMethod(c *gin.Context) {
	benchmarkID := c.Param("id")
	var in struct {
		ValidationRunID string `json:"validation_run_id" binding:"required"`
		Rationale       string `json:"rationale"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "validation_run_id is required"})
		return
	}
	var lockedAt sql.NullTime
	if err := s.db.QueryRowContext(c, `SELECT final_test_locked_at FROM explanation_benchmarks WHERE id=?`, benchmarkID).Scan(&lockedAt); err != nil {
		c.JSON(404, gin.H{"error": "explanation benchmark not found"})
		return
	}
	if lockedAt.Valid {
		c.JSON(409, gin.H{"error": "method selection is frozen because final explanation TEST is already locked"})
		return
	}
	var completedMethods int
	_ = s.db.QueryRowContext(c, `SELECT COUNT(DISTINCT method) FROM explanation_experiment_runs WHERE benchmark_id=? AND evaluation_split='VALIDATION' AND status='COMPLETED'`, benchmarkID).Scan(&completedMethods)
	if completedMethods < 2 {
		c.JSON(409, gin.H{"error": "run both explanation methods on VALIDATION before selecting one", "completed_methods": completedMethods, "required_methods": 2})
		return
	}
	var method, split, status string
	var caseCount int
	if err := s.db.QueryRowContext(c, `SELECT method,evaluation_split,status,case_count FROM explanation_experiment_runs WHERE id=? AND benchmark_id=?`, in.ValidationRunID, benchmarkID).Scan(&method, &split, &status, &caseCount); err != nil {
		c.JSON(400, gin.H{"error": "validation run not found for this benchmark"})
		return
	}
	if split != "VALIDATION" || status != "COMPLETED" {
		c.JSON(409, gin.H{"error": "only a completed VALIDATION run can be selected"})
		return
	}
	var totalValidationResults, reviewedValidationResults int
	_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM explanation_experiment_results r JOIN explanation_experiment_runs er ON er.id=r.run_id WHERE er.benchmark_id=? AND er.evaluation_split='VALIDATION' AND er.status='COMPLETED'`, benchmarkID).Scan(&totalValidationResults)
	_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM explanation_experiment_results r JOIN explanation_experiment_runs er ON er.id=r.run_id WHERE er.benchmark_id=? AND er.evaluation_split='VALIDATION' AND er.status='COMPLETED' AND r.reviewed_at IS NOT NULL`, benchmarkID).Scan(&reviewedValidationResults)
	if totalValidationResults == 0 || reviewedValidationResults != totalValidationResults {
		c.JSON(409, gin.H{"error": "review every completed VALIDATION explanation from both methods before method selection", "reviewed": reviewedValidationResults, "required": totalValidationResults})
		return
	}
	var humanUnsupported int
	_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM explanation_experiment_results WHERE run_id=? AND human_unsupported_claims=1`, in.ValidationRunID).Scan(&humanUnsupported)
	if humanUnsupported > 0 {
		c.JSON(409, gin.H{"error": "selected validation run contains human-reviewed unsupported claims", "unsupported_cases": humanUnsupported})
		return
	}
	rationale := strings.TrimSpace(in.Rationale)
	if rationale == "" {
		rationale = "Selected after reviewed VALIDATION comparison; no human-reviewed unsupported claims."
	}
	_, err := s.db.ExecContext(c, `INSERT INTO explanation_method_selection (benchmark_id,selected_method,validation_run_id,rationale) VALUES (?,?,?,?) ON DUPLICATE KEY UPDATE selected_method=VALUES(selected_method),validation_run_id=VALUES(validation_run_id),rationale=VALUES(rationale),selected_at=NOW(6)`, benchmarkID, method, in.ValidationRunID, rationale)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to select explanation method", "detail": err.Error()})
		return
	}
	c.JSON(200, gin.H{"benchmark_id": benchmarkID, "selected_method": method, "validation_run_id": in.ValidationRunID, "test_now_unlocked": true})
}

func (s *Server) listExplanationRuns(c *gin.Context) {
	benchmarkID := strings.TrimSpace(c.Query("benchmark_id"))
	query := `SELECT id,benchmark_id,method,evaluation_split,status,model_name,prompt_version,case_count,evidence_support_rate,required_fact_coverage,unsupported_claim_rate,numeric_grounding_rate,avg_readability_grade,COALESCE(error_message,''),created_at,completed_at FROM explanation_experiment_runs`
	args := []any{}
	if benchmarkID != "" {
		query += ` WHERE benchmark_id=?`
		args = append(args, benchmarkID)
	}
	query += ` ORDER BY created_at DESC`
	rows, err := s.db.QueryContext(c, query, args...)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to list explanation runs", "detail": err.Error()})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id, bid, method, split, status, model, prompt, errMsg string
		var caseCount int
		var support, coverage, unsupported, numeric, readability sql.NullFloat64
		var created time.Time
		var completed sql.NullTime
		if err := rows.Scan(&id, &bid, &method, &split, &status, &model, &prompt, &caseCount, &support, &coverage, &unsupported, &numeric, &readability, &errMsg, &created, &completed); err != nil {
			continue
		}
		item := gin.H{"id": id, "benchmark_id": bid, "method": method, "evaluation_split": split, "status": status, "model_name": model, "prompt_version": prompt, "case_count": caseCount, "created_at": created}
		if support.Valid {
			item["metrics"] = gin.H{"evidence_support_rate": support.Float64, "required_fact_coverage": coverage.Float64, "unsupported_claim_rate": unsupported.Float64, "numeric_grounding_rate": numeric.Float64, "avg_readability_grade": readability.Float64}
		}
		if errMsg != "" {
			item["error"] = errMsg
		}
		if completed.Valid {
			item["completed_at"] = completed.Time
		}
		out = append(out, item)
	}
	c.JSON(200, gin.H{"runs": out})
}

// Patient-facing preview over an already completed reconciliation run. This is
// deliberately a prototype integration view, not a new reconciliation method.
func (s *Server) getReconciliationPlainLanguageExplanation(c *gin.Context) {
	runID := c.Param("id")
	var pair, overall, summary, eobName, billName string
	if err := s.db.QueryRowContext(c, `SELECT r.pair_status,r.overall_status,r.summary,e.original_filename,b.original_filename FROM reconciliation_runs r JOIN documents e ON e.id=r.eob_document_id JOIN documents b ON b.id=r.bill_document_id WHERE r.id=?`, runID).Scan(&pair, &overall, &summary, &eobName, &billName); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "reconciliation not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to load reconciliation", "detail": err.Error()})
		return
	}
	rows, err := s.db.QueryContext(c, `SELECT comparison_key,label,category,COALESCE(eob_value,''),COALESCE(bill_value,''),status,COALESCE(difference_amount,0),rationale FROM reconciliation_comparisons WHERE run_id=? ORDER BY FIELD(category,'IDENTITY','SERVICE','FINANCIAL'),comparison_key`, runID)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load evidence"})
		return
	}
	defer rows.Close()
	facts := []explanationFact{{ID: "case.pair", Label: "Episode relationship", Value: strings.ReplaceAll(pair, "_", " "), Source: "episode pairing"}, {ID: "case.outcome", Label: "Reconciliation result", Value: summary, Source: "reconciliation v4"}}
	required := []string{"case.pair", "case.outcome"}
	for rows.Next() {
		var key, label, category, eobValue, billValue, status, rationale string
		var diff float64
		if err := rows.Scan(&key, &label, &category, &eobValue, &billValue, &status, &diff, &rationale); err != nil {
			continue
		}
		if category != "FINANCIAL" {
			continue
		}
		value := ""
		if eobValue != "" && billValue != "" {
			value = fmt.Sprintf("EOB %s; bill %s; %s", eobValue, billValue, strings.ReplaceAll(status, "_", " "))
		} else if eobValue != "" {
			value = "EOB " + eobValue
		} else if billValue != "" {
			value = "Bill " + billValue
		}
		if value != "" {
			id := "comparison." + key
			facts = append(facts, explanationFact{ID: id, Label: label, Value: value, Source: rationale})
			if status == "MISMATCH" {
				required = append(required, id)
			}
		}
	}
	actions := []explanationAction{}
	switch overall {
	case "CONSISTENT":
		actions = append(actions, explanationAction{ID: "action.verify", Text: "Before paying, confirm the provider, service date, and current balance are still correct."})
	case "MISMATCH":
		actions = append(actions, explanationAction{ID: "action.contact_provider", Text: "Contact the provider billing office and ask about the specific amount that differs from the EOB."})
	case "INSUFFICIENT_INFORMATION":
		actions = append(actions, explanationAction{ID: "action.obtain_documents", Text: "Obtain the finalized EOB and provider bill before deciding whether the amounts agree."})
	default:
		actions = append(actions, explanationAction{ID: "action.find_match", Text: "Find records with matching patient identity and compatible service dates before comparing amounts."})
	}
	explanationStatus := overall
	if pair == "UNLIKELY_MATCH" {
		explanationStatus = "NO_MATCH"
	}
	x := explanationCase{ID: runID, CaseKey: runID, Scope: "CASE", Title: eobName + " + " + billName, Context: explanationContext{DocumentType: "EOB_BILL_CASE", Status: explanationStatus, Facts: facts, Actions: actions}, RequiredFactIDs: required}
	for _, a := range actions {
		x.AllowedActionIDs = append(x.AllowedActionIDs, a.ID)
	}
	out := deterministicExplanation(x)
	m := evaluateExplanation(x, out)
	c.JSON(200, gin.H{"reconciliation_run_id": runID, "method": "DETERMINISTIC_V1", "output": out, "metrics": gin.H{"evidence_support_rate": m.EvidenceSupportRate, "required_fact_coverage": m.RequiredFactCoverage, "unsupported_claim_rate": m.UnsupportedClaimRate, "numeric_grounding_rate": m.NumericGroundingRate, "readability_grade": m.ReadabilityGrade}})
}

// Used only by deterministic tests to keep ordering stable in assertions.
func sortedStringKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// keep strconv linked for lightweight validation helpers shared with future v2.
var _ = strconv.Itoa

func (s *Server) getReconciliationE2EScenarioPlainLanguageExplanation(c *gin.Context) {
	runID := c.Param("id")
	scenarioKey := c.Param("scenario_key")
	var pair, overall string
	var comparisonsJSON []byte
	if err := s.db.QueryRowContext(c, `SELECT sr.actual_pair_status,sr.actual_overall_status,sr.comparisons_json FROM reconciliation_e2e_scenario_results sr JOIN reconciliation_e2e_runs r ON r.id=sr.run_id WHERE sr.run_id=? AND sr.scenario_key=? AND r.status='COMPLETED'`, runID, scenarioKey).Scan(&pair, &overall, &comparisonsJSON); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "scenario result not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to load scenario result", "detail": err.Error()})
		return
	}
	comparisons := []reconciliationComparison{}
	if err := json.Unmarshal(comparisonsJSON, &comparisons); err != nil {
		c.JSON(500, gin.H{"error": "failed to decode stored comparison evidence"})
		return
	}
	x := prototypeExplanationCase(runID, scenarioKey, pair, overall, comparisons)
	method := "DETERMINISTIC_V1"
	model := "deterministic-template"
	prompt := ""
	out := deterministicExplanation(x)
	if c.Request.Method == "POST" {
		method = "GEMINI_GROUNDED_V1"
		model = explanationModelName
		prompt = explanationPromptVersion
		ctx, cancel := context.WithTimeout(c.Request.Context(), 130*time.Second)
		defer cancel()
		resp, err := s.intel.RunGroundedExplanations(ctx, intelligence.GroundedExplanationRequest{
			Cases:         []intelligence.GroundedExplanationCase{{CaseID: x.ID, Scope: x.Scope, Title: x.Title, Context: explanationContextMap(x.Context), RequiredFactIDs: x.RequiredFactIDs, AllowedActionIDs: x.AllowedActionIDs}},
			Configuration: map[string]any{"model": model, "request_timeout_seconds": 120, "prompt_version": prompt},
		})
		if err != nil {
			status, message := 502, "Gemini explanation unavailable. Try again or use the deterministic method."
			if e, ok := err.(*intelligence.HTTPError); ok && (e.StatusCode == 429 || e.StatusCode == 503) {
				status = e.StatusCode
				message = "Gemini quota or provider temporarily unavailable. Try later or use the deterministic method."
			}
			if ctx.Err() == context.DeadlineExceeded {
				status, message = 504, "Gemini explanation timed out. Try again or use the deterministic method."
			}
			c.JSON(status, gin.H{"error": message})
			return
		}
		if resp == nil || resp.Method != method || resp.Model != model || resp.PromptVersion != prompt || len(resp.Results) != 1 || resp.Results[0].CaseID != x.ID || resp.Results[0].Model != model || resp.Results[0].PromptVersion != prompt {
			c.JSON(502, gin.H{"error": "Gemini returned unexpected explanation metadata. No explanation was displayed."})
			return
		}
		b, err := json.Marshal(resp.Results[0].Output)
		if err != nil {
			c.JSON(502, gin.H{"error": "Invalid Gemini explanation output"})
			return
		}
		out = explanationOutput{}
		if err := json.Unmarshal(b, &out); err != nil {
			c.JSON(502, gin.H{"error": "Invalid Gemini explanation output"})
			return
		}
		if err := validatePrototypeExplanation(x, &out); err != nil {
			c.JSON(422, gin.H{"error": "Gemini output did not pass the demo grounding checks: " + err.Error() + ". Try again or use the deterministic method."})
			return
		}
	}
	m := evaluateExplanation(x, out)
	c.Header("Cache-Control", "no-store")
	c.JSON(200, gin.H{"run_id": runID, "scenario_key": scenarioKey, "method": method, "model": model, "prompt_version": prompt, "evaluation_mode": "DEMO_ONLY", "output": out, "metrics": gin.H{"evidence_support_rate": m.EvidenceSupportRate, "required_fact_coverage": m.RequiredFactCoverage, "unsupported_claim_rate": m.UnsupportedClaimRate, "numeric_grounding_rate": m.NumericGroundingRate, "readability_grade": m.ReadabilityGrade}})
}

// The integrated demo reads existing evidence, never experiment ground truth or writes.
// Both methods receive the same context, independently of the frozen explanation TEST.
func prototypeExplanationCase(runID, scenarioKey, pair, overall string, comparisons []reconciliationComparison) explanationCase {
	facts := []explanationFact{
		{ID: "case.pair", Label: "Episode relationship", Value: strings.ReplaceAll(pair, "_", " "), Source: "episode pairing"},
		{ID: "case.outcome", Label: "Reconciliation result", Value: strings.ReplaceAll(overall, "_", " "), Source: "stored reconciliation result"},
	}
	required := []string{"case.pair", "case.outcome"}
	canCompare := pair == "LIKELY_SAME_EPISODE" || pair == "POSSIBLE_MATCH"
	if canCompare {
		for _, cmp := range comparisons {
			if cmp.Category != "FINANCIAL" && cmp.Key != "provider_name" && cmp.Key != "service_date" {
				continue
			}
			parts := []string{}
			if cmp.EOBValue != "" {
				parts = append(parts, "EOB "+cmp.EOBValue)
			}
			if cmp.BillValue != "" {
				parts = append(parts, "Bill "+cmp.BillValue)
			}
			parts = append(parts, strings.ReplaceAll(cmp.Status, "_", " "))
			// For single-document ledger checks, expose the already recorded equation,
			// not a new arithmetic computation by the explanation layer.
			if cmp.Key == "bill_ledger_equation" && cmp.BillEvidence != "" {
				parts = append(parts, cmp.BillEvidence)
			}
			if cmp.Key == "eob_ledger_equation" && cmp.EOBEvidence != "" {
				parts = append(parts, cmp.EOBEvidence)
			}
			if cmp.Rationale != "" {
				parts = append(parts, cmp.Rationale)
			}
			id := "comparison." + cmp.Key
			facts = append(facts, explanationFact{ID: id, Label: cmp.Label, Value: strings.Join(parts, "; "), Source: "stored reconciliation comparison"})
			if cmp.Category == "FINANCIAL" && (cmp.Key == "patient_balance" || cmp.Status == "MISMATCH" || cmp.Status == "INSUFFICIENT_INFORMATION") {
				required = append(required, id)
			}
		}
	}
	actions := []explanationAction{}
	if pair == "UNLIKELY_MATCH" || pair == "INSUFFICIENT_INFORMATION" {
		actions = append(actions, explanationAction{ID: "action.find_match", Text: "Find records with matching patient identity and compatible service dates before comparing financial amounts."})
	} else {
		switch overall {
		case "CONSISTENT":
			actions = append(actions, explanationAction{ID: "action.verify", Text: "Before paying, confirm the provider, service date, and current balance are still correct."})
		case "MISMATCH":
			actions = append(actions, explanationAction{ID: "action.contact_provider", Text: "Contact the provider billing office and ask about the specific amount that differs from the EOB."})
		default:
			actions = append(actions, explanationAction{ID: "action.obtain_documents", Text: "Obtain finalized records with the missing payment and balance details before deciding whether the amounts agree."})
		}
	}
	explanationStatus := overall
	if pair == "UNLIKELY_MATCH" {
		explanationStatus = "NO_MATCH"
	}
	x := explanationCase{ID: runID + ":" + scenarioKey, CaseKey: scenarioKey, Scope: "CASE", Title: scenarioKey, Context: explanationContext{DocumentType: "EOB_BILL_CASE", Status: explanationStatus, Facts: facts, Actions: actions}, RequiredFactIDs: required}
	for _, a := range actions {
		x.AllowedActionIDs = append(x.AllowedActionIDs, a.ID)
	}
	return x
}

// Demo-only safeguards. The frozen research evaluator is deliberately unchanged.
// Reference and numeric checks are not proof of semantic factual correctness.
func validatePrototypeExplanation(x explanationCase, out *explanationOutput) error {
	if strings.TrimSpace(out.Headline) == "" || strings.TrimSpace(out.Summary) == "" || len(out.KeyPoints) == 0 {
		return fmt.Errorf("missing explanation content")
	}
	allowed := map[string]string{}
	for _, a := range x.Context.Actions {
		allowed[a.ID] = a.Text
	}
	for i := range out.NextSteps {
		text, ok := allowed[out.NextSteps[i].ActionID]
		if !ok {
			return fmt.Errorf("unknown next action")
		}
		out.NextSteps[i].Text = text
	}
	if len(out.NextSteps) == 0 && len(x.AllowedActionIDs) > 0 {
		return fmt.Errorf("missing approved next action")
	}
	out.Caveat = "This is document-based administrative guidance, not medical, legal, insurance-coverage, or debt advice."
	m := evaluateExplanation(x, *out)
	if m.UnsupportedClaimRate != 0 {
		return fmt.Errorf("invalid evidence references")
	}
	if m.RequiredFactCoverage != 1 {
		return fmt.Errorf("required evidence was omitted")
	}
	// Treat equivalent numeric spellings (210 and 210.00) alike for this guard.
	// The displayed metrics still use the original frozen evaluator.
	allowedNumbers := map[string]bool{}
	for _, f := range x.Context.Facts {
		for _, n := range prototypeNumericTokens(f.Value) {
			allowedNumbers[prototypeNumberKey(n)] = true
		}
	}
	for _, n := range prototypeNumericTokens(renderExplanation(*out)) {
		if !allowedNumbers[prototypeNumberKey(n)] {
			return fmt.Errorf("number not present in supplied evidence")
		}
	}
	return nil
}

var prototypeISODate = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}\b`)

func prototypeNumericTokens(text string) []string {
	return numericTokens(prototypeISODate.ReplaceAllStringFunc(text, func(date string) string { return strings.ReplaceAll(date, "-", " ") }))
}

func prototypeNumberKey(n string) string {
	if v, err := strconv.ParseFloat(n, 64); err == nil {
		if v == 0 {
			return "0"
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return n
}
