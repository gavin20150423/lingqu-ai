package admin

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

const (
	balanceFields      = "name type base_url recharge_url key sub2api_email sub2api_password upstream_user_id recharge_multiplier balance_exchange_rate cost_sync_enabled cost_sync_locked enabled alert_enabled threshold alert_cooldown_hours contact_channel contact_info remark billing_identity"
	notificationFields = "bark_enabled bark_server_url bark_device_key bark_group dingtalk_enabled dingtalk_webhook dingtalk_secret email_enabled smtp_host smtp_port smtp_username smtp_password smtp_tls_mode email_from email_recipients"
	runtimeFields      = "dispatchEnabled dispatchOAuthPreference dispatchFailOpen dispatchSelectTimeoutMs dispatchAutoBypassFailures dispatchAutoRecover probeEnabled probeIntervalSeconds probeImageIntervalSeconds probeJitterSeconds probeMaxConcurrentAccounts probeTimeoutSeconds probeRetryCount alertMergeWindowMinutes dataRetentionDays"
)

// The legacy forms replace the full record. Keep the canonical record server
// side and return only fields which are safe to show in an admin form.
func pilotFields(data map[string]any, fields string) map[string]any {
	out := make(map[string]any)
	for _, k := range strings.Fields(fields) {
		if v, ok := data[k]; ok {
			out[k] = v
		}
	}
	return out
}

func pilotText(row map[string]any, k string) string {
	s, _ := row[k].(string)
	return strings.TrimSpace(s)
}

func pilotValidEmail(address string) bool {
	parsed, err := mail.ParseAddress(address)
	return err == nil && parsed.Address == address && !strings.ContainsAny(address, "\r\n")
}

func pilotHostAllowed(host string) bool {
	if host == "" || strings.ContainsAny(host, "/:@?#\\\r\n\t ") {
		return false
	}
	for _, trusted := range strings.Split(os.Getenv("SUBPILOT_OPERATIONS_HOSTS"), ",") {
		if strings.EqualFold(host, strings.TrimSpace(trusted)) {
			return true
		}
	}
	return false
}

func (p *PilotAdmin) validOpsURL(raw string, webhook bool) bool {
	return p.validPinnedURL(raw, webhook, "")
}

// Only balance accounts have a direct HTTP option. Keep webhook and other
// operation URL checks HTTPS-only, even for an explicitly allowed host.
func (p *PilotAdmin) validBalanceURL(raw, pin string) bool {
	return p.validPinnedURL(raw, false, pin) ||
		(p.local != nil && p.checks && !p.isolated && httpapi.PublicBalanceHTTPURL(raw))
}

// Pins are scoped to a stored balance account or its alert, never to arbitrary
// hostnames. Only manual checks on the embedded server consult them.
func (p *PilotAdmin) validPinnedURL(raw string, webhook bool, pin string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.Fragment != "" || u.User != nil || (!webhook && (u.RawQuery != "" || u.ForceQuery)) {
		return false
	}
	if u.Port() != "" && u.Port() != "443" {
		return false
	}
	return p.isolated || pilotHostAllowed(u.Hostname()) ||
		(pin != "" && p.local != nil && p.checks && p.balancePins[pin] == fmt.Sprintf("%x", sha256.Sum256([]byte(raw))))
}

func (p *PilotAdmin) manualBalancePolicy() *httpapi.ManualBalancePolicy {
	return &httpapi.ManualBalancePolicy{
		AllowAccount: func(id int64, raw string) bool {
			return p.validBalanceURL(raw, strconv.FormatInt(id, 10))
		},
		AllowAlerts: func(n httpapi.NotificationConfigDTO) bool {
			return p.balanceAlertsAllowed(map[string]any{
				"bark_enabled": n.BarkEnabled, "bark_server_url": n.BarkServerURL,
				"dingtalk_enabled": n.DingTalkEnabled, "dingtalk_webhook": n.DingTalkWebhook,
				"email_enabled": n.EmailEnabled, "smtp_host": n.SMTPHost,
				"smtp_port": json.Number(strconv.Itoa(n.SMTPPort)), "smtp_tls_mode": n.SMTPTLSMode,
			}, true)
		},
	}
}

func pilotInt(v any, low, high int64) bool {
	n, ok := v.(json.Number)
	i, err := n.Int64()
	return ok && err == nil && i >= low && i <= high
}

func pilotValidForm(data map[string]any, fields string) bool {
	if len(data) == 0 {
		return false
	}
	allowed := strings.Fields(fields)
	for k, v := range data {
		if !slices.Contains(allowed, k) {
			return false
		}
		switch k {
		case "enabled", "alert_enabled", "cost_sync_enabled", "cost_sync_locked", "bark_enabled", "dingtalk_enabled", "email_enabled", "dispatchEnabled", "dispatchFailOpen", "dispatchAutoRecover", "probeEnabled":
			if _, ok := v.(bool); !ok {
				return false
			}
		case "balance_exchange_rate", "recharge_multiplier", "threshold":
			n, ok := v.(json.Number)
			number, err := n.Float64()
			if !ok || err != nil || number < 0 || (k != "threshold" && number == 0) {
				return false
			}
		case "upstream_user_id":
			if !pilotInt(v, 0, 1<<63-1) {
				return false
			}
		case "auto_refresh_minutes":
			if !pilotInt(v, 0, 10080) {
				return false
			}
		case "alert_cooldown_hours":
			if !pilotInt(v, 1, 8760) {
				return false
			}
		case "smtp_port":
			if !pilotInt(v, 1, 65535) {
				return false
			}
		case "smtp_tls_mode":
			if v != "starttls" && v != "tls" {
				return false
			}
		case "type":
			if v != "newapi" && v != "sub2api" {
				return false
			}
		case "contact_channel":
			if v != "" && v != "qq" && v != "telegram" && v != "wechat" {
				return false
			}
		case "dispatchOAuthPreference":
			if v != "off" && v != "healthy_tiebreak" && v != "prefer_healthy" {
				return false
			}
		case "dispatchSelectTimeoutMs":
			if !pilotInt(v, 20, 5000) {
				return false
			}
		case "dispatchAutoBypassFailures":
			if !pilotInt(v, 1, 100) {
				return false
			}
		case "probeIntervalSeconds":
			if !pilotInt(v, 1, 86400) {
				return false
			}
		case "probeImageIntervalSeconds":
			if !pilotInt(v, 60, 86400) {
				return false
			}
		case "probeJitterSeconds":
			if !pilotInt(v, 0, 3600) {
				return false
			}
		case "probeMaxConcurrentAccounts":
			if !pilotInt(v, 1, 64) {
				return false
			}
		case "probeTimeoutSeconds":
			if !pilotInt(v, 1, 300) {
				return false
			}
		case "probeRetryCount":
			if !pilotInt(v, 0, 5) {
				return false
			}
		case "alertMergeWindowMinutes":
			if !pilotInt(v, 0, 1440) {
				return false
			}
		case "dataRetentionDays":
			if !pilotInt(v, 1, 1) && !pilotInt(v, 3, 3) && !pilotInt(v, 7, 7) {
				return false
			}
		default:
			s, ok := v.(string)
			if !ok || len(s) > 4096 || strings.ContainsAny(s, "\x00\r\n") || (k == "name" && (strings.TrimSpace(s) == "" || len(s) > 192)) {
				return false
			}
			if (k == "sub2api_email" || k == "email_from" || k == "email") && s != "" && !pilotValidEmail(s) {
				return false
			}
			if k == "email_recipients" && s != "" {
				for _, addr := range strings.Split(strings.ReplaceAll(s, ";", ","), ",") {
					if !pilotValidEmail(strings.TrimSpace(addr)) {
						return false
					}
				}
			}
		}
	}
	return true
}

func (p *PilotAdmin) opsRead(c *gin.Context, path string) map[string]any {
	raw, err := p.request(c.Request.Context(), http.MethodGet, path, "", nil)
	var data map[string]any
	if err != nil || pilotJSON(raw, &data) != nil || data == nil {
		pilotFailure(c)
		return nil
	}
	return data
}

func pilotMatchesVersion(c *gin.Context, data map[string]any, revision string) bool {
	if data == nil || revision == "" || pilotRevision(data) != revision {
		response.Error(c, http.StatusConflict, "设置已更新，请关闭窗口后重新核对")
		return false
	}
	return true
}

func (p *PilotAdmin) opsConfig(c *gin.Context, path string) {
	var out map[string]any
	switch path {
	case "notification/settings":
		v := p.opsRead(c, "notification/config")
		if v == nil {
			return
		}
		out = pilotFields(v, "bark_enabled bark_group email_enabled dingtalk_enabled smtp_host smtp_port smtp_tls_mode")
		out["_revision"] = pilotRevision(v)
		for _, k := range []string{"bark_server_url", "dingtalk_webhook", "smtp_username", "email_from", "email_recipients"} {
			out["has_"+k] = pilotText(v, k) != ""
		}
	case "runtime/settings":
		v := p.opsRead(c, "runtime/config")
		if v == nil {
			return
		}
		out = pilotFields(v, runtimeFields)
		out["_revision"] = pilotRevision(v)
	case "channel-balances/config":
		v := p.opsRead(c, "channel-balances/overview")
		if v == nil {
			return
		}
		settings, ok := v["settings"].(map[string]any)
		if !ok {
			pilotFailure(c)
			return
		}
		out = pilotFields(settings, "auto_refresh_minutes")
		out["_revision"] = pilotRevision(settings)
		rows, _ := v["items"].([]any)
		items := make([]any, 0, len(rows))
		for _, r := range rows {
			row, ok := r.(map[string]any)
			if !ok {
				continue
			}
			item := pilotFields(row, "id name type base_url enabled upstream_user_id balance_exchange_rate recharge_multiplier cost_sync_enabled cost_sync_locked threshold alert_enabled alert_cooldown_hours contact_channel has_key has_sub2api_password")
			// PostgreSQL stores these IDs as BIGINT. Preserve every digit when
			// the browser reads or edits New API users above Number.MAX_SAFE_INTEGER.
			if userID, ok := row["upstream_user_id"].(json.Number); ok {
				item["upstream_user_id"] = userID.String()
			}
			item["_revision"] = pilotRevision(row)
			for _, k := range []string{"sub2api_email", "contact_info", "remark", "billing_identity", "recharge_url"} {
				item["has_"+k] = pilotText(row, k) != ""
			}
			items = append(items, item)
		}
		out["items"] = items
	default:
		response.BadRequest(c, "不支持的设置")
		return
	}
	response.Success(c, p.sanitize(out))
}

// Never proxy raw refresh responses. The legacy service may include untrusted
// upstream error text and credential-bearing URLs in the message fields.
func (p *PilotAdmin) opsWrite(c *gin.Context, path string, payload any) {
	raw, err := p.request(c.Request.Context(), c.Request.Method, path, "", payload)
	if err != nil {
		if err.Error() == "pilot status 409" && strings.HasSuffix(path, "/refresh") {
			response.Error(c, http.StatusConflict, "余额刷新正在执行，请勿重复操作")
			return
		}
		response.Error(c, http.StatusBadGateway, "调度服务未完成本次操作，请检查参数或连接并刷新后核对")
		return
	}
	result := gin.H{"success": true}
	if path == "channel-balances/accounts/refresh" {
		var rows []struct {
			ID      int64 `json:"id"`
			Success bool  `json:"success"`
			Skipped bool  `json:"skipped,omitempty"`
		}
		if pilotJSON(raw, &rows) != nil {
			pilotFailure(c)
			return
		}
		good, skipped := 0, 0
		for _, r := range rows {
			if r.Skipped {
				skipped++
			} else if r.Success {
				good++
			}
		}
		result["succeeded"], result["failed"], result["skipped"] = good, len(rows)-good-skipped, skipped
		result["results"] = rows
	}
	response.Success(c, result)
}

func (p *PilotAdmin) Operations(pattern string) gin.HandlerFunc {
	return func(c *gin.Context) {
		path, ok := pilotPath(c, pattern)
		if !ok {
			return
		}
		method := c.Request.Method
		refresh := strings.HasSuffix(pattern, "/refresh")
		outbound := refresh || pattern == "notification/test"
		if !p.manage && (!p.checks || pattern != "channel-balances/accounts/:id/refresh") {
			response.Forbidden(c, "当前连接没有管理权限")
			return
		}
		if outbound && (!p.checks || p.isolated) {
			response.Forbidden(c, "当前连接未开启上游请求")
			return
		}
		if method == http.MethodGet {
			p.opsConfig(c, path)
			return
		}
		data, ok := pilotBody(c)
		if !ok {
			return
		}
		revision := pilotText(data, "_revision")
		delete(data, "_revision")
		if (method == http.MethodDelete || refresh || pattern == "notification/test") && len(data) > 0 {
			response.BadRequest(c, "请检查操作参数")
			return
		}

		// Serialize read-modify-write operations with other config editors.
		// Long-running network checks should not hold the policy lock.
		if !outbound {
			p.mu.Lock()
			defer p.mu.Unlock()
		}
		switch pattern {
		case "runtime/config":
			if !pilotValidForm(data, runtimeFields) {
				response.BadRequest(c, "运行参数超出范围")
				return
			}
			if (p.isolated && data["dispatchEnabled"] == true) || ((p.isolated || !p.checks) && data["probeEnabled"] == true) {
				response.Forbidden(c, "该环境不能开启真实调度或探测")
				return
			}
			curr := p.opsRead(c, path)
			if curr == nil || !pilotMatchesVersion(c, curr, revision) {
				return
			}
			p.opsWrite(c, path, data)
		case "notification/config", "notification/test":
			p.opsNotify(c, path, data, revision)
		case "channel-balances/settings", "channel-balances/accounts", "channel-balances/accounts/:id", "channel-balances/accounts/:id/refresh", "channel-balances/accounts/refresh":
			p.opsBalances(c, path, data, revision)
		default:
			response.BadRequest(c, "不支持的操作")
		}
	}
}

// Browser forms cannot change an existing destination for stored credentials.
// Replacing an upstream requires a new account and explicit credentials.
func (p *PilotAdmin) opsBalances(c *gin.Context, path string, patch map[string]any, revision string) {
	if path == "channel-balances/accounts" {
		p.opsAccount(c, path, nil, patch)
		return
	}
	overview := p.opsRead(c, "channel-balances/overview")
	if overview == nil {
		return
	}
	rows, _ := overview["items"].([]any)
	id := c.Param("id")
	var account map[string]any
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		n, _ := row["id"].(json.Number)
		if id != "" && id == n.String() {
			account = row
			break
		}
	}
	if id != "" && account == nil {
		response.Error(c, http.StatusNotFound, "余额账号已删除，请刷新")
		return
	}
	if path == "channel-balances/settings" {
		curr, _ := overview["settings"].(map[string]any)
		if !pilotMatchesVersion(c, curr, revision) {
			return
		}
		if !pilotValidForm(patch, "auto_refresh_minutes") || curr["cost_sync_interval_minutes"] == nil {
			response.BadRequest(c, "请核对刷新周期和原有成本同步设置")
			return
		}
		if patch["auto_refresh_minutes"] != json.Number("0") && !p.isolated {
			if !p.checks {
				response.Forbidden(c, "自动查询需开启上游请求")
				return
			}
			if !p.opsDestinationsAllowed(c, rows) {
				return
			}
		}
		patch["cost_sync_interval_minutes"] = curr["cost_sync_interval_minutes"]
		p.opsWrite(c, path, patch)
		return
	}
	if strings.HasSuffix(path, "/refresh") {
		if account != nil {
			if account["enabled"] != true {
				response.BadRequest(c, "请先启用余额账号")
				return
			}
			rows = []any{account}
		}
		if !p.balanceDestinationsAllowed(c, rows, true, account == nil) {
			return
		}
		p.opsWrite(c, path, nil)
		return
	}
	if !pilotMatchesVersion(c, account, revision) {
		return
	}
	if c.Request.Method == http.MethodDelete {
		p.opsWrite(c, path, nil)
		return
	}
	p.opsAccount(c, path, account, patch)
}

func (p *PilotAdmin) opsDestinationsAllowed(c *gin.Context, rows []any) bool {
	return p.balanceDestinationsAllowed(c, rows, false, false)
}

func (p *PilotAdmin) balanceDestinationsAllowed(c *gin.Context, rows []any, manual, batch bool) bool {
	checkAlerts := false
	manual = manual && p.local != nil && p.checks
	approved, skipped := 0, 0
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		if row["enabled"] != true {
			continue
		}
		pin := ""
		if manual {
			id, _ := row["id"].(json.Number)
			pin = id.String()
		}
		if !p.validBalanceURL(pilotText(row, "base_url"), pin) {
			if manual && batch {
				skipped++
				continue
			}
			response.Forbidden(c, "上游地址未加入服务器授权主机列表")
			return false
		}
		approved++
		checkAlerts = checkAlerts || row["alert_enabled"] == true
	}
	if approved == 0 && skipped > 0 {
		response.Forbidden(c, "没有已授权的余额账号")
		return false
	}
	if checkAlerts {
		settings := p.opsRead(c, "notification/config")
		if settings == nil {
			return false
		}
		if !p.balanceAlertsAllowed(settings, manual) {
			response.Forbidden(c, "请先核对告警接收服务的授权主机")
			return false
		}
	}
	return true
}

func (p *PilotAdmin) opsAccount(c *gin.Context, path string, old, patch map[string]any) {
	if id, ok := patch["upstream_user_id"].(string); ok {
		val, err := strconv.ParseInt(id, 10, 64)
		if err != nil || val <= 0 {
			response.BadRequest(c, "请填写有效的上游用户 ID")
			return
		}
		patch["upstream_user_id"] = json.Number(strconv.FormatInt(val, 10))
	}
	if !pilotValidForm(patch, balanceFields) {
		response.BadRequest(c, "请核对账号名称、类型和数值范围")
		return
	}
	if old != nil {
		if _, ok := patch["base_url"]; ok {
			response.BadRequest(c, "请为新地址单独创建账号")
			return
		}
		if _, ok := patch["type"]; ok {
			response.BadRequest(c, "请为新类型单独创建账号")
			return
		}
	}
	if u := pilotText(patch, "recharge_url"); u != "" {
		parsed, err := url.Parse(u)
		if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil {
			response.BadRequest(c, "充值地址需使用 HTTPS")
			return
		}
	}
	data := pilotFields(old, balanceFields)
	delete(data, "key")
	delete(data, "sub2api_password")
	for k, v := range patch {
		data[k] = v
	}
	if pilotText(data, "name") == "" || pilotText(data, "type") == "" || pilotText(data, "base_url") == "" {
		response.BadRequest(c, "名称、类型和服务地址必填")
		return
	}
	validDestination := p.validBalanceURL(pilotText(data, "base_url"), "")
	if old == nil && !validDestination {
		message := "请填写已授权主机的 HTTPS 服务地址，不含查询参数"
		if p.local != nil && p.checks && !p.isolated {
			message = "请填写已授权的 HTTPS 地址或 HTTP 公网 IP 地址，不含凭据和查询参数"
		}
		response.BadRequest(c, message)
		return
	}
	if !p.isolated && (old == nil || patch["enabled"] == true || patch["cost_sync_enabled"] == true || patch["key"] != nil || patch["sub2api_password"] != nil) {
		if !validDestination {
			response.Forbidden(c, "请先在服务端核对上游主机")
			return
		}
		if !p.checks && (patch["enabled"] == true || patch["cost_sync_enabled"] == true || (old == nil && data["enabled"] != false)) {
			response.Forbidden(c, "未授权外部请求，只能创建停用的账号")
			return
		}
	}
	if data["type"] == "newapi" && !pilotInt(data["upstream_user_id"], 1, 1<<63-1) {
		response.BadRequest(c, "New API 账号需填写上游用户 ID")
		return
	}
	if data["type"] != "newapi" && data["type"] != "sub2api" {
		response.BadRequest(c, "该余额账号类型已不受支持")
		return
	}
	if p.isolated {
		if pilotText(patch, "key") != "" || pilotText(patch, "sub2api_password") != "" {
			response.BadRequest(c, "隔离预览使用示例凭据，请勿填写真实密钥和密码")
			return
		}
		if old == nil {
			data["key"] = "local-example-only"
		}
		if data["type"] == "sub2api" && data["cost_sync_enabled"] == true {
			if pilotText(data, "sub2api_email") == "" {
				data["sub2api_email"] = "preview@example.invalid"
			}
			if old["has_sub2api_password"] != true {
				data["sub2api_password"] = "local-example-only"
			}
		}
	}
	if old == nil && pilotText(data, "key") == "" {
		response.BadRequest(c, "请提供上游访问凭据")
		return
	}
	p.opsWrite(c, path, data)
}

func (p *PilotAdmin) validAlertHosts(data map[string]any) bool {
	return p.balanceAlertsAllowed(data, false)
}

func (p *PilotAdmin) balanceAlertsAllowed(data map[string]any, manual bool) bool {
	pin := ""
	if manual {
		pin = "dingtalk_webhook"
	}
	if data["bark_enabled"] == true && !p.validOpsURL(pilotText(data, "bark_server_url"), false) {
		return false
	}
	if data["dingtalk_enabled"] == true && !p.validPinnedURL(pilotText(data, "dingtalk_webhook"), true, pin) {
		return false
	}
	if data["email_enabled"] == true {
		if !p.isolated && !pilotHostAllowed(pilotText(data, "smtp_host")) {
			return false
		}
		if data["smtp_tls_mode"] == "none" || (!pilotInt(data["smtp_port"], 465, 465) && !pilotInt(data["smtp_port"], 587, 587) && !pilotInt(data["smtp_port"], 25, 25)) {
			return false
		}
	}
	return true
}

func (p *PilotAdmin) opsNotify(c *gin.Context, path string, patch map[string]any, revision string) {
	old := p.opsRead(c, "notification/config")
	if old == nil {
		return
	}
	if path == "notification/test" {
		if !p.validAlertHosts(old) {
			response.Forbidden(c, "请核对通知服务地址和服务器授权主机")
			return
		}
		if old["bark_enabled"] != true && old["dingtalk_enabled"] != true && old["email_enabled"] != true {
			response.BadRequest(c, "尚未启用通知渠道")
			return
		}
		p.opsWrite(c, path, nil)
		return
	}
	if !pilotMatchesVersion(c, old, revision) {
		return
	}
	if !pilotValidForm(patch, notificationFields) {
		response.BadRequest(c, "请核对通知参数和邮件地址")
		return
	}
	data := pilotFields(old, notificationFields+" last_test_time last_test_succeeded last_test_message")
	for _, k := range []string{"bark_device_key", "smtp_password", "dingtalk_secret"} {
		delete(data, k)
		if p.isolated && pilotText(patch, k) != "" {
			response.BadRequest(c, "隔离预览不能写入真实凭据")
			return
		}
	}
	for k, v := range patch {
		data[k] = v
	}
	if !p.isolated {
		// A disabled destination can be enabled later by a legacy client.
		// Validate new URLs at write time without rewriting untouched settings.
		if (pilotText(patch, "bark_server_url") != "" && !p.validOpsURL(pilotText(patch, "bark_server_url"), false)) ||
			(pilotText(patch, "dingtalk_webhook") != "" && !p.validOpsURL(pilotText(patch, "dingtalk_webhook"), true)) ||
			(pilotText(patch, "smtp_host") != "" && !pilotHostAllowed(pilotText(patch, "smtp_host"))) {
			response.Forbidden(c, "请核对通知服务地址和服务器授权主机")
			return
		}
		if patch["bark_server_url"] != nil && pilotText(patch, "bark_server_url") != pilotText(old, "bark_server_url") && pilotText(patch, "bark_device_key") == "" {
			response.BadRequest(c, "修改推送地址时请重新填写设备密钥")
			return
		}
		if (patch["smtp_host"] != nil || patch["smtp_port"] != nil || patch["smtp_username"] != nil) && pilotText(old, "smtp_host") != "" && pilotText(patch, "smtp_password") == "" {
			response.BadRequest(c, "修改邮件服务器或账号时请重新填写授权码")
			return
		}
		if !p.checks && (patch["bark_enabled"] == true || patch["dingtalk_enabled"] == true || patch["email_enabled"] == true) {
			response.Forbidden(c, "实际启用通知需开放网络操作")
			return
		}
	} else {
		for _, key := range []string{"dingtalk_webhook", "smtp_username"} {
			if pilotText(patch, key) != "" {
				response.BadRequest(c, "隔离预览仅支持示例凭据")
				return
			}
		}
		if data["bark_enabled"] == true {
			if old["bark_enabled"] != true {
				data["bark_device_key"] = "local-example-only"
			}
			if pilotText(data, "bark_server_url") == "" {
				data["bark_server_url"] = "https://example.invalid"
			}
		}
		if data["dingtalk_enabled"] == true && pilotText(old, "dingtalk_webhook") == "" {
			data["dingtalk_webhook"] = "https://example.invalid/preview"
		}
	}
	if !p.validAlertHosts(data) {
		response.BadRequest(c, "请核对 HTTPS 地址、邮件端口及服务器授权主机")
		return
	}
	p.opsWrite(c, path, data)
}
