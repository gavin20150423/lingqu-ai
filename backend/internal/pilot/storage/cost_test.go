package storage

import "testing"

func TestCalculateEffectiveGroupCost(t *testing.T) {
	got := CalculateEffectiveGroupCost([]CostUsageEntry{
		{AccountID: "A", OfficialUSD: 100, CostCNYPerOfficialUSD: 0.10},
		{AccountID: "B", OfficialUSD: 80, CostCNYPerOfficialUSD: 0.08},
		{AccountID: "C", OfficialUSD: 60, CostCNYPerOfficialUSD: 0.06},
	})

	if got.OfficialUSD != 240 {
		t.Fatalf("official usd = %f", got.OfficialUSD)
	}
	if got.CostCNYPerOfficialUSD != "0.0833" {
		t.Fatalf("cost = %q, want 0.0833", got.CostCNYPerOfficialUSD)
	}
}

func TestCalculateEffectiveGroupCostNoUsage(t *testing.T) {
	got := CalculateEffectiveGroupCost([]CostUsageEntry{{AccountID: "A", OfficialUSD: 0, CostCNYPerOfficialUSD: 0.1}})
	if got.CostCNYPerOfficialUSD != "" {
		t.Fatalf("cost = %q, want empty", got.CostCNYPerOfficialUSD)
	}
}
