package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
)

type ReviewRequest struct {
	ChannelID  int64            `json:"channel_id"`
	Version    time.Time        `json:"version"`
	Plans      []ModelPricePlan `json:"plans"`
	RollbackID int64            `json:"rollback_id"`
}
type PriceDelta struct {
	Model    string               `json:"model"`
	Platform string               `json:"platform"`
	Before   *ChannelModelPricing `json:"before"`
	After    *ChannelModelPricing `json:"after"`
	OldCost  *ChannelModelPricing `json:"old_cost"`
	Cost     *ChannelModelPricing `json:"cost"`
}
type PricePreview struct {
	ID        string       `json:"id"`
	Changes   []PriceDelta `json:"changes"`
	ExpiresAt time.Time    `json:"expires_at"`
}
type priceSnapshot struct {
	Pricing []ChannelModelPricing
	Rules   []AccountStatsPricingRule
	Records []PriceRecord
}
type priceProposal struct {
	Previous   priceSnapshot
	Next       priceSnapshot
	Changes    []PriceDelta
	RollbackID int64
}
type priceCenterWriter interface {
	WritePriceCenterTx(context.Context, *sql.Tx, *Channel) error
}

func priceDeltas(ch, next *Channel, plans []ModelPricePlan) []PriceDelta {
	out := make([]PriceDelta, 0, len(plans))
	for _, p := range plans {
		d := PriceDelta{Platform: p.Platform, Model: p.Model}
		d.Before, d.OldCost = PlanPricePair(ch, p)
		d.After, d.Cost = PlanPricePair(next, p)
		out = append(out, d)
	}
	return out
}

// Verify the exact provider and model before a quote becomes a tracked baseline.
// Manual prices remain usable even if an upstream catalogue is unavailable.
func (s *PriceCenter) verifyQuotes(ctx context.Context, plans []ModelPricePlan) error {
	seen := map[PriceSource][]SourceQuote{}
	for i, p := range plans {
		if !p.Watch {
			plans[i].SourceSchedule = false
			continue
		}
		if _, ok := seen[p.Source]; !ok {
			if len(seen) >= 5 {
				return invalidPlan("一次最多使用五个来源")
			}
			quotes, _, err := s.catalogs.Read(ctx, p.Source, false)
			if err != nil {
				return err
			}
			seen[p.Source] = quotes
		}
		match := slices.IndexFunc(seen[p.Source], func(q SourceQuote) bool {
			return q.Model == p.SourceModel && q.Provider == p.Provider && q.Currency == p.Currency && q.Issue == "" && SameSourceRate(p.Base, q.Price)
		})
		if match < 0 {
			return invalidPlan(p.Model + " 的基准价与当前报价不一致，请重新检查价格或关闭跟踪后手动定价")
		}
		schedule := seen[p.Source][match].Price.TimePricing
		plans[i].SourceSchedule = schedule != nil && len(schedule.Periods) > 0
	}
	return nil
}

func (s *PriceCenter) Preview(ctx context.Context, actor int64, r ReviewRequest) (*PricePreview, error) {
	ch, err := s.channels.GetByID(ctx, r.ChannelID)
	if err != nil {
		return nil, err
	}
	if actor <= 0 || !ch.UpdatedAt.Equal(r.Version) {
		return nil, priceChanged()
	}
	previous, err := s.records(ctx, ch)
	if err != nil {
		return nil, err
	}
	proposal := priceProposal{Previous: priceSnapshot{ch.ModelPricing, ch.AccountStatsPricingRules, previous}, RollbackID: r.RollbackID}
	if r.RollbackID != 0 {
		var raw, changes []byte
		err = s.db.QueryRowContext(ctx, `SELECT previous,changes FROM price_center_history WHERE id=$1 AND channel_id=$2 AND version=$3`, r.RollbackID, ch.ID, ch.UpdatedAt).Scan(&raw, &changes)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, priceChanged()
		}
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &proposal.Next); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(changes, &proposal.Changes); err != nil {
			return nil, err
		}
		for i := range proposal.Changes {
			d := &proposal.Changes[i]
			d.Before, d.After = d.After, d.Before
			d.OldCost, d.Cost = d.Cost, d.OldCost
		}
	} else {
		if err = s.validatePlans(ctx, ch, r.Plans); err != nil {
			return nil, err
		}
		next, err := ApplyModelPricePlans(ch, r.Plans)
		if err != nil {
			return nil, invalidPlan(err.Error())
		}
		if err = s.verifyQuotes(ctx, r.Plans); err != nil {
			return nil, err
		}
		proposal.Changes = priceDeltas(ch, next, r.Plans)
		proposal.Next = priceSnapshot{Pricing: next.ModelPricing, Rules: next.AccountStatsPricingRules}
		for _, p := range r.Plans {
			record := PriceRecord{Plan: p}
			if p.Watch {
				now := time.Now()
				record.CheckedAt = &now
			}
			proposal.Next.Records = append(proposal.Next.Records, record)
		}
	}
	payload, err := json.Marshal(proposal)
	if err != nil {
		return nil, err
	}
	result := &PricePreview{ID: uuid.NewString(), Changes: proposal.Changes}
	_, err = s.db.ExecContext(ctx, `DELETE FROM price_center_previews WHERE expires_at<=NOW()`)
	if err != nil {
		return nil, err
	}
	err = s.db.QueryRowContext(ctx, `INSERT INTO price_center_previews(id,channel_id,actor_id,version,payload)
 VALUES($1,$2,$3,$4,$5) RETURNING expires_at`, result.ID, ch.ID, actor, ch.UpdatedAt, string(payload)).Scan(&result.ExpiresAt)
	return result, err
}

// The browser supplies only a single-use preview ID. Prices, history and
// watch baselines are committed under one channel version check.
func (s *PriceCenter) Confirm(ctx context.Context, actor int64, id string) error {
	writer, ok := s.channels.repo.(priceCenterWriter)
	if !ok {
		return errors.New("transactional price storage unavailable")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var channelID int64
	var version time.Time
	var raw []byte
	err = tx.QueryRowContext(ctx, `DELETE FROM price_center_previews WHERE id=$1 AND actor_id=$2 AND expires_at>NOW()
 RETURNING channel_id,version,payload`, id, actor).Scan(&channelID, &version, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return priceChanged()
	}
	if err != nil {
		return err
	}
	var p priceProposal
	if err = json.Unmarshal(raw, &p); err != nil {
		return err
	}
	var updated time.Time
	err = tx.QueryRowContext(ctx, `UPDATE channels SET updated_at=clock_timestamp() WHERE id=$1 AND updated_at=$2 RETURNING updated_at`, channelID, version).Scan(&updated)
	if errors.Is(err, sql.ErrNoRows) {
		return priceChanged()
	}
	if err != nil {
		return err
	}
	// A background check may have invalidated a pending quote after preview.
	if len(p.Previous.Records) > 0 {
		if err = lockPriceRecords(ctx, tx, channelID, p); err != nil {
			return err
		}
	}
	var groups []int64
	rows, err := tx.QueryContext(ctx, `SELECT group_id FROM channel_groups WHERE channel_id=$1 ORDER BY group_id`, channelID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var gid int64
		if err = rows.Scan(&gid); err != nil {
			_ = rows.Close()
			return err
		}
		groups = append(groups, gid)
	}
	_ = rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	before, err := json.Marshal(p.Previous)
	if err != nil {
		return err
	}
	changes, err := json.Marshal(p.Changes)
	if err != nil {
		return err
	}
	var revision int64
	err = tx.QueryRowContext(ctx, `INSERT INTO price_center_history(channel_id,actor_id,version,previous,changes,rollback_of)
 VALUES($1,$2,$3,$4,$5,NULLIF($6::bigint,0)) RETURNING id`, channelID, actor, updated, string(before), string(changes), p.RollbackID).Scan(&revision)
	if err != nil {
		return err
	}
	ch := &Channel{ID: channelID, GroupIDs: groups, ModelPricing: p.Next.Pricing, AccountStatsPricingRules: p.Next.Rules}
	if err = writer.WritePriceCenterTx(ctx, tx, ch); err != nil {
		return err
	}
	if p.RollbackID != 0 {
		if _, err = tx.ExecContext(ctx, `DELETE FROM price_center_plans WHERE channel_id=$1`, channelID); err != nil {
			return err
		}
	}
	for _, r := range p.Next.Records {
		data, err := json.Marshal(r.Plan)
		if err != nil {
			return err
		}
		var pending any
		if r.Pending != nil {
			quote, err := json.Marshal(r.Pending)
			if err != nil {
				return err
			}
			pending = string(quote)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO price_center_plans(channel_id,plan_key,plan,revision,checked_at,pending,check_error)
   VALUES($1,$2,$3,$4,$5,$6,$7)
   ON CONFLICT(channel_id,plan_key) DO UPDATE SET plan=excluded.plan,revision=excluded.revision,
   checked_at=excluded.checked_at,pending=excluded.pending,check_error=excluded.check_error`,
			channelID, PricePlanKey(r.Plan), string(data), revision, r.CheckedAt, pending, r.Error)
		if err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.channels.InvalidateCache()
	s.channels.invalidateAuthCacheForGroups(ctx, groups)
	return nil
}

// A routine check of unrelated models does not invalidate the preview.
func lockPriceRecords(ctx context.Context, tx *sql.Tx, channelID int64, p priceProposal) error {
	touched := make(map[string]bool, len(p.Next.Records))
	for _, r := range p.Next.Records {
		touched[PricePlanKey(r.Plan)] = true
	}
	expected := map[string]*time.Time{}
	for _, r := range p.Previous.Records {
		key := PricePlanKey(r.Plan)
		if p.RollbackID != 0 || touched[key] {
			expected[key] = r.CheckedAt
		}
	}
	if len(expected) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT plan_key,checked_at FROM price_center_plans WHERE channel_id=$1 FOR UPDATE`, channelID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var key string
		var checked *time.Time
		if err = rows.Scan(&key, &checked); err != nil {
			return err
		}
		if old, ok := expected[key]; ok {
			if (checked == nil) != (old == nil) || checked != nil && !checked.Equal(*old) {
				return priceChanged()
			}
			delete(expected, key)
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(expected) > 0 {
		return priceChanged()
	}
	return nil
}
