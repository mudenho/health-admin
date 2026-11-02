package httpapi

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"health-admin/apps/api/internal/intelligence"
)

type runTextBaselineInput struct {
	EvaluationSplit string `json:"evaluation_split"`
}

type classificationSample struct {
	DocumentID string
	Filename   string
	Text       string
	Label      string
}

type layoutClassificationSample struct {
	classificationSample
	Elements []intelligence.LayoutElement
}

func (s *Server) runTextBaselineExperiment(c *gin.Context) {
	experimentID := c.Param("id")
	var in runTextBaselineInput
	if err := c.ShouldBindJSON(&in); err != nil && err != io.EOF {
		c.JSON(400, gin.H{"error": "invalid request body"})
		return
	}
	if in.EvaluationSplit == "" {
		in.EvaluationSplit = "VALIDATION"
	}
	if in.EvaluationSplit != "VALIDATION" && in.EvaluationSplit != "TEST" {
		c.JSON(400, gin.H{"error": "evaluation_split must be VALIDATION or TEST"})
		return
	}

	var datasetID, status string
	var cfgBytes []byte
	err := s.db.QueryRowContext(c, `SELECT dataset_id,status,COALESCE(configuration_json,JSON_OBJECT()) FROM experiments WHERE id=?`, experimentID).Scan(&datasetID, &status, &cfgBytes)
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "experiment not found"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	if status == "RUNNING" {
		c.JSON(409, gin.H{"error": "experiment is already running"})
		return
	}

	var cfg map[string]any
	if len(cfgBytes) > 0 {
		_ = json.Unmarshal(cfgBytes, &cfg)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}

	train, err := s.loadClassificationSamples(c, datasetID, "DEVELOPMENT")
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load development samples"})
		return
	}
	eval, err := s.loadClassificationSamples(c, datasetID, in.EvaluationSplit)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load evaluation samples"})
		return
	}
	if len(train) == 0 {
		c.JSON(422, gin.H{"error": "no REVIEWED or APPROVED ground-truth documents in DEVELOPMENT split"})
		return
	}
	if len(eval) == 0 {
		c.JSON(422, gin.H{"error": "no REVIEWED or APPROVED ground-truth documents in " + in.EvaluationSplit + " split"})
		return
	}
	classSet := map[string]bool{}
	for _, sample := range train {
		classSet[sample.Label] = true
	}
	if len(classSet) < 2 {
		c.JSON(422, gin.H{"error": "DEVELOPMENT split must contain at least two document classes"})
		return
	}

	_, _ = s.db.ExecContext(c, `UPDATE experiments SET status='RUNNING',started_at=NOW(6),completed_at=NULL WHERE id=?`, experimentID)

	request := intelligence.TextBaselineRequest{Configuration: cfg}
	for _, sample := range train {
		request.TrainSamples = append(request.TrainSamples, intelligence.BaselineSample{DocumentID: sample.DocumentID, Text: sample.Text, Label: sample.Label})
	}
	for _, sample := range eval {
		request.EvalSamples = append(request.EvalSamples, intelligence.BaselineSample{DocumentID: sample.DocumentID, Text: sample.Text, Label: sample.Label})
	}

	result, err := s.intel.RunTextBaseline(c, request)
	if err != nil {
		s.failExperiment(c, experimentID, err)
		c.JSON(502, gin.H{"error": err.Error()})
		return
	}

	if err := s.persistClassificationExperiment(c, experimentID, in.EvaluationSplit, result); err != nil {
		s.failExperiment(c, experimentID, err)
		c.JSON(500, gin.H{"error": "failed to persist experiment results"})
		return
	}

	c.JSON(200, gin.H{
		"experiment_id":      experimentID,
		"evaluation_split":   in.EvaluationSplit,
		"training_samples":   result.Training.SampleCount,
		"evaluation_samples": result.Evaluation.SampleCount,
		"accuracy":           result.Evaluation.Accuracy,
		"macro_f1":           result.Evaluation.MacroF1,
		"status":             "COMPLETED",
	})
}

func (s *Server) loadClassificationSamples(ctx context.Context, datasetID, split string) ([]classificationSample, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT d.id,d.original_filename,gt.document_type
		FROM dataset_documents dd
		JOIN documents d ON d.id=dd.document_id
		JOIN document_ground_truth gt ON gt.document_id=d.id
		JOIN document_research_metadata rm ON rm.document_id=d.id
		WHERE dd.dataset_id=? AND dd.split=?
		  AND gt.review_status IN ('REVIEWED','APPROVED')
		  AND rm.inclusion_status='INCLUDED'
		  AND d.processing_status='PARSED'
		ORDER BY d.id`, datasetID, split)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var samples []classificationSample
	for rows.Next() {
		var sample classificationSample
		if err := rows.Scan(&sample.DocumentID, &sample.Filename, &sample.Label); err != nil {
			return nil, err
		}
		pageRows, err := s.db.QueryContext(ctx, `SELECT text FROM document_pages WHERE document_id=? ORDER BY page_number`, sample.DocumentID)
		if err != nil {
			return nil, err
		}
		var text strings.Builder
		for pageRows.Next() {
			var pageText string
			if err := pageRows.Scan(&pageText); err != nil {
				pageRows.Close()
				return nil, err
			}
			if text.Len() > 0 {
				text.WriteString("\n\n")
			}
			text.WriteString(pageText)
		}
		if err := pageRows.Err(); err != nil {
			pageRows.Close()
			return nil, err
		}
		pageRows.Close()
		sample.Text = strings.TrimSpace(text.String())
		if sample.Text == "" {
			continue
		}
		samples = append(samples, sample)
	}
	return samples, rows.Err()
}

func (s *Server) persistClassificationExperiment(ctx context.Context, experimentID, evaluationSplit string, result *intelligence.TextBaselineResponse) error {
	labelOrder, _ := json.Marshal(result.Evaluation.LabelOrder)
	matrix, _ := json.Marshal(result.Evaluation.ConfusionMatrix)
	perClass, _ := json.Marshal(result.Evaluation.PerClass)
	trainCounts, _ := json.Marshal(result.Training.ClassCounts)
	evalCounts, _ := json.Marshal(result.Evaluation.ClassCounts)
	modelJSON, _ := json.Marshal(result.Model)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err = tx.ExecContext(ctx, `DELETE FROM classification_results WHERE experiment_id=?`, experimentID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM experiment_metrics WHERE experiment_id=?`, experimentID); err != nil {
		return err
	}

	for _, pred := range result.Predictions {
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO classification_results
			(id,experiment_id,document_id,split,actual_class,predicted_class,confidence,correct)
			VALUES (?,?,?,?,?,?,?,?)`,
			uuid.NewString(), experimentID, pred.DocumentID, evaluationSplit, pred.ActualClass, pred.PredictedClass, pred.Confidence, pred.Correct); err != nil {
			return err
		}
	}

	if _, err = tx.ExecContext(ctx, `
		INSERT INTO experiment_metrics
		(id,experiment_id,evaluation_split,training_sample_count,evaluation_sample_count,accuracy,macro_precision,macro_recall,macro_f1,label_order_json,confusion_matrix_json,per_class_json,training_class_counts_json,evaluation_class_counts_json,model_json)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		uuid.NewString(), experimentID, evaluationSplit, result.Training.SampleCount, result.Evaluation.SampleCount,
		result.Evaluation.Accuracy, result.Evaluation.MacroPrecision, result.Evaluation.MacroRecall, result.Evaluation.MacroF1,
		string(labelOrder), string(matrix), string(perClass), string(trainCounts), string(evalCounts), string(modelJSON)); err != nil {
		return err
	}

	if _, err = tx.ExecContext(ctx, `UPDATE experiments SET status='COMPLETED',completed_at=NOW(6) WHERE id=?`, experimentID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Server) failExperiment(ctx context.Context, experimentID string, cause error) {
	_, _ = s.db.ExecContext(ctx, `UPDATE experiments SET status='FAILED',completed_at=NOW(6) WHERE id=?`, experimentID)
	_ = cause
}

func (s *Server) getClassificationExperimentResults(c *gin.Context) {
	experimentID := c.Param("id")
	var split string
	var trainCount, evalCount int
	var accuracy, precision, recall, f1 float64
	var labelJSON, matrixJSON, perClassJSON, trainCountsJSON, evalCountsJSON, modelJSON []byte
	err := s.db.QueryRowContext(c, `
		SELECT evaluation_split,training_sample_count,evaluation_sample_count,accuracy,macro_precision,macro_recall,macro_f1,
		       label_order_json,confusion_matrix_json,per_class_json,training_class_counts_json,evaluation_class_counts_json,COALESCE(model_json,JSON_OBJECT())
		FROM experiment_metrics WHERE experiment_id=?`, experimentID).Scan(
		&split, &trainCount, &evalCount, &accuracy, &precision, &recall, &f1,
		&labelJSON, &matrixJSON, &perClassJSON, &trainCountsJSON, &evalCountsJSON, &modelJSON,
	)
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "experiment has no completed classification results"})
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
		SELECT cr.document_id,d.original_filename,cr.split,cr.actual_class,cr.predicted_class,cr.confidence,cr.correct
		FROM classification_results cr
		JOIN documents d ON d.id=cr.document_id
		WHERE cr.experiment_id=?
		ORDER BY d.original_filename`, experimentID)
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	defer rows.Close()
	predictions := []gin.H{}
	for rows.Next() {
		var docID, filename, rowSplit, actual, predicted string
		var confidence float64
		var correct bool
		if err := rows.Scan(&docID, &filename, &rowSplit, &actual, &predicted, &confidence, &correct); err != nil {
			c.JSON(500, gin.H{"error": "database read failed"})
			return
		}
		predictions = append(predictions, gin.H{
			"document_id": docID, "filename": filename, "split": rowSplit, "actual_class": actual,
			"predicted_class": predicted, "confidence": confidence, "correct": correct,
		})
	}

	c.JSON(200, gin.H{
		"experiment_id":           experimentID,
		"evaluation_split":        split,
		"training_sample_count":   trainCount,
		"evaluation_sample_count": evalCount,
		"metrics": gin.H{
			"accuracy": accuracy, "macro_precision": precision, "macro_recall": recall, "macro_f1": f1,
		},
		"label_order":             decode(labelJSON),
		"confusion_matrix":        decode(matrixJSON),
		"per_class":               decode(perClassJSON),
		"training_class_counts":   decode(trainCountsJSON),
		"evaluation_class_counts": decode(evalCountsJSON),
		"model":                   decode(modelJSON),
		"predictions":             predictions,
	})
}

func (s *Server) validateDatasetForClassification(c *gin.Context) {
	datasetID := c.Param("id")
	var exists int
	if err := s.db.QueryRowContext(c, `SELECT COUNT(*) FROM datasets WHERE id=?`, datasetID).Scan(&exists); err != nil || exists == 0 {
		c.JSON(404, gin.H{"error": "dataset not found"})
		return
	}

	type splitSummary struct {
		Total       int            `json:"total"`
		Ready       int            `json:"ready"`
		ByClass     map[string]int `json:"by_class"`
		Draft       int            `json:"draft_ground_truth"`
		Unparsed    int            `json:"unparsed"`
		NoGround    int            `json:"missing_ground_truth"`
		MissingMeta int            `json:"missing_research_metadata"`
		NotIncluded int            `json:"not_included"`
	}

	out := map[string]splitSummary{}
	for _, split := range []string{"DEVELOPMENT", "VALIDATION", "TEST"} {
		summary := splitSummary{ByClass: map[string]int{}}
		rows, err := s.db.QueryContext(c, `
			SELECT d.processing_status,COALESCE(gt.document_type,''),COALESCE(gt.review_status,''),
			       COALESCE(rm.inclusion_status,'')
			FROM dataset_documents dd
			JOIN documents d ON d.id=dd.document_id
			LEFT JOIN document_ground_truth gt ON gt.document_id=d.id
			LEFT JOIN document_research_metadata rm ON rm.document_id=d.id
			WHERE dd.dataset_id=? AND dd.split=?`, datasetID, split)
		if err != nil {
			c.JSON(500, gin.H{"error": "database query failed"})
			return
		}
		for rows.Next() {
			var processing, docType, review, inclusion string
			if err := rows.Scan(&processing, &docType, &review, &inclusion); err != nil {
				rows.Close()
				c.JSON(500, gin.H{"error": "database read failed"})
				return
			}
			summary.Total++
			if processing != "PARSED" {
				summary.Unparsed++
			}
			if docType == "" {
				summary.NoGround++
			}
			if review == "DRAFT" {
				summary.Draft++
			}
			if inclusion == "" {
				summary.MissingMeta++
			}
			if inclusion != "" && inclusion != "INCLUDED" {
				summary.NotIncluded++
			}
			if processing == "PARSED" && docType != "" && (review == "REVIEWED" || review == "APPROVED") && inclusion == "INCLUDED" {
				summary.Ready++
				summary.ByClass[docType]++
			}
		}
		rows.Close()
		out[split] = summary
	}

	// Detect template-family leakage across splits. Documents from one template family
	// should stay in one split so the classifier is evaluated on unseen templates.
	leakage := []gin.H{}
	rows, err := s.db.QueryContext(c, `
		SELECT rm.template_family,COUNT(DISTINCT dd.split) AS split_count,GROUP_CONCAT(DISTINCT dd.split ORDER BY dd.split SEPARATOR ', ')
		FROM dataset_documents dd
		JOIN document_research_metadata rm ON rm.document_id=dd.document_id
		WHERE dd.dataset_id=? AND rm.template_family IS NOT NULL AND TRIM(rm.template_family)<>''
		GROUP BY rm.template_family
		HAVING COUNT(DISTINCT dd.split)>1
		ORDER BY rm.template_family`, datasetID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var family, splits string
			var count int
			if rows.Scan(&family, &count, &splits) == nil {
				leakage = append(leakage, gin.H{"template_family": family, "split_count": count, "splits": splits})
			}
		}
	}

	developmentClasses := 0
	for _, n := range out["DEVELOPMENT"].ByClass {
		if n > 0 {
			developmentClasses++
		}
	}
	ready := out["DEVELOPMENT"].Ready > 0 && developmentClasses >= 2 && out["VALIDATION"].Ready > 0 && len(leakage) == 0
	c.JSON(200, gin.H{
		"dataset_id":                    datasetID,
		"ready_for_validation_baseline": ready,
		"template_leakage":              leakage,
		"required": []string{
			"Documents must be marked INCLUDED in research metadata",
			"Ground truth must be REVIEWED or APPROVED",
			"DEVELOPMENT must contain at least two classes",
			"VALIDATION must contain at least one ready document",
			"A template family must not appear in multiple splits",
			"Only PARSED documents are used",
		},
		"splits": out,
	})
}

func (s *Server) runLayoutBaselineExperiment(c *gin.Context) {
	experimentID := c.Param("id")
	var in runTextBaselineInput
	if err := c.ShouldBindJSON(&in); err != nil && err != io.EOF {
		c.JSON(400, gin.H{"error": "invalid request body"})
		return
	}
	if in.EvaluationSplit == "" {
		in.EvaluationSplit = "VALIDATION"
	}
	if in.EvaluationSplit != "VALIDATION" && in.EvaluationSplit != "TEST" {
		c.JSON(400, gin.H{"error": "evaluation_split must be VALIDATION or TEST"})
		return
	}

	var datasetID, status, pipelineName string
	var cfgBytes []byte
	err := s.db.QueryRowContext(c, `SELECT dataset_id,status,pipeline_name,COALESCE(configuration_json,JSON_OBJECT()) FROM experiments WHERE id=?`, experimentID).Scan(&datasetID, &status, &pipelineName, &cfgBytes)
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "experiment not found"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	if status == "RUNNING" {
		c.JSON(409, gin.H{"error": "experiment is already running"})
		return
	}
	if pipelineName != "layout_tfidf_logreg" {
		c.JSON(422, gin.H{"error": "experiment pipeline must be layout_tfidf_logreg"})
		return
	}

	var cfg map[string]any
	if len(cfgBytes) > 0 {
		_ = json.Unmarshal(cfgBytes, &cfg)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}

	train, err := s.loadLayoutClassificationSamples(c, datasetID, "DEVELOPMENT")
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load development layout samples"})
		return
	}
	eval, err := s.loadLayoutClassificationSamples(c, datasetID, in.EvaluationSplit)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load evaluation layout samples"})
		return
	}
	if len(train) == 0 || len(eval) == 0 {
		c.JSON(422, gin.H{"error": "layout experiment requires ready documents with stored layout elements in both splits"})
		return
	}
	classSet := map[string]bool{}
	for _, sample := range train {
		classSet[sample.Label] = true
	}
	if len(classSet) < 2 {
		c.JSON(422, gin.H{"error": "DEVELOPMENT split must contain at least two document classes"})
		return
	}

	_, _ = s.db.ExecContext(c, `UPDATE experiments SET status='RUNNING',started_at=NOW(6),completed_at=NULL WHERE id=?`, experimentID)
	request := intelligence.LayoutBaselineRequest{Configuration: cfg}
	for _, sample := range train {
		request.TrainSamples = append(request.TrainSamples, intelligence.LayoutBaselineSample{
			DocumentID: sample.DocumentID, Text: sample.Text, Label: sample.Label, Elements: sample.Elements,
		})
	}
	for _, sample := range eval {
		request.EvalSamples = append(request.EvalSamples, intelligence.LayoutBaselineSample{
			DocumentID: sample.DocumentID, Text: sample.Text, Label: sample.Label, Elements: sample.Elements,
		})
	}

	result, err := s.intel.RunLayoutBaseline(c, request)
	if err != nil {
		s.failExperiment(c, experimentID, err)
		c.JSON(502, gin.H{"error": err.Error()})
		return
	}
	if err := s.persistClassificationExperiment(c, experimentID, in.EvaluationSplit, result); err != nil {
		s.failExperiment(c, experimentID, err)
		c.JSON(500, gin.H{"error": "failed to persist experiment results"})
		return
	}
	c.JSON(200, gin.H{
		"experiment_id": experimentID, "evaluation_split": in.EvaluationSplit,
		"training_samples": result.Training.SampleCount, "evaluation_samples": result.Evaluation.SampleCount,
		"accuracy": result.Evaluation.Accuracy, "macro_f1": result.Evaluation.MacroF1, "status": "COMPLETED",
	})
}

func (s *Server) loadLayoutClassificationSamples(ctx context.Context, datasetID, split string) ([]layoutClassificationSample, error) {
	base, err := s.loadClassificationSamples(ctx, datasetID, split)
	if err != nil {
		return nil, err
	}
	out := make([]layoutClassificationSample, 0, len(base))
	for _, sample := range base {
		rows, err := s.db.QueryContext(ctx, `
			SELECT page_number,text,x1_normalized,y1_normalized,x2_normalized,y2_normalized
			FROM document_elements
			WHERE document_id=?
			ORDER BY page_number,element_order`, sample.DocumentID)
		if err != nil {
			return nil, err
		}
		var elements []intelligence.LayoutElement
		for rows.Next() {
			var e intelligence.LayoutElement
			if err := rows.Scan(&e.PageNumber, &e.Text, &e.X1Normalized, &e.Y1Normalized, &e.X2Normalized, &e.Y2Normalized); err != nil {
				rows.Close()
				return nil, err
			}
			elements = append(elements, e)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		if len(elements) == 0 {
			continue
		}
		out = append(out, layoutClassificationSample{classificationSample: sample, Elements: elements})
	}
	return out, nil
}

var _ = fmt.Sprintf

type multimodalClassificationSample struct {
	DocumentID string
	Filename   string
	StorageKey string
	Label      string
}

func (s *Server) runMultimodalExperiment(c *gin.Context) {
	experimentID := c.Param("id")
	var in runTextBaselineInput
	if err := c.ShouldBindJSON(&in); err != nil && err != io.EOF {
		c.JSON(400, gin.H{"error": "invalid request body"})
		return
	}
	if in.EvaluationSplit == "" {
		in.EvaluationSplit = "VALIDATION"
	}
	if in.EvaluationSplit != "VALIDATION" && in.EvaluationSplit != "TEST" {
		c.JSON(400, gin.H{"error": "evaluation_split must be VALIDATION or TEST"})
		return
	}

	var datasetID, status, pipelineName string
	var cfgBytes []byte
	err := s.db.QueryRowContext(c, `SELECT dataset_id,status,pipeline_name,COALESCE(configuration_json,JSON_OBJECT()) FROM experiments WHERE id=?`, experimentID).Scan(&datasetID, &status, &pipelineName, &cfgBytes)
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "experiment not found"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	if status == "RUNNING" {
		c.JSON(409, gin.H{"error": "experiment is already running"})
		return
	}
	if pipelineName != "multimodal_zero_shot" {
		c.JSON(422, gin.H{"error": "experiment pipeline must be multimodal_zero_shot"})
		return
	}

	var cfg map[string]any
	if len(cfgBytes) > 0 {
		_ = json.Unmarshal(cfgBytes, &cfg)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}

	eval, err := s.loadMultimodalClassificationSamples(c, datasetID, in.EvaluationSplit)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load evaluation samples"})
		return
	}
	if len(eval) == 0 {
		c.JSON(422, gin.H{"error": "no ready documents in " + in.EvaluationSplit + " split"})
		return
	}

	request := intelligence.MultimodalClassificationRequest{Configuration: cfg}
	for _, sample := range eval {
		r, err := s.store.Get(c, sample.StorageKey)
		if err != nil {
			c.JSON(500, gin.H{"error": "failed to load document from object storage"})
			return
		}
		data, readErr := io.ReadAll(io.LimitReader(r, s.cfg.MaxUploadBytes+1))
		_ = r.Close()
		if readErr != nil {
			c.JSON(500, gin.H{"error": "failed to read document from object storage"})
			return
		}
		if int64(len(data)) > s.cfg.MaxUploadBytes {
			c.JSON(422, gin.H{"error": "document exceeds configured upload limit"})
			return
		}
		request.EvalSamples = append(request.EvalSamples, intelligence.MultimodalSample{
			DocumentID: sample.DocumentID, Filename: sample.Filename, PDFBase64: base64.StdEncoding.EncodeToString(data), Label: sample.Label,
		})
	}

	_, _ = s.db.ExecContext(c, `UPDATE experiments SET status='RUNNING',started_at=NOW(6),completed_at=NULL WHERE id=?`, experimentID)
	result, err := s.intel.RunMultimodalZeroShot(c, request)
	if err != nil {
		s.failExperiment(c, experimentID, err)
		c.JSON(502, gin.H{"error": err.Error()})
		return
	}
	if err := s.persistClassificationExperiment(c, experimentID, in.EvaluationSplit, result); err != nil {
		s.failExperiment(c, experimentID, err)
		c.JSON(500, gin.H{"error": "failed to persist experiment results"})
		return
	}
	c.JSON(200, gin.H{
		"experiment_id": experimentID, "evaluation_split": in.EvaluationSplit,
		"training_samples": 0, "evaluation_samples": result.Evaluation.SampleCount,
		"accuracy": result.Evaluation.Accuracy, "macro_f1": result.Evaluation.MacroF1, "status": "COMPLETED",
	})
}

func (s *Server) loadMultimodalClassificationSamples(ctx context.Context, datasetID, split string) ([]multimodalClassificationSample, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT d.id,d.original_filename,d.storage_key,gt.document_type
		FROM dataset_documents dd
		JOIN documents d ON d.id=dd.document_id
		JOIN document_ground_truth gt ON gt.document_id=d.id
		JOIN document_research_metadata rm ON rm.document_id=d.id
		WHERE dd.dataset_id=? AND dd.split=?
		  AND gt.review_status IN ('REVIEWED','APPROVED')
		  AND rm.inclusion_status='INCLUDED'
		  AND d.processing_status='PARSED'
		ORDER BY d.id`, datasetID, split)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var samples []multimodalClassificationSample
	for rows.Next() {
		var sample multimodalClassificationSample
		if err := rows.Scan(&sample.DocumentID, &sample.Filename, &sample.StorageKey, &sample.Label); err != nil {
			return nil, err
		}
		samples = append(samples, sample)
	}
	return samples, rows.Err()
}
