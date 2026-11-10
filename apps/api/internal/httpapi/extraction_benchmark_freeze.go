package httpapi

import (
	"database/sql"
	"encoding/json"
	"log"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type frozenExtractionBenchmark struct {
	ID                   string         `json:"id"`
	DatasetID            string         `json:"dataset_id"`
	Name                 string         `json:"name"`
	Version              string         `json:"version"`
	Status               string         `json:"status"`
	SourceDatasetName    string         `json:"source_dataset_name"`
	SourceDatasetVersion string         `json:"source_dataset_version"`
	PrimaryClasses       []string       `json:"primary_classes"`
	OtherPolicy          string         `json:"other_policy"`
	EvaluationRules      map[string]any `json:"evaluation_rules"`
	AuditSummary         map[string]any `json:"audit_summary"`
	FrozenAt             string         `json:"frozen_at"`
	DocumentCount        int            `json:"document_count"`
	FieldDefinitionCount int            `json:"field_definition_count"`
	GroundTruthRowCount  int            `json:"ground_truth_row_count"`
	PresentCount         int            `json:"present_count"`
	AbsentCount          int            `json:"absent_count"`
	PlaceholderCount     int            `json:"template_placeholder_count"`
}

func extractionBenchmarkName() string    { return "health-admin-extraction" }
func extractionBenchmarkVersion() string { return "v1" }

func (s *Server) getFrozenExtractionBenchmark(c *gin.Context) {
	datasetID := c.Param("id")
	var b frozenExtractionBenchmark
	var primaryJSON, rulesJSON, auditJSON []byte
	err := s.db.QueryRowContext(c, `
        SELECT id,dataset_id,name,version,status,source_dataset_name,source_dataset_version,
               primary_classes_json,other_policy,evaluation_rules_json,audit_summary_json,
               DATE_FORMAT(frozen_at,'%Y-%m-%dT%H:%i:%s.%fZ')
        FROM extraction_benchmarks
        WHERE dataset_id=? AND name=? AND version=?`,
		datasetID, extractionBenchmarkName(), extractionBenchmarkVersion()).Scan(
		&b.ID, &b.DatasetID, &b.Name, &b.Version, &b.Status, &b.SourceDatasetName, &b.SourceDatasetVersion,
		&primaryJSON, &b.OtherPolicy, &rulesJSON, &auditJSON, &b.FrozenAt,
	)
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "extraction benchmark not frozen"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to read frozen extraction benchmark"})
		return
	}
	_ = json.Unmarshal(primaryJSON, &b.PrimaryClasses)
	_ = json.Unmarshal(rulesJSON, &b.EvaluationRules)
	_ = json.Unmarshal(auditJSON, &b.AuditSummary)

	if err := s.db.QueryRowContext(c, `SELECT COUNT(*) FROM extraction_benchmark_documents WHERE benchmark_id=?`, b.ID).Scan(&b.DocumentCount); err != nil {
		c.JSON(500, gin.H{"error": "failed to count benchmark documents"})
		return
	}
	if err := s.db.QueryRowContext(c, `SELECT COUNT(*) FROM extraction_benchmark_fields WHERE benchmark_id=?`, b.ID).Scan(&b.FieldDefinitionCount); err != nil {
		c.JSON(500, gin.H{"error": "failed to count benchmark fields"})
		return
	}
	if err := s.db.QueryRowContext(c, `
        SELECT COUNT(*),
               SUM(semantic_state='PRESENT'),
               SUM(semantic_state='ABSENT'),
               SUM(semantic_state='TEMPLATE_PLACEHOLDER')
        FROM extraction_benchmark_ground_truth WHERE benchmark_id=?`, b.ID).Scan(
		&b.GroundTruthRowCount, &b.PresentCount, &b.AbsentCount, &b.PlaceholderCount); err != nil {
		c.JSON(500, gin.H{"error": "failed to count benchmark ground truth"})
		return
	}
	c.JSON(200, b)
}

func (s *Server) freezeExtractionBenchmark(c *gin.Context) {
	datasetID := c.Param("id")

	// Freeze is intentionally one-way for this benchmark version.
	var existingID string
	err := s.db.QueryRowContext(c, `SELECT id FROM extraction_benchmarks WHERE dataset_id=? AND name=? AND version=?`,
		datasetID, extractionBenchmarkName(), extractionBenchmarkVersion()).Scan(&existingID)
	if err == nil {
		c.JSON(409, gin.H{"error": "health-admin-extraction-v1 is already frozen", "benchmark_id": existingID})
		return
	}
	if err != nil && err != sql.ErrNoRows {
		c.JSON(500, gin.H{"error": "failed to check benchmark freeze state"})
		return
	}

	var datasetName, datasetVersion string
	if err := s.db.QueryRowContext(c, `SELECT name,version FROM datasets WHERE id=?`, datasetID).Scan(&datasetName, &datasetVersion); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "dataset not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "failed to read dataset"})
		return
	}

	// Hard readiness gates. The user has manually confirmed every raw-without-normalized
	// value is a template placeholder; we therefore snapshot those rows explicitly as
	// TEMPLATE_PLACEHOLDER rather than treating them as missing normalization.
	var datasetDocs, primaryDocs, otherDocs, missingGT, unreviewedGT, primaryWithoutFields int
	if err := s.db.QueryRowContext(c, `
        SELECT COUNT(*),
               SUM(CASE WHEN gt.document_type IN ('EOB','MEDICAL_BILL','CLAIM_DENIAL') THEN 1 ELSE 0 END),
               SUM(CASE WHEN gt.document_type='OTHER' THEN 1 ELSE 0 END),
               SUM(CASE WHEN gt.id IS NULL THEN 1 ELSE 0 END),
               SUM(CASE WHEN gt.id IS NOT NULL AND gt.review_status NOT IN ('REVIEWED','APPROVED') THEN 1 ELSE 0 END)
        FROM dataset_documents dd
        LEFT JOIN document_ground_truth gt ON gt.document_id=dd.document_id
        WHERE dd.dataset_id=?`, datasetID).Scan(&datasetDocs, &primaryDocs, &otherDocs, &missingGT, &unreviewedGT); err != nil {
		c.JSON(500, gin.H{"error": "failed to audit dataset before freeze"})
		return
	}
	if err := s.db.QueryRowContext(c, `
        SELECT COUNT(*) FROM (
          SELECT dd.document_id
          FROM dataset_documents dd
          JOIN document_ground_truth gt ON gt.document_id=dd.document_id
          LEFT JOIN ground_truth_fields f ON f.ground_truth_id=gt.id
          WHERE dd.dataset_id=? AND gt.document_type IN ('EOB','MEDICAL_BILL','CLAIM_DENIAL')
          GROUP BY dd.document_id
          HAVING COUNT(f.id)=0
        ) q`, datasetID).Scan(&primaryWithoutFields); err != nil {
		c.JSON(500, gin.H{"error": "failed to audit extraction field coverage"})
		return
	}

	var presentRows, absentRows, missingPage, rawNoNorm, normNoRaw int
	presentExpr := extractionFieldPresentSQL("f")
	placeholderExpr := extractionTemplatePlaceholderSQL("f")
	absentExpr := extractionAbsentSQL("f")
	if err := s.db.QueryRowContext(c, `
        SELECT
          COALESCE(SUM(CASE WHEN `+presentExpr+` THEN 1 ELSE 0 END),0),
          COALESCE(SUM(CASE WHEN `+absentExpr+` THEN 1 ELSE 0 END),0),
          COALESCE(SUM(CASE WHEN (`+presentExpr+` OR `+placeholderExpr+`) AND f.page_number IS NULL THEN 1 ELSE 0 END),0),
          COALESCE(SUM(CASE WHEN `+placeholderExpr+` THEN 1 ELSE 0 END),0),
          COALESCE(SUM(CASE WHEN COALESCE(TRIM(f.normalized_value),'')<>'' AND COALESCE(TRIM(f.raw_value),'')='' THEN 1 ELSE 0 END),0)
        FROM dataset_documents dd
        JOIN document_ground_truth gt ON gt.document_id=dd.document_id
        JOIN ground_truth_fields f ON f.ground_truth_id=gt.id
        WHERE dd.dataset_id=?`, datasetID).Scan(&presentRows, &absentRows, &missingPage, &rawNoNorm, &normNoRaw); err != nil {
		c.JSON(500, gin.H{"error": "failed to audit field completeness"})
		return
	}

	// Require primary classes in all three frozen splits.
	for _, className := range []string{"CLAIM_DENIAL", "EOB", "MEDICAL_BILL"} {
		var dev, val, test int
		if err := s.db.QueryRowContext(c, `
            SELECT
              SUM(dd.split='DEVELOPMENT'),SUM(dd.split='VALIDATION'),SUM(dd.split='TEST')
            FROM dataset_documents dd
            JOIN document_ground_truth gt ON gt.document_id=dd.document_id
            WHERE dd.dataset_id=? AND gt.document_type=?`, datasetID, className).Scan(&dev, &val, &test); err != nil {
			c.JSON(500, gin.H{"error": "failed to verify split coverage"})
			return
		}
		if dev == 0 || val == 0 || test == 0 {
			c.JSON(409, gin.H{"error": "benchmark is not ready: every primary class must be represented in DEVELOPMENT, VALIDATION, and TEST", "document_type": className})
			return
		}
	}

	if datasetDocs == 0 || missingGT != 0 || unreviewedGT != 0 || primaryWithoutFields != 0 || missingPage != 0 || normNoRaw != 0 {
		c.JSON(409, gin.H{
			"error": "benchmark is not ready to freeze",
			"quality": gin.H{
				"dataset_documents":                  datasetDocs,
				"missing_ground_truth":               missingGT,
				"unreviewed_ground_truth":            unreviewedGT,
				"primary_documents_without_fields":   primaryWithoutFields,
				"present_rows_missing_page_evidence": missingPage,
				"normalized_present_raw_missing":     normNoRaw,
			},
		})
		return
	}

	benchmarkID := uuid.NewString()
	primaryClasses := []string{"CLAIM_DENIAL", "EOB", "MEDICAL_BILL"}
	tierCriteria := map[string]string{
		"CORE":         "Present in at least 2 documents and represented in at least 2 dataset splits.",
		"EXTENDED":     "Present in at least 2 documents in one split, or observed at least once in VALIDATION/TEST, but does not meet CORE cross-split coverage.",
		"RARE":         "Only one DEVELOPMENT example or otherwise too sparse for comparative per-field claims; retained for descriptive analysis.",
		"OUT_OF_SCOPE": "OTHER documents are retained for schema routing/classification but excluded from primary field-value extraction metrics.",
	}
	evaluationRules := map[string]any{
		"primary_classes":                 primaryClasses,
		"other_policy":                    "SCHEMA_ROUTING_ONLY",
		"semantic_states":                 []string{"PRESENT", "ABSENT", "TEMPLATE_PLACEHOLDER"},
		"template_placeholder_rule":       "A row with a non-empty raw value and blank normalized value is frozen as TEMPLATE_PLACEHOLDER. All such rows were manually verified before freeze.",
		"template_placeholder_evaluation": "Exclude from populated-value accuracy; do not count as ABSENT; do not reward reproduction of placeholder text as a real value.",
		"normalized_exact_match":          "Use when normalized ground truth exists.",
		"raw_text_evaluation":             "Use raw/text comparison only where normalization is not applicable and the row is not a template placeholder.",
		"absent_field_rule":               "A predicted value on an ABSENT field is a false positive.",
		"splits":                          "Reuse the frozen DEVELOPMENT/VALIDATION/TEST assignments from health-admin-v1.",
		"immutability":                    "This benchmark snapshot is immutable. Changes require a new benchmark version.",
	}
	auditSummary := map[string]any{
		"dataset_documents":                     datasetDocs,
		"primary_extraction_documents":          primaryDocs,
		"other_documents":                       otherDocs,
		"present_field_rows_pre_semantic_split": presentRows,
		"explicit_absent_field_rows":            absentRows,
		"confirmed_template_placeholder_rows":   rawNoNorm,
		"present_rows_missing_page_evidence":    missingPage,
		"normalized_present_raw_missing":        normNoRaw,
		"manual_placeholder_confirmation":       true,
	}
	primaryJSON, _ := json.Marshal(primaryClasses)
	tierJSON, _ := json.Marshal(tierCriteria)
	rulesJSON, _ := json.Marshal(evaluationRules)
	auditJSON, _ := json.Marshal(auditSummary)

	tx, err := s.db.BeginTx(c, nil)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to start benchmark freeze transaction"})
		return
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(c, `
        INSERT INTO extraction_benchmarks
          (id,dataset_id,name,version,status,source_dataset_name,source_dataset_version,primary_classes_json,other_policy,tier_criteria_json,evaluation_rules_json,audit_summary_json)
        VALUES (?,?,?,?, 'FROZEN', ?,?,?,?,?,?,?)`,
		benchmarkID, datasetID, extractionBenchmarkName(), extractionBenchmarkVersion(), datasetName, datasetVersion,
		primaryJSON, "SCHEMA_ROUTING_ONLY", tierJSON, rulesJSON, auditJSON); err != nil {
		log.Printf("freeze_extraction_benchmark step=create_benchmark dataset_id=%s error=%v", datasetID, err)
		c.JSON(500, gin.H{"error": "failed to create frozen extraction benchmark", "detail": err.Error()})
		return
	}

	// Snapshot documents and split assignments.
	type benchmarkDocumentSnapshot struct {
		documentID, split, documentType, annotationVersion, reviewStatus string
	}
	docRows, err := tx.QueryContext(c, `
        SELECT dd.document_id,dd.split,gt.document_type,gt.annotation_version,gt.review_status
        FROM dataset_documents dd
        JOIN document_ground_truth gt ON gt.document_id=dd.document_id
        WHERE dd.dataset_id=?
        ORDER BY dd.document_id`, datasetID)
	if err != nil {
		log.Printf("freeze_extraction_benchmark step=query_documents dataset_id=%s error=%v", datasetID, err)
		c.JSON(500, gin.H{"error": "failed to snapshot benchmark documents", "detail": err.Error()})
		return
	}
	docSnapshots := make([]benchmarkDocumentSnapshot, 0, datasetDocs)
	for docRows.Next() {
		var row benchmarkDocumentSnapshot
		if err := docRows.Scan(&row.documentID, &row.split, &row.documentType, &row.annotationVersion, &row.reviewStatus); err != nil {
			docRows.Close()
			log.Printf("freeze_extraction_benchmark step=scan_documents dataset_id=%s error=%v", datasetID, err)
			c.JSON(500, gin.H{"error": "failed to read benchmark document snapshot", "detail": err.Error()})
			return
		}
		docSnapshots = append(docSnapshots, row)
	}
	if err := docRows.Err(); err != nil {
		docRows.Close()
		log.Printf("freeze_extraction_benchmark step=iterate_documents dataset_id=%s error=%v", datasetID, err)
		c.JSON(500, gin.H{"error": "failed to read benchmark document snapshot", "detail": err.Error()})
		return
	}
	docRows.Close()
	for _, row := range docSnapshots {
		scope := "PRIMARY_EXTRACTION"
		if row.documentType == "OTHER" {
			scope = "SCHEMA_ROUTING_ONLY"
		}
		if _, err := tx.ExecContext(c, `
            INSERT INTO extraction_benchmark_documents
              (benchmark_id,document_id,split,document_type,scope,annotation_version,review_status)
            VALUES (?,?,?,?,?,?,?)`, benchmarkID, row.documentID, row.split, row.documentType, scope, row.annotationVersion, row.reviewStatus); err != nil {
			log.Printf("freeze_extraction_benchmark step=insert_document dataset_id=%s document_id=%s error=%v", datasetID, row.documentID, err)
			c.JSON(500, gin.H{"error": "failed to persist benchmark document snapshot", "detail": err.Error()})
			return
		}
	}

	// Build and freeze field definitions using the same tier rules as the audit UI.
	type benchmarkFieldSnapshot struct {
		documentType, fieldName                                         string
		annotatedDocs, presentDocs, devPresent, valPresent, testPresent int
		rawCount, normCount, pageCount                                  int
	}
	fieldRows, err := tx.QueryContext(c, `
        SELECT gt.document_type,f.field_name,
               COUNT(DISTINCT gt.document_id),
               COUNT(DISTINCT CASE WHEN `+presentExpr+` THEN gt.document_id END),
               COUNT(DISTINCT CASE WHEN dd.split='DEVELOPMENT' AND `+presentExpr+` THEN gt.document_id END),
               COUNT(DISTINCT CASE WHEN dd.split='VALIDATION' AND `+presentExpr+` THEN gt.document_id END),
               COUNT(DISTINCT CASE WHEN dd.split='TEST' AND `+presentExpr+` THEN gt.document_id END),
               SUM(CASE WHEN COALESCE(TRIM(f.raw_value),'')<>'' THEN 1 ELSE 0 END),
               SUM(CASE WHEN COALESCE(TRIM(f.normalized_value),'')<>'' THEN 1 ELSE 0 END),
               SUM(CASE WHEN f.page_number IS NOT NULL THEN 1 ELSE 0 END)
        FROM dataset_documents dd
        JOIN document_ground_truth gt ON gt.document_id=dd.document_id
        JOIN ground_truth_fields f ON f.ground_truth_id=gt.id
        WHERE dd.dataset_id=?
        GROUP BY gt.document_type,f.field_name
        ORDER BY gt.document_type,f.field_name`, datasetID)
	if err != nil {
		log.Printf("freeze_extraction_benchmark step=query_fields dataset_id=%s error=%v", datasetID, err)
		c.JSON(500, gin.H{"error": "failed to snapshot benchmark field definitions", "detail": err.Error()})
		return
	}
	fieldSnapshots := make([]benchmarkFieldSnapshot, 0)
	for fieldRows.Next() {
		var row benchmarkFieldSnapshot
		if err := fieldRows.Scan(&row.documentType, &row.fieldName, &row.annotatedDocs, &row.presentDocs, &row.devPresent, &row.valPresent, &row.testPresent, &row.rawCount, &row.normCount, &row.pageCount); err != nil {
			fieldRows.Close()
			log.Printf("freeze_extraction_benchmark step=scan_fields dataset_id=%s error=%v", datasetID, err)
			c.JSON(500, gin.H{"error": "failed to read benchmark field definition", "detail": err.Error()})
			return
		}
		fieldSnapshots = append(fieldSnapshots, row)
	}
	if err := fieldRows.Err(); err != nil {
		fieldRows.Close()
		log.Printf("freeze_extraction_benchmark step=iterate_fields dataset_id=%s error=%v", datasetID, err)
		c.JSON(500, gin.H{"error": "failed to read benchmark field definition", "detail": err.Error()})
		return
	}
	fieldRows.Close()
	tierByField := map[string]string{}
	for _, row := range fieldSnapshots {
		tier := extractionTier(row.documentType, row.presentDocs, 0, row.valPresent, row.testPresent)
		canonical := canonicalExtractionFieldName(row.fieldName)
		tierByField[row.documentType+"\x00"+row.fieldName] = tier
		if _, err := tx.ExecContext(c, `
            INSERT INTO extraction_benchmark_fields
              (benchmark_id,document_type,field_name,canonical_name,tier,annotated_docs,present_docs,development_present,validation_present,test_present,raw_value_count,normalized_value_count,page_evidence_count)
            VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			benchmarkID, row.documentType, row.fieldName, canonical, tier, row.annotatedDocs, row.presentDocs, row.devPresent, row.valPresent, row.testPresent, row.rawCount, row.normCount, row.pageCount); err != nil {
			log.Printf("freeze_extraction_benchmark step=insert_field dataset_id=%s document_type=%s field_name=%s error=%v", datasetID, row.documentType, row.fieldName, err)
			c.JSON(500, gin.H{"error": "failed to persist benchmark field definition", "detail": err.Error()})
			return
		}
	}

	// Snapshot every annotation row with explicit semantic state.
	type benchmarkGroundTruthSnapshot struct {
		sourceFieldID, documentID, split, documentType, fieldName string
		raw, normalized                                           sql.NullString
		page                                                      sql.NullInt64
	}
	gtRows, err := tx.QueryContext(c, `
        SELECT f.id,gt.document_id,dd.split,gt.document_type,f.field_name,f.raw_value,f.normalized_value,f.page_number
        FROM dataset_documents dd
        JOIN document_ground_truth gt ON gt.document_id=dd.document_id
        JOIN ground_truth_fields f ON f.ground_truth_id=gt.id
        WHERE dd.dataset_id=?
        ORDER BY gt.document_id,f.field_name,f.id`, datasetID)
	if err != nil {
		log.Printf("freeze_extraction_benchmark step=query_ground_truth dataset_id=%s error=%v", datasetID, err)
		c.JSON(500, gin.H{"error": "failed to snapshot extraction ground truth", "detail": err.Error()})
		return
	}
	gtSnapshots := make([]benchmarkGroundTruthSnapshot, 0)
	for gtRows.Next() {
		var row benchmarkGroundTruthSnapshot
		if err := gtRows.Scan(&row.sourceFieldID, &row.documentID, &row.split, &row.documentType, &row.fieldName, &row.raw, &row.normalized, &row.page); err != nil {
			gtRows.Close()
			log.Printf("freeze_extraction_benchmark step=scan_ground_truth dataset_id=%s error=%v", datasetID, err)
			c.JSON(500, gin.H{"error": "failed to read extraction ground-truth row", "detail": err.Error()})
			return
		}
		gtSnapshots = append(gtSnapshots, row)
	}
	if err := gtRows.Err(); err != nil {
		gtRows.Close()
		log.Printf("freeze_extraction_benchmark step=iterate_ground_truth dataset_id=%s error=%v", datasetID, err)
		c.JSON(500, gin.H{"error": "failed to read extraction ground-truth row", "detail": err.Error()})
		return
	}
	gtRows.Close()
	placeholderCount := 0
	for _, row := range gtSnapshots {
		rawTrim := strings.TrimSpace(row.raw.String)
		normTrim := strings.TrimSpace(row.normalized.String)
		semantic := "ABSENT"
		if rawTrim != "" && normTrim == "" {
			semantic = "TEMPLATE_PLACEHOLDER"
			placeholderCount++
		} else if rawTrim != "" || normTrim != "" {
			semantic = "PRESENT"
		}
		tier := tierByField[row.documentType+"\x00"+row.fieldName]
		if tier == "" {
			tier = "RARE"
		}
		var pageValue any
		if row.page.Valid {
			pageValue = row.page.Int64
		}
		if _, err := tx.ExecContext(c, `
            INSERT INTO extraction_benchmark_ground_truth
              (benchmark_id,source_field_id,document_id,split,document_type,field_name,canonical_name,tier,semantic_state,raw_value,normalized_value,page_number)
            VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
			benchmarkID, row.sourceFieldID, row.documentID, row.split, row.documentType, row.fieldName, canonicalExtractionFieldName(row.fieldName), tier, semantic,
			nullString(row.raw.String), nullString(row.normalized.String), pageValue); err != nil {
			log.Printf("freeze_extraction_benchmark step=insert_ground_truth dataset_id=%s document_id=%s field_name=%s error=%v", datasetID, row.documentID, row.fieldName, err)
			c.JSON(500, gin.H{"error": "failed to persist extraction ground-truth snapshot", "detail": err.Error()})
			return
		}
	}

	// The freeze relies on the user's completed manual audit of all raw/no-normalized rows.
	// Fail instead of silently freezing if the snapshot count differs from the audited count.
	if placeholderCount != rawNoNorm {
		c.JSON(409, gin.H{"error": "template-placeholder count changed during freeze; rerun readiness audit"})
		return
	}

	if err := tx.Commit(); err != nil {
		c.JSON(500, gin.H{"error": "failed to commit frozen extraction benchmark"})
		return
	}

	c.JSON(201, gin.H{
		"id":                         benchmarkID,
		"name":                       extractionBenchmarkName(),
		"version":                    extractionBenchmarkVersion(),
		"status":                     "FROZEN",
		"dataset_id":                 datasetID,
		"template_placeholder_count": placeholderCount,
		"message":                    "health-admin-extraction-v1 frozen successfully",
	})
}
