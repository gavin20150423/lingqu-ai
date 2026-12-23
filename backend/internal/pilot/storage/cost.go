package storage

import "fmt"

type CostUsageEntry struct {
	AccountID             string
	OfficialUSD           float64
	CostCNYPerOfficialUSD float64
}

type EffectiveGroupCost struct {
	OfficialUSD           float64
	TotalCNY              float64
	CostCNYPerOfficialUSD string
}

func CalculateEffectiveGroupCost(entries []CostUsageEntry) EffectiveGroupCost {
	var officialUSD float64
	var totalCNY float64
	for _, entry := range entries {
		if entry.OfficialUSD <= 0 {
			continue
		}
		cost := entry.CostCNYPerOfficialUSD
		if cost < 0 {
			cost = 0
		}
		officialUSD += entry.OfficialUSD
		totalCNY += entry.OfficialUSD * cost
	}
	if officialUSD == 0 {
		return EffectiveGroupCost{}
	}
	return EffectiveGroupCost{
		OfficialUSD:           officialUSD,
		TotalCNY:              totalCNY,
		CostCNYPerOfficialUSD: fmt.Sprintf("%.4f", totalCNY/officialUSD),
	}
}
