package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	"github.com/Wei-Shaw/sub2api/internal/pilot/runtime"
)

func TestDispatchSelectPurchaseViaContext(t *testing.T) {
	a, b := httpCandidate("a"), httpCandidate("b")
	a.Metrics5m = core.WindowMetrics{Requests: 40, Successes: 40}
	b.Metrics5m = a.Metrics5m
	*a.CostCNYPerOfficialUSD = .01
	api := NewServer(ServerConfig{
		Runtime: runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{
			GroupID: "speed", GroupConfig: GroupConfigDTO{GroupID: "speed", Enabled: true, DispatchStrategy: "cost_first"},
			Candidates: []core.ChannelCandidate{a, b},
		}},
		EventSink: &recordingSink{},
	})
	r := httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", strings.NewReader(`{"request_id":"purchase","platform":"openai","group_id":"speed","model":"gpt-5"}`))
	ctx := core.WithPurchaseLookup(r.Context(), func(group, platform, model, account string) (core.TokenPurchase, bool) {
		if group != "speed" || platform != "openai" || model != "gpt-5" {
			t.Fatalf("lookup escaped request context: %q %q %q", group, platform, model)
		}
		price := map[string]float64{"a": 8e-6, "b": 1e-6}[account]
		return core.TokenPurchase{Input: price, Output: price}, true
	})
	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, r.WithContext(ctx))
	var got selectResponse
	if resp.Code != http.StatusOK || json.Unmarshal(resp.Body.Bytes(), &got) != nil || got.Account.ID != "b" || strings.Contains(strings.ToLower(resp.Body.String()), "purchases") {
		t.Fatalf("unexpected dispatch: %s", resp.Body.String())
	}
}
