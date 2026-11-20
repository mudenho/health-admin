package httpapi

import "testing"

func TestDeterministicExplanationGrounding(t *testing.T) {
	x := explanationCase{
		ID:      "case-1",
		CaseKey: "CASE-1",
		Scope:   "CASE",
		Context: explanationContext{
			DocumentType: "EOB_BILL_CASE",
			Status:       "MISMATCH",
			Facts: []explanationFact{
				{ID: "case.pair", Label: "Episode relationship", Value: "Likely same episode", Source: "pairing"},
				{ID: "financial.eob_responsibility", Label: "EOB patient responsibility", Value: "$120.00", Source: "EOB"},
				{ID: "financial.bill_balance", Label: "Bill balance", Value: "$220.00", Source: "bill"},
				{ID: "financial.difference", Label: "Observed difference", Value: "$100.00", Source: "reconciliation"},
				{ID: "case.outcome", Label: "Outcome", Value: "The bill is $100.00 higher than the EOB responsibility.", Source: "reconciliation"},
			},
			Actions: []explanationAction{{ID: "action.contact_provider", Text: "Contact the provider billing office about the difference."}},
		},
		RequiredFactIDs:  []string{"case.pair", "financial.eob_responsibility", "financial.bill_balance", "financial.difference", "case.outcome"},
		AllowedActionIDs: []string{"action.contact_provider"},
	}
	out := deterministicExplanation(x)
	m := evaluateExplanation(x, out)
	if m.EvidenceSupportRate != 1 {
		t.Fatalf("support rate = %v, want 1", m.EvidenceSupportRate)
	}
	if m.RequiredFactCoverage != 1 {
		t.Fatalf("coverage = %v, want 1", m.RequiredFactCoverage)
	}
	if m.UnsupportedClaimRate != 0 {
		t.Fatalf("unsupported rate = %v, want 0", m.UnsupportedClaimRate)
	}
	if m.NumericGroundingRate != 1 {
		t.Fatalf("numeric grounding = %v, want 1", m.NumericGroundingRate)
	}
}

func TestNumericGroundingDetectsInventedAmount(t *testing.T) {
	x := explanationCase{
		Context:         explanationContext{Facts: []explanationFact{{ID: "amount", Label: "Amount", Value: "$120.00", Source: "doc"}}},
		RequiredFactIDs: []string{"amount"},
	}
	out := explanationOutput{
		Headline:  "Summary",
		Summary:   "The document lists $999.00.",
		KeyPoints: []explanationClaim{{Text: "Amount: $120.00", EvidenceIDs: []string{"amount"}}},
	}
	m := evaluateExplanation(x, out)
	if m.NumericGroundingRate >= 1 {
		t.Fatalf("numeric grounding = %v, expected less than 1 for invented amount", m.NumericGroundingRate)
	}
}
