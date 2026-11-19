package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type reconciliationBenchmarkCase struct {
	ID                    string            `json:"id"`
	ScenarioKey           string            `json:"scenario_key"`
	CaseKey               string            `json:"case_key"`
	CandidateLabel        string            `json:"candidate_label"`
	ExpectedIsSameEpisode bool              `json:"expected_is_same_episode"`
	ExpectedPairStatus    string            `json:"expected_pair_status"`
	ExpectedOverallStatus string            `json:"expected_overall_status"`
	EOBFields             map[string]string `json:"eob_fields"`
	BillFields            map[string]string `json:"bill_fields"`
	Notes                 string            `json:"notes"`
}

type reconciliationBenchmarkCaseResult struct {
	CaseID                string                     `json:"case_id"`
	ScenarioKey           string                     `json:"scenario_key"`
	CaseKey               string                     `json:"case_key"`
	CandidateLabel        string                     `json:"candidate_label"`
	ExpectedIsSameEpisode bool                       `json:"expected_is_same_episode"`
	ExpectedPairStatus    string                     `json:"expected_pair_status"`
	ActualPairStatus      string                     `json:"actual_pair_status"`
	ExpectedOverallStatus string                     `json:"expected_overall_status"`
	ActualOverallStatus   string                     `json:"actual_overall_status"`
	EpisodeScore          float64                    `json:"episode_score"`
	EvidenceCoverage      float64                    `json:"evidence_coverage"`
	PairCorrect           bool                       `json:"pair_correct"`
	OverallCorrect        bool                       `json:"overall_correct"`
	JointCorrect          bool                       `json:"joint_correct"`
	Comparisons           []reconciliationComparison `json:"comparisons"`
}

type reconciliationBenchmarkMetrics struct {
	CaseCount                 int     `json:"case_count"`
	ScenarioCount             int     `json:"scenario_count"`
	PairStatusAccuracy        float64 `json:"pair_status_accuracy"`
	OverallStatusAccuracy     float64 `json:"overall_status_accuracy"`
	JointAccuracy             float64 `json:"joint_accuracy"`
	PositivePairRecall        float64 `json:"positive_pair_recall"`
	NegativeRejectionRate     float64 `json:"negative_rejection_rate"`
	RankingTop1Accuracy       float64 `json:"ranking_top1_accuracy"`
	NoMatchAbstentionAccuracy float64 `json:"no_match_abstention_accuracy"`
}

func (s *Server) listReconciliationBenchmarks(c *gin.Context) {
	rows, err := s.db.QueryContext(c, `
        SELECT b.id,b.name,b.version,b.description,b.status,b.schema_version,b.pairing_version,b.reconciliation_version,b.created_at,
               COUNT(DISTINCT bc.id) AS case_count, COUNT(DISTINCT bc.scenario_key) AS scenario_count,
               (SELECT r.id FROM reconciliation_benchmark_runs r WHERE r.benchmark_id=b.id ORDER BY r.created_at DESC LIMIT 1) AS latest_run_id
        FROM reconciliation_benchmarks b
        LEFT JOIN reconciliation_benchmark_cases bc ON bc.benchmark_id=b.id
        GROUP BY b.id,b.name,b.version,b.description,b.status,b.schema_version,b.pairing_version,b.reconciliation_version,b.created_at
        ORDER BY b.created_at DESC`)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to list reconciliation benchmarks", "detail": err.Error()})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id, name, version, description, status, schemaVersion, pairingVersion, reconciliationVersion string
		var created time.Time
		var caseCount, scenarioCount int
		var latest sql.NullString
		if err := rows.Scan(&id, &name, &version, &description, &status, &schemaVersion, &pairingVersion, &reconciliationVersion, &created, &caseCount, &scenarioCount, &latest); err != nil {
			c.JSON(500, gin.H{"error": "failed to read reconciliation benchmark", "detail": err.Error()})
			return
		}
		item := gin.H{"id": id, "name": name, "version": version, "description": description, "status": status, "schema_version": schemaVersion, "pairing_version": pairingVersion, "reconciliation_version": reconciliationVersion, "created_at": created, "case_count": caseCount, "scenario_count": scenarioCount}
		if latest.Valid {
			item["latest_run_id"] = latest.String
		}
		out = append(out, item)
	}
	c.JSON(200, gin.H{"benchmarks": out})
}

func (s *Server) getReconciliationBenchmark(c *gin.Context) {
	benchmarkID := c.Param("id")
	var id, name, version, description, status, schemaVersion, pairingVersion, reconciliationVersion string
	var created time.Time
	if err := s.db.QueryRowContext(c, `SELECT id,name,version,description,status,schema_version,pairing_version,reconciliation_version,created_at FROM reconciliation_benchmarks WHERE id=?`, benchmarkID).Scan(&id, &name, &version, &description, &status, &schemaVersion, &pairingVersion, &reconciliationVersion, &created); err != nil {
		if err == sql.ErrNoRows {
			c.JSON(404, gin.H{"error": "reconciliation benchmark not found"})
		} else {
			c.JSON(500, gin.H{"error": "failed to load reconciliation benchmark", "detail": err.Error()})
		}
		return
	}
	cases, err := s.loadReconciliationBenchmarkCases(c, benchmarkID)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load reconciliation benchmark cases", "detail": err.Error()})
		return
	}
	out := gin.H{"id": id, "name": name, "version": version, "description": description, "status": status, "schema_version": schemaVersion, "pairing_version": pairingVersion, "reconciliation_version": reconciliationVersion, "created_at": created, "cases": cases}
	if latest, err := s.loadLatestReconciliationBenchmarkRun(c, benchmarkID); err == nil && latest != nil {
		out["latest_run"] = latest
	}
	c.JSON(200, out)
}

func (s *Server) runReconciliationBenchmark(c *gin.Context) {
	benchmarkID := c.Param("id")
	var status, schemaVersion, pairingVersion, reconciliationVersion string
	if err := s.db.QueryRowContext(c, `SELECT status,schema_version,pairing_version,reconciliation_version FROM reconciliation_benchmarks WHERE id=?`, benchmarkID).Scan(&status, &schemaVersion, &pairingVersion, &reconciliationVersion); err != nil {
		if err == sql.ErrNoRows {
			c.JSON(404, gin.H{"error": "reconciliation benchmark not found"})
		} else {
			c.JSON(500, gin.H{"error": "failed to load reconciliation benchmark", "detail": err.Error()})
		}
		return
	}
	if status != "FROZEN" {
		c.JSON(409, gin.H{"error": "only a frozen reconciliation benchmark can be run"})
		return
	}
	if schemaVersion != reconciliationSchemaVersion || pairingVersion != episodePairingVersion || reconciliationVersion != reconciliationRulesVersion {
		c.JSON(409, gin.H{"error": "benchmark versions do not match the active canonical reconciliation engine", "benchmark_schema": schemaVersion, "active_schema": reconciliationSchemaVersion, "benchmark_pairing": pairingVersion, "active_pairing": episodePairingVersion})
		return
	}
	cases, err := s.loadReconciliationBenchmarkCases(c, benchmarkID)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load reconciliation benchmark cases", "detail": err.Error()})
		return
	}
	if len(cases) == 0 {
		c.JSON(409, gin.H{"error": "benchmark contains no cases"})
		return
	}

	results := make([]reconciliationBenchmarkCaseResult, 0, len(cases))
	candidateByCase := map[string]episodeCandidate{}
	pairCorrect, overallCorrect, jointCorrect := 0, 0, 0
	positiveTotal, positiveAccepted := 0, 0
	negativeTotal, negativeRejected := 0, 0
	scenarios := map[string]bool{}

	for _, bc := range cases {
		eob := benchmarkReconciliationDocument("benchmark-eob-"+bc.CaseKey, "Synthetic EOB · "+bc.ScenarioKey, "EOB", bc.EOBFields)
		bill := benchmarkReconciliationDocument("benchmark-bill-"+bc.CaseKey, bc.CandidateLabel, "MEDICAL_BILL", bc.BillFields)
		candidate := scoreEpisodeCandidate(eob, bill)
		comparisons := buildEOBBillComparisons(eob, bill)
		overall, _ := determineReconciliationOutcome(candidate.PairStatus, comparisons)
		pc := candidate.PairStatus == bc.ExpectedPairStatus
		oc := overall == bc.ExpectedOverallStatus
		jc := pc && oc
		if pc {
			pairCorrect++
		}
		if oc {
			overallCorrect++
		}
		if jc {
			jointCorrect++
		}
		if bc.ExpectedIsSameEpisode {
			positiveTotal++
			if candidate.PairStatus == "LIKELY_SAME_EPISODE" || candidate.PairStatus == "POSSIBLE_MATCH" {
				positiveAccepted++
			}
		} else {
			negativeTotal++
			if candidate.PairStatus == "UNLIKELY_MATCH" || candidate.PairStatus == "INSUFFICIENT_INFORMATION" {
				negativeRejected++
			}
		}
		scenarios[bc.ScenarioKey] = true
		candidateByCase[bc.ID] = candidate
		results = append(results, reconciliationBenchmarkCaseResult{
			CaseID: bc.ID, ScenarioKey: bc.ScenarioKey, CaseKey: bc.CaseKey, CandidateLabel: bc.CandidateLabel,
			ExpectedIsSameEpisode: bc.ExpectedIsSameEpisode, ExpectedPairStatus: bc.ExpectedPairStatus, ActualPairStatus: candidate.PairStatus,
			ExpectedOverallStatus: bc.ExpectedOverallStatus, ActualOverallStatus: overall, EpisodeScore: candidate.Score, EvidenceCoverage: candidate.Coverage,
			PairCorrect: pc, OverallCorrect: oc, JointCorrect: jc, Comparisons: comparisons,
		})
	}

	topScenarios, topCorrect := 0, 0
	noMatchScenarios, noMatchCorrect := 0, 0
	grouped := map[string][]reconciliationBenchmarkCase{}
	for _, bc := range cases {
		grouped[bc.ScenarioKey] = append(grouped[bc.ScenarioKey], bc)
	}
	for _, group := range grouped {
		hasTrue := false
		for _, bc := range group {
			if bc.ExpectedIsSameEpisode {
				hasTrue = true
				break
			}
		}
		if hasTrue {
			topScenarios++
			sort.SliceStable(group, func(i, j int) bool {
				return episodeCandidateLess(candidateByCase[group[i].ID], candidateByCase[group[j].ID])
			})
			if len(group) > 0 && group[0].ExpectedIsSameEpisode {
				topCorrect++
			}
		} else {
			noMatchScenarios++
			abstained := true
			for _, bc := range group {
				status := candidateByCase[bc.ID].PairStatus
				if status == "LIKELY_SAME_EPISODE" || status == "POSSIBLE_MATCH" {
					abstained = false
					break
				}
			}
			if abstained {
				noMatchCorrect++
			}
		}
	}

	metrics := reconciliationBenchmarkMetrics{
		CaseCount: len(cases), ScenarioCount: len(scenarios),
		PairStatusAccuracy: ratio(pairCorrect, len(cases)), OverallStatusAccuracy: ratio(overallCorrect, len(cases)), JointAccuracy: ratio(jointCorrect, len(cases)),
		PositivePairRecall: ratio(positiveAccepted, positiveTotal), NegativeRejectionRate: ratio(negativeRejected, negativeTotal),
		RankingTop1Accuracy: ratio(topCorrect, topScenarios), NoMatchAbstentionAccuracy: ratio(noMatchCorrect, noMatchScenarios),
	}

	runID := uuid.NewString()
	tx, err := s.db.BeginTx(c, nil)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to start reconciliation benchmark transaction", "detail": err.Error()})
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(c, `INSERT INTO reconciliation_benchmark_runs (id,benchmark_id,schema_version,pairing_version,reconciliation_version,case_count,scenario_count,pair_status_accuracy,overall_status_accuracy,joint_accuracy,positive_pair_recall,negative_rejection_rate,ranking_top1_accuracy,no_match_abstention_accuracy) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, runID, benchmarkID, schemaVersion, pairingVersion, reconciliationVersion, metrics.CaseCount, metrics.ScenarioCount, metrics.PairStatusAccuracy, metrics.OverallStatusAccuracy, metrics.JointAccuracy, metrics.PositivePairRecall, metrics.NegativeRejectionRate, metrics.RankingTop1Accuracy, metrics.NoMatchAbstentionAccuracy); err != nil {
		c.JSON(500, gin.H{"error": "failed to persist reconciliation benchmark run", "detail": err.Error()})
		return
	}
	for _, result := range results {
		comparisonsJSON, _ := json.Marshal(result.Comparisons)
		if _, err := tx.ExecContext(c, `INSERT INTO reconciliation_benchmark_case_results (id,run_id,case_id,actual_pair_status,actual_overall_status,episode_score,evidence_coverage,pair_correct,overall_correct,joint_correct,comparisons_json) VALUES (?,?,?,?,?,?,?,?,?,?,?)`, uuid.NewString(), runID, result.CaseID, result.ActualPairStatus, result.ActualOverallStatus, result.EpisodeScore, result.EvidenceCoverage, result.PairCorrect, result.OverallCorrect, result.JointCorrect, comparisonsJSON); err != nil {
			c.JSON(500, gin.H{"error": "failed to persist reconciliation benchmark case result", "detail": err.Error()})
			return
		}
	}
	if err := tx.Commit(); err != nil {
		c.JSON(500, gin.H{"error": "failed to commit reconciliation benchmark run", "detail": err.Error()})
		return
	}
	c.JSON(201, gin.H{"id": runID, "benchmark_id": benchmarkID, "metrics": metrics, "results": results, "schema_version": schemaVersion, "pairing_version": pairingVersion, "reconciliation_version": reconciliationVersion})
}

func benchmarkReconciliationDocument(id, filename, docType string, fields map[string]string) reconciliationDocument {
	doc := reconciliationDocument{ID: id, Filename: filename, Type: docType, Fields: map[string]reconciliationField{}}
	for name, value := range fields {
		doc.Fields[name] = reconciliationField{Name: name, Value: value, RawValue: value, Evidence: fmt.Sprintf("Synthetic benchmark: %s = %s", name, value)}
	}
	return applyCanonicalReconciliationFields(doc)
}

func (s *Server) loadReconciliationBenchmarkCases(ctx *gin.Context, benchmarkID string) ([]reconciliationBenchmarkCase, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,scenario_key,case_key,candidate_label,expected_is_same_episode,expected_pair_status,expected_overall_status,eob_fields_json,bill_fields_json,COALESCE(notes,'') FROM reconciliation_benchmark_cases WHERE benchmark_id=? ORDER BY scenario_key,case_key`, benchmarkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []reconciliationBenchmarkCase{}
	for rows.Next() {
		var bc reconciliationBenchmarkCase
		var eobJSON, billJSON []byte
		if err := rows.Scan(&bc.ID, &bc.ScenarioKey, &bc.CaseKey, &bc.CandidateLabel, &bc.ExpectedIsSameEpisode, &bc.ExpectedPairStatus, &bc.ExpectedOverallStatus, &eobJSON, &billJSON, &bc.Notes); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(eobJSON, &bc.EOBFields); err != nil {
			return nil, fmt.Errorf("case %s invalid EOB JSON: %w", bc.CaseKey, err)
		}
		if err := json.Unmarshal(billJSON, &bc.BillFields); err != nil {
			return nil, fmt.Errorf("case %s invalid bill JSON: %w", bc.CaseKey, err)
		}
		out = append(out, bc)
	}
	return out, rows.Err()
}

func (s *Server) loadLatestReconciliationBenchmarkRun(ctx *gin.Context, benchmarkID string) (gin.H, error) {
	var id, schemaVersion, pairingVersion, reconciliationVersion string
	var created time.Time
	var metrics reconciliationBenchmarkMetrics
	err := s.db.QueryRowContext(ctx, `SELECT id,schema_version,pairing_version,reconciliation_version,case_count,scenario_count,pair_status_accuracy,overall_status_accuracy,joint_accuracy,positive_pair_recall,negative_rejection_rate,ranking_top1_accuracy,no_match_abstention_accuracy,created_at FROM reconciliation_benchmark_runs WHERE benchmark_id=? ORDER BY created_at DESC LIMIT 1`, benchmarkID).Scan(&id, &schemaVersion, &pairingVersion, &reconciliationVersion, &metrics.CaseCount, &metrics.ScenarioCount, &metrics.PairStatusAccuracy, &metrics.OverallStatusAccuracy, &metrics.JointAccuracy, &metrics.PositivePairRecall, &metrics.NegativeRejectionRate, &metrics.RankingTop1Accuracy, &metrics.NoMatchAbstentionAccuracy, &created)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.case_id,c.scenario_key,c.case_key,c.candidate_label,c.expected_is_same_episode,c.expected_pair_status,r.actual_pair_status,c.expected_overall_status,r.actual_overall_status,r.episode_score,r.evidence_coverage,r.pair_correct,r.overall_correct,r.joint_correct,r.comparisons_json FROM reconciliation_benchmark_case_results r JOIN reconciliation_benchmark_cases c ON c.id=r.case_id WHERE r.run_id=? ORDER BY c.scenario_key,c.case_key`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := []reconciliationBenchmarkCaseResult{}
	for rows.Next() {
		var result reconciliationBenchmarkCaseResult
		var comparisonsJSON []byte
		if err := rows.Scan(&result.CaseID, &result.ScenarioKey, &result.CaseKey, &result.CandidateLabel, &result.ExpectedIsSameEpisode, &result.ExpectedPairStatus, &result.ActualPairStatus, &result.ExpectedOverallStatus, &result.ActualOverallStatus, &result.EpisodeScore, &result.EvidenceCoverage, &result.PairCorrect, &result.OverallCorrect, &result.JointCorrect, &comparisonsJSON); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(comparisonsJSON, &result.Comparisons)
		results = append(results, result)
	}
	return gin.H{"id": id, "created_at": created, "schema_version": schemaVersion, "pairing_version": pairingVersion, "reconciliation_version": reconciliationVersion, "metrics": metrics, "results": results}, nil
}

func ratio(n, d int) float64 {
	if d == 0 {
		return 0
	}
	return float64(n) / float64(d)
}

func episodeCandidateLess(a, b episodeCandidate) bool {
	rank := map[string]int{"LIKELY_SAME_EPISODE": 4, "POSSIBLE_MATCH": 3, "INSUFFICIENT_INFORMATION": 2, "UNLIKELY_MATCH": 1}
	if rank[a.PairStatus] != rank[b.PairStatus] {
		return rank[a.PairStatus] > rank[b.PairStatus]
	}
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	return a.Coverage > b.Coverage
}
