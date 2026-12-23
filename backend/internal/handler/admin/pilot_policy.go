package admin

import (
	"encoding/json"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

const pilotGroupSettings = "enabled dispatch_strategy include_non_stream_usage forced_account_id preferred_account_id forced_fallback sticky_ttl_ms max_acceptable_ttft_ms probe_interval_seconds dispatch_max_attempts dispatch_retry_budget_ms dispatch_image_retry_budget_ms dispatch_adaptive_timeout dispatch_adaptive_timeout_min_ms dispatch_adaptive_timeout_max_ms dispatch_adaptive_timeout_factor dispatch_model_policies dispatch_tuning"
const pilotAccountSettings = "enabled manual_priority max_concurrency probe_interval_seconds probe_model probe_prompt probe_as_claude_code client_type"

func validPilotPatch(patch map[string]any, account bool) bool {
	keys := strings.Fields(pilotGroupSettings)
	if account {
		keys = strings.Fields(pilotAccountSettings)
	}
	if len(patch) == 0 {
		return false
	}
	for k, v := range patch {
		if !slices.Contains(keys, k) || v == nil {
			return false
		}
		switch k {
		case "dispatch_strategy":
			if v != "stable_first" && v != "balanced" && v != "cost_first" {
				return false
			}
		case "forced_fallback":
			if v != "smart" && v != "reject" && v != "strict" && v != "" {
				return false
			}
		case "client_type":
			if v != "normal" && v != "claude_code" && v != "" {
				return false
			}
		case "enabled", "include_non_stream_usage", "dispatch_adaptive_timeout", "probe_as_claude_code":
			if _, ok := v.(bool); !ok {
				return false
			}
		case "forced_account_id", "preferred_account_id":
			if v != "" {
				id, _ := v.(string)
				n, err := strconv.ParseInt(id, 10, 64)
				if err != nil || n <= 0 {
					return false
				}
			}
		case "probe_prompt", "probe_model":
			if text, ok := v.(string); !ok || len(text) > 8192 {
				return false
			}
		case "dispatch_model_policies", "dispatch_tuning":
			// Checked together with inherited fields before forwarding.
		default:
			n, ok := v.(json.Number)
			if !ok {
				return false
			}
			num, err := n.Float64()
			_, intErr := n.Int64()
			if err != nil || (num < 0 && k != "manual_priority") || (k != "dispatch_adaptive_timeout_factor" && intErr != nil) {
				return false
			}
		}
	}
	return true
}

// The legacy service normalizes *all* model rules and tuning on any PUT.
// Refuse values which would be silently dropped, defaulted, or clamped.
func pilotPolicyLossless(current, patch map[string]any) bool {
	value := func(k string) any {
		if v, ok := patch[k]; ok {
			return v
		}
		return current[k]
	}
	within := func(v any, max float64, integer, positive bool) bool {
		n, ok := v.(json.Number)
		if !ok {
			return false
		}
		number, err := n.Float64()
		if err != nil || number < 0 || number > max || (positive && number == 0) {
			return false
		}
		_, err = n.Int64()
		return !integer || err == nil
	}
	for _, key := range []string{"dispatch_max_attempts", "dispatch_retry_budget_ms", "dispatch_image_retry_budget_ms",
		"dispatch_adaptive_timeout_min_ms", "dispatch_adaptive_timeout_max_ms", "dispatch_adaptive_timeout_factor"} {
		max := 300000.
		if key == "dispatch_max_attempts" || key == "dispatch_adaptive_timeout_factor" {
			max = 10
		}
		if v := value(key); v != nil && !within(v, max, key != "dispatch_adaptive_timeout_factor", false) {
			return false
		}
	}
	if v := value("dispatch_model_policies"); v != nil {
		rules, ok := v.([]any)
		if !ok || len(rules) > 20 {
			return false
		}
		for _, raw := range rules {
			rule, _ := raw.(map[string]any)
			pattern, _ := rule["pattern"].(string)
			if pattern == "" || pattern != strings.TrimSpace(pattern) {
				return false
			}
			if _, err := path.Match(strings.ToLower(pattern), "model"); err != nil {
				return false
			}
			for k, v := range rule {
				if k != "pattern" && !(k == "max_attempts" && within(v, 10, true, false)) &&
					!(k == "retry_budget_ms" && within(v, 300000, true, false)) {
					return false
				}
			}
		}
	}
	if v := value("dispatch_tuning"); v != nil {
		tuning, ok := v.(map[string]any)
		if !ok {
			return false
		}
		for k, number := range tuning {
			var max float64
			integer := false
			switch k {
			case "stable_first_cost_tie_quality_gap", "balanced_cost_quality_gap", "cost_first_degraded_quality_gap",
				"degraded_fallback_quality_gap", "cost_first_band_quality_gap", "tie_spread_quality_gap", "oauth_preference_quality_gap":
				max = 2000
			case "cost_first_band_relative_tolerance", "sticky_max_relative_premium":
				max = 1
			case "sticky_max_absolute_premium":
				max = 10
			case "unobserved_exploration_modulo", "unobserved_exploration_starved_modulo", "quarantined_canary_modulo", "quarantined_canary_starved_modulo":
				max, integer = 4096, true
			case "unobserved_exploration_starved_wait_ms":
				max, integer = 86400000, true
			default:
				return false
			}
			if !within(number, max, integer, true) {
				return false
			}
		}
	}
	return true
}

// Serialize edits made through this gateway. A legacy writer can still edit the
// external store independently; never blindly replay a stale full object.
func (p *PilotAdmin) Update(pattern string) gin.HandlerFunc {
	account := pattern == "channels/:id/config"
	return func(c *gin.Context) {
		if !p.writable || (account && !p.isolated && !p.manage) {
			response.Forbidden(c, "当前连接仅支持查看这项配置")
			return
		}
		path, ok := pilotPath(c, pattern)
		if !ok {
			return
		}
		patch, ok := pilotBody(c)
		if !ok {
			return
		}
		version, _ := patch["_revision"].(string)
		delete(patch, "_revision")
		if version == "" || !validPilotPatch(patch, account) {
			response.BadRequest(c, "请检查调度参数和配置版本")
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		ctx := c.Request.Context()
		old, err := p.request(ctx, http.MethodGet, path, "", nil)
		var current map[string]any
		if err != nil || pilotJSON(old, &current) != nil || current == nil {
			pilotFailure(c)
			return
		}
		if pilotRevision(current) != version {
			response.Error(c, 409, "调度设置已更新，请刷新后重新核对")
			return
		}
		if account {
			if p.local != nil {
				p.editChannel(c, pattern, path, current, patch)
				return
			}
			// Legacy account PUT is a full replacement and turns absent costs into zero.
			if current["cost_cny_per_official_usd"] == nil || current["account_id"] != c.Param("id") {
				response.Forbidden(c, "保留原账号成本，请先核对采购规则")
				return
			}
			for key, value := range patch {
				current[key] = value
			}
			patch = current
		} else {
			if current["group_id"] != c.Param("id") {
				response.BadRequest(c, "分组不匹配")
				return
			}
			if !pilotPolicyLossless(current, patch) {
				response.Error(c, http.StatusUnprocessableEntity, "旧版调度服务会改写部分策略参数，请核对模型规则和调度范围后再保存")
				return
			}
			// Older servers default this to true on an unrelated config update.
			if _, sent := patch["include_non_stream_usage"]; !sent {
				if oldValue, ok := current["include_non_stream_usage"].(bool); ok {
					patch["include_non_stream_usage"] = oldValue
				}
			}
		}
		raw, err := p.request(ctx, http.MethodPut, path, "", patch)
		if err != nil {
			pilotFailure(c)
			return
		}
		p.reply(c, pattern, raw)
	}
}
