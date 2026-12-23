package service

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"math"
	"slices"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"golang.org/x/sync/errgroup"
)

// SameSourceRate compares a saved base price with an incoming quote. The
// second argument is the source. It can omit a schedule retained locally.
func SameSourceRate(base, source ChannelModelPricing) bool {
	if !sameSourceAmounts(
		[6]*float64{base.InputPrice, base.OutputPrice, base.CacheReadPrice, base.CacheWritePrice, base.CacheWrite1hPrice, base.CacheWrite12hPrice},
		[6]*float64{source.InputPrice, source.OutputPrice, source.CacheReadPrice, source.CacheWritePrice, source.CacheWrite1hPrice, source.CacheWrite12hPrice},
	) || len(base.Intervals) != len(source.Intervals) {
		return false
	}
	ordered := func(intervals []PricingInterval) []PricingInterval {
		out := slices.Clone(intervals)
		slices.SortFunc(out, func(a, b PricingInterval) int { return cmp.Compare(a.MinTokens, b.MinTokens) })
		return out
	}
	left, right := ordered(base.Intervals), ordered(source.Intervals)
	for i, a := range left {
		b := right[i]
		if a.MinTokens != b.MinTokens || (a.MaxTokens == nil) != (b.MaxTokens == nil) ||
			(a.MaxTokens != nil && *a.MaxTokens != *b.MaxTokens) || !sameSourceAmounts(
			[6]*float64{a.InputPrice, a.OutputPrice, a.CacheReadPrice, a.CacheWritePrice, a.CacheWrite1hPrice, a.CacheWrite12hPrice},
			[6]*float64{b.InputPrice, b.OutputPrice, b.CacheReadPrice, b.CacheWritePrice, b.CacheWrite1hPrice, b.CacheWrite12hPrice},
		) {
			return false
		}
	}
	a, b := base.TimePricing, source.TimePricing
	if b == nil || len(b.Periods) == 0 {
		return true
	}
	if a == nil || a.Timezone != b.Timezone || a.WeekdaysOnly != b.WeekdaysOnly || len(a.Periods) != len(b.Periods) {
		return false
	}
	// Canonicalize HH:mm vs HH:mm:ss and compare sorted weekday windows.
	aPeriods, aErr := parseChannelTimePeriods(a.Periods)
	bPeriods, bErr := parseChannelTimePeriods(b.Periods)
	return aErr == nil && bErr == nil && slices.Equal(aPeriods, bPeriods)
}

func sameSourceAmounts(a, b [6]*float64) bool {
	for i, price := range a {
		other := b[i]
		if (price == nil) != (other == nil) || (price != nil && math.Round(*price*1e12) != math.Round(*other*1e12)) {
			return false
		}
	}
	return true
}

// RunWatcher is a blocking background loop. Its caller owns the goroutine
// and cancellation. Only successfully checked plans wait a full 24 hours.
func (s *PriceCenter) RunWatcher(ctx context.Context) {
	if s == nil || s.db == nil {
		return
	}
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			cycle, cancel := context.WithTimeout(ctx, 5*time.Minute)
			err := s.checkWatchedPrices(cycle, 0)
			cancel()
			if err != nil && ctx.Err() == nil {
				log.Printf("[PriceCenter] scheduled catalog check failed: %v", err)
			}
			timer.Reset(time.Hour)
		}
	}
}

// Check manually refreshes only this channel's watched plans. Source errors
// are recorded per plan so the response can show partial results.
func (s *PriceCenter) Check(ctx context.Context, channelID int64) error {
	if channelID <= 0 {
		return infraerrors.BadRequest("PRICE_CHANNEL_INVALID", "请选择需要检查价格的渠道")
	}
	return s.checkWatchedPrices(ctx, channelID)
}

type watchedPricePlan struct {
	channelID int64
	key       string
	revision  int64
	checkedAt sql.NullTime
	plan      ModelPricePlan
	problem   string
}

func (s *PriceCenter) checkWatchedPrices(ctx context.Context, channelID int64) error {
	if s == nil || s.db == nil {
		return infraerrors.InternalServer("PRICE_WATCH_UNAVAILABLE", "价格监测服务暂不可用")
	}
	// The advisory lock reserves one connection for the automatic scan.
	// Single-connection pools rely on the guarded write below instead.
	if channelID == 0 && s.db.Stats().MaxOpenConnections != 1 {
		release, acquired, err := tryAcquireDBAdvisoryLockWithError(ctx, s.db, hashAdvisoryLockID("price_center:watch"))
		if err != nil || !acquired {
			return err
		}
		defer release()
	}
	groups, err := s.watchedPriceGroups(ctx, channelID)
	if err != nil {
		return err
	}
	// Keep the other catalogs independent of a slow or unreachable source.
	var workers errgroup.Group
	workers.SetLimit(2)
	for _, group := range groups {
		workers.Go(func() error {
			return s.checkPriceGroup(ctx, group)
		})
	}
	return workers.Wait()
}

func (s *PriceCenter) watchedPriceGroups(ctx context.Context, channelID int64) (map[string][]watchedPricePlan, error) {
	query := `SELECT channel_id, plan_key, revision, checked_at, plan FROM price_center_plans
		WHERE plan @> '{"watch":true}'::jsonb`
	var args []any
	if channelID > 0 {
		query += ` AND channel_id = $1`
		args = append(args, channelID)
	} else {
		query += ` AND (checked_at IS NULL OR checked_at <= NOW() - INTERVAL '24 hours'
			OR (check_error <> '' AND checked_at <= NOW() - INTERVAL '30 minutes'))`
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	groups := make(map[string][]watchedPricePlan)
	for rows.Next() {
		var w watchedPricePlan
		var raw []byte
		if err := rows.Scan(&w.channelID, &w.key, &w.revision, &w.checkedAt, &raw); err != nil {
			return nil, err
		}
		key := ""
		if err := json.Unmarshal(raw, &w.plan); err != nil {
			w.problem = "价格方案格式无效，请核对已保存的规则"
		} else if !w.plan.Watch {
			continue
		} else if endpoint, err := priceSourceEndpoint(w.plan.Source); err != nil {
			w.problem = "价格来源地址或类型无效，请重新选择来源"
		} else {
			key = w.plan.Source.Kind + "|" + endpoint.String()
		}
		groups[key] = append(groups[key], w)
	}
	return groups, rows.Err()
}

func (s *PriceCenter) checkPriceGroup(ctx context.Context, group []watchedPricePlan) error {
	var sourceErr string
	index := make(map[[3]string]*SourceQuote)
	if group[0].problem == "" {
		quotes, _, err := s.catalogs.Read(ctx, group[0].plan.Source, true)
		if err != nil {
			sourceErr = infraerrors.Message(err)
		}
		for i := range quotes {
			q := &quotes[i]
			index[[3]string{q.Provider, q.Model, q.Currency}] = q
		}
	}
	for _, w := range group {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var pending any
		problem := cmp.Or(w.problem, sourceErr)
		if problem == "" {
			q := index[[3]string{w.plan.Provider, w.plan.SourceModel, w.plan.Currency}]
			switch {
			case q == nil:
				problem = "来源中未找到供应商、模型和币种完全匹配的报价"
			case q.Issue != "":
				problem = "来源报价无效或包含不支持的计费规则，请核对来源"
			case !sameTrackedRate(w.plan, q.Price):
				raw, err := json.Marshal(q)
				if err != nil {
					problem = "来源报价格式无效，请核对来源"
				} else {
					pending = string(raw)
				}
			}
		}

		// Preserve pending on errors. A successful return to the active
		// rate clears the obsolete quote. Guard against concurrent edits
		// and newer manual checks completed during the remote request.
		_, err := s.db.ExecContext(ctx, `UPDATE price_center_plans
			SET checked_at = NOW(), check_error = $4, pending = CASE WHEN $4 = '' THEN $5::jsonb ELSE pending END
			WHERE channel_id = $1 AND plan_key = $2 AND revision = $3
				AND checked_at IS NOT DISTINCT FROM $6::timestamptz AND plan @> '{"watch":true}'::jsonb`,
			w.channelID, w.key, w.revision, problem, pending, w.checkedAt)
		if err != nil {
			return err
		}
	}
	return nil
}

// A deleted upstream window is a change. A local-only schedule is independent
// of providers that publish token prices without time-of-day rates.
func sameTrackedRate(plan ModelPricePlan, quote ChannelModelPricing) bool {
	if plan.SourceSchedule && (quote.TimePricing == nil || len(quote.TimePricing.Periods) == 0) {
		return false
	}
	return SameSourceRate(plan.Base, quote)
}
