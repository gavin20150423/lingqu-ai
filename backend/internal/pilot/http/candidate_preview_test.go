package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	"github.com/Wei-Shaw/sub2api/internal/pilot/runtime"
)

func TestCandidatePreviewLeavesRecoveryAndDispatchUntouched(t *testing.T) {
	store := runtime.NewMemoryStore()
	snapshot := staticSnapshot{ChannelSnapshot{GroupID: "7", DispatchDisabled: true,
		Candidates: []core.ChannelCandidate{{AccountID: "12", Enabled: true, ProbeRecoveryReady: true}}}}
	api := NewServer(ServerConfig{AdminToken: "local-test", Runtime: store, SnapshotProvider: snapshot})
	key := selectionLedgerKey("7", "12")
	marker := recoveryLedgerEntry{ready: false, observedAt: time.Now()}
	api.selectionLedger.recovery[key] = marker
	for _, auth := range []bool{false, true, true} {
		req := httptest.NewRequest(http.MethodGet, "/v1/admin/groups/7/candidates?platform=openai", nil)
		if auth {
			req.Header.Set("Authorization", "Bearer local-test")
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if !auth {
			if w.Code != 401 {
				t.Fatal(w.Code)
			}
			continue
		}
		var result struct {
			Request         core.SelectRequest
			DispatchEnabled bool
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil ||
			result.DispatchEnabled || result.Request.GroupID != "7" || len(result.Request.RecoveryTrialAccountIDs) != 1 {
			t.Fatalf("invalid preview code %d", w.Code)
		}
		if api.selectionLedger.recovery[key] != marker || len(api.decisions.list()) != 0 || store.Inflight("12") != 0 {
			t.Fatal("preview modified live state")
		}
	}
}
