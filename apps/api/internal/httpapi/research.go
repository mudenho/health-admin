package httpapi

import (
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type groundTruthFieldInput struct {
	FieldName       string `json:"field_name" binding:"required"`
	RawValue        string `json:"raw_value"`
	NormalizedValue string `json:"normalized_value"`
	PageNumber      *int   `json:"page_number,omitempty"`
}

type groundTruthInput struct {
	DocumentType      string                  `json:"document_type" binding:"required"`
	AnnotationVersion string                  `json:"annotation_version"`
	AnnotatedBy       string                  `json:"annotated_by"`
	ReviewStatus      string                  `json:"review_status"`
	Fields            []groundTruthFieldInput `json:"fields"`
}

func validDocumentType(v string) bool {
	switch v {
	case "EOB", "MEDICAL_BILL", "CLAIM_DENIAL", "OTHER":
		return true
	}
	return false
}
func validReviewStatus(v string) bool {
	switch v {
	case "DRAFT", "REVIEWED", "APPROVED":
		return true
	}
	return false
}
func validSplit(v string) bool {
	switch v {
	case "DEVELOPMENT", "VALIDATION", "TEST":
		return true
	}
	return false
}

func (s *Server) getGroundTruth(c *gin.Context) {
	docID := c.Param("id")
	var gtID, docType, annVer, annotatedBy, review string
	err := s.db.QueryRowContext(c, `SELECT id,document_type,annotation_version,COALESCE(annotated_by,''),review_status FROM document_ground_truth WHERE document_id=?`, docID).Scan(&gtID, &docType, &annVer, &annotatedBy, &review)
	if err == sql.ErrNoRows {
		c.JSON(200, gin.H{"exists": false, "document_id": docID, "fields": []any{}})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	rows, err := s.db.QueryContext(c, `SELECT field_name,COALESCE(raw_value,''),COALESCE(normalized_value,''),page_number FROM ground_truth_fields WHERE ground_truth_id=? ORDER BY field_name`, gtID)
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	defer rows.Close()
	fields := []gin.H{}
	for rows.Next() {
		var name, raw, norm string
		var page *int
		if err := rows.Scan(&name, &raw, &norm, &page); err != nil {
			c.JSON(500, gin.H{"error": "database read failed"})
			return
		}
		fields = append(fields, gin.H{"field_name": name, "raw_value": raw, "normalized_value": norm, "page_number": page})
	}
	c.JSON(200, gin.H{"exists": true, "id": gtID, "document_id": docID, "document_type": docType, "annotation_version": annVer, "annotated_by": annotatedBy, "review_status": review, "fields": fields})
}

func (s *Server) upsertGroundTruth(c *gin.Context) {
	docID := c.Param("id")
	if _, err := s.fetchDocument(c, docID); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "document not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	var in groundTruthInput
	if err := c.ShouldBindJSON(&in); err != nil || !validDocumentType(strings.TrimSpace(in.DocumentType)) {
		c.JSON(400, gin.H{"error": "document_type must be EOB, MEDICAL_BILL, CLAIM_DENIAL, or OTHER"})
		return
	}
	if in.AnnotationVersion == "" {
		in.AnnotationVersion = "v1"
	}
	if in.ReviewStatus == "" {
		in.ReviewStatus = "DRAFT"
	}
	if !validReviewStatus(in.ReviewStatus) {
		c.JSON(400, gin.H{"error": "review_status must be DRAFT, REVIEWED, or APPROVED"})
		return
	}
	tx, err := s.db.BeginTx(c, nil)
	if err != nil {
		c.JSON(500, gin.H{"error": "transaction failed"})
		return
	}
	defer tx.Rollback()
	var gtID string
	err = tx.QueryRowContext(c, `SELECT id FROM document_ground_truth WHERE document_id=?`, docID).Scan(&gtID)
	if err == sql.ErrNoRows {
		gtID = uuid.NewString()
		_, err = tx.ExecContext(c, `INSERT INTO document_ground_truth (id,document_id,document_type,annotation_version,annotated_by,review_status) VALUES (?,?,?,?,?,?)`, gtID, docID, in.DocumentType, in.AnnotationVersion, nullString(in.AnnotatedBy), in.ReviewStatus)
	} else if err == nil {
		_, err = tx.ExecContext(c, `UPDATE document_ground_truth SET document_type=?,annotation_version=?,annotated_by=?,review_status=? WHERE id=?`, in.DocumentType, in.AnnotationVersion, nullString(in.AnnotatedBy), in.ReviewStatus, gtID)
		if err == nil {
			_, err = tx.ExecContext(c, `DELETE FROM ground_truth_fields WHERE ground_truth_id=?`, gtID)
		}
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "ground truth persistence failed"})
		return
	}
	if len(in.Fields) > 100 {
		c.JSON(400, gin.H{"error": "maximum 100 ground-truth fields"})
		return
	}
	for _, f := range in.Fields {
		if strings.TrimSpace(f.FieldName) == "" {
			c.JSON(400, gin.H{"error": "field_name is required"})
			return
		}
		_, err = tx.ExecContext(c, `INSERT INTO ground_truth_fields (id,ground_truth_id,field_name,raw_value,normalized_value,page_number) VALUES (?,?,?,?,?,?)`, uuid.NewString(), gtID, strings.TrimSpace(f.FieldName), nullString(f.RawValue), nullString(f.NormalizedValue), f.PageNumber)
		if err != nil {
			c.JSON(500, gin.H{"error": "ground truth field persistence failed"})
			return
		}
	}
	if err = tx.Commit(); err != nil {
		c.JSON(500, gin.H{"error": "transaction commit failed"})
		return
	}
	s.getGroundTruth(c)
}

type datasetInput struct {
	Name        string `json:"name" binding:"required"`
	Version     string `json:"version" binding:"required"`
	Description string `json:"description"`
}

func (s *Server) createDataset(c *gin.Context) {
	var in datasetInput
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Version) == "" {
		c.JSON(400, gin.H{"error": "name and version are required"})
		return
	}
	id := uuid.NewString()
	_, err := s.db.ExecContext(c, `INSERT INTO datasets (id,name,version,description) VALUES (?,?,?,?)`, id, strings.TrimSpace(in.Name), strings.TrimSpace(in.Version), nullString(in.Description))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			c.JSON(409, gin.H{"error": "dataset name/version already exists"})
			return
		}
		c.JSON(500, gin.H{"error": "dataset creation failed"})
		return
	}
	c.JSON(201, gin.H{"id": id, "name": in.Name, "version": in.Version, "description": in.Description})
}

func (s *Server) listDatasets(c *gin.Context) {
	rows, err := s.db.QueryContext(c, `SELECT id,name,version,COALESCE(description,''),created_at FROM datasets ORDER BY created_at DESC`)
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id, name, ver, desc string
		var created any
		if err := rows.Scan(&id, &name, &ver, &desc, &created); err != nil {
			c.JSON(500, gin.H{"error": "database read failed"})
			return
		}
		var count int
		_ = s.db.QueryRowContext(c, `SELECT COUNT(*) FROM dataset_documents WHERE dataset_id=?`, id).Scan(&count)
		out = append(out, gin.H{"id": id, "name": name, "version": ver, "description": desc, "document_count": count, "created_at": created})
	}
	c.JSON(200, out)
}

func (s *Server) assignDocumentToDataset(c *gin.Context) {
	datasetID, docID := c.Param("id"), c.Param("document_id")
	var in struct {
		Split string `json:"split" binding:"required"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || !validSplit(in.Split) {
		c.JSON(400, gin.H{"error": "split must be DEVELOPMENT, VALIDATION, or TEST"})
		return
	}
	var exists int
	if err := s.db.QueryRowContext(c, `SELECT COUNT(*) FROM datasets WHERE id=?`, datasetID).Scan(&exists); err != nil || exists == 0 {
		c.JSON(404, gin.H{"error": "dataset not found"})
		return
	}
	if _, err := s.fetchDocument(c, docID); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "document not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}

	var inclusion, review, family string
	err := s.db.QueryRowContext(c, `SELECT COALESCE(rm.inclusion_status,''),COALESCE(gt.review_status,''),COALESCE(rm.template_family,'')
		FROM documents d
		LEFT JOIN document_research_metadata rm ON rm.document_id=d.id
		LEFT JOIN document_ground_truth gt ON gt.document_id=d.id
		WHERE d.id=?`, docID).Scan(&inclusion, &review, &family)
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	if inclusion != "INCLUDED" {
		c.JSON(422, gin.H{"error": "document must be marked INCLUDED in research metadata before dataset assignment"})
		return
	}
	if review != "REVIEWED" && review != "APPROVED" {
		c.JSON(422, gin.H{"error": "ground truth must be REVIEWED or APPROVED before dataset assignment"})
		return
	}
	if strings.TrimSpace(family) != "" {
		var conflictingSplit string
		err = s.db.QueryRowContext(c, `SELECT dd.split
			FROM dataset_documents dd
			JOIN document_research_metadata rm ON rm.document_id=dd.document_id
			WHERE dd.dataset_id=? AND rm.template_family=? AND dd.document_id<>? AND dd.split<>?
			LIMIT 1`, datasetID, family, docID, in.Split).Scan(&conflictingSplit)
		if err == nil {
			c.JSON(409, gin.H{"error": "template family already exists in " + conflictingSplit + "; keep one template family within a single split to avoid leakage"})
			return
		}
		if err != sql.ErrNoRows {
			c.JSON(500, gin.H{"error": "template leakage check failed"})
			return
		}
	}

	_, err = s.db.ExecContext(c, `INSERT INTO dataset_documents (dataset_id,document_id,split) VALUES (?,?,?) ON DUPLICATE KEY UPDATE split=VALUES(split)`, datasetID, docID, in.Split)
	if err != nil {
		c.JSON(500, gin.H{"error": "dataset assignment failed"})
		return
	}
	c.JSON(200, gin.H{"dataset_id": datasetID, "document_id": docID, "split": in.Split})
}

func (s *Server) listDatasetDocuments(c *gin.Context) {
	datasetID := c.Param("id")
	rows, err := s.db.QueryContext(c, `SELECT d.id,d.original_filename,dd.split,d.processing_status,d.source_type,
		COALESCE(gt.document_type,''),COALESCE(gt.review_status,''),COALESCE(rm.corpus_source,''),COALESCE(rm.inclusion_status,''),COALESCE(rm.source_organization,''),COALESCE(rm.template_family,'')
		FROM dataset_documents dd
		JOIN documents d ON d.id=dd.document_id
		LEFT JOIN document_ground_truth gt ON gt.document_id=d.id
		LEFT JOIN document_research_metadata rm ON rm.document_id=d.id
		WHERE dd.dataset_id=? ORDER BY d.created_at DESC`, datasetID)
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id, name, split, status, src, docType, review, corpusSource, inclusion, org, family string
		if err := rows.Scan(&id, &name, &split, &status, &src, &docType, &review, &corpusSource, &inclusion, &org, &family); err != nil {
			c.JSON(500, gin.H{"error": "database read failed"})
			return
		}
		out = append(out, gin.H{"document_id": id, "original_filename": name, "split": split, "processing_status": status, "source_type": src, "document_type": docType, "review_status": review, "corpus_source": corpusSource, "inclusion_status": inclusion, "source_organization": org, "template_family": family})
	}
	c.JSON(200, out)
}

type experimentInput struct {
	Name            string         `json:"name" binding:"required"`
	Description     string         `json:"description"`
	PipelineName    string         `json:"pipeline_name" binding:"required"`
	PipelineVersion string         `json:"pipeline_version" binding:"required"`
	ModelName       string         `json:"model_name"`
	ModelVersion    string         `json:"model_version"`
	PromptVersion   string         `json:"prompt_version"`
	SchemaVersion   string         `json:"schema_version"`
	DatasetID       string         `json:"dataset_id" binding:"required"`
	Configuration   map[string]any `json:"configuration"`
}

func (s *Server) createExperiment(c *gin.Context) {
	var in experimentInput
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.PipelineName) == "" || strings.TrimSpace(in.PipelineVersion) == "" || strings.TrimSpace(in.DatasetID) == "" {
		c.JSON(400, gin.H{"error": "name, pipeline_name, pipeline_version, and dataset_id are required"})
		return
	}
	var datasetName, datasetVersion string
	if err := s.db.QueryRowContext(c, `SELECT name,version FROM datasets WHERE id=?`, in.DatasetID).Scan(&datasetName, &datasetVersion); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "dataset not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	if in.Configuration == nil {
		in.Configuration = map[string]any{}
	}
	cfgJSON, err := json.Marshal(in.Configuration)
	if err != nil {
		c.JSON(400, gin.H{"error": "configuration must be valid JSON"})
		return
	}
	id := uuid.NewString()
	_, err = s.db.ExecContext(c, `INSERT INTO experiments (id,name,description,pipeline_name,pipeline_version,model_name,model_version,prompt_version,schema_version,dataset_id,configuration_json) VALUES (?,?,?,?,?,?,?,?,?,?,?)`, id, strings.TrimSpace(in.Name), nullString(in.Description), strings.TrimSpace(in.PipelineName), strings.TrimSpace(in.PipelineVersion), nullString(in.ModelName), nullString(in.ModelVersion), nullString(in.PromptVersion), nullString(in.SchemaVersion), in.DatasetID, string(cfgJSON))
	if err != nil {
		c.JSON(500, gin.H{"error": "experiment creation failed"})
		return
	}
	c.JSON(201, gin.H{"id": id, "name": in.Name, "dataset_id": in.DatasetID, "dataset": datasetName + " · " + datasetVersion, "status": "CREATED"})
}

func (s *Server) listExperiments(c *gin.Context) {
	rows, err := s.db.QueryContext(c, `SELECT e.id,e.name,COALESCE(e.description,''),e.pipeline_name,e.pipeline_version,COALESCE(e.model_name,''),COALESCE(e.model_version,''),COALESCE(e.prompt_version,''),COALESCE(e.schema_version,''),e.dataset_id,e.configuration_json,e.status,e.started_at,e.completed_at,e.created_at FROM experiments e ORDER BY e.created_at DESC`)
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id, name, desc, pn, pv, mn, mv, pr, sv, dataset, status string
		var cfg []byte
		var started, completed, created any
		if err := rows.Scan(&id, &name, &desc, &pn, &pv, &mn, &mv, &pr, &sv, &dataset, &cfg, &status, &started, &completed, &created); err != nil {
			c.JSON(500, gin.H{"error": "database read failed"})
			return
		}
		var cfgObj any
		if len(cfg) > 0 {
			_ = json.Unmarshal(cfg, &cfgObj)
		}
		out = append(out, gin.H{"id": id, "name": name, "description": desc, "pipeline_name": pn, "pipeline_version": pv, "model_name": mn, "model_version": mv, "prompt_version": pr, "schema_version": sv, "dataset_id": dataset, "configuration": cfgObj, "status": status, "started_at": started, "completed_at": completed, "created_at": created})
	}
	c.JSON(200, out)
}

func (s *Server) updateExperiment(c *gin.Context) {
	id := c.Param("id")
	var in struct {
		Status string `json:"status" binding:"required"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "status is required"})
		return
	}
	switch in.Status {
	case "CREATED", "QUEUED", "RUNNING", "COMPLETED", "PARTIAL_FAILURE", "FAILED", "STOPPED":
	default:
		c.JSON(400, gin.H{"error": "invalid experiment status"})
		return
	}
	q := `UPDATE experiments SET status=?, started_at=CASE WHEN ? IN ('QUEUED','RUNNING') OR ? IN ('COMPLETED','PARTIAL_FAILURE','FAILED','STOPPED') THEN COALESCE(started_at,NOW(6)) ELSE started_at END, completed_at=CASE WHEN ? IN ('COMPLETED','PARTIAL_FAILURE','FAILED','STOPPED') THEN NOW(6) ELSE completed_at END WHERE id=?`
	res, err := s.db.ExecContext(c, q, in.Status, in.Status, in.Status, in.Status, id)
	if err != nil {
		c.JSON(500, gin.H{"error": "experiment update failed"})
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		c.JSON(404, gin.H{"error": "experiment not found"})
		return
	}
	c.JSON(200, gin.H{"id": id, "status": in.Status})
}

type extractionResultInput struct {
	ProcessingRunID string   `json:"processing_run_id" binding:"required"`
	ExperimentID    string   `json:"experiment_id"`
	FieldName       string   `json:"field_name" binding:"required"`
	RawValue        string   `json:"raw_value"`
	NormalizedValue string   `json:"normalized_value"`
	Confidence      *float64 `json:"confidence,omitempty"`
	PageNumber      *int     `json:"page_number,omitempty"`
	EvidenceText    string   `json:"evidence_text"`
}

func (s *Server) createExtractionResults(c *gin.Context) {
	var in []extractionResultInput
	if err := c.ShouldBindJSON(&in); err != nil || len(in) == 0 || len(in) > 500 {
		c.JSON(400, gin.H{"error": "provide 1 to 500 extraction results"})
		return
	}
	var runExists int
	if err := s.db.QueryRowContext(c, `SELECT COUNT(*) FROM processing_runs WHERE id=?`, in[0].ProcessingRunID).Scan(&runExists); err != nil || runExists == 0 {
		c.JSON(404, gin.H{"error": "processing run not found"})
		return
	}
	for _, r := range in {
		if strings.TrimSpace(r.FieldName) == "" || strings.TrimSpace(r.ProcessingRunID) == "" {
			c.JSON(400, gin.H{"error": "processing_run_id and field_name are required"})
			return
		}
	}
	tx, err := s.db.BeginTx(c, nil)
	if err != nil {
		c.JSON(500, gin.H{"error": "transaction failed"})
		return
	}
	defer tx.Rollback()
	for _, r := range in {
		if r.Confidence != nil && (*r.Confidence < 0 || *r.Confidence > 1) {
			c.JSON(400, gin.H{"error": "confidence must be between 0 and 1"})
			return
		}
		if _, err := tx.ExecContext(c, `INSERT INTO extraction_results (id,processing_run_id,experiment_id,field_name,raw_value,normalized_value,confidence,page_number,evidence_text) VALUES (?,?,?,?,?,?,?,?,?)`, uuid.NewString(), r.ProcessingRunID, nullString(r.ExperimentID), strings.TrimSpace(r.FieldName), nullString(r.RawValue), nullString(r.NormalizedValue), r.Confidence, r.PageNumber, nullString(r.EvidenceText)); err != nil {
			c.JSON(500, gin.H{"error": "extraction result persistence failed"})
			return
		}
	}
	if err := tx.Commit(); err != nil {
		c.JSON(500, gin.H{"error": "transaction commit failed"})
		return
	}
	c.JSON(201, gin.H{"created": len(in)})
}

func (s *Server) listExtractionResults(c *gin.Context) {
	runID := c.Query("processing_run_id")
	expID := c.Query("experiment_id")
	q := `SELECT id,processing_run_id,COALESCE(experiment_id,''),field_name,COALESCE(raw_value,''),COALESCE(normalized_value,''),confidence,page_number,COALESCE(evidence_text,'') FROM extraction_results WHERE 1=1`
	args := []any{}
	if runID != "" {
		q += ` AND processing_run_id=?`
		args = append(args, runID)
	}
	if expID != "" {
		q += ` AND experiment_id=?`
		args = append(args, expID)
	}
	q += ` ORDER BY created_at`
	rows, err := s.db.QueryContext(c, q, args...)
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id, rid, eid, fn, raw, norm, evid string
		var conf *float64
		var page *int
		if err := rows.Scan(&id, &rid, &eid, &fn, &raw, &norm, &conf, &page, &evid); err != nil {
			c.JSON(500, gin.H{"error": "database read failed"})
			return
		}
		out = append(out, gin.H{"id": id, "processing_run_id": rid, "experiment_id": eid, "field_name": fn, "raw_value": raw, "normalized_value": norm, "confidence": conf, "page_number": page, "evidence_text": evid})
	}
	c.JSON(200, out)
}

func (s *Server) listProcessingRuns(c *gin.Context) {
	docID := c.Param("id")
	rows, err := s.db.QueryContext(c, `SELECT id,pipeline_name,pipeline_version,status,started_at,completed_at,COALESCE(error_message,'') FROM processing_runs WHERE document_id=? ORDER BY created_at DESC`, docID)
	if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id, pn, pv, status, em string
		var started, completed any
		if err := rows.Scan(&id, &pn, &pv, &status, &started, &completed, &em); err != nil {
			c.JSON(500, gin.H{"error": "database read failed"})
			return
		}
		out = append(out, gin.H{"id": id, "pipeline_name": pn, "pipeline_version": pv, "status": status, "started_at": started, "completed_at": completed, "error_message": em})
	}
	c.JSON(200, out)
}
