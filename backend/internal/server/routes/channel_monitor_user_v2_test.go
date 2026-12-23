package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2UserEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	settings := newChannelMonitorModeSettings(true, service.ChannelMonitorModeV1)
	auth := func(c *gin.Context) {
		if c.GetHeader("Authorization") == "" {
			c.AbortWithStatus(401)
			return
		}
		c.Next()
	}
	RegisterUserRoutes(router.Group("/api/v1"), &handler.Handlers{}, auth, func(c *gin.Context) { c.Next() }, settings, nil)
	paths := map[string]string{}
	for _, r := range router.Routes() {
		paths[r.Path] = r.Handler
	}
	for _, name := range []string{"dimensions", "snapshot", "models", "matrix", "errors", "users", "quality", "quality/preview"} {
		path := "/api/v1/channel-monitor-v2/" + name
		require.Contains(t, paths, path)
		require.NotContains(t, paths[path], ".Admin")
		for _, authenticated := range []bool{false, true} {
			r := httptest.NewRequest(http.MethodGet, path, nil)
			if authenticated {
				r.Header.Set("Authorization", "unit")
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if authenticated {
				require.Equal(t, 403, w.Code)
				require.Contains(t, w.Body.String(), "CHANNEL_MONITOR_MODE_MISMATCH")
			} else {
				require.Equal(t, 401, w.Code)
			}
		}
	}
	require.NotContains(t, paths, "/api/v1/channel-monitor-v2/config")
}
