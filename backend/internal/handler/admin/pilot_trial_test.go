//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pilot/transport"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPilotTrialIsolatedLifecycle(t *testing.T) {
	for _, outcome := range []string{"success", "failure", "release", "cancel", "denied", "invalid"} {
		t.Run(outcome, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var paths []string
			var requestID string
			local := transport.Local{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := strings.TrimPrefix(r.URL.Path, "/v1/dispatch/")
				paths = append(paths, path)
				require.Equal(t, "1", r.Header.Get("X-SubPilot-Isolated-Trial"))
				require.Empty(t, r.Header.Get("Authorization"))
				require.NoError(t, r.Context().Err())
				var req map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
				if path == "select" {
					requestID = req["request_id"].(string)
					require.True(t, strings.HasPrefix(requestID, "local-demo-"))
					_, _ = w.Write([]byte(`{"decision":"selected","reason":"highest_score","group_id":"4","account":{"id":"9","name":"private-info"},"lease":{"id":"private-lease","account_id":"9"},"skipped_by_reason":{"private-tag":1}}`))
					return
				}
				require.Equal(t, requestID, req["request_id"])
				require.Equal(t, "private-lease", req["lease_id"])
				require.Equal(t, "9", req["account_id"])
				require.NotContains(t, req, "official_usd_used")
				if path == "report-failure" {
					require.Equal(t, float64(503), req["status_code"])
				}
				if path == "report-success" && outcome == "cancel" {
					cancel()
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})}
			p := &PilotAdmin{local: &pilotLocal{}, isolated: outcome != "denied", client: &http.Client{Transport: local}}
			mode := outcome
			if mode == "cancel" {
				mode = "success"
			}
			engine := gin.New()
			engine.POST("/trial", p.Trial)
			req := httptest.NewRequest("POST", "/trial", strings.NewReader(`{"group":"4","platform":"openai","model":"test","outcome":"`+mode+`"}`)).WithContext(ctx)
			req.Header.Set("Authorization", "private-downstream")
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			require.NotContains(t, rec.Body.String(), "private-")
			require.False(t, p.client.Transport.(transport.Local).Trial)
			switch outcome {
			case "invalid", "denied":
				require.Empty(t, paths)
				if outcome == "denied" {
					require.Equal(t, 403, rec.Code)
				} else {
					require.Equal(t, 400, rec.Code)
				}
			case "cancel":
				require.Equal(t, 502, rec.Code)
				require.Equal(t, []string{"select", "report-success", "release-lease"}, paths)
			default:
				require.Equal(t, 200, rec.Code)
				command := "report-" + mode
				if mode == "release" {
					command = "release-lease"
				}
				require.Equal(t, []string{"select", command}, paths)
				require.Contains(t, rec.Body.String(), requestID)
			}
		})
	}
}
