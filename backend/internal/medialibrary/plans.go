// Package medialibrary isolates private assets and end-user egress accounting
// from model routing, generation billing and API key quotas.
package medialibrary

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"sort"
	"time"
)

const GB int64 = 1_000_000_000

var (
	ErrInput    = errors.New("请检查素材或配额设置")
	ErrCapacity = errors.New("素材空间不足，请清理文件或调整等级")
	ErrTraffic  = errors.New("本月剩余流量不足，请检查素材库流量设置")
	ErrCap      = errors.New("本次传输将超过月付费上限或可用余额")
	ErrBusy     = errors.New("上一次传输仍在结算，请稍后再试")
	ErrConsent  = errors.New("当前等级或价格已变化，请刷新后重新确认")
)

type Library struct {
	DB        *sql.DB
	Backend   string
	MaxUpload int64
}

type Plan struct {
	MinSpend float64 `json:"min_spend"`
	Tier     string  `json:"tier"`
	Storage  int64   `json:"storage_limit_bytes"`
	Traffic  int64   `json:"traffic_limit_bytes"`
	Rate     float64 `json:"price_per_gb"`
	Allow    bool    `json:"allow_overage"`
}

type Usage struct {
	Plan
	LifetimeSpend float64 `json:"lifetime_spend"`
	TierMode      string  `json:"tier_mode"`
	NextTier      string  `json:"next_tier,omitempty"`
	NextMinSpend  float64 `json:"next_min_spend,omitempty"`
	Used          int64   `json:"storage_bytes"`
	Transferred   int64   `json:"traffic_bytes"`
	Free          int64   `json:"free_bytes"`
	Cost          float64 `json:"overage_cost"`
	Enabled       bool    `json:"overage_enabled"`
	Cap           float64 `json:"monthly_cap"`
	Period        string  `json:"period"`
	MaxUpload     int64   `json:"max_upload_bytes"`
	Backend       string  `json:"backend"`
	revision      int64
}

type Consent struct {
	Enabled bool    `json:"enabled"`
	Rate    float64 `json:"price_per_gb"`
	Cap     float64 `json:"monthly_cap"`
}

func tierValid(t string) bool         { return t == "normal" || t == "vip" || t == "svip" }
func precision(n, scale float64) bool { return math.Abs(n*scale-math.Round(n*scale)) < 0.000001 }
func (l *Library) Plans(ctx context.Context) ([]Plan, error) {
	rows, err := l.DB.QueryContext(ctx, `SELECT min_spend,tier,storage_limit_bytes,traffic_limit_bytes,price_per_gb,allow_overage FROM media_plans ORDER BY CASE tier WHEN 'normal' THEN 1 WHEN 'vip' THEN 2 ELSE 3 END`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var result []Plan
	for rows.Next() {
		var p Plan
		if err = rows.Scan(&p.MinSpend, &p.Tier, &p.Storage, &p.Traffic, &p.Rate, &p.Allow); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

func (l *Library) SavePlans(ctx context.Context, plans []Plan) error {
	if len(plans) != 3 {
		return ErrInput
	}
	rank := map[string]int{"normal": 0, "vip": 1, "svip": 2}
	sort.Slice(plans, func(i, j int) bool { return rank[plans[i].Tier] < rank[plans[j].Tier] })
	for i, p := range plans {
		if !tierValid(p.Tier) || rank[p.Tier] != i || !precision(p.MinSpend, 100) || p.MinSpend > 1e12 ||
			i == 0 && p.MinSpend != 0 || i > 0 && p.MinSpend <= plans[i-1].MinSpend {
			return ErrInput
		}
	}
	tx, err := l.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var thresholdsChanged bool
	err = tx.QueryRowContext(ctx, `SELECT bool_or((tier='vip' AND min_spend<>$1) OR (tier='svip' AND min_spend<>$2))
		FROM (SELECT tier,min_spend FROM media_plans ORDER BY tier FOR UPDATE) x`, plans[1].MinSpend, plans[2].MinSpend).Scan(&thresholdsChanged)
	if err != nil {
		return err
	}
	for _, p := range plans {
		if p.Storage < 0 || p.Storage > 1_000_000*GB || p.Traffic < 0 || p.Traffic > 1_000_000*GB || p.Rate < 0 || p.Rate > 1000 || !precision(p.Rate, 10000) || p.Allow && p.Rate == 0 {
			return ErrInput
		}
		_, err = tx.ExecContext(ctx, `UPDATE media_plans SET storage_limit_bytes=$2,traffic_limit_bytes=$3,price_per_gb=$4,allow_overage=$5,min_spend=$6,
 revision=revision+CASE WHEN $7 OR (traffic_limit_bytes,price_per_gb,allow_overage) IS DISTINCT FROM ($3::bigint,$4::numeric,$5::boolean) THEN 1 ELSE 0 END WHERE tier=$1`, p.Tier, p.Storage, p.Traffic, p.Rate, p.Allow, p.MinSpend, thresholdsChanged)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Serialize decisions for this member across replicas. Never hold a database
// transaction open while transferring media.
func (l *Library) lock(ctx context.Context, uid int64) (*sql.Tx, error) {
	tx, err := l.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO media_members(user_id) SELECT id FROM users WHERE id=$1 AND deleted_at IS NULL ON CONFLICT DO NOTHING`, uid)
	if err == nil {
		err = tx.QueryRowContext(ctx, `SELECT m.user_id FROM media_members m JOIN users u ON u.id=m.user_id WHERE m.user_id=$1 AND u.deleted_at IS NULL FOR UPDATE OF m`, uid).Scan(&uid)
	}
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

var zone = time.FixedZone("UTC+8", 8*3600)

const active = `(finalized_at IS NOT NULL OR created_at > now() - interval '30 minutes')`

func (l *Library) usage(ctx context.Context, tx *sql.Tx, uid int64) (Usage, error) {
	u := Usage{Period: time.Now().In(zone).Format("2006-01"), Backend: l.Backend, MaxUpload: l.MaxUpload}
	err := tx.QueryRowContext(ctx, `SELECT l.lifetime_spend,l.tier_mode,p.min_spend,COALESCE(n.tier,''),COALESCE(n.min_spend,0),
 p.tier,p.storage_limit_bytes,p.traffic_limit_bytes,p.price_per_gb,p.allow_overage,p.revision,
 COALESCE(m.consent_tier=p.tier AND m.consent_revision=p.revision AND p.allow_overage,false),m.monthly_cap,
 (SELECT COALESCE(sum(size_bytes),0) FROM media_assets WHERE user_id=$1),
 t.traffic,t.free,t.cost FROM media_members m JOIN media_user_tiers l ON l.user_id=m.user_id
 JOIN media_plans p ON p.tier=l.tier
 LEFT JOIN media_plans n ON l.tier_mode='auto' AND n.tier=CASE p.tier WHEN 'normal' THEN 'vip' WHEN 'vip' THEN 'svip' END
 CROSS JOIN (SELECT COALESCE(sum(traffic_bytes),0) traffic,COALESCE(sum(free_bytes),0) free,COALESCE(sum(cost),0) cost
 FROM media_transfers WHERE user_id=$1 AND period=$2 AND `+active+`) t WHERE m.user_id=$1 FOR SHARE OF p`, uid, u.Period).Scan(&u.LifetimeSpend, &u.TierMode, &u.MinSpend, &u.NextTier, &u.NextMinSpend, &u.Tier, &u.Storage, &u.Traffic, &u.Rate, &u.Allow, &u.revision, &u.Enabled, &u.Cap, &u.Used, &u.Transferred, &u.Free, &u.Cost)
	if !u.Enabled {
		u.Cap = 0
	}
	return u, err
}

func (l *Library) Settings(ctx context.Context, uid int64, tier string, consent *Consent) (Usage, error) {
	tx, err := l.lock(ctx, uid)
	if err != nil {
		return Usage{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if tier != "" {
		mode := "manual"
		if tier == "auto" {
			mode, tier = "auto", "normal"
		} else if !tierValid(tier) {
			return Usage{}, ErrInput
		}
		_, err = tx.ExecContext(ctx, `UPDATE media_members SET tier=$2,tier_mode=$3,consent_tier=NULL,consent_revision=NULL,monthly_cap=0,changed_at=now() WHERE user_id=$1 AND (tier<>$2 OR tier_mode<>$3)`, uid, tier, mode)
		if err != nil {
			return Usage{}, err
		}
	}
	u, err := l.usage(ctx, tx, uid)
	if err != nil {
		return Usage{}, err
	}
	if consent != nil {
		var rev any
		u.Enabled = false
		u.Cap = 0
		if consent.Enabled {
			if !u.Allow || u.Rate != consent.Rate {
				return Usage{}, ErrConsent
			}
			if consent.Cap < 0.01 || consent.Cap > 10000 || !precision(consent.Cap, 100) {
				return Usage{}, ErrInput
			}
			rev = u.revision
			u.Enabled = true
			u.Cap = consent.Cap
		}
		_, err = tx.ExecContext(ctx, `UPDATE media_members SET consent_revision=$2,monthly_cap=$3,consent_tier=CASE WHEN $2::bigint IS NOT NULL THEN $4::text END,changed_at=now() WHERE user_id=$1`, uid, rev, u.Cap, u.Tier)
		if err != nil {
			return Usage{}, err
		}
	}
	return u, tx.Commit()
}
