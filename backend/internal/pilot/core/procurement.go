package core

import (
	"context"
	"math"
	"slices"
)

// Prices are per token, after account and time multipliers. An absent cache
// dimension is distinct from an explicitly free one.
type TokenPurchase struct {
	Input         float64  `json:"input"`
	Output        float64  `json:"output"`
	CacheRead     *float64 `json:"cacheRead,omitempty"`
	CacheWrite    *float64 `json:"cacheWrite,omitempty"`
	CacheWrite1h  *float64 `json:"cacheWrite1h,omitempty"`
	CacheWrite12h *float64 `json:"cacheWrite12h,omitempty"`
}

// Only the private in-process transport can carry a lookup. Do not let the
// dispatch API supply prices or change pricing rules.
type PurchaseLookup func(groupID, platform, model, accountID string) (TokenPurchase, bool)
type purchaseLookupKey struct{}

func WithPurchaseLookup(ctx context.Context, lookup PurchaseLookup) context.Context {
	if lookup == nil {
		return ctx
	}
	return context.WithValue(ctx, purchaseLookupKey{}, lookup)
}

func PurchaseLookupFromContext(ctx context.Context) PurchaseLookup {
	lookup, _ := ctx.Value(purchaseLookupKey{}).(PurchaseLookup)
	return lookup
}

func purchaseQualityCohort(req SelectRequest, healthy []scoredCandidate) []scoredCandidate {
	best := qualityScore(healthy[0].score)
	for _, item := range healthy[1:] {
		best = math.Max(best, qualityScore(item.score))
	}
	return qualityCohort(healthy, best, req.tuning().CostFirstBandQualityGap)
}

type tokenPrices [6]float64

func (p TokenPurchase) prices() (tokenPrices, bool) {
	prices := tokenPrices{p.Input, p.Output, -1, -1, -1, -1}
	for i, part := range []*float64{p.CacheRead, p.CacheWrite, p.CacheWrite1h, p.CacheWrite12h} {
		if part != nil {
			if *part < 0 {
				return tokenPrices{}, false
			}
			prices[i+2] = *part
		}
	}
	for _, value := range prices {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return tokenPrices{}, false
		}
	}
	return prices, p.Input > 0 && p.Output > 0
}

// If the token mix is unknown, a price is cheaper only when no dimension
// costs more. Validate the entire filtered pool (including exploration) before
// changing even one score. A missing, crossed or incomparable bid leaves the
// legacy coefficient path completely intact.
func applyTokenPurchases(req SelectRequest, scored []scoredCandidate, nowMS int64) map[string]TokenPurchase {
	healthy := filterCostFirstHealthyEligible(scored)
	if len(healthy) == 0 || len(scored) < 2 {
		return nil
	}
	cohort := purchaseQualityCohort(req, healthy)
	quotes := make(map[string]TokenPurchase, len(scored))
	bids := make([]tokenPrices, len(scored))
	for i, item := range scored {
		id := item.candidate.AccountID
		q, ok := req.PurchaseLookup(req.GroupID, req.Platform, req.Model, id)
		if !ok {
			return nil
		}
		if bids[i], ok = q.prices(); !ok {
			return nil
		}
		quotes[id] = q
	}
	// Sorting a copy keeps fallback tie-breaking in its original order.
	ordered := slices.Clone(bids)
	slices.SortFunc(ordered, func(a, b tokenPrices) int { return slices.Compare(a[:], b[:]) })
	for i, row := range ordered[1:] {
		for j, value := range row {
			prev := ordered[i][j]
			if value < prev || (prev <= 0 && value != prev) {
				return nil
			}
		}
	}

	// The cheapest healthy peer is the baseline for the relative cost band.
	// Use the worst premium across dimensions, never an assumed token mix.
	base, _ := quotes[cohort[0].candidate.AccountID].prices()
	for _, peer := range cohort[1:] {
		prices, _ := quotes[peer.candidate.AccountID].prices()
		if slices.Compare(prices[:], base[:]) < 0 {
			base = prices
		}
	}
	ratios := make([]float64, len(bids))
	for i, bid := range bids {
		for j, value := range bid {
			if base[j] > 0 {
				ratios[i] = math.Max(ratios[i], value/base[j])
			}
		}
		// 999 is the existing selector's sentinel for an unknown cost.
		if ratios[i] <= 0 || ratios[i] >= 999 {
			return nil
		}
	}
	for i, ratio := range ratios {
		item := &scored[i]
		item.candidate.purchaseRatio = ratio
		score := ScoreChannel(req, item.candidate, nowMS)
		penalty := -maxCostPenaltyScore * clamp(ratio-1, 0, 1)
		score.Total += penalty - score.Components.CostPenalty
		score.Components.CostPenalty = penalty
		if !withinCostFirstCheapestBand(req.tuning(), ratio, 1) {
			score.Total -= score.Components.CacheAffinity
			score.Components.CacheAffinity = 0
		}
		item.score = score
	}
	return quotes
}
