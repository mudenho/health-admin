package httpapi

import (
	"encoding/json"
	"testing"

	"health-admin/apps/api/internal/intelligence"
)

func TestReconciliationRulesV4FrozenE2EScenarios(t *testing.T) {
	tests := []struct {
		name     string
		pair     string
		eob      map[string]string
		bill     map[string]string
		expected string
	}{
		{
			name:     "E2E-001 consistent",
			pair:     "LIKELY_SAME_EPISODE",
			eob:      map[string]string{"provider_name": "Summit Health Center", "service_date": "2026-05-01", "billed_amount": "1200.00", "allowed_amount": "800.00", "plan_paid": "600.00", "patient_responsibility": "200.00"},
			bill:     map[string]string{"provider_name": "Summit Health Center", "service_date": "2026-05-01", "billed_amount": "1200.00", "insurance_payment": "-600.00", "adjustments": "-400.00", "balance_due": "200.00"},
			expected: "CONSISTENT",
		},
		{
			name:     "E2E-002 balance mismatch",
			pair:     "LIKELY_SAME_EPISODE",
			eob:      map[string]string{"provider_name": "Valley Orthopedics", "service_date": "2026-06-14", "billed_amount": "850.00", "allowed_amount": "600.00", "plan_paid": "480.00", "patient_responsibility": "120.00"},
			bill:     map[string]string{"provider_name": "Valley Orthopedics Clinic", "service_date": "2026-06-14", "billed_amount": "850.00", "insurance_payment": "-480.00", "adjustments": "-250.00", "balance_due": "220.00"},
			expected: "MISMATCH",
		},
		{
			name:     "E2E-003 near date finances consistent",
			pair:     "LIKELY_SAME_EPISODE",
			eob:      map[string]string{"provider_name": "Mercy Medical Group", "service_date": "2026-07-10", "billed_amount": "500.00", "allowed_amount": "350.00", "plan_paid": "280.00", "patient_responsibility": "70.00"},
			bill:     map[string]string{"provider_name": "Mercy Medical Group - Riverside", "service_date": "2026-07-11", "billed_amount": "500.00", "insurance_payment": "-280.00", "adjustments": "-150.00", "balance_due": "70.00"},
			expected: "CONSISTENT",
		},
		{
			name:     "E2E-004 no match abstains",
			pair:     "UNLIKELY_MATCH",
			eob:      map[string]string{"provider_name": "Cedar Imaging Center", "service_date": "2026-08-20", "billed_amount": "900.00", "allowed_amount": "600.00", "plan_paid": "450.00", "patient_responsibility": "150.00"},
			bill:     map[string]string{"provider_name": "Cedar Imaging Center", "service_date": "2026-09-30", "billed_amount": "900.00", "insurance_payment": "-600.00", "adjustments": "-150.00", "balance_due": "150.00"},
			expected: "INSUFFICIENT_INFORMATION",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			eob := benchmarkReconciliationDocument("eob", "eob.pdf", "EOB", tc.eob)
			bill := benchmarkReconciliationDocument("bill", "bill.pdf", "MEDICAL_BILL", tc.bill)
			actual, _ := determineReconciliationOutcome(tc.pair, buildEOBBillComparisons(eob, bill))
			if actual != tc.expected {
				t.Fatalf("outcome = %s, want %s", actual, tc.expected)
			}
		})
	}
}

func TestReconciliationRulesV4StoredPredictionRoundTrip(t *testing.T) {
	predictions := []intelligence.TextExtractionPrediction{
		{FieldName: "billed_amount", PredictedState: "PRESENT", RawValue: "$1,200.00", NormalizedValue: "1200.00"},
		{FieldName: "insurance_payment", PredictedState: "PRESENT", RawValue: "-$600.00", NormalizedValue: "-600.00"},
		{FieldName: "adjustments", PredictedState: "PRESENT", RawValue: "-$400.00", NormalizedValue: "-400.00"},
		{FieldName: "balance_due", PredictedState: "PRESENT", RawValue: "$200.00", NormalizedValue: "200.00"},
	}
	stored := canonicalFieldsFromPredictions(predictions)
	raw, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	reloaded := map[string]reconciliationField{}
	if err := json.Unmarshal(raw, &reloaded); err != nil {
		t.Fatal(err)
	}

	eob := benchmarkReconciliationDocument("eob", "eob.pdf", "EOB", map[string]string{
		"billed_amount": "1200.00", "allowed_amount": "800.00", "plan_paid": "600.00", "patient_responsibility": "200.00",
	})
	bill := applyCanonicalReconciliationFields(reconciliationDocument{ID: "bill", Filename: "bill.pdf", Type: "MEDICAL_BILL", Fields: reloaded})
	actual, _ := determineReconciliationOutcome("LIKELY_SAME_EPISODE", buildEOBBillComparisons(eob, bill))
	if actual != "CONSISTENT" {
		t.Fatalf("stored prediction round trip outcome = %s, want CONSISTENT", actual)
	}
}

func TestReconciliationRulesV4AcceptsPositiveOrNegativeProviderReductionSigns(t *testing.T) {
	eob := benchmarkReconciliationDocument("eob", "eob.pdf", "EOB", map[string]string{
		"billed_amount": "1200.00", "allowed_amount": "800.00", "plan_paid": "600.00", "patient_responsibility": "200.00",
	})
	for _, tc := range []struct {
		name        string
		payment     string
		adjustments string
	}{
		{name: "negative credits", payment: "-600.00", adjustments: "-400.00"},
		{name: "positive reductions", payment: "600.00", adjustments: "400.00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bill := benchmarkReconciliationDocument("bill", "bill.pdf", "MEDICAL_BILL", map[string]string{
				"billed_amount": "1200.00", "insurance_payment": tc.payment, "adjustments": tc.adjustments, "balance_due": "200.00",
			})
			actual, _ := determineReconciliationOutcome("LIKELY_SAME_EPISODE", buildEOBBillComparisons(eob, bill))
			if actual != "CONSISTENT" {
				t.Fatalf("outcome = %s, want CONSISTENT", actual)
			}
		})
	}
}
