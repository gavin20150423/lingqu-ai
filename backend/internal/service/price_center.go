package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/lib/pq"
)

type PriceCenter struct {
	db       *sql.DB
	catalogs PriceCatalogCache
	channels *ChannelService
	billing  *BillingService
}

func NewPriceCenter(db *sql.DB, channels *ChannelService, billing *BillingService, pricing *PricingService) *PriceCenter {
	s := &PriceCenter{db: db, channels: channels, billing: billing}
	if db != nil && pricing != nil && pricing.stopCh != nil {
		pricing.wg.Add(1)
		go func() {
			defer pricing.wg.Done()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go func() {
				select {
				case <-pricing.stopCh:
					cancel()
				case <-ctx.Done():
				}
			}()
			s.RunWatcher(ctx)
		}()
	}
	return s
}

func (s *PriceCenter) Catalog(ctx context.Context, req PriceCatalogRequest) (*PriceCatalogPage, error) {
	return s.catalogs.Page(ctx, req)
}

type PriceAccount struct {
	Platform string  `json:"platform"`
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Rate     float64 `json:"rate"`
	Groups   []int64 `json:"groups"`

	longContextGate *bool // 仅供站内试算使用，非 OpenAI 账号没有独立开关。
}

func (s *PriceCenter) accounts(ctx context.Context, ch *Channel) ([]PriceAccount, error) {
	result := []PriceAccount{}
	if len(ch.GroupIDs) == 0 {
		return result, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT a.platform,a.id,a.name,COALESCE(a.rate_multiplier,1),array_agg(ag.group_id ORDER BY ag.group_id),
 CASE WHEN a.platform='openai' THEN COALESCE(a.extra->'openai_long_context_billing_enabled'='true'::jsonb,false) END
 FROM accounts a JOIN account_groups ag ON ag.account_id=a.id
 WHERE a.deleted_at IS NULL AND ag.group_id=ANY($1) GROUP BY a.id ORDER BY a.id`, pq.Array(ch.GroupIDs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var a PriceAccount
		if err = rows.Scan(&a.Platform, &a.ID, &a.Name, &a.Rate, pq.Array(&a.Groups), &a.longContextGate); err != nil {
			return nil, err
		}
		a.Rate = (&Account{RateMultiplier: &a.Rate}).BillingRateMultiplier()
		result = append(result, a)
	}
	return result, rows.Err()
}

type PriceRecord struct {
	Plan      ModelPricePlan       `json:"plan"`
	CheckedAt *time.Time           `json:"checked_at"`
	Pending   *SourceQuote         `json:"pending"`
	Error     string               `json:"check_error"`
	Cost      *ChannelModelPricing `json:"cost"`
}
type PriceHistory struct {
	ID          int64           `json:"id"`
	Actor       int64           `json:"actor_id"`
	CreatedAt   time.Time       `json:"created_at"`
	Changes     json.RawMessage `json:"changes"`
	RollbackOf  *int64          `json:"rollback_of"`
	CanRollback bool            `json:"can_rollback"`
}
type PriceState struct {
	Pricing  []ChannelModelPricing `json:"pricing"`
	Version  time.Time             `json:"version"`
	Plans    []PriceRecord         `json:"plans"`
	Accounts []PriceAccount        `json:"accounts"`
	History  []PriceHistory        `json:"history"`
}

type PriceSummary struct {
	Pending   int   `json:"pending"`
	Errors    int   `json:"errors"`
	ChannelID int64 `json:"channel_id"`
}

func (s *PriceCenter) Summary(ctx context.Context) (PriceSummary, error) {
	var out PriceSummary
	err := s.db.QueryRowContext(ctx, `SELECT count(pending),count(*) FILTER (WHERE check_error<>''),
 COALESCE(min(channel_id) FILTER(WHERE pending IS NOT NULL),min(channel_id),0)
 FROM price_center_plans WHERE pending IS NOT NULL OR check_error<>''`).Scan(&out.Pending, &out.Errors, &out.ChannelID)
	return out, err
}

func (s *PriceCenter) records(ctx context.Context, ch *Channel) ([]PriceRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT plan,checked_at,pending,check_error FROM price_center_plans
 WHERE channel_id=$1 ORDER BY plan->>'model',plan_key`, ch.ID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := []PriceRecord{}
	for rows.Next() {
		var r PriceRecord
		var plan, pending []byte
		if err = rows.Scan(&plan, &r.CheckedAt, &pending, &r.Error); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(plan, &r.Plan); err != nil {
			return nil, err
		}
		if len(pending) > 0 {
			if err = json.Unmarshal(pending, &r.Pending); err != nil {
				return nil, err
			}
		}
		_, r.Cost = PlanPricePair(ch, r.Plan)
		result = append(result, r)
	}
	return result, rows.Err()
}
func (s *PriceCenter) State(ctx context.Context, id int64) (*PriceState, error) {
	ch, err := s.channels.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	state := &PriceState{Version: ch.UpdatedAt, Pricing: ch.ModelPricing, History: []PriceHistory{}}
	if state.Accounts, err = s.accounts(ctx, ch); err != nil {
		return nil, err
	}
	if state.Plans, err = s.records(ctx, ch); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,actor_id,created_at,changes,rollback_of,version=$2 FROM price_center_history
 WHERE channel_id=$1 ORDER BY id DESC LIMIT 30`, id, ch.UpdatedAt)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var h PriceHistory
		if err = rows.Scan(&h.ID, &h.Actor, &h.CreatedAt, &h.Changes, &h.RollbackOf, &h.CanRollback); err != nil {
			return nil, err
		}
		state.History = append(state.History, h)
	}
	return state, rows.Err()
}

func invalidPlan(message string) error { return infraerrors.BadRequest("INVALID_PRICE_PLAN", message) }
func priceChanged() error {
	return infraerrors.Conflict("PRICE_CHANGED", "渠道、报价或预览已变更，请刷新后重新核对")
}

func (s *PriceCenter) validatePlans(ctx context.Context, ch *Channel, plans []ModelPricePlan) error {
	_, err := s.validatePlansWithAccounts(ctx, ch, plans)
	return err
}

func (s *PriceCenter) validatePlansWithAccounts(ctx context.Context, ch *Channel, plans []ModelPricePlan) ([]PriceAccount, error) {
	if len(plans) == 0 || len(plans) > 100 {
		return nil, invalidPlan("每次请选择 1 至 100 个模型")
	}
	var accounts []PriceAccount
	platforms := map[int64]string{}
	if len(ch.GroupIDs) > 0 {
		rows, err := s.db.QueryContext(ctx, `SELECT id,platform FROM groups WHERE deleted_at IS NULL AND id=ANY($1)`, pq.Array(ch.GroupIDs))
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id int64
			var platform string
			if err = rows.Scan(&id, &platform); err != nil {
				return nil, err
			}
			platforms[id] = platform
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	for _, p := range plans {
		matches := func(id int64) bool { return isPlatformPricingMatch(platforms[id], p.Platform) }
		if len(ch.GroupIDs) > 0 && !slices.ContainsFunc(ch.GroupIDs, matches) {
			return nil, invalidPlan("渠道分组不支持所选平台")
		}
		for _, id := range p.GroupIDs {
			if !matches(id) {
				return nil, invalidPlan("指定分组与模型平台不匹配")
			}
		}
		if p.Platform != strings.TrimSpace(strings.ToLower(p.Platform)) || p.Model != strings.TrimSpace(p.Model) {
			return nil, invalidPlan("请检查平台或模型名")
		}
		if p.Watch && (ValidatePriceSource(p.Source) != nil || p.SourceModel == "" || p.Provider == "") {
			return nil, invalidPlan("请从在线价库选择可跟踪的模型")
		}
		if !p.Watch && p.Source.URL != "" && ValidatePriceSource(p.Source) != nil {
			return nil, invalidPlan("价格来源无效")
		}
		if len(p.AccountIDs) > 0 && accounts == nil {
			var err error
			if accounts, err = s.accounts(ctx, ch); err != nil {
				return nil, err
			}
		}
		for _, id := range p.AccountIDs {
			if !slices.ContainsFunc(accounts, func(a PriceAccount) bool {
				return a.ID == id && a.Platform == p.Platform && slices.ContainsFunc(a.Groups, matches)
			}) {
				return nil, invalidPlan("采购账号与当前渠道或模型平台不匹配")
			}
		}
	}
	return accounts, nil
}
