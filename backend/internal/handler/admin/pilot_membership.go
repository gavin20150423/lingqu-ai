package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pilot/storage"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

// Deliberately project only routing properties. Never copy credentials, price
// schedules or the rest of a group DTO through a read/edit/save cycle.
const pilotGroupsSQL = `SELECT row_to_json(g) FROM (
 SELECT id::text, name, platform, rate_multiplier AS "rateMultiplier",
 auto_assign_accounts_by_rate AS "autoAssignAccountsByRate", auto_assign_max_rate AS "autoAssignMaxRate"
 FROM groups WHERE deleted_at IS NULL AND ($1='' OR id::text=$1) ORDER BY groups.id) g`
const pilotAccountsSQL = `SELECT row_to_json(a) FROM (
 SELECT a.id::text, a.name, a.platform, a.schedulable, coalesce(c.dynamic_group_enabled,true) AS "dynamicGroupEnabled",
 coalesce(c.enabled,true) AS "channelEnabled"
 FROM accounts a LEFT JOIN subpilot_channel_configs c ON c.account_id=a.id::text
 WHERE a.deleted_at IS NULL AND ($1='' OR a.id::text=$1) ORDER BY a.id) a`
const pilotBindingsSQL = `SELECT row_to_json(b) FROM (
 SELECT b.account_id::text AS account,b.group_id::text AS "group", coalesce(b.auto_managed,false) AS automatic
 FROM account_groups b JOIN accounts a ON a.id=b.account_id JOIN groups g ON g.id=b.group_id
 WHERE a.deleted_at IS NULL AND g.deleted_at IS NULL ORDER BY b.group_id,b.account_id) b`

func (p *PilotAdmin) membershipRows(ctx context.Context, tx *sql.Tx, q string, args ...any) ([]map[string]any, error) {
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]map[string]any, 0)
	for rows.Next() {
		var raw []byte
		var item map[string]any
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := pilotJSON(raw, &item); err != nil {
			return nil, err
		}
		if q != pilotBindingsSQL {
			item["_revision"] = pilotRevision(item)
		}
		p.sanitize(item)
		result = append(result, item)
	}
	return result, rows.Err()
}

func pilotDynamicInput(body map[string]any, create bool) bool {
	enabled, ok := body["autoAssignAccountsByRate"].(bool)
	if _, present := body["autoAssignMaxRate"]; !ok || !present {
		return false
	}
	if enabled {
		v, ok := body["autoAssignMaxRate"].(json.Number)
		rate, err := v.Float64()
		if !ok || err != nil || rate < 0 {
			return false
		}
	} else if body["autoAssignMaxRate"] != nil {
		return false
	}
	if !create {
		return len(body) == 3 && body["_revision"] != nil
	}
	name, _ := body["name"].(string)
	platform, _ := body["platform"].(string)
	return len(body) == 4 && strings.TrimSpace(name) != "" && len(name) <= 100 && slices.Contains([]string{"openai", "anthropic", "gemini", "grok", "antigravity", "openrouter", "xiaoapi"}, platform)
}

func (p *PilotAdmin) Membership(pattern string) gin.HandlerFunc {
	return func(c *gin.Context) {
		read := pattern == "membership"
		if p.local == nil || (!read && !p.membership) {
			response.Forbidden(c, "当前连接未开放分组管理")
			return
		}
		if _, ok := pilotPath(c, pattern); !ok {
			return
		}
		ctx := c.Request.Context()
		if !read {
			p.mu.Lock()
			defer p.mu.Unlock()
		}
		tx, err := p.local.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: read})
		if err != nil {
			pilotFailure(c)
			return
		}
		defer func() { _ = tx.Rollback() }()
		if read {
			groups, e := p.membershipRows(ctx, tx, pilotGroupsSQL, "")
			if e != nil {
				pilotFailure(c)
				return
			}
			accounts, e := p.membershipRows(ctx, tx, pilotAccountsSQL, "")
			if e != nil {
				pilotFailure(c)
				return
			}
			bindings, e := p.membershipRows(ctx, tx, pilotBindingsSQL)
			if e != nil || tx.Commit() != nil {
				pilotFailure(c)
				return
			}
			response.Success(c, gin.H{"groups": groups, "accounts": accounts, "bindings": bindings})
			return
		}
		body, ok := pilotBody(c)
		if !ok {
			return
		}
		create := pattern == "groups"
		group := create || pattern == "groups/:id/dynamic"
		enabled, flag := body["enabled"].(bool)
		if group && !pilotDynamicInput(body, create) || !group && (!flag || len(body) != 2) {
			response.BadRequest(c, "请检查分组条件和调度开关")
			return
		}
		id := c.Param("id")
		var bindings *storage.BindingGuard
		if !create {
			query := pilotAccountsSQL
			if group {
				query = pilotGroupsSQL
			}
			items, err := p.membershipRows(ctx, tx, query, id)
			if err != nil {
				pilotFailure(c)
				return
			}
			if len(items) != 1 || items[0]["_revision"] != body["_revision"] {
				response.Error(c, 409, "配置已更新，请刷新后再保存")
				return
			}
			bindings, err = storage.LockBindings(ctx, tx, id, group)
			if err != nil {
				pilotFailure(c)
				return
			}
		}
		switch pattern {
		case "groups":
			name, ok := body["name"].(string)
			if !ok || strings.TrimSpace(name) == "" {
				response.BadRequest(c, "请检查分组名称")
				return
			}
			err = tx.QueryRowContext(ctx, `INSERT INTO groups(name,platform,rate_multiplier,auto_assign_accounts_by_rate,auto_assign_max_rate,status,subscription_type,is_exclusive)
 VALUES ($1,$2,1,$3,$4,'active','standard',false) RETURNING id::text`, strings.TrimSpace(name), body["platform"], body["autoAssignAccountsByRate"], body["autoAssignMaxRate"]).Scan(&id)
		case "groups/:id/dynamic":
			_, err = tx.ExecContext(ctx, `UPDATE groups SET auto_assign_accounts_by_rate=$2,auto_assign_max_rate=$3,updated_at=now() WHERE id=$1 AND deleted_at IS NULL`, id, body["autoAssignAccountsByRate"], body["autoAssignMaxRate"])
		case "channels/:id/scheduling":
			_, err = tx.ExecContext(ctx, `UPDATE accounts SET schedulable=$2,updated_at=now() WHERE id=$1 AND deleted_at IS NULL`, id, enabled)
			if err == nil {
				_, err = tx.ExecContext(ctx, `INSERT INTO subpilot_channel_configs(account_id,enabled) VALUES ($1,$2)
 ON CONFLICT (account_id) DO UPDATE SET enabled=excluded.enabled,updated_at=now()`, id, enabled)
			}
		case "channels/:id/dynamic-group":
			_, err = tx.ExecContext(ctx, `INSERT INTO subpilot_channel_configs(account_id,dynamic_group_enabled) VALUES ($1,$2)
 ON CONFLICT (account_id) DO UPDATE SET dynamic_group_enabled=excluded.dynamic_group_enabled,updated_at=now()`, id, enabled)
		default:
			response.BadRequest(c, "不支持的分组操作")
			return
		}
		if err == nil {
			err = bindings.Restore(ctx, tx, true)
		}
		if err == nil && !p.isolated {
			// A membership change can also remove a binding. Rebuild from authoritative
			// rows so a previous group cannot retain an account after reassignment.
			_, err = tx.ExecContext(ctx, `INSERT INTO scheduler_outbox(event_type) VALUES ('full_rebuild')`)
		}
		if err != nil || tx.Commit() != nil {
			response.Error(c, 409, "未能保存，请核对名称、分组条件和最新配置")
			return
		}
		p.local.refresh(ctx)
		response.Success(c, gin.H{"id": id})
	}
}

// Keep the pricing column out of routing writes. An INSERT can fire the old
// automatic assignment trigger, so guard membership even on the first edit.
func savePilotRouting(ctx context.Context, db *sql.DB, id string, cost any, patch map[string]any) error {
	if !validPilotPatch(patch, true) {
		return errPilotMissing
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	args := []any{id}
	columns, params := []string{"account_id"}, []string{"$1"}
	updates := []string{"updated_at=now()"}
	for _, field := range strings.Fields(pilotAccountSettings) {
		if v, ok := patch[field]; ok {
			args = append(args, v)
			columns = append(columns, field)
			arg := fmt.Sprintf("$%d", len(args))
			params = append(params, arg)
			updates = append(updates, field+"="+arg)
		}
	}
	var guard *storage.BindingGuard
	var query string
	if cost == nil {
		var live bool
		if err = tx.QueryRowContext(ctx, "SELECT true FROM accounts WHERE id=$1 AND deleted_at IS NULL FOR UPDATE", id).Scan(&live); err != nil {
			return err
		}
		guard, err = storage.LockBindings(ctx, tx, id, false)
		if err != nil {
			return err
		}
		// Zero is the legacy "inherit" default. Never upsert an explicit price
		// over a concurrent edit. Some existing databases also allow NULL.
		query = "INSERT INTO subpilot_channel_configs (" + strings.Join(columns, ",") + ") VALUES (" + strings.Join(params, ",") + ") ON CONFLICT (account_id) DO UPDATE SET " + strings.Join(updates, ",") + " WHERE subpilot_channel_configs.cost_cny_per_official_usd IS NULL"
	} else {
		args = append(args, cost)
		query = "UPDATE subpilot_channel_configs SET " + strings.Join(updates, ",") + " WHERE account_id=$1 AND cost_cny_per_official_usd=" + fmt.Sprintf("$%d", len(args))
	}
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errPilotMissing
	}
	if err = guard.Restore(ctx, tx, false); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *PilotAdmin) editChannel(c *gin.Context, pattern, path string, current, patch map[string]any) {
	id := c.Param("id")
	ctx := c.Request.Context()
	if current["account_id"] != id || savePilotRouting(ctx, p.local.db, id, current["cost_cny_per_official_usd"], patch) != nil {
		response.Error(c, 409, "账号、成本或分组已变更，请刷新后再保存")
		return
	}
	p.local.refresh(ctx)
	raw, err := p.request(ctx, http.MethodGet, path, "", nil)
	if err != nil {
		pilotFailure(c)
		return
	}
	p.reply(c, pattern, raw)
}
