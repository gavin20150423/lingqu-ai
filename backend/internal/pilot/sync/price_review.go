package sync

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/Wei-Shaw/sub2api/internal/pilot/storage"
	"github.com/google/uuid"
)

// These keys are private to the embedded reviewer. The external sidecar only
// reads the original fixed setting names. No migration or rewrite on startup.
const reviewPrefix = "gavin_price_review_v1_"

type reviewDocument struct {
	Settings  *httpapi.CostManagementSettingsDTO `json:"settings,omitempty"`
	Items     []httpapi.PriceProposal            `json:"items"`
	Checked   int64                              `json:"checked"`
	BalanceID int64                              `json:"balance_account_id,omitempty"`
	LastFull  int64                              `json:"last_full,omitempty"`
	Failures  int                                `json:"failures"`
	Observed  int                                `json:"observed"`
}

type reviewQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (s *AdminStore) PriceReview(ctx context.Context, kind string, withTargets bool) (httpapi.PriceReview, error) {
	var view httpapi.PriceReview
	var doc reviewDocument
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM subpilot_runtime_settings WHERE key=$1", reviewPrefix+kind).Scan(&raw)
	if err == nil {
		if err = json.Unmarshal([]byte(raw), &doc); err != nil {
			return view, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return view, err
	}
	view.Checked, view.Observed, view.Failures = doc.Checked, doc.Observed, doc.Failures
	view.BalanceID, view.LastFull = doc.BalanceID, doc.lastFullCheck()
	view.Inherited = doc.Settings == nil
	if doc.Settings != nil {
		view.Settings = *doc.Settings
	} else if kind == "costs" {
		cfg, err := s.costManagementSettings(ctx)
		if err != nil {
			return view, err
		}
		view.Settings = cfg
	} else {
		cfg, err := s.GetVideoPriceMonitorSettings(ctx)
		if err != nil {
			return view, err
		}
		if cfg.Enabled {
			view.Settings.IntervalMinutes = cfg.IntervalMinutes
		}
		view.Settings.AlertEnabled = cfg.AlertEnabled
		view.Settings.AlertThresholdPercent = 0
	}
	if !withTargets {
		return view, nil
	}
	view.Items = doc.Items
	if view.Items == nil {
		view.Items = []httpapi.PriceProposal{}
	}
	view.Targets, err = loadPriceTargets(ctx, s.db, kind, "")
	return view, err
}

// Include the rule and account binding in an opaque revision. Never send
// provider credentials or account JSON to the review UI.
func priceRevision(t httpapi.PriceTarget, binding string) string {
	data, _ := json.Marshal(t)
	return fmt.Sprintf("%x", sha256.Sum256(append(data, binding...)))
}

func loadPriceTargets(ctx context.Context, db reviewQuery, kind, account string) ([]httpapi.PriceTarget, error) {
	query := `
SELECT a.id::text, a.name, md5(COALESCE(a.credentials::text,'')),
       cfg.cost_cny_per_official_usd,
       EXISTS(SELECT 1 FROM subpilot_channel_balance_accounts b
              WHERE b.cost_sync_locked AND b.enabled
                AND lower(rtrim(b.base_url,'/'))=lower(rtrim(COALESCE(a.credentials->>'base_url',a.credentials->>'baseURL',a.credentials->>'url',a.credentials->>'endpoint',''),'/'))),
       NULL::jsonb
FROM accounts a LEFT JOIN subpilot_channel_configs cfg ON cfg.account_id=a.id::text
WHERE a.deleted_at IS NULL AND lower(a.platform)<>'xiaoapi'`
	if kind == "video" {
		query = `
SELECT a.id::text,a.name,md5((a.credentials-'video_pricing')::text),NULL::numeric,FALSE,a.credentials->'video_pricing'
FROM accounts a WHERE a.deleted_at IS NULL AND lower(a.platform)='xiaoapi'
AND jsonb_typeof(a.credentials->'video_pricing')='array'`
	}
	var args []any
	if account != "" {
		query += " AND a.id::text=$1 FOR UPDATE OF a"
		args = append(args, account)
	} else {
		query += " ORDER BY a.name,a.id"
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	targets := []httpapi.PriceTarget{}
	for rows.Next() {
		var binding string
		var t httpapi.PriceTarget
		var rules []byte
		if err = rows.Scan(&t.AccountID, &t.Name, &binding, &t.Cost, &t.Locked, &rules); err != nil {
			return nil, err
		}
		if kind == "costs" {
			t.Unit = "multiplier"
			t.ID = priceRevision(t, binding)
			targets = append(targets, t)
			continue
		}
		targets = append(targets, reviewVideoTargets(t, binding, rules)...)
	}
	return targets, rows.Err()
}

// Only existing, unambiguous model/resolution pairs can accept a cost.
// Leave unknown extensions, legacy sale fields and unsupported units intact.
func reviewVideoTargets(account httpapi.PriceTarget, binding string, data []byte) []httpapi.PriceTarget {
	var records []json.RawMessage
	if json.Unmarshal(data, &records) != nil {
		return nil
	}
	out := []httpapi.PriceTarget{}
	counts := map[[2]string]int{}
	for i, raw := range records {
		var rule struct {
			Model      string   `json:"model"`
			Resolution string   `json:"resolution"`
			Unit       string   `json:"billing_unit"`
			Cost       *float64 `json:"cost_per_unit"`
		}
		if json.Unmarshal(raw, &rule) != nil {
			continue
		}
		t := account
		t.Model, t.Resolution = strings.TrimSpace(rule.Model), strings.TrimSpace(rule.Resolution)
		if t.Model == "" || t.Resolution == "" {
			continue
		}
		counts[[2]string{t.Model, t.Resolution}]++
		switch strings.ToLower(strings.TrimSpace(rule.Unit)) {
		case "per_second", "second", "per-second", "":
			t.Unit = "per_second"
		case "request", "per_request", "per-request", "task", "per_task", "per-task":
			t.Unit = "per_request"
		default:
			continue
		}
		t.RuleIndex = i
		t.Cost = rule.Cost
		t.ID = priceRevision(t, binding+string(raw))
		out = append(out, t)
	}
	unique := out[:0]
	for _, t := range out {
		if counts[[2]string{t.Model, t.Resolution}] == 1 {
			unique = append(unique, t)
		}
	}
	return unique
}

func (s *AdminStore) ChangePriceReview(ctx context.Context, cmd httpapi.PriceReviewCommand, quotes []httpapi.PriceProposal, failures, observed int) ([]httpapi.PriceProposal, error) {
	if !cmd.ValidScope() {
		return nil, httpapi.ErrPriceReviewConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	key := reviewPrefix + cmd.Kind
	if _, err = tx.ExecContext(ctx, `INSERT INTO subpilot_runtime_settings (key,value) VALUES($1,'{}') ON CONFLICT (key) DO NOTHING`, key); err != nil {
		return nil, err
	}
	var raw string
	if err = tx.QueryRowContext(ctx, `SELECT value FROM subpilot_runtime_settings WHERE key=$1 FOR UPDATE`, key).Scan(&raw); err != nil {
		return nil, err
	}
	var doc reviewDocument
	if err = json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	var added []httpapi.PriceProposal
	switch cmd.Action {
	case "settings":
		if cfg := cmd.Settings; cfg != nil && (cfg.IntervalMinutes < 0 || cfg.IntervalMinutes > 10080 || cfg.AlertThresholdPercent < 0 || cfg.AlertThresholdPercent > 1000) {
			return nil, httpapi.ErrPriceReviewConflict
		}
		doc.Settings = cmd.Settings
	case "propose", "scan":
		targets, err := loadPriceTargets(ctx, tx, cmd.Kind, "")
		if err != nil {
			return nil, err
		}
		if cmd.Action == "propose" {
			source := "manual"
			if cmd.Example {
				source = "example"
			}
			quotes = []httpapi.PriceProposal{{Target: httpapi.PriceTarget{ID: cmd.Target}, After: cmd.After, Source: source, CreatedBy: cmd.Actor}}
		} else {
			quotes = doc.recordScan(cmd.BalanceID, targets, quotes, failures, observed, now)
		}
		added = doc.stage(targets, quotes, now)
		if cmd.Action == "propose" && len(added) == 0 {
			return nil, httpapi.ErrPriceReviewConflict
		}
	case "approve", "reject":
		var item *httpapi.PriceProposal
		for i := range doc.Items {
			if doc.Items[i].ID == cmd.ID && doc.Items[i].Status == "pending" {
				item = &doc.Items[i]
				break
			}
		}
		if item == nil {
			return nil, httpapi.ErrPriceReviewConflict
		}
		if cmd.Action == "approve" {
			var bindings *storage.BindingGuard
			if cmd.Kind == "costs" {
				bindings, err = storage.LockBindings(ctx, tx, item.Target.AccountID, false)
				if err != nil {
					return nil, err
				}
			}
			if err = applyReviewedCost(ctx, tx, cmd.Kind, *item, cmd.Isolated); err != nil {
				return nil, err
			}
			if bindings != nil {
				if err = bindings.Restore(ctx, tx, s.allowMembership); err != nil {
					if errors.Is(err, storage.ErrBindingChange) {
						return nil, httpapi.ErrPriceReviewConflict
					}
					return nil, err
				}
				if s.allowMembership && !cmd.Isolated {
					if _, err = tx.ExecContext(ctx, `INSERT INTO scheduler_outbox (event_type) VALUES ('full_rebuild')`); err != nil {
						return nil, err
					}
				}
			}
			item.Status = "approved"
		} else {
			item.Status = "rejected"
		}
		item.DecidedBy, item.Decided = cmd.Actor, now
	default:
		return nil, httpapi.ErrPriceReviewConflict
	}
	// All pending items and the 200 most recent decisions survive restarts.
	sort.SliceStable(doc.Items, func(i, j int) bool {
		a, b := doc.Items[i], doc.Items[j]
		if (a.Decided == 0) != (b.Decided == 0) {
			return a.Decided == 0
		}
		return a.Decided > b.Decided
	})
	kept := doc.Items[:0]
	closed := 0
	for _, item := range doc.Items {
		if item.Status != "pending" {
			closed++
			if closed > 200 {
				continue
			}
		}
		kept = append(kept, item)
	}
	doc.Items = kept
	encoded, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE subpilot_runtime_settings SET value=$2,updated_at=now() WHERE key=$1`, key, string(encoded)); err != nil {
		return nil, err
	}
	return added, tx.Commit()
}

// Old documents contain only full scans. A targeted check updates the latest
// report without delaying the next scheduled check for all other suppliers.
func (doc *reviewDocument) lastFullCheck() int64 {
	if doc.BalanceID == 0 {
		return doc.Checked
	}
	return doc.LastFull
}

func (doc *reviewDocument) recordScan(scope *int64, targets []httpapi.PriceTarget, quotes []httpapi.PriceProposal, failures, observed int, now int64) []httpapi.PriceProposal {
	doc.LastFull = doc.lastFullCheck()
	doc.BalanceID = 0
	if scope != nil {
		doc.BalanceID = *scope
	} else {
		doc.LastFull = now
	}
	quotes, failures = doc.reconcileScan(targets, quotes, failures, now)
	doc.Checked, doc.Observed, doc.Failures = now, observed, failures
	return quotes
}

// Supersede unverified upstream offers. In particular, do not pick a balance
// account by scan order when more than one supplier claims the same key.
func (doc *reviewDocument) reconcileScan(targets []httpapi.PriceTarget, quotes []httpapi.PriceProposal, failures int, now int64) ([]httpapi.PriceProposal, int) {
	valid := make(map[string]bool, len(targets))
	for _, t := range targets {
		valid[t.ID] = !t.Locked
	}
	count := make(map[string]int, len(quotes))
	for _, q := range quotes {
		count[q.Target.ID]++
	}
	// A targeted scan cannot disprove an existing pending quote from a
	// different supplier, even if both suppliers claim the same account.
	protected := make(map[string]bool)
	if doc.BalanceID > 0 {
		for _, item := range doc.Items {
			if item.Status == "pending" && item.Source == "upstream" && item.BalanceID != doc.BalanceID {
				protected[item.Target.AccountID] = true
			}
		}
	}
	current := make(map[string]bool, len(quotes))
	filtered := quotes[:0]
	for _, q := range quotes {
		id := q.Target.ID
		if count[id] != 1 || !valid[id] || !httpapi.ValidPriceCost(q.After) ||
			(doc.BalanceID > 0 && (q.BalanceID != doc.BalanceID || protected[q.Target.AccountID])) {
			failures++
			continue
		}
		current[id] = true
		filtered = append(filtered, q)
	}
	for i := range doc.Items {
		item := &doc.Items[i]
		if item.Status == "pending" && item.Source == "upstream" && !current[item.Target.ID] && (doc.BalanceID == 0 || item.BalanceID == doc.BalanceID) {
			item.Status = "superseded"
			item.Decided = now
		}
	}
	return filtered, failures
}

func (doc *reviewDocument) stage(targets []httpapi.PriceTarget, quotes []httpapi.PriceProposal, now int64) []httpapi.PriceProposal {
	known := make(map[string]httpapi.PriceTarget, len(targets))
	for _, t := range targets {
		known[t.ID] = t
	}
	seen := map[string]bool{}
	added := []httpapi.PriceProposal{}
	for _, q := range quotes {
		t, ok := known[q.Target.ID]
		if !ok || t.Locked || seen[t.ID] || !httpapi.ValidPriceCost(q.After) {
			continue
		}
		seen[t.ID] = true
		q.Target = t
		skip := t.Cost != nil && *t.Cost == q.After
		for i := range doc.Items {
			item := &doc.Items[i]
			if item.Target.AccountID != t.AccountID || item.Target.Model != t.Model || item.Target.Resolution != t.Resolution {
				continue
			}
			same := item.Target.ID == t.ID && item.After == q.After && item.BalanceID == q.BalanceID && item.Recharge == q.Recharge
			if item.Status == "rejected" && same && q.Source == "upstream" {
				skip = true
			}
			if item.Status != "pending" {
				continue
			}
			if same || (q.Source == "upstream" && item.Source != "upstream" && (item.Target.ID == t.ID || doc.BalanceID > 0)) {
				skip = true
				continue
			}
			item.Status = "superseded"
			item.Decided = now
		}
		if skip {
			continue
		}
		q.ID = uuid.NewString()
		q.Status = "pending"
		q.Created = now
		added = append(added, q)
	}
	doc.Items = append(added, doc.Items...)
	return added
}

func applyReviewedCost(ctx context.Context, tx *sql.Tx, kind string, item httpapi.PriceProposal, isolated bool) error {
	if !httpapi.ValidPriceCost(item.After) || (item.Source == "example" && !isolated) {
		return httpapi.ErrPriceReviewConflict
	}
	targets, err := loadPriceTargets(ctx, tx, kind, item.Target.AccountID)
	if err != nil {
		return err
	}
	for _, t := range targets {
		if t.ID != item.Target.ID || t.Locked {
			continue
		}
		if item.BalanceID > 0 {
			var eligible bool
			err = tx.QueryRowContext(ctx, `SELECT b.enabled AND b.cost_sync_enabled AND NOT b.cost_sync_locked AND b.recharge_multiplier=$2
AND lower(rtrim(b.base_url,'/'))=lower(rtrim(COALESCE(a.credentials->>'base_url',a.credentials->>'baseURL',a.credentials->>'url',a.credentials->>'endpoint',''),'/'))
FROM subpilot_channel_balance_accounts b JOIN accounts a ON a.id::text=$3 WHERE b.id=$1 FOR UPDATE OF b`, item.BalanceID, item.Recharge, t.AccountID).Scan(&eligible)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && !eligible) {
				return httpapi.ErrPriceReviewConflict
			}
			if err != nil {
				return err
			}
		}
		var result sql.Result
		if kind == "video" {
			// jsonb_set preserves every unknown attribute on this rule. No tariff
			// mutation, no rule deletion, and no write to other account fields.
			result, err = tx.ExecContext(ctx, `UPDATE accounts SET credentials=jsonb_set(credentials,ARRAY['video_pricing',$2::text,'cost_per_unit'],to_jsonb($3::numeric),true),updated_at=now() WHERE id::text=$1 AND deleted_at IS NULL`, t.AccountID, strconv.Itoa(t.RuleIndex), item.After)
		} else if t.Cost != nil {
			result, err = tx.ExecContext(ctx, `UPDATE subpilot_channel_configs SET cost_cny_per_official_usd=$2,updated_at=now() WHERE account_id=$1 AND cost_cny_per_official_usd=$3`, t.AccountID, item.After, *t.Cost)
		} else {
			result, err = tx.ExecContext(ctx, `INSERT INTO subpilot_channel_configs(account_id,cost_cny_per_official_usd) VALUES ($1,$2) ON CONFLICT(account_id) DO NOTHING`, t.AccountID, item.After)
		}
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return httpapi.ErrPriceReviewConflict
		}
		if kind == "video" {
			// Keep the gateway's scheduling snapshot in step with an explicitly
			// approved cost. Never publish preview account IDs to the gateway.
			if !isolated {
				_, err = tx.ExecContext(ctx, `INSERT INTO scheduler_outbox (event_type, account_id)
VALUES ('account_changed', $1::text::bigint)`, t.AccountID)
			}
			return err
		}
		if err = upsertCostHistory(ctx, tx, t.AccountID, item.After, true); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE subpilot_cost_sync_snapshots SET current_config_cost=$2 WHERE account_id=$1`, t.AccountID, item.After)
		return err
	}
	return httpapi.ErrPriceReviewConflict
}
