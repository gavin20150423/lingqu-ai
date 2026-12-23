//go:build unit

package routes

import (
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPilotRoutesAreSessionOnlyAndLimitActions(t *testing.T) {
	t.Setenv("SUBPILOT_ADMIN_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
	r := gin.New()
	group := r.Group("/admin", func(c *gin.Context) { c.Set("auth_method", c.GetHeader("X-Test-Auth")) })
	h := &handler.Handlers{Admin: &handler.AdminHandlers{Channel: &admin.ChannelHandler{}}}
	registerPilotRoutes(group, h, func(c *gin.Context) { c.AbortWithStatus(428) })
	for _, tc := range []struct {
		method, path, auth string
		status             int
	}{
		{"GET", "status", "api_key", 403},
		{"GET", "dashboard", "", 403},
		{"GET", "status", "jwt", 200},
		{"PUT", "groups/4/config", "jwt", 428},
		{"PUT", "channels/9/config", "jwt", 428},
		{"POST", "channels/9/probe", "jwt", 428},
		{"POST", "channels/9/iq-test", "jwt", 404},
		{"GET", "tasks", "api_key", 403},
		{"POST", "tasks/probe", "jwt", 428},
		{"POST", "tasks/snapshot", "api_key", 403},
		{"POST", "live-dispatch/ticket", "jwt", 404},
		{"GET", "live-dispatch/ws", "jwt", 404},
		{"POST", "video-price-monitor/run", "jwt", 404},
		{"PUT", "runtime/config", "jwt", 428},
		{"POST", "price-review", "jwt", 428},
		{"POST", "trial", "jwt", 428},
		{"GET", "membership", "jwt", 403},
		{"POST", "groups", "jwt", 428},
		{"PUT", "groups/4/dynamic", "jwt", 428},
		{"PUT", "channels/9/scheduling", "jwt", 428},
		{"PUT", "channels/9/dynamic-group", "jwt", 428},
		{"DELETE", "channel-balances/accounts/8", "jwt", 428},
		{"POST", "dispatch/select", "jwt", 404},
	} {
		req := httptest.NewRequest(tc.method, "/admin/pilot/"+tc.path, nil)
		req.Header.Set("X-Test-Auth", tc.auth)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, tc.status, w.Code, tc.path)
		if tc.status == 200 {
			require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
			require.Contains(t, w.Body.String(), `"configured":false`)
		}
	}
}
