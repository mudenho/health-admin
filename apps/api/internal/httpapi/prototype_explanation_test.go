package httpapi

import (
	"strings"
	"testing"
)

func demoComparisonFixture() []reconciliationComparison {
	return []reconciliationComparison{
		{Key: "provider_name", Category: "IDENTITY", Label: "Provider", EOBValue: "Redwood Dermatology", BillValue: "Redwood Dermatology", Status: "MATCH"},
		{Key: "service_date", Category: "SERVICE", Label: "Service date", EOBValue: "2026-01-12", BillValue: "2026-01-12", Status: "MATCH"},
		{Key: "patient_balance", Category: "FINANCIAL", Label: "Patient responsibility vs bill balance", EOBValue: "210.00", BillValue: "210.00", Status: "MATCH"},
		{Key: "bill_ledger_equation", Category: "FINANCIAL", Label: "Bill ledger", BillValue: "210.00", BillEvidence: "Derived balance 210.00 = billed 350.00 - |adjustments -140.00| - |insurance payment 0.00|.", Status: "MATCH"},
	}
}
func TestPrototypeExplanationContext(t *testing.T) {
	x := prototypeExplanationCase("run", "TST-001", "LIKELY_SAME_EPISODE", "CONSISTENT", demoComparisonFixture())
	if x.Context.Status != "CONSISTENT" || len(x.Context.Facts) != 6 {
		t.Fatalf("unexpected context: %+v", x)
	}
	out := deterministicExplanation(x)
	if !strings.Contains(renderExplanation(out), "210.00") || evaluateExplanation(x, out).RequiredFactCoverage != 1 {
		t.Fatal("missing balance evidence")
	}
	if err := validatePrototypeExplanation(x, &out); err != nil {
		t.Fatal(err)
	}
}
func TestPrototypeExplanationAbstainsOnUnmatchedBill(t *testing.T) {
	for _, pair := range []string{"UNLIKELY_MATCH", "INSUFFICIENT_INFORMATION"} {
		x := prototypeExplanationCase("run", "TST-008", pair, "INSUFFICIENT_INFORMATION", demoComparisonFixture())
		if len(x.Context.Facts) != 2 || x.AllowedActionIDs[0] != "action.find_match" {
			t.Fatalf("unmatched bill leaked financial facts: %+v", x)
		}
		if pair == "UNLIKELY_MATCH" && x.Context.Status != "NO_MATCH" {
			t.Fatal("missing no-match status")
		}
	}
}
func TestPrototypeExplanationGroundingGuard(t *testing.T) {
	x := prototypeExplanationCase("run", "TST-001", "LIKELY_SAME_EPISODE", "CONSISTENT", demoComparisonFixture())
	for _, tc := range []struct {
		name      string
		change    func(*explanationOutput)
		wantError bool
	}{
		{"canonical action", func(o *explanationOutput) { o.NextSteps[0].Text = "Invented action" }, false},
		{"equivalent money and date formats", func(o *explanationOutput) { o.Summary = "The January 12, 2026 records list $210." }, false},
		{"invented amount", func(o *explanationOutput) { o.Summary = "The bill lists $999." }, true},
		{"unknown action", func(o *explanationOutput) { o.NextSteps[0].ActionID = "unknown" }, true},
		{"missing action", func(o *explanationOutput) { o.NextSteps = nil }, true},
		{"unknown evidence", func(o *explanationOutput) { o.KeyPoints[0].EvidenceIDs = []string{"unknown"} }, true},
		{"missing required fact", func(o *explanationOutput) { o.KeyPoints = o.KeyPoints[:2] }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := deterministicExplanation(x)
			tc.change(&out)
			err := validatePrototypeExplanation(x, &out)
			if (err != nil) != tc.wantError {
				t.Fatalf("unexpected error: %v", err)
			}
			if err == nil && out.NextSteps[0].Text != x.Context.Actions[0].Text {
				t.Fatal("action was not canonicalized")
			}
		})
	}
}
func TestPrototypeMissingFinancialEvidenceIncluded(t *testing.T) {
	x := prototypeExplanationCase("run", "TST-006", "POSSIBLE_MATCH", "INSUFFICIENT_INFORMATION", []reconciliationComparison{{Key: "patient_balance", Category: "FINANCIAL", Label: "Balance", Status: "INSUFFICIENT_INFORMATION", Rationale: "A comparable monetary value is not available on both documents."}})
	if len(x.RequiredFactIDs) != 3 || !strings.Contains(x.Context.Facts[2].Value, "INSUFFICIENT INFORMATION") {
		t.Fatalf("missing status evidence: %+v", x)
	}
}
