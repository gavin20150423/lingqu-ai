package admin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/util/logredact"
	"github.com/gin-gonic/gin"
)

// Management is opt-in and deliberately independent of gateway.subpilot.
// In particular, configuring this client must never change dispatch ownership.
type pilotSettings struct {
	URL                string `json:"url"`
	TokenFile          string `json:"token_file"`
	Mode               string `json:"mode"`
	ManualChecks       bool   `json:"manual_checks"`
	UpstreamReports    bool   `json:"upstream_reports"`
	Embedded           bool   `json:"embedded"`
	DatabaseFile       string `json:"database_file"`
	NewAPIDatabaseFile string `json:"newapi_database_file"`
	Management         bool   `json:"management"`
	AllowMembership    bool   `json:"allow_membership"`
	Background         bool   `json:"background"`
	Retention          bool   `json:"retention"`
	GatewayDispatch    bool   `json:"gateway_dispatch"`
}

type PilotAdmin struct {
	base, token                string
	client                     *http.Client
	isolated, writable, checks bool
	reports                    bool
	manage, membership         bool
	local                      *pilotLocal
	balancePins                map[string]string
	mu                         sync.Mutex
}

// Resolve on each admin request. Routes are registered only once, before a
// standby instance may have acquired ownership. Keep external clients shared.
func PilotResolver() func() *PilotAdmin {
	cfg, token, ok := readPilotSettings()
	fallback := &PilotAdmin{}
	if ok && !cfg.Embedded {
		fallback = pilotClient(cfg, token)
	}
	return func() *PilotAdmin {
		if p := activePilot.Load(); p != nil {
			return p
		}
		return fallback
	}
}

func NewPilotAdmin() *PilotAdmin { return PilotResolver()() }

func pilotConfigPath() string {
	path := os.Getenv("SUBPILOT_ADMIN_CONFIG")
	if path == "" {
		path = "/run/secrets/lingqu-pilot.json"
	}
	return path
}

func readPilotSettings() (pilotSettings, string, bool) {
	path := pilotConfigPath()
	raw, err := os.ReadFile(path) //nolint:gosec // G703: fixed deployment secret or SUBPILOT_ADMIN_CONFIG set by the operator, never HTTP input.
	var cfg pilotSettings
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		return cfg, "", false
	}
	token, err := os.ReadFile(cfg.TokenFile)
	if err != nil && cfg.Embedded && cfg.TokenFile == "" {
		token, err = []byte(os.Getenv("SUBPILOT_ADMIN_TOKEN")), nil
	}
	return cfg, strings.TrimSpace(string(token)), err == nil
}

func pilotClient(cfg pilotSettings, token string) *PilotAdmin {
	u, err := url.Parse(strings.TrimSpace(cfg.URL))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "https" && u.Scheme != "http") || token == "" || strings.ContainsAny(token, "\r\n") {
		return &PilotAdmin{}
	}
	// Only the dedicated, network-isolated preview may edit full legacy
	// account forms. Unknown modes default to observation only.
	isolated := cfg.Mode == "preview" && u.String() == "http://lingqu-pilot-preview:8080"
	transport := &http.Transport{MaxIdleConnsPerHost: 4, MaxConnsPerHost: 12, IdleConnTimeout: 45 * time.Second, TLSHandshakeTimeout: 8 * time.Second}
	return &PilotAdmin{
		base: strings.TrimRight(u.String(), "/") + "/v1/admin/", token: token,
		isolated: isolated, writable: isolated || cfg.Mode == "policy",
		checks:  cfg.ManualChecks && cfg.Mode == "policy",
		reports: isolated || cfg.UpstreamReports,
		client:  &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (p *PilotAdmin) Status(c *gin.Context) {
	response.Success(c, gin.H{"configured": p.client != nil, "isolated": p.isolated, "writable": p.writable, "probeAllowed": p.checks, "reportsAllowed": p.reports,
		"manage": p.manage, "membership": p.membership, "embedded": p.local != nil, "gatewayDispatch": p.local != nil && p.local.dispatch, "background": p.local != nil && p.local.background})
}

func pilotPath(c *gin.Context, pattern string) (string, bool) {
	if strings.Contains(pattern, ":id") {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id < 1 {
			response.BadRequest(c, "无效的编号")
			return "", false
		}
		pattern = strings.Replace(pattern, ":id", strconv.FormatInt(id, 10), 1)
	}
	return pattern, true
}

func pilotQuery(c *gin.Context, pattern string) string {
	var keys []string
	switch pattern {
	case "dispatch-records":
		keys = []string{"group_id", "hours"}
	case "dashboard/channels/:id/cache-metrics":
		keys = []string{"group_id"}
	case "daily-profit/overview":
		keys = []string{"date"}
	case "daily-profit/trend":
		keys = []string{"date", "days"}
	case "cost-management/history":
		keys = []string{"limit", "balance_account_id", "account_id"}
	}
	params := url.Values{}
	for _, key := range keys {
		if value := c.Query(key); value != "" && len(value) < 40 {
			params.Set(key, value)
		}
	}
	return params.Encode()
}

var errPilotMissing = errors.New("pilot endpoint unavailable")

// No API key, cookie, original path, or downstream authorization is forwarded.
func (p *PilotAdmin) request(ctx context.Context, method, path, query string, data any) (json.RawMessage, error) {
	if p.client == nil {
		return nil, errPilotMissing
	}
	timeout := 25 * time.Second
	if method == "POST" {
		timeout = 115 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var body io.Reader
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	endpoint := p.base + path
	if query != "" {
		endpoint += "?" + query
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Accept", "application/json")
	if data != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if p.local != nil && method != http.MethodGet && res.StatusCode >= 200 && res.StatusCode < 300 &&
		(strings.HasPrefix(path, "groups") || strings.HasPrefix(path, "channels/") || path == "runtime/config" || path == "price-review") {
		p.local.refresh(ctx)
	}
	if res.StatusCode == http.StatusNoContent {
		return json.RawMessage(`{}`), nil
	}
	if res.StatusCode == 404 {
		return nil, errPilotMissing
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("pilot status %d", res.StatusCode)
	}
	const size = 24 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, size+1))
	if err != nil || len(b) > size || !json.Valid(b) {
		return nil, errors.New("invalid pilot response")
	}
	return b, nil
}

func pilotFailure(c *gin.Context) {
	response.Error(c, http.StatusBadGateway, "调度管理服务暂时无法读取，请检查连接与管理授权")
}

func pilotJSON(raw []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return d.Decode(target)
}

var pilotSecretPattern = regexp.MustCompile(`(?i)(?:bearer[ \t]+[a-zA-Z0-9/+=._-]+|sk-[a-zA-Z0-9_-]{8,})`)

func (p *PilotAdmin) sanitize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			key := strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(k), "_", ""), "-", "")
			switch key {
			case "subscriptionquota", "costsynclastmessage", "apikeyfingerprint", "smtpuser", "emailrecipients":
				delete(x, k)
			case "credentials", "key", "apikey", "authorization", "accesstoken", "token", "password", "sub2apipassword", "sub2apiemail", "refreshtoken", "privatekey", "cookie", "secret", "smtpusername", "smtppassword", "barkdevicekey", "dingtalkwebhook", "dingtalksecret", "sessionkey", "contactinfo", "remark", "rechargeurl", "billingidentity", "webhook", "url":
				delete(x, k)
			case "baseurl":
				u, err := url.Parse(fmt.Sprint(child))
				if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
					delete(x, k)
				} else {
					x[k] = u.Scheme + "://" + u.Host
				}
			default:
				x[k] = p.sanitize(child)
			}
		}
	case []any:
		for i, child := range x {
			x[i] = p.sanitize(child)
		}
	case string:
		if p.token != "" && strings.Contains(x, p.token) {
			return "[已隐藏]"
		}
		if strings.ContainsAny(x, "- \t") {
			x = pilotSecretPattern.ReplaceAllString(x, "[已隐藏]")
		}
		if strings.Contains(x, "=") || (strings.Contains(x, ":") && strings.ContainsAny(x, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_")) {
			x = logredact.RedactText(x, "token", "api_key", "api-key", "apikey", "authorization", "secret", "cookie", "session_key", "key")
		}
		return x
	}
	return v
}

func pilotRevision(obj map[string]any) string {
	data, _ := json.Marshal(obj)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (p *PilotAdmin) reply(c *gin.Context, pattern string, raw json.RawMessage) {
	var obj any
	if pilotJSON(raw, &obj) != nil {
		pilotFailure(c)
		return
	}
	if pattern == "notification/config" {
		flags := map[string]any{}
		values, _ := obj.(map[string]any)
		for _, key := range []string{"bark_enabled", "email_enabled", "dingtalk_enabled", "last_test_time", "last_test_succeeded"} {
			if value, ok := values[key].(bool); ok {
				flags[key] = value
			}
			if key == "last_test_time" {
				if n, ok := values[key].(json.Number); ok {
					flags[key] = n
				}
			}
		}
		obj = flags
	}
	if pattern == "groups/:id/config" || pattern == "channels/:id/config" {
		if values, ok := obj.(map[string]any); ok {
			values["_revision"] = pilotRevision(values)
			// A legacy external PUT cannot preserve an absent cost.
			if pattern == "channels/:id/config" && values["cost_cny_per_official_usd"] == nil {
				values["_can_edit_routing"] = p.local != nil
			}
		}
	}
	response.Success(c, p.sanitize(obj))
}

func (p *PilotAdmin) Read(pattern string) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Legacy reports can log in to upstreams and query usage on a cache miss.
		if strings.HasPrefix(pattern, "daily-profit/") && !p.reports {
			response.Forbidden(c, "未启用上游用量核对")
			return
		}
		path, ok := pilotPath(c, pattern)
		if !ok {
			return
		}
		raw, err := p.request(c.Request.Context(), http.MethodGet, path, pilotQuery(c, pattern), nil)
		if err != nil {
			pilotFailure(c)
			return
		}
		p.reply(c, pattern, raw)
	}
}

func pilotBody(c *gin.Context) (map[string]any, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10))
	var body map[string]any
	if err != nil || !json.Valid(raw) || pilotJSON(raw, &body) != nil || body == nil {
		response.BadRequest(c, "参数格式错误")
		return nil, false
	}
	return body, true
}

func (p *PilotAdmin) Action(pattern string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !p.checks {
			response.Forbidden(c, "当前连接不允许主动检测")
			return
		}
		path, ok := pilotPath(c, pattern)
		if !ok {
			return
		}
		body, ok := pilotBody(c)
		if !ok {
			return
		}
		if pattern != "channels/:id/probe" || len(body) != 0 {
			response.BadRequest(c, "不支持的检测参数")
			return
		}
		raw, err := p.request(c.Request.Context(), http.MethodPost, path, "", body)
		if err != nil {
			pilotFailure(c)
			return
		}
		p.reply(c, pattern, raw)
	}
}
