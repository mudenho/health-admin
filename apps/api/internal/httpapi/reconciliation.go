package httpapi

import (
	"database/sql"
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
)

type reconciliationField struct {
	Name       string
	Value      string
	RawValue   string
	PageNumber *int
	Evidence   string
}

type reconciliationDocument struct {
	ID       string
	Filename string
	Type     string
	Fields   map[string]reconciliationField
}

type reconciliationComparison struct {
	Key          string   `json:"comparison_key"`
	Label        string   `json:"label"`
	Category     string   `json:"category"`
	EOBField     string   `json:"eob_field_name,omitempty"`
	BillField    string   `json:"bill_field_name,omitempty"`
	EOBValue     string   `json:"eob_value,omitempty"`
	BillValue    string   `json:"bill_value,omitempty"`
	EOBPage      *int     `json:"eob_page_number,omitempty"`
	BillPage     *int     `json:"bill_page_number,omitempty"`
	EOBEvidence  string   `json:"eob_evidence_text,omitempty"`
	BillEvidence string   `json:"bill_evidence_text,omitempty"`
	Status       string   `json:"status"`
	Difference   *float64 `json:"difference_amount,omitempty"`
	Rationale    string   `json:"rationale"`
}

type reconciliationInput struct {
	EOBDocumentID          string `json:"eob_document_id" binding:"required"`
	BillDocumentID         string `json:"bill_document_id" binding:"required"`
	SourceMode             string `json:"source_mode" binding:"required"`
	ExtractionExperimentID string `json:"extraction_experiment_id"`
}

func (s *Server) listReconciliationCandidates(c *gin.Context) {
	rows, err := s.db.QueryContext(c, `
        SELECT d.id,d.original_filename,gt.document_type,gt.review_status,
               EXISTS(
                   SELECT 1
                   FROM extraction_experiment_predictions ep
                   JOIN extraction_experiment_runs er ON er.id=ep.run_id
                   JOIN experiments e ON e.id=er.experiment_id
                   WHERE ep.document_id=d.id
                     AND e.pipeline_name='multimodal_extraction'
                     AND e.pipeline_version='v2'
                     AND er.status='COMPLETED'
               ) AS model_available
        FROM documents d
        JOIN document_ground_truth gt ON gt.document_id=d.id
        WHERE gt.document_type IN ('EOB','MEDICAL_BILL')
          AND gt.review_status IN ('REVIEWED','APPROVED')
        ORDER BY gt.document_type,d.original_filename`)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load reconciliation candidates", "detail": err.Error()})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id, filename, docType, review string
		var modelAvailable bool
		if err := rows.Scan(&id, &filename, &docType, &review, &modelAvailable); err != nil {
			c.JSON(500, gin.H{"error": "failed to read reconciliation candidates", "detail": err.Error()})
			return
		}
		out = append(out, gin.H{"id": id, "filename": filename, "document_type": docType, "review_status": review, "model_output_available": modelAvailable})
	}
	c.JSON(200, gin.H{"documents": out})
}

func (s *Server) createReconciliation(c *gin.Context) {
	var in reconciliationInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "eob_document_id, bill_document_id, and source_mode are required"})
		return
	}
	in.SourceMode = strings.ToUpper(strings.TrimSpace(in.SourceMode))
	if in.SourceMode != "GROUND_TRUTH" && in.SourceMode != "MODEL_OUTPUT" {
		c.JSON(400, gin.H{"error": "source_mode must be GROUND_TRUTH or MODEL_OUTPUT"})
		return
	}
	if in.EOBDocumentID == in.BillDocumentID {
		c.JSON(400, gin.H{"error": "EOB and medical bill must be different documents"})
		return
	}

	eob, err := s.loadReconciliationDocument(c, in.EOBDocumentID, "EOB", in.SourceMode, in.ExtractionExperimentID)
	if err != nil {
		c.JSON(400, gin.H{"error": "failed to load EOB structured fields", "detail": err.Error()})
		return
	}
	bill, err := s.loadReconciliationDocument(c, in.BillDocumentID, "MEDICAL_BILL", in.SourceMode, in.ExtractionExperimentID)
	if err != nil {
		c.JSON(400, gin.H{"error": "failed to load medical bill structured fields", "detail": err.Error()})
		return
	}

	comparisons := buildEOBBillComparisons(eob, bill)
	pairStatus := determinePairStatus(comparisons)
	overallStatus, summary := determineReconciliationOutcome(pairStatus, comparisons)

	tx, err := s.db.BeginTx(c, nil)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to start reconciliation transaction"})
		return
	}
	defer tx.Rollback()
	runID := uuid.NewString()
	var experiment any
	if strings.TrimSpace(in.ExtractionExperimentID) != "" {
		experiment = in.ExtractionExperimentID
	}
	if _, err := tx.ExecContext(c, `INSERT INTO reconciliation_runs (id,eob_document_id,bill_document_id,source_mode,extraction_experiment_id,pair_status,overall_status,summary) VALUES (?,?,?,?,?,?,?,?)`, runID, eob.ID, bill.ID, in.SourceMode, experiment, pairStatus, overallStatus, summary); err != nil {
		c.JSON(500, gin.H{"error": "failed to persist reconciliation", "detail": err.Error()})
		return
	}
	for _, cmp := range comparisons {
		var diff any
		if cmp.Difference != nil {
			diff = *cmp.Difference
		}
		if _, err := tx.ExecContext(c, `INSERT INTO reconciliation_comparisons (id,run_id,comparison_key,label,category,eob_field_name,bill_field_name,eob_value,bill_value,eob_page_number,bill_page_number,eob_evidence_text,bill_evidence_text,status,difference_amount,rationale) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, uuid.NewString(), runID, cmp.Key, cmp.Label, cmp.Category, nullString(cmp.EOBField), nullString(cmp.BillField), nullString(cmp.EOBValue), nullString(cmp.BillValue), cmp.EOBPage, cmp.BillPage, nullString(cmp.EOBEvidence), nullString(cmp.BillEvidence), cmp.Status, diff, cmp.Rationale); err != nil {
			c.JSON(500, gin.H{"error": "failed to persist reconciliation comparison", "detail": err.Error()})
			return
		}
	}
	if err := tx.Commit(); err != nil {
		c.JSON(500, gin.H{"error": "failed to commit reconciliation", "detail": err.Error()})
		return
	}
	c.JSON(201, gin.H{"id": runID, "pair_status": pairStatus, "overall_status": overallStatus, "summary": summary, "eob": gin.H{"id": eob.ID, "filename": eob.Filename}, "medical_bill": gin.H{"id": bill.ID, "filename": bill.Filename}, "source_mode": in.SourceMode, "comparisons": comparisons})
}

func (s *Server) listReconciliations(c *gin.Context) {
	rows, err := s.db.QueryContext(c, `SELECT r.id,r.source_mode,r.pair_status,r.overall_status,r.summary,r.created_at,e.original_filename,b.original_filename FROM reconciliation_runs r JOIN documents e ON e.id=r.eob_document_id JOIN documents b ON b.id=r.bill_document_id ORDER BY r.created_at DESC LIMIT 50`)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to list reconciliations", "detail": err.Error()})
		return
	}
	defer rows.Close()
	out := []gin.H{}
	for rows.Next() {
		var id, source, pair, overall, summary, eobName, billName string
		var created time.Time
		if err := rows.Scan(&id, &source, &pair, &overall, &summary, &created, &eobName, &billName); err != nil {
			c.JSON(500, gin.H{"error": "failed to read reconciliations", "detail": err.Error()})
			return
		}
		out = append(out, gin.H{"id": id, "source_mode": source, "pair_status": pair, "overall_status": overall, "summary": summary, "created_at": created, "eob_filename": eobName, "bill_filename": billName})
	}
	c.JSON(200, gin.H{"reconciliations": out})
}

func (s *Server) getReconciliation(c *gin.Context) {
	id := c.Param("id")
	var source, pair, overall, summary, eobID, billID, eobName, billName string
	var experiment sql.NullString
	var created time.Time
	err := s.db.QueryRowContext(c, `SELECT r.source_mode,r.pair_status,r.overall_status,r.summary,r.eob_document_id,r.bill_document_id,r.extraction_experiment_id,r.created_at,e.original_filename,b.original_filename FROM reconciliation_runs r JOIN documents e ON e.id=r.eob_document_id JOIN documents b ON b.id=r.bill_document_id WHERE r.id=?`, id).Scan(&source, &pair, &overall, &summary, &eobID, &billID, &experiment, &created, &eobName, &billName)
	if err == sql.ErrNoRows {
		c.JSON(404, gin.H{"error": "reconciliation not found"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load reconciliation", "detail": err.Error()})
		return
	}
	rows, err := s.db.QueryContext(c, `SELECT comparison_key,label,category,COALESCE(eob_field_name,''),COALESCE(bill_field_name,''),COALESCE(eob_value,''),COALESCE(bill_value,''),eob_page_number,bill_page_number,COALESCE(eob_evidence_text,''),COALESCE(bill_evidence_text,''),status,difference_amount,rationale FROM reconciliation_comparisons WHERE run_id=? ORDER BY FIELD(category,'IDENTITY','SERVICE','FINANCIAL'),comparison_key`, id)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to load reconciliation comparisons", "detail": err.Error()})
		return
	}
	defer rows.Close()
	comparisons := []reconciliationComparison{}
	for rows.Next() {
		var cmp reconciliationComparison
		var diff sql.NullFloat64
		if err := rows.Scan(&cmp.Key, &cmp.Label, &cmp.Category, &cmp.EOBField, &cmp.BillField, &cmp.EOBValue, &cmp.BillValue, &cmp.EOBPage, &cmp.BillPage, &cmp.EOBEvidence, &cmp.BillEvidence, &cmp.Status, &diff, &cmp.Rationale); err != nil {
			c.JSON(500, gin.H{"error": "failed to read reconciliation comparisons", "detail": err.Error()})
			return
		}
		if diff.Valid {
			v := diff.Float64
			cmp.Difference = &v
		}
		comparisons = append(comparisons, cmp)
	}
	out := gin.H{"id": id, "source_mode": source, "pair_status": pair, "overall_status": overall, "summary": summary, "created_at": created, "eob": gin.H{"id": eobID, "filename": eobName}, "medical_bill": gin.H{"id": billID, "filename": billName}, "comparisons": comparisons}
	if experiment.Valid {
		out["extraction_experiment_id"] = experiment.String
	}
	c.JSON(200, out)
}

func (s *Server) loadReconciliationDocument(ctx *gin.Context, documentID, expectedType, sourceMode, experimentID string) (reconciliationDocument, error) {
	var filename, docType string
	if err := s.db.QueryRowContext(ctx, `SELECT d.original_filename,gt.document_type FROM documents d JOIN document_ground_truth gt ON gt.document_id=d.id WHERE d.id=?`, documentID).Scan(&filename, &docType); err != nil {
		return reconciliationDocument{}, err
	}
	if docType != expectedType {
		return reconciliationDocument{}, fmt.Errorf("document %s is %s, expected %s", filename, docType, expectedType)
	}
	doc := reconciliationDocument{ID: documentID, Filename: filename, Type: docType, Fields: map[string]reconciliationField{}}
	if sourceMode == "GROUND_TRUTH" {
		rows, err := s.db.QueryContext(ctx, `SELECT f.field_name,COALESCE(f.raw_value,''),COALESCE(f.normalized_value,''),f.page_number FROM ground_truth_fields f JOIN document_ground_truth gt ON gt.id=f.ground_truth_id WHERE gt.document_id=?`, documentID)
		if err != nil {
			return doc, err
		}
		defer rows.Close()
		for rows.Next() {
			var name, raw, normalized string
			var page *int
			if err := rows.Scan(&name, &raw, &normalized, &page); err != nil {
				return doc, err
			}
			value := strings.TrimSpace(normalized)
			if value == "" {
				value = strings.TrimSpace(raw)
			}
			if value == "" {
				continue
			}
			doc.Fields[name] = reconciliationField{Name: name, Value: value, RawValue: raw, PageNumber: page, Evidence: raw}
		}
		return doc, nil
	}

	var runID string
	if strings.TrimSpace(experimentID) != "" {
		err := s.db.QueryRowContext(ctx, `SELECT er.id FROM extraction_experiment_runs er WHERE er.experiment_id=? AND er.status='COMPLETED' AND EXISTS (SELECT 1 FROM extraction_experiment_predictions ep WHERE ep.run_id=er.id AND ep.document_id=?) ORDER BY er.created_at DESC LIMIT 1`, experimentID, documentID).Scan(&runID)
		if err != nil {
			return doc, fmt.Errorf("no completed model-output run for this document and experiment")
		}
	} else {
		err := s.db.QueryRowContext(ctx, `SELECT er.id FROM extraction_experiment_runs er JOIN experiments e ON e.id=er.experiment_id WHERE er.status='COMPLETED' AND e.pipeline_name='multimodal_extraction' AND e.pipeline_version='v2' AND EXISTS (SELECT 1 FROM extraction_experiment_predictions ep WHERE ep.run_id=er.id AND ep.document_id=?) ORDER BY er.created_at DESC LIMIT 1`, documentID).Scan(&runID)
		if err != nil {
			return doc, fmt.Errorf("no EXP-006B model output is available for this document")
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT field_name,COALESCE(predicted_raw_value,''),COALESCE(predicted_normalized_value,''),page_number,COALESCE(evidence_text,'') FROM extraction_experiment_predictions WHERE run_id=? AND document_id=? AND predicted_state='PRESENT'`, runID, documentID)
	if err != nil {
		return doc, err
	}
	defer rows.Close()
	for rows.Next() {
		var name, raw, normalized, evidence string
		var page *int
		if err := rows.Scan(&name, &raw, &normalized, &page, &evidence); err != nil {
			return doc, err
		}
		value := strings.TrimSpace(normalized)
		if value == "" {
			value = strings.TrimSpace(raw)
		}
		if value == "" {
			continue
		}
		doc.Fields[name] = reconciliationField{Name: name, Value: value, RawValue: raw, PageNumber: page, Evidence: evidence}
	}
	return doc, nil
}

func buildEOBBillComparisons(eob, bill reconciliationDocument) []reconciliationComparison {
	out := []reconciliationComparison{}
	out = append(out, compareTextField("provider_name", "Provider", "IDENTITY", eob, bill, []string{"provider_name"}, []string{"provider_name"}))
	out = append(out, compareDateField("service_date", "Service date", "SERVICE", eob, bill, []string{"service_date"}, []string{"service_date"}))
	out = append(out, compareMoneyField("billed_amount", "Billed amount vs total charges", "FINANCIAL", eob, bill, []string{"amount_billed", "billed_amount"}, []string{"total_charges", "amount_billed", "charges"}))
	out = append(out, compareMoneyField("insurance_payment", "Plan paid vs insurance payment", "FINANCIAL", eob, bill, []string{"plan_paid", "insurance_payment"}, []string{"insurance_payment", "insurance_payments", "plan_paid"}))
	out = append(out, compareMoneyField("patient_balance", "Patient responsibility vs bill balance", "FINANCIAL", eob, bill, []string{"patient_responsibility", "patient_owes"}, []string{"balance_due", "amount_due", "patient_responsibility"}))
	return out
}

func firstField(doc reconciliationDocument, names []string) (reconciliationField, bool) {
	for _, name := range names {
		if f, ok := doc.Fields[name]; ok && strings.TrimSpace(f.Value) != "" {
			return f, true
		}
	}
	return reconciliationField{}, false
}

func compareTextField(key, label, category string, eob, bill reconciliationDocument, eobNames, billNames []string) reconciliationComparison {
	ef, eok := firstField(eob, eobNames)
	bf, bok := firstField(bill, billNames)
	cmp := baseComparison(key, label, category, ef, bf, eok, bok)
	if !eok || !bok {
		cmp.Status = "INSUFFICIENT_INFORMATION"
		cmp.Rationale = "The field is not available on both documents."
		return cmp
	}
	score := tokenSimilarity(ef.Value, bf.Value)
	if score >= 0.72 {
		cmp.Status = "MATCH"
		cmp.Rationale = fmt.Sprintf("Normalized provider names are substantially similar (token similarity %.0f%%).", score*100)
	} else {
		cmp.Status = "MISMATCH"
		cmp.Rationale = fmt.Sprintf("Provider names differ materially (token similarity %.0f%%).", score*100)
	}
	return cmp
}

func compareDateField(key, label, category string, eob, bill reconciliationDocument, eobNames, billNames []string) reconciliationComparison {
	ef, eok := firstField(eob, eobNames)
	bf, bok := firstField(bill, billNames)
	cmp := baseComparison(key, label, category, ef, bf, eok, bok)
	if !eok || !bok {
		cmp.Status = "INSUFFICIENT_INFORMATION"
		cmp.Rationale = "A service date is not available on both documents."
		return cmp
	}
	ed, eerr := parseDateValue(ef.Value)
	bd, berr := parseDateValue(bf.Value)
	if eerr != nil || berr != nil {
		cmp.Status = "INSUFFICIENT_INFORMATION"
		cmp.Rationale = "At least one service-date value could not be normalized safely."
		return cmp
	}
	if ed.Equal(bd) {
		cmp.Status = "MATCH"
		cmp.Rationale = "Service dates match exactly."
	} else {
		cmp.Status = "MISMATCH"
		cmp.Rationale = fmt.Sprintf("Service dates differ: %s vs %s.", ed.Format("2006-01-02"), bd.Format("2006-01-02"))
	}
	return cmp
}

func compareMoneyField(key, label, category string, eob, bill reconciliationDocument, eobNames, billNames []string) reconciliationComparison {
	ef, eok := firstField(eob, eobNames)
	bf, bok := firstField(bill, billNames)
	cmp := baseComparison(key, label, category, ef, bf, eok, bok)
	if !eok || !bok {
		cmp.Status = "INSUFFICIENT_INFORMATION"
		cmp.Rationale = "A comparable monetary value is not available on both documents."
		return cmp
	}
	ev, eerr := parseMoney(ef.Value)
	bv, berr := parseMoney(bf.Value)
	if eerr != nil || berr != nil {
		cmp.Status = "INSUFFICIENT_INFORMATION"
		cmp.Rationale = "At least one monetary value could not be normalized safely."
		return cmp
	}
	d := math.Round((bv-ev)*100) / 100
	cmp.Difference = &d
	if math.Abs(d) <= 0.01 {
		cmp.Status = "MATCH"
		cmp.Rationale = "The monetary values match to the cent."
	} else {
		cmp.Status = "MISMATCH"
		cmp.Rationale = fmt.Sprintf("The medical-bill value differs from the EOB by $%.2f.", d)
	}
	return cmp
}

func baseComparison(key, label, category string, ef, bf reconciliationField, eok, bok bool) reconciliationComparison {
	cmp := reconciliationComparison{Key: key, Label: label, Category: category, Status: "INSUFFICIENT_INFORMATION"}
	if eok {
		cmp.EOBField = ef.Name
		cmp.EOBValue = ef.Value
		cmp.EOBPage = ef.PageNumber
		cmp.EOBEvidence = ef.Evidence
	}
	if bok {
		cmp.BillField = bf.Name
		cmp.BillValue = bf.Value
		cmp.BillPage = bf.PageNumber
		cmp.BillEvidence = bf.Evidence
	}
	return cmp
}

func determinePairStatus(comparisons []reconciliationComparison) string {
	strongMatches := 0
	strongMismatches := 0
	observed := 0
	for _, key := range []string{"provider_name", "service_date", "billed_amount"} {
		for _, cmp := range comparisons {
			if cmp.Key != key {
				continue
			}
			if cmp.Status == "MATCH" {
				strongMatches++
				observed++
			}
			if cmp.Status == "MISMATCH" {
				strongMismatches++
				observed++
			}
		}
	}
	if observed < 2 {
		return "INSUFFICIENT_INFORMATION"
	}
	if strongMatches >= 2 && strongMismatches == 0 {
		return "LIKELY_SAME_EPISODE"
	}
	if strongMatches >= 2 {
		return "POSSIBLE_MATCH"
	}
	if strongMismatches >= 2 {
		return "UNLIKELY_MATCH"
	}
	return "POSSIBLE_MATCH"
}

func determineReconciliationOutcome(pairStatus string, comparisons []reconciliationComparison) (string, string) {
	if pairStatus == "UNLIKELY_MATCH" {
		return "INSUFFICIENT_INFORMATION", "The documents do not appear to describe the same episode strongly enough for a financial reconciliation."
	}
	if pairStatus == "INSUFFICIENT_INFORMATION" {
		return "INSUFFICIENT_INFORMATION", "There is not enough shared episode information to reconcile these documents safely."
	}
	financialObserved := 0
	mismatches := 0
	for _, cmp := range comparisons {
		if cmp.Category != "FINANCIAL" {
			continue
		}
		if cmp.Status == "MATCH" || cmp.Status == "MISMATCH" {
			financialObserved++
		}
		if cmp.Status == "MISMATCH" {
			mismatches++
		}
	}
	if financialObserved < 2 {
		return "INSUFFICIENT_INFORMATION", "The documents may describe the same episode, but too few comparable financial fields are available for a reliable reconciliation."
	}
	if mismatches > 0 {
		return "MISMATCH", fmt.Sprintf("The documents appear related, but %d comparable financial field(s) do not agree. Review the EOB and provider bill before relying on the balance.", mismatches)
	}
	return "CONSISTENT", "The documents appear to describe the same episode and the available comparable financial fields agree. This is an administrative consistency result, not a coverage or legal determination."
}

func parseMoney(v string) (float64, error) {
	cleaned := strings.TrimSpace(v)
	cleaned = strings.ReplaceAll(cleaned, "$", "")
	cleaned = strings.ReplaceAll(cleaned, ",", "")
	cleaned = strings.TrimSpace(cleaned)
	re := regexp.MustCompile(`[-+]?\d+(?:\.\d+)?`)
	m := re.FindString(cleaned)
	if m == "" {
		return 0, fmt.Errorf("no amount")
	}
	return strconv.ParseFloat(m, 64)
}

func parseDateValue(v string) (time.Time, error) {
	value := strings.TrimSpace(v)
	layouts := []string{"2006-01-02", "01/02/2006", "1/2/2006", "01-02-2006", "Jan 2, 2006", "January 2, 2006", "2006/01/02"}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, value); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported date")
}

func tokenSimilarity(a, b string) float64 {
	ta := tokenSet(a)
	tb := tokenSet(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	inter := 0
	union := map[string]bool{}
	for k := range ta {
		union[k] = true
		if tb[k] {
			inter++
		}
	}
	for k := range tb {
		union[k] = true
	}
	return float64(inter) / float64(len(union))
}

func tokenSet(s string) map[string]bool {
	s = strings.ToLower(s)
	b := strings.Builder{}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	stop := map[string]bool{"the": true, "of": true, "and": true, "inc": true, "llc": true, "corp": true, "corporation": true, "medical": false}
	out := map[string]bool{}
	for _, p := range strings.Fields(b.String()) {
		if len(p) < 2 || stop[p] {
			continue
		}
		out[p] = true
	}
	return out
}

func sortComparisons(c []reconciliationComparison) {
	sort.SliceStable(c, func(i, j int) bool { return c[i].Key < c[j].Key })
}
