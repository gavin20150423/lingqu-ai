package core

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

func purchaseRequest() SelectRequest {
	a, b := baseCandidate("a"), baseCandidate("b")
	a.CostCNYPerOfficialUSD = floatPtr(.02)
	b.CostCNYPerOfficialUSD = floatPtr(.10)
	a.Metrics5m = WindowMetrics{Requests: 40, Successes: 40}
	b.Metrics5m = a.Metrics5m
	req := baseRequest(a, b)
	req.Policy.DispatchStrategy = DispatchStrategyCostFirst
	return req
}

func purchaseQuotes(bids map[string]TokenPurchase) PurchaseLookup {
	return func(_, _, _, id string) (TokenPurchase, bool) {
		q, ok := bids[id]
		return q, ok
	}
}

func TestPilotPurchaseStrategyIsolation(t *testing.T) {
	req := purchaseRequest()
	legacy := SelectChannel(req)
	if legacy.AccountID != "a" {
		t.Fatalf("unexpected coefficient baseline: %+v", legacy)
	}
	quotes := purchaseQuotes(map[string]TokenPurchase{
		"a": {Input: 8e-6, Output: 10e-6},
		"b": {Input: 4e-6, Output: 5e-6},
	})
	req.PurchaseLookup = quotes
	got := SelectChannel(req)
	if got.AccountID != "b" || len(got.Details.Purchases) != 2 || got.Details.Scores[0].Components.CostPenalty != 0 {
		t.Fatalf("purchase cost not used: %+v", got)
	}
	if _, err := json.Marshal(req); err != nil {
		t.Fatalf("lookup must not enter the wire format: %v", err)
	}
	req.PurchaseLookup = nil
	if !reflect.DeepEqual(legacy, SelectChannel(req)) || req.Candidates[1].purchaseRatio != 0 || *req.Candidates[1].CostCNYPerOfficialUSD != .10 {
		t.Fatal("mutated the shared snapshot")
	}
	for _, strategy := range []DispatchStrategy{DispatchStrategyStableFirst, DispatchStrategyBalanced} {
		req.Policy.DispatchStrategy = strategy
		req.PurchaseLookup = nil
		want := SelectChannel(req)
		req.PurchaseLookup = quotes
		if !reflect.DeepEqual(want, SelectChannel(req)) {
			t.Fatalf("%s changed after adding purchase quotes", strategy)
		}
	}
}

func TestPilotPurchaseFallbackIsAtomic(t *testing.T) {
	req := purchaseRequest()
	want := SelectChannel(req)
	for name, q := range map[string]TokenPurchase{
		"missing":        {},
		"crossed":        {Input: 1e-6, Output: 12e-6, CacheRead: floatPtr(1e-6)},
		"cache conflict": {Input: 1e-6, Output: 2e-6, CacheRead: floatPtr(4e-6)},
		"cache missing":  {Input: 1e-6, Output: 2e-6},
		"invalid":        {Input: math.Inf(1), Output: 1e-6, CacheRead: floatPtr(1e-6)},
	} {
		t.Run(name, func(t *testing.T) {
			quotes := map[string]TokenPurchase{"a": {Input: 8e-6, Output: 10e-6, CacheRead: floatPtr(2e-6)}}
			if name != "missing" {
				quotes["b"] = q
			}
			req.PurchaseLookup = purchaseQuotes(quotes)
			if got := SelectChannel(req); !reflect.DeepEqual(want, got) {
				t.Fatalf("partial cost override: %+v", got)
			}
		})
	}
}

func TestPilotPurchaseAfterCapacityAndQuality(t *testing.T) {
	req := purchaseRequest()
	c := req.Candidates[0]
	c.AccountID = "c"
	c.Inflight = c.MaxConcurrency
	req.Candidates = append(req.Candidates, c)
	req.PurchaseLookup = purchaseQuotes(map[string]TokenPurchase{
		"a": {Input: 4e-6, Output: 8e-6},
		"b": {Input: 1e-6, Output: 2e-6},
	})
	if got := SelectChannel(req); got.AccountID != "b" || len(got.Details.Purchases) != 2 {
		t.Fatalf("full account should not enter price comparison: %+v", got)
	}
	req.Candidates[2].Inflight = 0
	req.LeaseExcludedAccountIDs = map[string]struct{}{"c": {}}
	if got := SelectChannel(req); got.AccountID != "b" {
		t.Fatalf("lease exclusion should not block comparison: %+v", got)
	}
	req.Candidates[1].ManualPriority = -180
	if got := SelectChannel(req); got.AccountID != "a" || len(got.Details.Purchases) != 2 {
		t.Fatalf("lower quality tier bypassed a healthy peer: %+v", got)
	}
	req.Candidates[1].ManualPriority = 0
	req.Candidates[1].Metrics5m = WindowMetrics{Requests: 40, Successes: 37, Failures: 3}
	if got := SelectChannel(req); got.AccountID != "a" || got.Details.HealthGrades["b"] == CandidateHealthHealthy {
		t.Fatalf("cheap degraded peer bypassed the sole healthy candidate: %+v", got)
	}
}
