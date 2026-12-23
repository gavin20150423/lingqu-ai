//go:build unit

package admin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func pilotCall(t *testing.T, p *PilotAdmin, method, pattern, target, body string, status int) string {
	t.Helper()
	engine := gin.New()
	var h gin.HandlerFunc
	switch method {
	case "GET":
		h = p.Read(pattern)
	case "PUT":
		h = p.Update(pattern)
	case "POST":
		if pattern == "compare" {
			h = p.Compare
		} else {
			h = p.Action(pattern)
		}
	}
	engine.Handle(method, "/"+pattern, h)
	req := httptest.NewRequest(method, "/"+target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer downstream")
	req.Header.Set("Cookie", "private=true")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	require.Equal(t, status, rec.Code, rec.Body.String())
	return rec.Body.String()
}

func TestPilotReadOnly(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer internal-test" || r.Header.Get("Cookie") != "" || r.Method != "GET" {
			t.Error("unexpected forwarding")
		}
		if r.URL.Path == "/v1/admin/dashboard" {
			http.Redirect(w, r, "/unexpected", 302)
			return
		}
		if r.URL.Path != "/v1/admin/dispatch-records" || r.URL.RawQuery != "hours=24" {
			t.Error("unexpected URL")
		}
		fmt.Fprint(w, `{"count":9007199254740993,"base_url":"https://operator:hidden@intranet.local/a?q=hidden","info":{"api-key":"hidden","credentials":"hidden","access_token":"hidden","error":"2026-12-18 token=hidden","detail":"Bearer hidden","reason":"internal-test"}}`)
	}))
	defer s.Close()
	p := pilotClient(pilotSettings{URL: s.URL, Mode: "preview", ManualChecks: true}, "internal-test")
	require.False(t, p.isolated || p.writable || p.checks)
	pilotCall(t, p, "PUT", "groups/:id/config", "groups/3/config", "{}", 403)
	pilotCall(t, p, "POST", "channels/:id/probe", "channels/3/probe", "{}", 403)
	pilotCall(t, p, "GET", "daily-profit/overview", "daily-profit/overview", "", 403)
	pilotCall(t, p, "GET", "groups/:id/config", "groups/-1/config", "", 400)
	require.Zero(t, calls.Load())
	val := pilotCall(t, p, "GET", "dispatch-records", "dispatch-records?hours=24&admin=true", "", 200)
	require.NotContains(t, val, "hidden")
	require.NotContains(t, val, "internal-test")
	require.Contains(t, val, "9007199254740993")
	require.Contains(t, val, "https://intranet.local")
	pilotCall(t, p, "GET", "dashboard", "dashboard", "", 502)
	require.EqualValues(t, 2, calls.Load())
}

func TestPilotPolicyPatch(t *testing.T) {
	const group = "groups/:id/config"
	const account = "channels/:id/config"
	const a = "channels/9/config"
	const g = "groups/4/config"
	values := map[string]string{
		g:                   `{"group_id":"4","include_non_stream_usage":false,"dispatch_strategy":"stable_first","dispatch_tuning":{"tie_spread_quality_gap":10}}`,
		a:                   `{"account_id":"9","cost_cny_per_official_usd":0.17,"manual_priority":10,"dynamic_group_enabled":true}`,
		"channels/8/config": `{"account_id":"8"}`,
		"groups/2/config":   `{"group_id":"2","dispatch_tuning":{"balanced_cost_quality_gap":0}}`,
	}
	patch := func(path, fields string) string {
		var obj map[string]any
		require.NoError(t, pilotJSON([]byte(values[path]), &obj))
		return fmt.Sprintf(`{"_revision":"%s",%s}`, pilotRevision(obj), fields)
	}
	puts := make(chan map[string]any, 8)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/v1/admin/")
		if r.Method == "PUT" {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			puts <- body
		}
		fmt.Fprint(w, values[path])
	}))
	defer s.Close()
	p := pilotClient(pilotSettings{URL: s.URL, Mode: "policy"}, "internal-test")
	pilotCall(t, p, "PUT", group, g, `{"_revision":"stale","enabled":true}`, 409)
	pilotCall(t, p, "PUT", group, g, patch(g, `"cost_cny_per_official_usd":0`), 400)
	pilotCall(t, p, "PUT", group, g, patch(g, `"dispatch_max_attempts":11`), 422)
	pilotCall(t, p, "PUT", group, g, patch(g, `"dispatch_model_policies":[{"pattern":"["}]`), 422)
	pilotCall(t, p, "PUT", group, "groups/2/config", patch("groups/2/config", `"enabled":true`), 422)
	pilotCall(t, p, "PUT", account, a, patch(a, `"manual_priority":20`), 403)
	require.Empty(t, puts)
	pilotCall(t, p, "PUT", group, g, patch(g, `"dispatch_strategy":"balanced"`), 200)
	require.Len(t, puts, 1)
	require.Equal(t, map[string]any{"include_non_stream_usage": false, "dispatch_strategy": "balanced"}, <-puts)
	p.isolated = true
	pilotCall(t, p, "PUT", account, "channels/8/config", patch("channels/8/config", `"enabled":true`), 403)
	pilotCall(t, p, "PUT", account, a, patch(a, `"cost_cny_per_official_usd":1`), 400)
	pilotCall(t, p, "PUT", account, a, patch(a, `"manual_priority":20`), 200)
	require.Len(t, puts, 1)
	require.Equal(t, map[string]any{"account_id": "9", "cost_cny_per_official_usd": 0.17, "manual_priority": float64(20), "dynamic_group_enabled": true}, <-puts)
}

func TestPilotCompare(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.RequestURI() != "/v1/admin/groups/4/candidates?platform=openai" {
			t.Error("comparison must only read candidate snapshot")
		}
		snapshot := pilotExample()
		snapshot.Request.GroupID = "4"
		for i := range snapshot.Request.Candidates {
			snapshot.Request.Candidates[i].GroupIDs = []string{"4"}
		}
		_ = json.NewEncoder(w).Encode(snapshot)
	}))
	defer s.Close()
	p := pilotClient(pilotSettings{URL: s.URL}, "internal-test")
	const example = `{"group":"example","platform":"openai","model":"gpt-5","example":true}`
	pilotCall(t, p, "POST", "compare", "compare", example, 403)
	p.isolated = true
	var result struct {
		Data struct {
			Results []pilotComparison `json:"results"`
		} `json:"data"`
	}
	for _, body := range []string{example, `{"group":"4","platform":"openai","model":"gpt-5"}`} {
		raw := pilotCall(t, p, "POST", "compare", "compare", body, 200)
		require.NoError(t, json.Unmarshal([]byte(raw), &result))
		require.Len(t, result.Data.Results, 3)
		for _, v := range result.Data.Results {
			require.NotEmpty(t, v.ID)
			require.NotEqual(t, "C", v.ID)
			require.Equal(t, "concurrency_full", v.Excluded["C"])
		}
		require.Equal(t, "A", result.Data.Results[0].ID)
		require.Equal(t, "B", result.Data.Results[1].ID)
	}
	val := pilotCall(t, p, "POST", "compare", "compare", `{"group":"4","platform":"openai","model":"gpt-5","exclude":["A","B"]}`, 200)
	require.Equal(t, 3, strings.Count(val, `"decision":"no_channel"`))
	require.EqualValues(t, 2, calls.Load())
}
