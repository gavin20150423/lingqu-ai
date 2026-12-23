package httpapi

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Price reviews operate on procurement fields only. A video rule's legacy sale
// price, the shared public tariff and model mappings are never review targets.
type PriceTarget struct {
	ID         string   `json:"id"`
	AccountID  string   `json:"account_id"`
	Name       string   `json:"name"`
	Model      string   `json:"model,omitempty"`
	Resolution string   `json:"resolution,omitempty"`
	Unit       string   `json:"unit,omitempty"`
	Cost       *float64 `json:"cost"`
	Locked     bool     `json:"locked,omitempty"`
	RuleIndex  int      `json:"-"`
}

type PriceProposal struct {
	ID         string      `json:"id"`
	Target     PriceTarget `json:"target"`
	After      float64     `json:"after"`
	Source     string      `json:"source"`
	BalanceID  int64       `json:"balance_id,omitempty"`
	Recharge   float64     `json:"recharge,omitempty"`
	Multiplier float64     `json:"multiplier,omitempty"`
	Currency   string      `json:"currency,omitempty"`
	Status     string      `json:"status"`
	Created    int64       `json:"created"`
	CreatedBy  int64       `json:"created_by,omitempty"`
	Decided    int64       `json:"decided,omitempty"`
	DecidedBy  int64       `json:"decided_by,omitempty"`
}

type PriceReview struct {
	Targets   []PriceTarget             `json:"targets"`
	Items     []PriceProposal           `json:"items"`
	Settings  CostManagementSettingsDTO `json:"settings"`
	Inherited bool                      `json:"inherited"`
	Checked   int64                     `json:"checked"`
	BalanceID int64                     `json:"balance_account_id,omitempty"`
	LastFull  int64                     `json:"-"`
	Failures  int                       `json:"failures"`
	Observed  int                       `json:"observed"`
}

type PriceReviewCommand struct {
	Action    string                     `json:"action"`
	BalanceID *int64                     `json:"balance_account_id,omitempty"`
	Kind      string                     `json:"kind"`
	ID        string                     `json:"id"`
	Target    string                     `json:"target"`
	After     float64                    `json:"after"`
	Actor     int64                      `json:"actor"`
	Settings  *CostManagementSettingsDTO `json:"settings"`
	Example   bool                       `json:"example"`
	Isolated  bool                       `json:"isolated"`
}

type PriceReviewStore interface {
	PriceReview(context.Context, string, bool) (PriceReview, error)
	ChangePriceReview(context.Context, PriceReviewCommand, []PriceProposal, int, int) ([]PriceProposal, error)
}

var ErrPriceReviewConflict = errors.New("price candidate changed or locked")

func (cmd PriceReviewCommand) ValidScope() bool {
	return cmd.BalanceID == nil || (cmd.Action == "scan" && cmd.Kind == "costs" && *cmd.BalanceID > 0)
}

func ValidPriceCost(n float64) bool {
	return n > 0 && n < 1e10 && !math.IsNaN(n) && !math.IsInf(n, 0) && roundCost(n) == n
}

func (s *Server) handlePriceReview(w http.ResponseWriter, r *http.Request) {
	store, ok := s.adminStore.(PriceReviewStore)
	if !ok {
		writeError(w, 503, "price review unavailable")
		return
	}
	ctx := r.Context()
	cmd := PriceReviewCommand{Kind: r.URL.Query().Get("kind")}
	if r.Method == "POST" && (decodeJSON(r, &cmd) != nil || cmd.Actor <= 0) {
		writeError(w, 400, "invalid review request")
		return
	}
	if (cmd.Kind != "costs" && cmd.Kind != "video") || !cmd.ValidScope() {
		writeError(w, 400, "unknown price type")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "GET" {
		view, err := store.PriceReview(ctx, cmd.Kind, true)
		if err != nil {
			writeError(w, 503, "review unavailable")
			return
		}
		writeJSON(w, 200, view)
		return
	}
	var err error
	switch cmd.Action {
	case "scan":
		id := cmd.Kind
		if id == "costs" {
			id = "cost"
		}
		var balanceID int64
		if cmd.BalanceID != nil {
			balanceID = *cmd.BalanceID
		}
		if result, ok := s.checkNow(w, r, id, balanceID); ok {
			writeJSON(w, 200, map[string]any{"success": true, "observed": result.Review.Observed, "failures": result.Review.Failures, "added": result.Review.Added})
		}
		return
	case "settings", "propose", "approve", "reject":
		_, err = store.ChangePriceReview(ctx, cmd, nil, 0, 0)
		if err == nil && cmd.Action == "approve" {
			s.dashboardCache.invalidate()
		}
	default:
		writeError(w, 400, "unsupported action")
		return
	}
	if errors.Is(err, ErrPriceReviewConflict) {
		writeError(w, 409, "review conflict")
		return
	}
	if err != nil {
		writeError(w, 503, "review failed")
		return
	}
	writeJSON(w, 200, map[string]bool{"success": true})
}

// Keep the old sidecar's monitor settings intact. Overrides affect only the
// embedded review worker, never the legacy mutating synchronizer.
func (s *Server) PriceReviewInterval(ctx context.Context, kind string) (time.Duration, error) {
	store, ok := s.adminStore.(PriceReviewStore)
	if !ok || (kind != "costs" && kind != "video") {
		return 0, errors.New("price review unavailable")
	}
	view, err := store.PriceReview(ctx, kind, false)
	return time.Duration(view.Settings.IntervalMinutes) * time.Minute, err
}

var reviewLock sync.Mutex

func (s *Server) RunPriceReview(ctx context.Context, kind string) error {
	_, err := s.RunPriceReviewStats(ctx, kind)
	return err
}

type ReviewStats struct {
	Observed, Failures, Added int
}

// Read counters after reconciliation: a source can return a price yet have
// an ambiguous binding or a target that changed during the scan.
func (s *Server) RunPriceReviewStats(ctx context.Context, kind string) (ReviewStats, error) {
	var stats ReviewStats
	err := s.runReview(ctx, kind, 0, &stats)
	return stats, err
}

func (s *Server) runReview(ctx context.Context, kind string, balanceID int64, stats *ReviewStats) error {
	store, ok := s.adminStore.(PriceReviewStore)
	if !ok || (kind != "costs" && kind != "video") {
		return errors.New("price review unavailable")
	}
	if !reviewLock.TryLock() {
		return ErrCheckBusy
	}
	defer reviewLock.Unlock()
	view, err := store.PriceReview(ctx, kind, true)
	if err != nil {
		return err
	}
	var quotes []PriceProposal
	var failures, observed int
	if kind == "costs" {
		quotes, failures, observed, err = s.reviewCostQuotes(ctx, view.Targets, balanceID)
	} else {
		quotes, failures, observed, err = s.reviewVideoQuotes(ctx, view.Targets)
	}
	if err != nil {
		return err
	}
	cmd := PriceReviewCommand{Kind: kind, Action: "scan"}
	if balanceID > 0 {
		if observed == 0 {
			// A removed or disabled source yields no evidence about previous quotes.
			return nil
		}
		cmd.BalanceID = &balanceID
	}
	added, err := store.ChangePriceReview(ctx, cmd, quotes, failures, observed)
	if err != nil {
		return err
	}
	stats.Observed, stats.Failures, stats.Added = observed, failures, len(added)
	saved, err := store.PriceReview(ctx, kind, false)
	if err != nil {
		return err
	}
	stats.Failures = saved.Failures
	if len(added) == 0 || !view.Settings.AlertEnabled || s.notifier == nil {
		return err
	}
	count := 0
	for _, q := range added {
		if q.Target.Cost == nil || *q.Target.Cost == 0 || math.Abs(costChangePercent(*q.Target.Cost, q.After)) >= float64(view.Settings.AlertThresholdPercent) {
			count++
		}
	}
	if count == 0 {
		return nil
	}
	cfg, err := s.adminStore.GetNotificationConfig(ctx)
	if err != nil {
		return err
	}
	if !cfg.BarkEnabled && !cfg.DingTalkEnabled && !cfg.EmailEnabled {
		return nil
	}
	label := "账号"
	if kind == "video" {
		label = "视频"
	}
	return s.notifier.Send(ctx, cfg, NotificationMessage{
		Title: "价格中心 · " + label + "采购成本变动",
		Body:  fmt.Sprintf("新增 %d 条待确认报价，其中 %d 条达到告警条件。请在价格中心核对，当前成本和用户售价均未更改。", len(added), count),
	})
}

func (s *Server) reviewCostQuotes(ctx context.Context, targets []PriceTarget, balanceID int64) ([]PriceProposal, int, int, error) {
	u := newUpstreamCostSyncer(s.adminStore, nil)
	u.reviewOnly = true
	results, err := u.RunFor(ctx, balanceID)
	if err != nil {
		return nil, 0, 0, err
	}
	byAccount := map[string]PriceTarget{}
	for _, t := range targets {
		byAccount[t.AccountID] = t
	}
	var proposals []PriceProposal
	failures := 0
	for _, result := range results {
		target, ok := byAccount[result.AccountID]
		if !ok || !result.Success || !ValidPriceCost(result.NewCost) {
			result.Success = false
			failures++
			result.Message = "检查未取得有效报价，请核对账号绑定与上游权限"
		} else if result.Locked || target.Locked {
			result.Message = "已锁定，保留原成本"
			result.Locked = true
		} else {
			result.Message = "已采集采购报价，未自动改价"
			proposals = append(proposals, PriceProposal{
				Target: target, After: result.NewCost, Source: "upstream", BalanceID: result.BalanceAccountID,
				Recharge: result.RechargeMultiplier, Multiplier: result.GroupMultiplier,
			})
		}
		// Never persist raw upstream responses (which may include credentials).
		if result.BalanceAccountID > 0 {
			now := time.Now().Unix()
			if err := s.adminStore.RecordUpstreamCostSyncResult(ctx, result.BalanceAccountID, result.Success, result.Message, now); err != nil {
				return nil, 0, 0, err
			}
			if ok && result.AccountID != "" {
				snapshot := costManagementAccountFromSyncResult(result, result.Message, now)
				if err := s.adminStore.RecordCostSyncSnapshot(ctx, snapshot, result.Success, false); err != nil {
					return nil, 0, 0, err
				}
			}
		}
	}
	return proposals, failures, len(results), nil
}

func (s *Server) reviewVideoQuotes(ctx context.Context, targets []PriceTarget) ([]PriceProposal, int, int, error) {
	store, err := s.videoPriceStore()
	if err != nil {
		return nil, 0, 0, err
	}
	sources, err := store.ListVideoPriceMonitorSources(ctx)
	if err != nil {
		return nil, 0, 0, err
	}
	items, err := store.GetVideoPriceMonitorState(ctx)
	if err != nil {
		return nil, 0, 0, err
	}
	// Keep unrelated historic observations even when a source is currently
	// absent. An unavailable or removed specification never deletes a model.
	index := map[string]int{}
	for i, item := range items {
		index[item.ID] = i
	}
	byRule := map[[3]string]PriceTarget{}
	for _, t := range targets {
		byRule[[3]string{t.AccountID, t.Model, t.Resolution}] = t
	}
	type catalog struct {
		specs []videoUpstreamSpec
		err   error
	}
	catalogs := map[string]catalog{}
	client := newUpstreamCostSyncer(s.adminStore, nil).client
	quotes := []PriceProposal{}
	failures, observed := 0, 0
	for _, source := range sources {
		target, ok := byRule[[3]string{source.AccountID, source.Model, source.Resolution}]
		if !ok || !source.LocalConfigured {
			continue
		}
		if ctx.Err() != nil {
			return nil, 0, 0, ctx.Err()
		}
		source.BillingUnit = target.Unit
		current, ok := catalogs[source.AccountID]
		if !ok {
			current.specs, current.err = fetchVideoUpstreamSpecs(ctx, client, source)
			catalogs[source.AccountID] = current
		}
		i, exists := index[source.ID]
		if !exists {
			i = len(items)
			index[source.ID] = i
			items = append(items, VideoPriceMonitorItemDTO{})
		}
		observed++
		item := compareVideoPrice(source, current.specs, items[i], current.err, time.Now().Unix())
		spec, found := findVideoUpstreamSpec(current.specs, source)
		currency := strings.ToUpper(strings.TrimSpace(spec.Currency))
		switch {
		case current.err != nil:
			item.Message = "上游报价读取失败"
			failures++
		case !found:
			item.Status = "upstream_spec_removed"
			item.Message = "当前目录未找到匹配规格，保留本地规则"
			failures++
		case !ValidPriceCost(spec.Price) || (currency != "" && currency != "USD" && currency != "CNY" && currency != "RMB"):
			item.Status = "failed"
			item.Message = "报价币种或精度不匹配"
			failures++
		default:
			if currency != "" {
				item.Currency = currency
			}
			quotes = append(quotes, PriceProposal{Target: target, After: spec.Price, Source: "upstream", Currency: item.Currency})
		}
		items[i] = item
	}
	if observed > 0 {
		err = store.SaveVideoPriceMonitorState(ctx, items)
	}
	return quotes, failures, observed, err
}
