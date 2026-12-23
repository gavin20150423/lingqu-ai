package service

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"
)

type videoSpec struct {
	model, resolution string
}

type videoTariffTable map[videoSpec]VideoTariff

func (s *XiaoVideoService) salePrices(ctx context.Context) (videoTariffTable, error) {
	prices, err := s.ListVideoTariffs(ctx)
	if err != nil {
		return nil, ErrVideoPricingUnavailable.WithCause(err)
	}
	table := make(videoTariffTable, len(prices))
	for _, tariff := range prices {
		table[videoSpec{tariff.Model, tariff.Resolution}] = tariff
	}
	return table, nil
}

// Never fall back to a channel's legacy price, even when the tariff is missing.
func (t videoTariffTable) offered(rules []XiaoVideoPricingRule) []XiaoVideoPricingRule {
	out := make([]XiaoVideoPricingRule, 0, len(rules))
	for _, rule := range rules {
		if _, ok := t[videoSpec{rule.Model, rule.Resolution}]; ok {
			out = append(out, rule)
		}
	}
	return out
}

func supportsVideoSpec(account *Account, model, resolution string) bool {
	rules, err := account.XiaoVideoPricingRules()
	if err != nil {
		return false
	}
	for _, r := range rules {
		if r.Model == model && r.Resolution == resolution {
			return true
		}
	}
	return false
}

type videoRouteKey struct {
	id    int64
	model string
}

// Immediate upstream refusals do not produce terminal jobs. Briefly demote
// that account for this model only. It remains available as a last resort.
type videoRouteHealth struct {
	mu    sync.Mutex
	until map[videoRouteKey]time.Time
}

func (h *videoRouteHealth) record(id int64, model string, failed bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := videoRouteKey{id, model}
	if !failed {
		delete(h.until, key)
		return
	}
	if h.until == nil {
		h.until = make(map[videoRouteKey]time.Time)
	}
	h.until[key] = time.Now().Add(time.Minute)
}

type videoRoute struct {
	account *Account
	cost    *decimal.Decimal
	tier    int
	rate    float64
}

const (
	videoStable = iota
	videoUnproven
	videoDegraded
	videoCooling
)

func videoAccountBefore(a, b *Account) bool {
	if a.Priority != b.Priority {
		return a.Priority < b.Priority
	}
	if (a.LastUsedAt == nil) != (b.LastUsedAt == nil) {
		return a.LastUsedAt == nil
	}
	if a.LastUsedAt != nil && !a.LastUsedAt.Equal(*b.LastUsedAt) {
		return a.LastUsedAt.Before(*b.LastUsedAt)
	}
	return a.ID < b.ID
}

func (s *XiaoVideoService) rankVideoRoutes(ctx context.Context, model string, routes []videoRoute) {
	if len(routes) < 2 {
		return
	}
	ids := make([]int64, len(routes))
	for i := range routes {
		ids[i] = routes[i].account.ID
	}
	stats, err := s.repo.VideoStabilityStats(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "video.stability_unavailable", "model", model, "error", err)
	}
	byID := make(map[int64]VideoStability)
	for _, stat := range stats {
		if stat.Model == model {
			byID[stat.AccountID] = stat
		}
	}
	now := time.Now()
	h := &s.routeHealth
	h.mu.Lock()
	for key, until := range h.until {
		if !now.Before(until) {
			delete(h.until, key)
		}
	}
	for i := range routes {
		r := &routes[i]
		stat := byID[r.account.ID]
		total := stat.Successes + stat.Failures
		if total > 0 {
			r.rate = float64(stat.Successes) / float64(total)
		}
		switch {
		case now.Before(h.until[videoRouteKey{r.account.ID, model}]):
			r.tier = videoCooling
		case total < 10:
			r.tier = videoUnproven
		case r.rate >= 0.95:
			r.tier = videoStable
		default:
			r.tier = videoDegraded
		}
	}
	h.mu.Unlock()
	sort.Slice(routes, func(i, j int) bool {
		a, b := routes[i], routes[j]
		if a.tier != b.tier {
			return a.tier < b.tier
		}
		if a.tier >= videoDegraded && a.rate != b.rate {
			return a.rate > b.rate
		}
		if (a.cost == nil) != (b.cost == nil) {
			return a.cost != nil
		}
		if a.cost != nil && !a.cost.Equal(*b.cost) {
			return a.cost.LessThan(*b.cost)
		}
		return videoAccountBefore(a.account, b.account)
	})
}

// Resolve defaults and the customer charge once. A retry can change the
// supplier, but never the spec, retail unit or reference-video surcharge.
func (s *XiaoVideoService) videoGenerationRoutes(ctx context.Context, owner VideoOwner, meta videoGenerationMeta, fixed int64) ([]videoRoute, videoGenerationMeta, float64, error) {
	var accounts []Account
	if fixed > 0 {
		a, err := s.accountByID(ctx, fixed)
		if err != nil {
			return nil, meta, 0, err
		}
		if !s.accountEligibleForVideo(owner, a, meta.Model) {
			return nil, meta, 0, ErrVideoUpstreamUnavailable
		}
		accounts = []Account{*a}
	} else {
		var err error
		accounts, err = s.videoAccounts(ctx, owner.GroupID, true)
		if err != nil {
			return nil, meta, 0, ErrVideoUpstreamUnavailable.WithCause(err)
		}
		sort.Slice(accounts, func(i, j int) bool { return videoAccountBefore(&accounts[i], &accounts[j]) })
	}
	prices, err := s.salePrices(ctx)
	if err != nil {
		return nil, meta, 0, err
	}
	unavailable := ErrVideoCapacityExhausted
	type option struct {
		a    *Account
		rule XiaoVideoPricingRule
	}
	var options []option
	for i := range accounts {
		a := &accounts[i]
		if !s.accountEligibleForVideo(owner, a, meta.Model) || strings.TrimSpace(a.GetCredential("api_key")) == "" || strings.TrimSpace(a.GetCredential("base_url")) == "" {
			continue
		}
		unavailable = ErrVideoPricingUnavailable
		rules, err := a.XiaoVideoPricingRules()
		if err != nil {
			continue
		}
		start := len(options)
		for _, r := range prices.offered(rules) {
			if r.Model == meta.Model && (meta.Resolution == "" || meta.Resolution == r.Resolution) {
				options = append(options, option{a, r})
			}
		}
		for _, o := range options[start:] {
			if meta.Resolution == "" && !o.rule.DefaultResolution && len(options)-start != 1 {
				continue
			}
			if meta.Duration == 0 && o.rule.DefaultDuration == 0 {
				continue
			}
			meta.Resolution = o.rule.Resolution
			if meta.Duration == 0 {
				meta.Duration = o.rule.DefaultDuration
			}
			break
		}
	}
	tariff, ok := prices[videoSpec{meta.Model, meta.Resolution}]
	if len(options) == 0 || !ok || meta.Duration <= 0 {
		return nil, meta, 0, unavailable
	}
	total := decimal.NewFromFloat(tariff.UnitPrice)
	if tariff.BillingUnit == "per_second" {
		total = total.Mul(decimal.NewFromInt(int64(meta.Duration)))
	}
	if meta.ReferenceVideo {
		total = total.Mul(decimal.NewFromFloat(tariff.ReferenceVideoMultiplier))
	}
	amount, _ := total.Round(8).Float64()
	if amount >= 1e12 || amount == 0 && total.IsPositive() {
		return nil, meta, 0, ErrVideoPricingUnavailable
	}
	var routes []videoRoute
	for _, o := range options {
		if o.rule.Resolution != meta.Resolution {
			continue
		}
		route := videoRoute{account: o.a}
		if o.rule.CostPerUnit != nil {
			cost := decimal.NewFromFloat(*o.rule.CostPerUnit)
			if o.rule.BillingUnit != "per_request" {
				cost = cost.Mul(decimal.NewFromInt(int64(meta.Duration)))
			}
			if meta.ReferenceVideo {
				cost = cost.Mul(decimal.NewFromFloat(o.a.XiaoVideoReferenceVideoMultiplier()))
			}
			route.cost = &cost
		}
		routes = append(routes, route)
	}
	s.rankVideoRoutes(ctx, meta.Model, routes)
	return routes, meta, amount, nil
}
