package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"health-admin/apps/api/internal/intelligence"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type frozenExtractionTruth struct {
	DocumentID, DocumentType, FieldName, Tier, ActualState, ActualRaw, ActualNormalized string
}

type extractionPredictionForScore struct {
	intelligence.TextExtractionPrediction
	Actual frozenExtractionTruth
}

func (s *Server) runTextExtractionBaselineExperiment(c *gin.Context) {
	experimentID := c.Param("id")
	var pipeline, status, datasetID string
	var cfgBytes []byte
	if err := s.db.QueryRowContext(c, `SELECT pipeline_name,status,dataset_id,COALESCE(configuration_json,JSON_OBJECT()) FROM experiments WHERE id=?`, experimentID).Scan(&pipeline, &status, &datasetID, &cfgBytes); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "experiment not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to read experiment"})
		return
	}
	if pipeline != "text_rule_extraction" {
		c.JSON(409, gin.H{"error": "experiment pipeline must be text_rule_extraction"})
		return
	}
	if status == "RUNNING" || status == "QUEUED" {
		c.JSON(409, gin.H{"error": "experiment is already running"})
		return
	}
	if status == "COMPLETED" {
		c.JSON(409, gin.H{"error": "EXP-004 validation is already complete; create a new experiment version rather than overwriting it"})
		return
	}

	var benchmarkID string
	if err := s.db.QueryRowContext(c, `SELECT id FROM extraction_benchmarks WHERE dataset_id=? AND name='health-admin-extraction' AND version='v1' AND status='FROZEN'`, datasetID).Scan(&benchmarkID); err == sql.ErrNoRows {
		c.JSON(409, gin.H{"error": "health-admin-extraction-v1 must be frozen before EXP-004 can run"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to read frozen extraction benchmark"})
		return
	}

	// EXP-004 is a model-selection experiment. TEST remains untouched.
	evaluationSplit := "VALIDATION"
	var existing int
	_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM extraction_experiment_runs WHERE experiment_id=? AND evaluation_split=?`, experimentID, evaluationSplit).Scan(&existing)
	if existing > 0 {
		c.JSON(409, gin.H{"error": "EXP-004 validation results already exist and are immutable"})
		return
	}

	cfg := map[string]any{}
	_ = json.Unmarshal(cfgBytes, &cfg)

	samples, truthRows, err := s.loadFrozenTextExtractionValidation(c, benchmarkID, evaluationSplit)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load frozen extraction validation set", "detail": err.Error()})
		return
	}
	if len(samples) == 0 || len(truthRows) == 0 {
		c.JSON(409, gin.H{"error": "frozen benchmark contains no scorable CORE validation rows"})
		return
	}
	if _, err := s.db.ExecContext(c, `UPDATE experiments SET status='RUNNING',started_at=COALESCE(started_at,NOW(6)),completed_at=NULL WHERE id=?`, experimentID); err != nil {
		c.JSON(500, gin.H{"error": "failed to start experiment"})
		return
	}

	result, err := s.intel.RunTextExtractionBaseline(c, intelligence.TextExtractionRequest{EvalSamples: samples, Configuration: cfg})
	if err != nil {
		_, _ = s.db.ExecContext(c, `UPDATE experiments SET status='FAILED',completed_at=NOW(6) WHERE id=?`, experimentID)
		c.JSON(502, gin.H{"error": "text extraction baseline failed", "detail": err.Error()})
		return
	}

	metrics, scored, err := scoreFrozenExtraction(truthRows, result.Predictions)
	if err != nil {
		_, _ = s.db.ExecContext(c, `UPDATE experiments SET status='FAILED',completed_at=NOW(6) WHERE id=?`, experimentID)
		c.JSON(500, gin.H{"error": "failed to score extraction baseline", "detail": err.Error()})
		return
	}
	if err := s.persistTextExtractionExperiment(c, experimentID, benchmarkID, evaluationSplit, metrics, result.Pipeline, scored); err != nil {
		_, _ = s.db.ExecContext(c, `UPDATE experiments SET status='FAILED',completed_at=NOW(6) WHERE id=?`, experimentID)
		c.JSON(500, gin.H{"error": "failed to persist extraction baseline", "detail": err.Error()})
		return
	}
	_, _ = s.db.ExecContext(c, `UPDATE experiments SET status='COMPLETED',completed_at=NOW(6) WHERE id=?`, experimentID)
	c.JSON(200, gin.H{"experiment_id": experimentID, "evaluation_split": evaluationSplit, "metrics": metrics, "message": "EXP-004 validation complete; TEST remains untouched"})
}

func (s *Server) loadFrozenTextExtractionValidation(ctx context.Context, benchmarkID, split string) ([]intelligence.TextExtractionSample, []frozenExtractionTruth, error) {
	fieldRows, err := s.db.QueryContext(ctx, `SELECT document_type,field_name FROM extraction_benchmark_fields WHERE benchmark_id=? AND tier='CORE' AND document_type IN ('CLAIM_DENIAL','EOB','MEDICAL_BILL') ORDER BY document_type,field_name`, benchmarkID)
	if err != nil {
		return nil, nil, err
	}
	fieldsByClass := map[string][]string{}
	for fieldRows.Next() {
		var dt, fn string
		if err := fieldRows.Scan(&dt, &fn); err != nil {
			fieldRows.Close()
			return nil, nil, err
		}
		fieldsByClass[dt] = append(fieldsByClass[dt], fn)
	}
	if err := fieldRows.Err(); err != nil {
		fieldRows.Close()
		return nil, nil, err
	}
	fieldRows.Close()

	docRows, err := s.db.QueryContext(ctx, `SELECT document_id,document_type FROM extraction_benchmark_documents WHERE benchmark_id=? AND split=? AND scope='PRIMARY_EXTRACTION' ORDER BY document_id`, benchmarkID, split)
	if err != nil {
		return nil, nil, err
	}
	type docRef struct{ id, dt string }
	docs := []docRef{}
	for docRows.Next() {
		var d docRef
		if err := docRows.Scan(&d.id, &d.dt); err != nil {
			docRows.Close()
			return nil, nil, err
		}
		docs = append(docs, d)
	}
	if err := docRows.Err(); err != nil {
		docRows.Close()
		return nil, nil, err
	}
	docRows.Close()

	samples := make([]intelligence.TextExtractionSample, 0, len(docs))
	for _, d := range docs {
		rows, err := s.db.QueryContext(ctx, `SELECT page_number,text FROM document_pages WHERE document_id=? ORDER BY page_number`, d.id)
		if err != nil {
			return nil, nil, err
		}
		pages := []intelligence.TextExtractionPage{}
		for rows.Next() {
			var p intelligence.TextExtractionPage
			if err := rows.Scan(&p.PageNumber, &p.Text); err != nil {
				rows.Close()
				return nil, nil, err
			}
			pages = append(pages, p)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, nil, err
		}
		rows.Close()
		if len(pages) > 0 && len(fieldsByClass[d.dt]) > 0 {
			samples = append(samples, intelligence.TextExtractionSample{DocumentID: d.id, DocumentType: d.dt, Pages: pages, Fields: fieldsByClass[d.dt]})
		}
	}

	gtRows, err := s.db.QueryContext(ctx, `
		SELECT document_id,document_type,field_name,tier,semantic_state,COALESCE(raw_value,''),COALESCE(normalized_value,'')
		FROM extraction_benchmark_ground_truth
		WHERE benchmark_id=? AND split=? AND tier='CORE' AND document_type IN ('CLAIM_DENIAL','EOB','MEDICAL_BILL') AND semantic_state<>'TEMPLATE_PLACEHOLDER'
		ORDER BY document_id,field_name`, benchmarkID, split)
	if err != nil {
		return nil, nil, err
	}
	truth := []frozenExtractionTruth{}
	for gtRows.Next() {
		var t frozenExtractionTruth
		if err := gtRows.Scan(&t.DocumentID, &t.DocumentType, &t.FieldName, &t.Tier, &t.ActualState, &t.ActualRaw, &t.ActualNormalized); err != nil {
			gtRows.Close()
			return nil, nil, err
		}
		truth = append(truth, t)
	}
	if err := gtRows.Err(); err != nil {
		gtRows.Close()
		return nil, nil, err
	}
	gtRows.Close()
	return samples, truth, nil
}

func canonicalExtractionValue(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.ReplaceAll(v, "$", "")
	v = strings.ReplaceAll(v, ",", "")
	v = strings.Join(strings.Fields(v), " ")
	v = strings.Trim(v, " .,:;|-–—")
	return v
}

func scoreFrozenExtraction(truth []frozenExtractionTruth, predictions []intelligence.TextExtractionPrediction) (map[string]any, []extractionPredictionForScore, error) {
	predMap := map[string]intelligence.TextExtractionPrediction{}
	for _, p := range predictions {
		predMap[p.DocumentID+"\x00"+p.FieldName] = p
	}
	tp, fp, fn, tn, presentCount, valueCorrect, totalCorrect := 0, 0, 0, 0, 0, 0, 0
	perClass := map[string]map[string]int{}
	perField := map[string]map[string]int{}
	docTotals := map[string]int{}
	docCorrect := map[string]int{}
	scored := make([]extractionPredictionForScore, 0, len(truth))
	for _, t := range truth {
		p, ok := predMap[t.DocumentID+"\x00"+t.FieldName]
		if !ok {
			p = intelligence.TextExtractionPrediction{DocumentID: t.DocumentID, DocumentType: t.DocumentType, FieldName: t.FieldName, PredictedState: "ABSENT"}
		}
		actualPresent := t.ActualState == "PRESENT"
		predPresent := p.PredictedState == "PRESENT" && strings.TrimSpace(p.RawValue) != ""
		presenceCorrect := actualPresent == predPresent
		valueOK := false
		if actualPresent {
			presentCount++
		}
		if actualPresent && predPresent {
			tp++
			actual := t.ActualNormalized
			if strings.TrimSpace(actual) == "" {
				actual = t.ActualRaw
			}
			pred := p.NormalizedValue
			if strings.TrimSpace(pred) == "" {
				pred = p.RawValue
			}
			valueOK = canonicalExtractionValue(actual) == canonicalExtractionValue(pred)
			if valueOK {
				valueCorrect++
			}
		} else if !actualPresent && predPresent {
			fp++
		} else if actualPresent && !predPresent {
			fn++
		} else {
			tn++
		}
		fieldCorrect := (!actualPresent && !predPresent) || (actualPresent && predPresent && valueOK)
		if fieldCorrect {
			totalCorrect++
			docCorrect[t.DocumentID]++
		}
		docTotals[t.DocumentID]++
		for _, key := range []string{t.DocumentType, t.DocumentType + "::" + t.FieldName} {
			m := perClass[key]
			if strings.Contains(key, "::") {
				m = perField[key]
			}
			if m == nil {
				m = map[string]int{}
			}
			m["support"]++
			if actualPresent {
				m["present"]++
			}
			if fieldCorrect {
				m["correct"]++
			}
			if valueOK {
				m["value_correct"]++
			}
			if key == t.DocumentType {
				perClass[key] = m
			} else {
				perField[key] = m
			}
		}
		p.PredictedState = map[bool]string{true: "PRESENT", false: "ABSENT"}[predPresent]
		scored = append(scored, extractionPredictionForScore{TextExtractionPrediction: p, Actual: t})
		_ = presenceCorrect
	}
	precision, recall := 0.0, 0.0
	if tp+fp > 0 {
		precision = float64(tp) / float64(tp+fp)
	}
	if tp+fn > 0 {
		recall = float64(tp) / float64(tp+fn)
	}
	f1 := 0.0
	if precision+recall > 0 {
		f1 = 2 * precision * recall / (precision + recall)
	}
	valueAcc := 0.0
	if presentCount > 0 {
		valueAcc = float64(valueCorrect) / float64(presentCount)
	}
	fieldAcc := 0.0
	if len(truth) > 0 {
		fieldAcc = float64(totalCorrect) / float64(len(truth))
	}
	allCorrectDocs := 0
	for id, total := range docTotals {
		if docCorrect[id] == total {
			allCorrectDocs++
		}
	}
	docAll := 0.0
	if len(docTotals) > 0 {
		docAll = float64(allCorrectDocs) / float64(len(docTotals))
	}
	return map[string]any{
		"scorable_rows": len(truth), "documents": len(docTotals), "present_rows": presentCount, "true_positive": tp, "false_positive": fp, "false_negative": fn, "true_negative": tn,
		"presence_precision": precision, "presence_recall": recall, "presence_f1": f1, "normalized_value_accuracy": valueAcc, "field_exact_accuracy": fieldAcc, "all_core_fields_correct_rate": docAll,
		"all_core_fields_correct_documents": allCorrectDocs, "per_class": perClass, "per_field": perField,
	}, scored, nil
}

func (s *Server) persistTextExtractionExperiment(ctx context.Context, experimentID, benchmarkID, split string, metrics, model map[string]any, scored []extractionPredictionForScore) error {
	metricsJSON, _ := json.Marshal(metrics)
	modelJSON, _ := json.Marshal(model)
	runID := uuid.NewString()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO extraction_experiment_runs (id,experiment_id,benchmark_id,evaluation_split,status,metrics_json,model_json) VALUES (?,?,?,?, 'COMPLETED', ?,?)`, runID, experimentID, benchmarkID, split, metricsJSON, modelJSON); err != nil {
		return err
	}
	seen := map[string]struct{}{}
	for _, sco := range scored {
		p, t := sco.TextExtractionPrediction, sco.Actual
		key := t.DocumentID + "\x00" + t.FieldName
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		if t.ActualState != "PRESENT" {
			t.ActualState = "ABSENT"
		}
		if p.PredictedState != "PRESENT" || strings.TrimSpace(p.RawValue) == "" {
			p.PredictedState = "ABSENT"
			p.RawValue = ""
			p.NormalizedValue = ""
		}
		actualPresent := t.ActualState == "PRESENT"
		predPresent := p.PredictedState == "PRESENT" && strings.TrimSpace(p.RawValue) != ""
		presenceCorrect := actualPresent == predPresent
		valueCorrect := false
		if actualPresent && predPresent {
			a := t.ActualNormalized
			if strings.TrimSpace(a) == "" {
				a = t.ActualRaw
			}
			b := p.NormalizedValue
			if strings.TrimSpace(b) == "" {
				b = p.RawValue
			}
			valueCorrect = canonicalExtractionValue(a) == canonicalExtractionValue(b)
		}
		fieldCorrect := (!actualPresent && !predPresent) || (actualPresent && predPresent && valueCorrect)
		if _, err = tx.ExecContext(ctx, `INSERT INTO extraction_experiment_predictions (id,run_id,document_id,document_type,field_name,tier,actual_state,predicted_state,actual_raw_value,actual_normalized_value,predicted_raw_value,predicted_normalized_value,page_number,evidence_text,presence_correct,value_correct,field_correct,confidence) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, uuid.NewString(), runID, t.DocumentID, t.DocumentType, t.FieldName, t.Tier, t.ActualState, p.PredictedState, nullString(t.ActualRaw), nullString(t.ActualNormalized), nullString(p.RawValue), nullString(p.NormalizedValue), p.PageNumber, nullString(p.EvidenceText), presenceCorrect, valueCorrect, fieldCorrect, p.Confidence); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Server) getExtractionExperimentResults(c *gin.Context) {
	s.getExtractionExperimentResultsForSplit(c, c.Param("id"), "VALIDATION")
}

func (s *Server) getExtractionExperimentResultsForSplit(c *gin.Context, experimentID, wantedSplit string) {
	var runID, split string
	var metricsJSON, modelJSON []byte
	if err := s.db.QueryRowContext(c, `SELECT id,evaluation_split,metrics_json,COALESCE(model_json,JSON_OBJECT()) FROM extraction_experiment_runs WHERE experiment_id=? AND evaluation_split=?`, experimentID, wantedSplit).Scan(&runID, &split, &metricsJSON, &modelJSON); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "extraction results not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to read extraction results"})
		return
	}
	var metrics, model any
	_ = json.Unmarshal(metricsJSON, &metrics)
	_ = json.Unmarshal(modelJSON, &model)
	rows, err := s.db.QueryContext(c, `SELECT document_id,document_type,field_name,tier,actual_state,predicted_state,COALESCE(actual_normalized_value,''),COALESCE(predicted_normalized_value,''),presence_correct,value_correct,field_correct,COALESCE(confidence,0) FROM extraction_experiment_predictions WHERE run_id=? ORDER BY document_type,document_id,field_name`, runID)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to read extraction predictions"})
		return
	}
	defer rows.Close()
	preds := []gin.H{}
	for rows.Next() {
		var doc, dt, fn, tier, as, ps, av, pv string
		var pc, vc, fc bool
		var conf float64
		if err := rows.Scan(&doc, &dt, &fn, &tier, &as, &ps, &av, &pv, &pc, &vc, &fc, &conf); err != nil {
			c.JSON(500, gin.H{"error": "failed to read extraction prediction"})
			return
		}
		preds = append(preds, gin.H{"document_id": doc, "document_type": dt, "field_name": fn, "tier": tier, "actual_state": as, "predicted_state": ps, "actual_value": av, "predicted_value": pv, "presence_correct": pc, "value_correct": vc, "field_correct": fc, "confidence": conf})
	}
	c.JSON(200, gin.H{"experiment_id": experimentID, "evaluation_split": split, "metrics": metrics, "model": model, "predictions": preds})
}

func (s *Server) registerExp004Preset(c *gin.Context) {
	datasetID := c.Param("id")
	var benchmarkID string
	if err := s.db.QueryRowContext(c, `SELECT id FROM extraction_benchmarks WHERE dataset_id=? AND name='health-admin-extraction' AND version='v1' AND status='FROZEN'`, datasetID).Scan(&benchmarkID); err != nil {
		c.JSON(409, gin.H{"error": "freeze health-admin-extraction-v1 before registering EXP-004"})
		return
	}
	var existing string
	if err := s.db.QueryRowContext(c, `SELECT id FROM experiments WHERE name='EXP-004 Text-only Structured Extraction' AND dataset_id=? LIMIT 1`, datasetID).Scan(&existing); err == nil {
		c.JSON(200, gin.H{"id": existing, "already_exists": true})
		return
	}
	cfg, _ := json.Marshal(map[string]any{"benchmark_id": benchmarkID, "field_tier": "CORE", "input": "parsed_text_only", "uses_layout": false, "uses_images": false, "uses_llm": false, "evaluation_split": "VALIDATION", "test_locked": true})
	id := uuid.NewString()
	_, err := s.db.ExecContext(c, `INSERT INTO experiments (id,name,description,pipeline_name,pipeline_version,model_name,model_version,prompt_version,schema_version,dataset_id,configuration_json) VALUES (?,?,?,?,?,?,?,?,?,?,?)`, id, "EXP-004 Text-only Structured Extraction", "Deterministic text-only CORE-field extraction baseline on frozen health-admin-extraction-v1.", "text_rule_extraction", "v1", "Label-Proximity + Type Normalization", "v1", nil, "health-admin-extraction-v1", datasetID, string(cfg))
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to register EXP-004", "detail": err.Error()})
		return
	}
	c.JSON(201, gin.H{"id": id, "name": "EXP-004 Text-only Structured Extraction", "benchmark_id": benchmarkID, "status": "CREATED"})
}

var _ = fmt.Sprintf
