package httpapi

import (
	"database/sql"
	"sort"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"
)

type extractionFieldAudit struct {
	DocumentType       string  `json:"document_type"`
	FieldName          string  `json:"field_name"`
	CanonicalName      string  `json:"canonical_name"`
	AnnotatedDocs      int     `json:"annotated_docs"`
	PresentDocs        int     `json:"present_docs"`
	DevelopmentPresent int     `json:"development_present"`
	ValidationPresent  int     `json:"validation_present"`
	TestPresent        int     `json:"test_present"`
	RawValueCount      int     `json:"raw_value_count"`
	NormalizedCount    int     `json:"normalized_value_count"`
	PageEvidenceCount  int     `json:"page_evidence_count"`
	PresenceRate       float64 `json:"presence_rate"`
	Tier               string  `json:"tier"`
}

type extractionClassAudit struct {
	DocumentType string         `json:"document_type"`
	Scope        string         `json:"scope"`
	TotalDocs    int            `json:"total_docs"`
	Splits       map[string]int `json:"splits"`
	FieldCount   int            `json:"field_count"`
	CoreFields   int            `json:"core_fields"`
	Extended     int            `json:"extended_fields"`
	Rare         int            `json:"rare_fields"`
}

type extractionQualityAudit struct {
	DatasetDocuments               int `json:"dataset_documents"`
	PrimaryExtractionDocuments     int `json:"primary_extraction_documents"`
	OtherDocuments                 int `json:"other_documents"`
	MissingGroundTruth             int `json:"missing_ground_truth"`
	UnreviewedGroundTruth          int `json:"unreviewed_ground_truth"`
	PrimaryDocumentsWithoutFields  int `json:"primary_documents_without_fields"`
	PresentFieldRows               int `json:"present_field_rows"`
	ExplicitAbsentFieldRows        int `json:"explicit_absent_field_rows"`
	PresentRowsMissingPageEvidence int `json:"present_rows_missing_page_evidence"`
	TemplatePlaceholderRows        int `json:"template_placeholder_rows"`
	RawPresentNormalizedMissing    int `json:"raw_present_normalized_missing"`
	NormalizedPresentRawMissing    int `json:"normalized_present_raw_missing"`
	CanonicalNameConflicts         int `json:"canonical_name_conflicts"`
}

type extractionNameConflict struct {
	DocumentType  string   `json:"document_type"`
	CanonicalName string   `json:"canonical_name"`
	FieldNames    []string `json:"field_names"`
}

func canonicalExtractionFieldName(v string) string {
	v = strings.TrimSpace(strings.ToLower(v))
	var b strings.Builder
	lastUnderscore := false
	for _, r := range v {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastUnderscore = false
			continue
		}
		if !lastUnderscore {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}

func extractionFieldPresentSQL(alias string) string {
	// After manual corpus audit, every real populated value has a normalized value.
	// Raw-only rows are template placeholders and are intentionally excluded from
	// populated-value support/tiering.
	return "(COALESCE(TRIM(" + alias + ".normalized_value),'')<>'')"
}

func extractionTemplatePlaceholderSQL(alias string) string {
	return "(COALESCE(TRIM(" + alias + ".raw_value),'')<>'' AND COALESCE(TRIM(" + alias + ".normalized_value),'')='')"
}

func extractionAbsentSQL(alias string) string {
	return "(COALESCE(TRIM(" + alias + ".raw_value),'')='' AND COALESCE(TRIM(" + alias + ".normalized_value),'')='')"
}

func extractionTier(documentType string, presentDocs, classDocs, validationPresent, testPresent int) string {
	if documentType == "OTHER" {
		return "OUT_OF_SCOPE"
	}
	_ = classDocs
	developmentPresent := presentDocs - validationPresent - testPresent
	splitCount := 0
	if developmentPresent > 0 {
		splitCount++
	}
	if validationPresent > 0 {
		splitCount++
	}
	if testPresent > 0 {
		splitCount++
	}
	// CORE fields have repeated evidence and cross-split representation. Requiring
	// two splits rather than both held-out splits is important for small classes
	// such as EOB (3/1/1), while still preventing a one-template field from becoming
	// a headline benchmark field.
	if presentDocs >= 2 && splitCount >= 2 {
		return "CORE"
	}
	// EXTENDED retains legitimate but sparse fields: repeated values in one split,
	// or any field observed in a held-out split.
	if presentDocs >= 2 || validationPresent > 0 || testPresent > 0 {
		return "EXTENDED"
	}
	return "RARE"
}

func (s *Server) getExtractionReadiness(c *gin.Context) {
	datasetID := c.Param("id")

	var datasetName, datasetVersion string
	if err := s.db.QueryRowContext(c, `SELECT name,version FROM datasets WHERE id=?`, datasetID).Scan(&datasetName, &datasetVersion); err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "dataset not found"})
		return
	} else if err != nil {
		c.JSON(500, gin.H{"error": "database query failed"})
		return
	}

	classOrder := []string{"CLAIM_DENIAL", "EOB", "MEDICAL_BILL", "OTHER"}
	classDocs := map[string]int{}
	classSplits := map[string]map[string]int{}
	for _, className := range classOrder {
		classSplits[className] = map[string]int{"DEVELOPMENT": 0, "VALIDATION": 0, "TEST": 0}
	}

	rows, err := s.db.QueryContext(c, `
        SELECT COALESCE(gt.document_type,'MISSING'),dd.split,COUNT(*)
        FROM dataset_documents dd
        LEFT JOIN document_ground_truth gt ON gt.document_id=dd.document_id
        WHERE dd.dataset_id=?
        GROUP BY COALESCE(gt.document_type,'MISSING'),dd.split`, datasetID)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to audit dataset classes"})
		return
	}
	for rows.Next() {
		var className, split string
		var count int
		if err := rows.Scan(&className, &split, &count); err != nil {
			rows.Close()
			c.JSON(500, gin.H{"error": "failed to read dataset audit"})
			return
		}
		classDocs[className] += count
		if _, ok := classSplits[className]; !ok {
			classSplits[className] = map[string]int{}
		}
		classSplits[className][split] = count
	}
	rows.Close()

	presentExpr := extractionFieldPresentSQL("f")
	placeholderExpr := extractionTemplatePlaceholderSQL("f")
	absentExpr := extractionAbsentSQL("f")
	fieldRows, err := s.db.QueryContext(c, `
        SELECT gt.document_type,f.field_name,
               COUNT(DISTINCT gt.document_id) annotated_docs,
               COUNT(DISTINCT CASE WHEN `+presentExpr+` THEN gt.document_id END) present_docs,
               COUNT(DISTINCT CASE WHEN dd.split='DEVELOPMENT' AND `+presentExpr+` THEN gt.document_id END) development_present,
               COUNT(DISTINCT CASE WHEN dd.split='VALIDATION' AND `+presentExpr+` THEN gt.document_id END) validation_present,
               COUNT(DISTINCT CASE WHEN dd.split='TEST' AND `+presentExpr+` THEN gt.document_id END) test_present,
               SUM(CASE WHEN COALESCE(TRIM(f.raw_value),'')<>'' THEN 1 ELSE 0 END) raw_value_count,
               SUM(CASE WHEN COALESCE(TRIM(f.normalized_value),'')<>'' THEN 1 ELSE 0 END) normalized_value_count,
               SUM(CASE WHEN f.page_number IS NOT NULL THEN 1 ELSE 0 END) page_evidence_count
        FROM dataset_documents dd
        JOIN document_ground_truth gt ON gt.document_id=dd.document_id
        JOIN ground_truth_fields f ON f.ground_truth_id=gt.id
        WHERE dd.dataset_id=?
        GROUP BY gt.document_type,f.field_name
        ORDER BY gt.document_type,f.field_name`, datasetID)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to audit ground-truth fields"})
		return
	}
	defer fieldRows.Close()

	fields := []extractionFieldAudit{}
	fieldCounts := map[string]int{}
	coreCounts := map[string]int{}
	extendedCounts := map[string]int{}
	rareCounts := map[string]int{}
	canonicalGroups := map[string]map[string]map[string]bool{}

	for fieldRows.Next() {
		var f extractionFieldAudit
		if err := fieldRows.Scan(&f.DocumentType, &f.FieldName, &f.AnnotatedDocs, &f.PresentDocs,
			&f.DevelopmentPresent, &f.ValidationPresent, &f.TestPresent,
			&f.RawValueCount, &f.NormalizedCount, &f.PageEvidenceCount); err != nil {
			c.JSON(500, gin.H{"error": "failed to read field audit"})
			return
		}
		f.CanonicalName = canonicalExtractionFieldName(f.FieldName)
		if classDocs[f.DocumentType] > 0 {
			f.PresenceRate = float64(f.PresentDocs) / float64(classDocs[f.DocumentType])
		}
		f.Tier = extractionTier(f.DocumentType, f.PresentDocs, classDocs[f.DocumentType], f.ValidationPresent, f.TestPresent)
		fields = append(fields, f)
		fieldCounts[f.DocumentType]++
		switch f.Tier {
		case "CORE":
			coreCounts[f.DocumentType]++
		case "EXTENDED":
			extendedCounts[f.DocumentType]++
		case "RARE":
			rareCounts[f.DocumentType]++
		}
		if _, ok := canonicalGroups[f.DocumentType]; !ok {
			canonicalGroups[f.DocumentType] = map[string]map[string]bool{}
		}
		if _, ok := canonicalGroups[f.DocumentType][f.CanonicalName]; !ok {
			canonicalGroups[f.DocumentType][f.CanonicalName] = map[string]bool{}
		}
		canonicalGroups[f.DocumentType][f.CanonicalName][f.FieldName] = true
	}

	conflicts := []extractionNameConflict{}
	for documentType, byCanonical := range canonicalGroups {
		for canonical, names := range byCanonical {
			if len(names) < 2 {
				continue
			}
			values := make([]string, 0, len(names))
			for name := range names {
				values = append(values, name)
			}
			sort.Strings(values)
			conflicts = append(conflicts, extractionNameConflict{DocumentType: documentType, CanonicalName: canonical, FieldNames: values})
		}
	}
	sort.Slice(conflicts, func(i, j int) bool {
		if conflicts[i].DocumentType == conflicts[j].DocumentType {
			return conflicts[i].CanonicalName < conflicts[j].CanonicalName
		}
		return conflicts[i].DocumentType < conflicts[j].DocumentType
	})

	quality := extractionQualityAudit{CanonicalNameConflicts: len(conflicts)}
	if err := s.db.QueryRowContext(c, `SELECT COUNT(*) FROM dataset_documents WHERE dataset_id=?`, datasetID).Scan(&quality.DatasetDocuments); err != nil {
		c.JSON(500, gin.H{"error": "failed to count dataset documents"})
		return
	}
	if err := s.db.QueryRowContext(c, `
        SELECT
          SUM(CASE WHEN gt.document_type IN ('EOB','MEDICAL_BILL','CLAIM_DENIAL') THEN 1 ELSE 0 END),
          SUM(CASE WHEN gt.document_type='OTHER' THEN 1 ELSE 0 END),
          SUM(CASE WHEN gt.id IS NULL THEN 1 ELSE 0 END),
          SUM(CASE WHEN gt.id IS NOT NULL AND gt.review_status NOT IN ('REVIEWED','APPROVED') THEN 1 ELSE 0 END)
        FROM dataset_documents dd
        LEFT JOIN document_ground_truth gt ON gt.document_id=dd.document_id
        WHERE dd.dataset_id=?`, datasetID).Scan(&quality.PrimaryExtractionDocuments, &quality.OtherDocuments, &quality.MissingGroundTruth, &quality.UnreviewedGroundTruth); err != nil {
		c.JSON(500, gin.H{"error": "failed to audit ground-truth status"})
		return
	}
	if err := s.db.QueryRowContext(c, `
        SELECT COUNT(*) FROM dataset_documents dd
        JOIN document_ground_truth gt ON gt.document_id=dd.document_id
        LEFT JOIN ground_truth_fields f ON f.ground_truth_id=gt.id
        WHERE dd.dataset_id=? AND gt.document_type IN ('EOB','MEDICAL_BILL','CLAIM_DENIAL')
        GROUP BY dd.dataset_id
        HAVING COUNT(DISTINCT dd.document_id) > 0`, datasetID).Scan(new(int)); err != nil && err != sql.ErrNoRows {
		c.JSON(500, gin.H{"error": "failed to audit extraction fields"})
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
        ) missing_fields`, datasetID).Scan(&quality.PrimaryDocumentsWithoutFields); err != nil {
		c.JSON(500, gin.H{"error": "failed to audit documents without fields"})
		return
	}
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
        WHERE dd.dataset_id=?`, datasetID).Scan(&quality.PresentFieldRows, &quality.ExplicitAbsentFieldRows,
		&quality.PresentRowsMissingPageEvidence, &quality.TemplatePlaceholderRows, &quality.NormalizedPresentRawMissing); err != nil {
		c.JSON(500, gin.H{"error": "failed to audit field completeness"})
		return
	}

	quality.RawPresentNormalizedMissing = quality.TemplatePlaceholderRows

	classes := []extractionClassAudit{}
	for _, className := range classOrder {
		scope := "PRIMARY_EXTRACTION"
		if className == "OTHER" {
			scope = "SCHEMA_ROUTING_ONLY"
		}
		classes = append(classes, extractionClassAudit{
			DocumentType: className,
			Scope:        scope,
			TotalDocs:    classDocs[className],
			Splits:       classSplits[className],
			FieldCount:   fieldCounts[className],
			CoreFields:   coreCounts[className],
			Extended:     extendedCounts[className],
			Rare:         rareCounts[className],
		})
	}

	primarySplitsReady := true
	for _, className := range []string{"CLAIM_DENIAL", "EOB", "MEDICAL_BILL"} {
		if classSplits[className]["DEVELOPMENT"] == 0 || classSplits[className]["VALIDATION"] == 0 || classSplits[className]["TEST"] == 0 || coreCounts[className] == 0 {
			primarySplitsReady = false
		}
	}
	ready := quality.DatasetDocuments > 0 && quality.MissingGroundTruth == 0 && quality.UnreviewedGroundTruth == 0 &&
		quality.PrimaryDocumentsWithoutFields == 0 && quality.CanonicalNameConflicts == 0 && primarySplitsReady

	warnings := []string{}
	if quality.PresentRowsMissingPageEvidence > 0 {
		warnings = append(warnings, "Some present values do not have page evidence; review before provenance-sensitive extraction evaluation.")
	}
	if quality.TemplatePlaceholderRows > 0 {
		warnings = append(warnings, "Template placeholders were manually verified and are excluded from populated-value support and value-accuracy scoring.")
	}
	if classDocs["OTHER"] > 0 {
		warnings = append(warnings, "OTHER documents remain in the corpus for classification/schema routing, but are excluded from primary structured field-value extraction metrics.")
	}

	c.JSON(200, gin.H{
		"dataset_id":                     datasetID,
		"dataset_name":                   datasetName,
		"dataset_version":                datasetVersion,
		"benchmark_name":                 "health-admin-extraction-v1",
		"ready_for_extraction_benchmark": ready,
		"primary_classes":                []string{"CLAIM_DENIAL", "EOB", "MEDICAL_BILL"},
		"other_policy":                   "SCHEMA_ROUTING_ONLY",
		"tier_criteria": gin.H{
			"CORE":     "Present in at least 2 documents and represented in at least 2 dataset splits.",
			"EXTENDED": "Present in at least 2 documents in one split, or observed at least once in VALIDATION/TEST, but does not meet CORE cross-split coverage.",
			"RARE":     "Only one DEVELOPMENT example or otherwise too sparse for comparative per-field claims; retained for descriptive analysis.",
		},
		"classes":        classes,
		"fields":         fields,
		"quality":        quality,
		"name_conflicts": conflicts,
		"warnings":       warnings,
	})
}
