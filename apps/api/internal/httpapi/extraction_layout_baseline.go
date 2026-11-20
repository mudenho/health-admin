package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"

	"health-admin/apps/api/internal/intelligence"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (s *Server) runLayoutExtractionBaselineExperiment(c *gin.Context) {
	experimentID := c.Param("id")
	var pipeline, status, datasetID string
	var cfgBytes []byte
	if err := s.db.QueryRowContext(c, `SELECT pipeline_name,status,dataset_id,COALESCE(configuration_json,JSON_OBJECT()) FROM experiments WHERE id=?`, experimentID).Scan(&pipeline, &status, &datasetID, &cfgBytes); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "experiment not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to read experiment", "detail": err.Error()})
		return
	}
	if pipeline != "layout_rule_extraction" {
		c.JSON(409, gin.H{"error": "experiment pipeline must be layout_rule_extraction"})
		return
	}
	if status == "RUNNING" || status == "QUEUED" {
		c.JSON(409, gin.H{"error": "experiment is already running"})
		return
	}
	if status == "COMPLETED" {
		c.JSON(409, gin.H{"error": "EXP-005 validation is already complete; create a new experiment version rather than overwriting it"})
		return
	}

	var benchmarkID string
	if err := s.db.QueryRowContext(c, `SELECT id FROM extraction_benchmarks WHERE dataset_id=? AND name='health-admin-extraction' AND version='v1' AND status='FROZEN'`, datasetID).Scan(&benchmarkID); err == sql.ErrNoRows {
		c.JSON(409, gin.H{"error": "health-admin-extraction-v1 must be frozen before EXP-005 can run"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to read frozen extraction benchmark", "detail": err.Error()})
		return
	}

	evaluationSplit := "VALIDATION"
	var existing int
	_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM extraction_experiment_runs WHERE experiment_id=? AND evaluation_split=?`, experimentID, evaluationSplit).Scan(&existing)
	if existing > 0 {
		c.JSON(409, gin.H{"error": "EXP-005 validation results already exist and are immutable"})
		return
	}

	cfg := map[string]any{}
	_ = json.Unmarshal(cfgBytes, &cfg)
	samples, truthRows, err := s.loadFrozenLayoutExtractionValidation(c, benchmarkID, evaluationSplit)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load frozen layout extraction validation set", "detail": err.Error()})
		return
	}
	if len(samples) == 0 || len(truthRows) == 0 {
		c.JSON(409, gin.H{"error": "frozen benchmark contains no scorable CORE validation rows with layout elements"})
		return
	}
	if _, err := s.db.ExecContext(c, `UPDATE experiments SET status='RUNNING',started_at=COALESCE(started_at,NOW(6)),completed_at=NULL WHERE id=?`, experimentID); err != nil {
		c.JSON(500, gin.H{"error": "failed to start experiment", "detail": err.Error()})
		return
	}

	result, err := s.intel.RunLayoutExtractionBaseline(c, intelligence.LayoutExtractionRequest{EvalSamples: samples, Configuration: cfg})
	if err != nil {
		_, _ = s.db.ExecContext(c, `UPDATE experiments SET status='FAILED',completed_at=NOW(6) WHERE id=?`, experimentID)
		c.JSON(502, gin.H{"error": "layout extraction baseline failed", "detail": err.Error()})
		return
	}
	metrics, scored, err := scoreFrozenExtraction(truthRows, result.Predictions)
	if err != nil {
		_, _ = s.db.ExecContext(c, `UPDATE experiments SET status='FAILED',completed_at=NOW(6) WHERE id=?`, experimentID)
		c.JSON(500, gin.H{"error": "failed to score layout extraction baseline", "detail": err.Error()})
		return
	}
	if err := s.persistTextExtractionExperiment(c, experimentID, benchmarkID, evaluationSplit, metrics, result.Pipeline, scored); err != nil {
		_, _ = s.db.ExecContext(c, `UPDATE experiments SET status='FAILED',completed_at=NOW(6) WHERE id=?`, experimentID)
		c.JSON(500, gin.H{"error": "failed to persist layout extraction baseline", "detail": err.Error()})
		return
	}
	_, _ = s.db.ExecContext(c, `UPDATE experiments SET status='COMPLETED',completed_at=NOW(6) WHERE id=?`, experimentID)
	c.JSON(200, gin.H{"experiment_id": experimentID, "evaluation_split": evaluationSplit, "metrics": metrics, "message": "EXP-005 validation complete; TEST remains untouched"})
}

func (s *Server) loadFrozenLayoutExtractionValidation(ctx context.Context, benchmarkID, split string) ([]intelligence.LayoutExtractionSample, []frozenExtractionTruth, error) {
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

	samples := make([]intelligence.LayoutExtractionSample, 0, len(docs))
	for _, d := range docs {
		rows, err := s.db.QueryContext(ctx, `SELECT page_number,text,x1_normalized,y1_normalized,x2_normalized,y2_normalized,block_number,line_number,word_number FROM document_elements WHERE document_id=? ORDER BY page_number,element_order`, d.id)
		if err != nil {
			return nil, nil, err
		}
		elements := []intelligence.LayoutExtractionElement{}
		for rows.Next() {
			var e intelligence.LayoutExtractionElement
			if err := rows.Scan(&e.PageNumber, &e.Text, &e.X1Normalized, &e.Y1Normalized, &e.X2Normalized, &e.Y2Normalized, &e.BlockNumber, &e.LineNumber, &e.WordNumber); err != nil {
				rows.Close()
				return nil, nil, err
			}
			elements = append(elements, e)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, nil, err
		}
		rows.Close()
		if len(elements) > 0 && len(fieldsByClass[d.dt]) > 0 {
			samples = append(samples, intelligence.LayoutExtractionSample{DocumentID: d.id, DocumentType: d.dt, Elements: elements, Fields: fieldsByClass[d.dt]})
		}
	}

	gtRows, err := s.db.QueryContext(ctx, `SELECT document_id,document_type,field_name,tier,semantic_state,COALESCE(raw_value,''),COALESCE(normalized_value,'') FROM extraction_benchmark_ground_truth WHERE benchmark_id=? AND split=? AND tier='CORE' AND document_type IN ('CLAIM_DENIAL','EOB','MEDICAL_BILL') AND semantic_state<>'TEMPLATE_PLACEHOLDER' ORDER BY document_id,field_name`, benchmarkID, split)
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

func (s *Server) registerExp005Preset(c *gin.Context) {
	datasetID := c.Param("id")
	var benchmarkID string
	if err := s.db.QueryRowContext(c, `SELECT id FROM extraction_benchmarks WHERE dataset_id=? AND name='health-admin-extraction' AND version='v1' AND status='FROZEN'`, datasetID).Scan(&benchmarkID); err != nil {
		c.JSON(409, gin.H{"error": "freeze health-admin-extraction-v1 before registering EXP-005"})
		return
	}
	var existing string
	if err := s.db.QueryRowContext(c, `SELECT id FROM experiments WHERE name='EXP-005 Layout-Aware Structured Extraction' AND dataset_id=? LIMIT 1`, datasetID).Scan(&existing); err == nil {
		c.JSON(200, gin.H{"id": existing, "already_exists": true})
		return
	}
	cfg, _ := json.Marshal(map[string]any{"benchmark_id": benchmarkID, "field_tier": "CORE", "input": "document_elements_word_boxes", "uses_layout": true, "uses_images": false, "uses_llm": false, "evaluation_split": "VALIDATION", "test_locked": true})
	id := uuid.NewString()
	_, err := s.db.ExecContext(c, `INSERT INTO experiments (id,name,description,pipeline_name,pipeline_version,model_name,model_version,prompt_version,schema_version,dataset_id,configuration_json) VALUES (?,?,?,?,?,?,?,?,?,?,?)`, id, "EXP-005 Layout-Aware Structured Extraction", "Deterministic spatial CORE-field extraction baseline on frozen health-admin-extraction-v1.", "layout_rule_extraction", "v1", "Spatial Label-Value Association + Type Normalization", "v1", nil, "health-admin-extraction-v1", datasetID, string(cfg))
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to register EXP-005", "detail": err.Error()})
		return
	}
	c.JSON(201, gin.H{"id": id, "name": "EXP-005 Layout-Aware Structured Extraction", "benchmark_id": benchmarkID, "status": "CREATED"})
}
