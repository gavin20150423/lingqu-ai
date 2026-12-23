package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// Prices exposes review actions only. The legacy endpoints that mutate rules,
// model mappings and user-facing prices remain unavailable.
func (p *PilotAdmin) Prices(c *gin.Context) {
	var payload any
	var query string
	method := c.Request.Method
	validKind := func(kind string) bool { return kind == "costs" || kind == "video" }
	if method == http.MethodGet {
		kind := c.Query("kind")
		if !validKind(kind) {
			response.BadRequest(c, "未知的报价类型")
			return
		}
		query = url.Values{"kind": {kind}}.Encode()
	} else {
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if method != http.MethodPost || !p.manage || !ok || subject.UserID <= 0 {
			response.Forbidden(c, "当前连接仅支持查看成本")
			return
		}
		obj, ok := pilotBody(c)
		if !ok {
			return
		}
		raw, _ := json.Marshal(obj)
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		var cmd httpapi.PriceReviewCommand
		_, scoped := obj["balance_account_id"]
		if d.Decode(&cmd) != nil || !validKind(cmd.Kind) || !cmd.ValidScope() || (scoped && cmd.BalanceID == nil) || cmd.Actor != 0 || (cmd.Example && !p.isolated) {
			response.BadRequest(c, "报价参数不正确")
			return
		}
		cmd.Actor = subject.UserID
		cmd.Isolated = p.isolated
		switch cmd.Action {
		case "approve", "reject":
			if len(cmd.ID) != 36 {
				response.BadRequest(c, "请重新选择待确认报价")
				return
			}
		case "scan":
			if !p.checks || p.isolated {
				response.Forbidden(c, "当前连接未开放上游检查")
				return
			}
		case "propose":
			if len(cmd.Target) != 64 || !httpapi.ValidPriceCost(cmd.After) {
				response.BadRequest(c, "请核对采购成本和目标账号")
				return
			}
		case "settings":
			if _, ok := obj["settings"]; !ok {
				response.BadRequest(c, "缺少检查设置")
				return
			}
		default:
			response.BadRequest(c, "不支持此报价操作")
			return
		}
		if cmd.Action == "approve" {
			p.mu.Lock()
			defer p.mu.Unlock()
		}
		payload = cmd
	}
	raw, err := p.request(c.Request.Context(), method, "price-review", query, payload)
	if err != nil {
		if err.Error() == "pilot status 409" {
			if cmd, ok := payload.(httpapi.PriceReviewCommand); ok && cmd.Action == "scan" {
				response.Error(c, http.StatusConflict, "报价检查正在执行，请勿重复操作")
				return
			}
			response.Error(c, http.StatusConflict, "报价已处理、配置变更、成本锁定或未获授权调整分组，请刷新后核对")
			return
		}
		pilotFailure(c)
		return
	}
	p.reply(c, "price-review", raw)
}
