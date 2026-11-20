package httpapi

import (
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
)

const reconciliationSchemaVersion = "health-admin-reconciliation-schema-v1"
const episodePairingVersion = "episode_pairing_v2_canonical"
const reconciliationRulesVersion = "eob_bill_reconciliation_v4_signed_reductions"

type reconciliationCanonicalField struct {
	CanonicalName string   `json:"canonical_name"`
	Category      string   `json:"category"`
	DocumentTypes []string `json:"document_types"`
	Aliases       []string `json:"aliases"`
}

var reconciliationCanonicalFields = []reconciliationCanonicalField{
	{"provider_name", "IDENTITY", []string{"EOB", "MEDICAL_BILL"}, []string{"provider_name", "billing_provider", "facility_name", "rendering_provider", "service_provider", "healthcare_provider", "provider", "hospital_name", "professional_provider", "provider_1", "rendering_provider_*"}},
	{"patient_name", "IDENTITY", []string{"EOB", "MEDICAL_BILL"}, []string{"patient_name", "member_name", "subscriber_name", "patient", "member"}},
	{"member_id", "IDENTITY", []string{"EOB", "MEDICAL_BILL"}, []string{"member_id", "member_number", "member_identifier", "subscriber_id", "patient_id", "insured_id"}},
	{"service_date", "SERVICE", []string{"EOB", "MEDICAL_BILL"}, []string{"service_date", "date_of_service", "date_of_care", "service_from", "service_date_from", "dates_of_service", "dos", "service_date_range", "service_date_start", "last_service_date", "service_date_*"}},
	{"claim_number", "SERVICE", []string{"EOB", "MEDICAL_BILL"}, []string{"claim_number", "claim_id", "claim_no", "claim_identifier"}},
	{"billed_amount", "FINANCIAL", []string{"EOB", "MEDICAL_BILL"}, []string{"billed_amount", "amount_billed", "total_charges", "provider_charges", "charged_amount", "charges", "total_amount", "total_provider_charged", "claim_amount", "professional_charge"}},
	{"allowed_amount", "FINANCIAL", []string{"EOB"}, []string{"allowed_amount", "allowed_charge", "allowed_charges", "negotiated_amount", "eligible_amount"}},
	{"plan_paid", "FINANCIAL", []string{"EOB"}, []string{"plan_paid", "paid_by_plan", "plan_payment", "insurer_payment", "insurance_payment", "amount_paid_by_plan", "health_plan_paid"}},
	{"patient_responsibility", "FINANCIAL", []string{"EOB"}, []string{"patient_responsibility", "patient_owes", "member_responsibility", "your_cost", "your_responsibility", "amount_you_owe"}},
	{"insurance_payment", "FINANCIAL", []string{"MEDICAL_BILL"}, []string{"insurance_payment", "insurance_payments", "insurer_payment", "insurance_paid", "plan_paid", "payer_payment", "professional_insurance_payment"}},
	{"adjustments", "FINANCIAL", []string{"MEDICAL_BILL"}, []string{"adjustments", "insurance_adjustment", "insurance_adjustments", "contractual_adjustment", "discounts_adjustments"}},
	{"balance_due", "FINANCIAL", []string{"MEDICAL_BILL"}, []string{"balance_due", "amount_due", "patient_responsibility", "current_balance", "total_due", "patient_balance", "total_balance_due", "professional_balance_due", "hospital_amount_due", "account_balance"}},
}

func canonicalFieldApplies(def reconciliationCanonicalField, documentType string) bool {
	for _, t := range def.DocumentTypes {
		if t == documentType {
			return true
		}
	}
	return false
}

// applyCanonicalReconciliationFields preserves every original field key and adds
// canonical keys that point back to the exact original annotation/prediction used.
// Alias order is deliberate: the canonical spelling is preferred, followed by
// progressively broader synonyms.
func applyCanonicalReconciliationFields(doc reconciliationDocument) reconciliationDocument {
	if doc.Fields == nil {
		doc.Fields = map[string]reconciliationField{}
	}
	for _, def := range reconciliationCanonicalFields {
		if !canonicalFieldApplies(def, doc.Type) {
			continue
		}
		if existing, ok := doc.Fields[def.CanonicalName]; ok && strings.TrimSpace(existing.Value) != "" {
			continue
		}
		for _, alias := range def.Aliases {
			if f, ok := reconciliationFieldByAlias(doc.Fields, alias); ok {
				doc.Fields[def.CanonicalName] = f
				break
			}
		}
	}
	return doc
}

func reconciliationFieldByAlias(fields map[string]reconciliationField, alias string) (reconciliationField, bool) {
	if !strings.HasSuffix(alias, "*") {
		f, ok := fields[alias]
		return f, ok && strings.TrimSpace(f.Value) != ""
	}
	prefix := strings.TrimSuffix(alias, "*")
	keys := make([]string, 0)
	for key, f := range fields {
		if strings.HasPrefix(key, prefix) && strings.TrimSpace(f.Value) != "" {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return reconciliationField{}, false
	}
	sort.Strings(keys)
	return fields[keys[0]], true
}

func (s *Server) getReconciliationCanonicalSchema(c *gin.Context) {
	fields := append([]reconciliationCanonicalField(nil), reconciliationCanonicalFields...)
	sort.SliceStable(fields, func(i, j int) bool {
		if fields[i].Category != fields[j].Category {
			return fields[i].Category < fields[j].Category
		}
		return fields[i].CanonicalName < fields[j].CanonicalName
	})
	c.JSON(200, gin.H{
		"schema_version":         reconciliationSchemaVersion,
		"pairing_version":        episodePairingVersion,
		"reconciliation_version": reconciliationRulesVersion,
		"fields":                 fields,
	})
}
