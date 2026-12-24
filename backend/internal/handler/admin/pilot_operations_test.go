//go:build unit

package admin

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPilotOperations(t *testing.T) {
	type request struct {
		method, path string
		body         map[string]any
	}
	writes := make(chan request, 10)
	const balance = `{"settings":{"auto_refresh_minutes":30,"cost_sync_interval_minutes":40},"items":[{"id":9,"name":"old","type":"sub2api","base_url":"https://a.example/private","enabled":true,"key":"hidden","sub2api_email":"hidden@example.org","sub2api_password":"hidden","contact_info":"hidden","recharge_multiplier":1.2,"cost_sync_locked":true,"cost_sync_enabled":true,"billing_identity":"hidden","has_key":true,"has_sub2api_password":true}]}`
	const notification = `{"bark_enabled":false,"bark_server_url":"https://a.example","dingtalk_enabled":false,"dingtalk_webhook":"https://a.example?token=hidden","smtp_host":"a.example","smtp_username":"hidden","email_recipients":"hidden@example.org","smtp_port":587,"smtp_tls_mode":"starttls","last_test_message":"hidden"}`
	const runtime = `{"dispatchEnabled":false,"probeEnabled":false,"probeIntervalSeconds":60,"dataRetentionDays":3}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/v1/admin/")
		if r.Method == "GET" {
			record, ok := map[string]string{"channel-balances/overview": balance, "notification/config": notification, "runtime/config": runtime}[path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, record)
			return
		}
		var data map[string]any
		_ = json.NewDecoder(r.Body).Decode(&data)
		writes <- request{r.Method, path, data}
		if r.Method == "DELETE" {
			w.WriteHeader(204)
			return
		}
		_, _ = io.WriteString(w, `{"success":true,"key":"hidden","message":"hidden"}`)
	}))
	defer s.Close()
	p := pilotClient(pilotSettings{URL: s.URL}, "fixture")
	call := func(method, path string, body map[string]any, status int) map[string]any {
		t.Helper()
		r := gin.New()
		r.Handle(method, "/"+path, p.Operations(path))
		w := httptest.NewRecorder()
		encoded, err := json.Marshal(body)
		require.NoError(t, err)
		r.ServeHTTP(w, httptest.NewRequest(method, "/"+strings.ReplaceAll(path, ":id", "9"), strings.NewReader(string(encoded))))
		require.Equal(t, status, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "hidden")
		var result struct {
			Data map[string]any `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		return result.Data
	}
	command := func() request {
		t.Helper()
		require.Len(t, writes, 1)
		return <-writes
	}
	const account = "channel-balances/accounts/:id"
	call("GET", "channel-balances/config", nil, 403)
	call("POST", "channel-balances/accounts", map[string]any{}, 403)
	p.manage = true
	p.isolated = true
	for _, path := range []string{"notification/test", "channel-balances/accounts/refresh", "channel-balances/accounts/:id/refresh"} {
		call("POST", path, map[string]any{}, 403)
	}
	call("PUT", "runtime/config", map[string]any{"dispatchEnabled": true}, 403)
	require.Empty(t, writes)
	cfg := call("GET", "channel-balances/config", nil, 200)
	row := cfg["items"].([]any)[0].(map[string]any)
	require.Equal(t, "https://a.example", row["base_url"])
	rev := row["_revision"]
	call("DELETE", account, map[string]any{"_revision": "stale"}, 409)
	call("PUT", account, map[string]any{"_revision": rev, "base_url": "https://b.example"}, 400)
	call("PUT", account, map[string]any{"_revision": rev, "key": "credential"}, 400)
	call("PUT", account, map[string]any{"_revision": rev, "cost_cny_per_official_usd": 0}, 400)
	require.Empty(t, writes)
	call("PUT", account, map[string]any{"_revision": rev, "name": "new"}, 200)
	saved := command().body
	require.Equal(t, "new", saved["name"])
	require.Equal(t, 1.2, saved["recharge_multiplier"])
	require.Equal(t, "https://a.example/private", saved["base_url"])
	require.Equal(t, true, saved["cost_sync_locked"])
	require.Equal(t, "hidden", saved["contact_info"])
	require.Equal(t, "hidden@example.org", saved["sub2api_email"])
	require.NotContains(t, saved, "key")
	require.NotContains(t, saved, "sub2api_password")
	call("PUT", "channel-balances/settings", map[string]any{"_revision": cfg["_revision"], "auto_refresh_minutes": 0}, 200)
	require.Equal(t, float64(40), command().body["cost_sync_interval_minutes"])
	call("POST", "channel-balances/accounts", map[string]any{"name": "upstream", "type": "newapi", "upstream_user_id": 42, "base_url": "https://example.invalid"}, 200)
	require.NotEmpty(t, command().body["key"])
	call("DELETE", account, map[string]any{"_revision": rev}, 200)
	require.Equal(t, "channel-balances/accounts/9", command().path)
	rt := call("GET", "runtime/settings", nil, 200)
	call("PUT", "runtime/config", map[string]any{"_revision": rt["_revision"], "probeMaxConcurrentAccounts": 65}, 400)
	call("PUT", "runtime/config", map[string]any{"_revision": rt["_revision"], "probeIntervalSeconds": 120}, 200)
	require.Equal(t, map[string]any{"probeIntervalSeconds": float64(120)}, command().body)
	note := call("GET", "notification/settings", nil, 200)
	call("PUT", "notification/config", map[string]any{"_revision": note["_revision"], "bark_group": "other"}, 200)
	settings := command().body
	require.Equal(t, "https://a.example?token=hidden", settings["dingtalk_webhook"])
	require.Equal(t, "hidden@example.org", settings["email_recipients"])
	require.Equal(t, "other", settings["bark_group"])
	p.isolated = false
	p.checks = true
	t.Setenv("SUBPILOT_OPERATIONS_HOSTS", "a.example")
	call("PUT", "notification/config", map[string]any{"_revision": note["_revision"], "dingtalk_webhook": "https://other.example/internal"}, 403)
	call("PUT", "notification/config", map[string]any{"_revision": note["_revision"], "smtp_host": "other.example"}, 403)
	require.Empty(t, writes)
	call("POST", "channel-balances/accounts/:id/refresh", map[string]any{}, 200)
	require.Equal(t, "channel-balances/accounts/9/refresh", command().path)
	t.Setenv("SUBPILOT_OPERATIONS_HOSTS", "another.example")
	call("POST", "channel-balances/accounts/:id/refresh", map[string]any{}, 403)
	require.Empty(t, writes)
	p.local = &pilotLocal{}
	p.balancePins = map[string]string{"9": fmt.Sprintf("%x", sha256.Sum256([]byte("https://a.example/private")))}
	call("POST", "channel-balances/accounts/:id/refresh", map[string]any{}, 200)
	require.Equal(t, "channel-balances/accounts/9/refresh", command().path)
	p.balancePins = nil
	call("POST", "channel-balances/accounts/:id/refresh", map[string]any{}, 403)
	require.Empty(t, writes)
}

func TestPilotDirectBalanceOperations(t *testing.T) {
	t.Setenv("SUBPILOT_OPERATIONS_HOSTS", "")
	const base = "http://8.8.8.8:8080"
	const record = `{"settings":{"auto_refresh_minutes":30,"cost_sync_interval_minutes":40},"items":[{"id":76,"name":"direct","type":"sub2api","enabled":true,"base_url":"` + base + `"}]}`
	const batch = `[{"id":76,"success":true,"balance":120,"unit":"hidden"},{"id":7,"success":false,"message":"hidden"},{"id":8,"success":false,"skipped":true,"alert_message":"hidden"}]`
	// Only the local admin stub receives HTTP requests. No balance target is contacted.
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/admin/channel-balances/overview":
			_, _ = io.WriteString(w, record)
		case "/v1/admin/channel-balances/accounts/refresh":
			_, _ = io.WriteString(w, batch)
		case "/v1/admin/channel-balances/accounts/76/refresh", "/v1/admin/channel-balances/accounts", "/v1/admin/channel-balances/accounts/76", "/v1/admin/channel-balances/settings":
			_, _ = io.WriteString(w, `{"success":true,"message":"hidden"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	p := pilotClient(pilotSettings{URL: s.URL, Mode: "policy", ManualChecks: true}, "fixture")
	p.manage = true
	call := func(method, path, body string, expected int) map[string]any {
		t.Helper()
		router := gin.New()
		router.Handle(method, "/"+path, p.Operations(path))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, "/"+strings.ReplaceAll(path, ":id", "76"), strings.NewReader(body)))
		require.Equal(t, expected, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "hidden")
		var result struct {
			Data map[string]any `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		return result.Data
	}
	const accounts = "channel-balances/accounts"
	const single = accounts + "/:id/refresh"
	const create = `{"name":"new","type":"sub2api","key":"hidden","base_url":"` + base + `/path"}`
	call("POST", single, "{}", 403) // Standalone cannot opt into direct HTTP.
	p.local = &pilotLocal{}
	p.checks = false
	call("POST", single, "{}", 403)
	require.False(t, p.validBalanceURL(base, ""))
	p.checks = true
	p.isolated = true
	require.False(t, p.validBalanceURL(base, ""))
	p.isolated = false
	p.manage = false
	call("POST", accounts, create, 403)
	p.manage = true
	call("POST", accounts, create, 200)
	call("POST", accounts, strings.ReplaceAll(create, "8.8.8.8", "127.0.0.1"), 400)
	call("POST", single, "{}", 200)
	result := call("POST", accounts+"/refresh", "{}", 200)
	require.Equal(t, float64(1), result["succeeded"])
	require.Equal(t, float64(1), result["failed"])
	require.Equal(t, float64(1), result["skipped"])
	require.Equal(t, []any{
		map[string]any{"id": float64(76), "success": true},
		map[string]any{"id": float64(7), "success": false},
		map[string]any{"id": float64(8), "success": false, "skipped": true},
	}, result["results"])
	cfg := call("GET", "channel-balances/config", "", 200)
	row := cfg["items"].([]any)[0].(map[string]any)
	call("PUT", accounts+"/:id", fmt.Sprintf(`{"_revision":%q,"enabled":true,"key":"hidden"}`, row["_revision"]), 200)
	call("PUT", accounts+"/:id", fmt.Sprintf(`{"_revision":%q,"base_url":"http://1.1.1.1"}`, row["_revision"]), 400)
	call("PUT", "channel-balances/settings", fmt.Sprintf(`{"_revision":%q,"auto_refresh_minutes":45}`, cfg["_revision"]), 200)
	policy := p.manualBalancePolicy()
	require.True(t, policy.AllowAccount(76, base))
	require.False(t, policy.AllowAccount(76, "http://127.0.0.1"))
	require.False(t, p.validOpsURL(base, false))
	require.False(t, p.validAlertHosts(map[string]any{"bark_enabled": true, "bark_server_url": base}))
	require.False(t, p.balanceAlertsAllowed(map[string]any{"dingtalk_enabled": true, "dingtalk_webhook": base}, true))
}

func TestManualBalancePinsReadIndependentFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "pilot.json")
	t.Setenv("SUBPILOT_ADMIN_CONFIG", file)
	require.Nil(t, readManualBalancePins())
	require.NoError(t, os.WriteFile(file+".balance-pins", []byte(`{"4":"ok","bad":1}`), 0600))
	require.Nil(t, readManualBalancePins())
	require.NoError(t, os.WriteFile(file+".balance-pins", []byte(`{"4":"ok"}`), 0600))
	require.Equal(t, map[string]string{"4": "ok"}, readManualBalancePins())
}

func TestManualBalancePinsDoNotAuthorizeConfigurationOrNewTargets(t *testing.T) {
	t.Setenv("SUBPILOT_OPERATIONS_HOSTS", "")
	const address = "https://source.example/one"
	const webhook = "https://notify.example/webhook?k=fixture"
	hash := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
	p := &PilotAdmin{local: &pilotLocal{}, checks: true, balancePins: map[string]string{
		"7": hash(address), "8": hash("http://legacy.example:8080"), "dingtalk_webhook": hash(webhook),
	}}
	policy := p.manualBalancePolicy()
	require.True(t, policy.AllowAccount(7, address))
	require.False(t, policy.AllowAccount(7, address+"/other"))
	require.False(t, policy.AllowAccount(8, address))
	require.False(t, policy.AllowAccount(8, "http://legacy.example:8080"))
	require.False(t, p.validOpsURL(address, false))
	require.False(t, p.validOpsURL(webhook, true))
	settings := map[string]any{"dingtalk_enabled": true, "dingtalk_webhook": webhook}
	require.True(t, p.balanceAlertsAllowed(settings, true))
	require.False(t, p.validAlertHosts(settings))
	settings["dingtalk_webhook"] = webhook + "x"
	require.False(t, p.balanceAlertsAllowed(settings, true))
	rows := []any{
		map[string]any{"id": json.Number("7"), "base_url": address, "enabled": true},
		map[string]any{"id": json.Number("8"), "base_url": "http://legacy.example:8080", "enabled": true},
	}
	check := func(items []any, manual, batch bool) bool {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		return p.balanceDestinationsAllowed(c, items, manual, batch)
	}
	require.True(t, check(rows, true, true))
	require.False(t, check(rows, false, true))
	require.False(t, check(rows[1:], true, true))
	require.False(t, check(rows[1:], true, false))
	p.checks = false
	require.False(t, policy.AllowAccount(7, address))
}

func TestPilotOperationsURL(t *testing.T) {
	p := &PilotAdmin{}
	t.Setenv("SUBPILOT_OPERATIONS_HOSTS", "a.example, b.example")
	require.True(t, p.validOpsURL("https://a.example/path", false))
	require.True(t, p.validOpsURL("https://b.example:443/path?token=fixture", true))
	for _, u := range []string{"https://a.example.internal", "https://a.example@b.example/", "http://a.example", "https://a.example:22/", "https://a.example/?private=x", "https://127.0.0.1/", "https://[::1]/", "https://a.example/#path"} {
		require.False(t, p.validOpsURL(u, false))
	}
}
