//go:build unit

package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestUpdateSettings_ChannelMonitorMode(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &settingHandlerRepoStub{values: map[string]string{service.SettingKeyChannelMonitorMode: "v1"}}
	svc := service.NewSettingService(repo, &config.Config{Default: config.DefaultConfig{UserConcurrency: 5}})
	handler := NewSettingHandler(svc, nil, nil, nil, nil, nil, nil)

	for _, tc := range []struct{ body, want string }{
		{`{"channel_monitor_enabled":true,"channel_monitor_mode":"v2"}`, "v2"},
		{`{"channel_monitor_hide_throughput":true}`, "v2"},
		{`{"channel_monitor_mode":"v1"}`, "v1"},
	} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPut, "/api/v1/admin/settings", strings.NewReader(tc.body))
		c.Request.Header.Set("Content-Type", "application/json")
		handler.UpdateSettings(c)
		require.Equal(t, http.StatusOK, rec.Code)
		var response struct {
			Data struct {
				Mode string `json:"channel_monitor_mode"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
		require.Equal(t, tc.want, response.Data.Mode)
		require.Equal(t, tc.want, repo.values[service.SettingKeyChannelMonitorMode])
	}
	require.Contains(t, diffSettings(
		&service.SystemSettings{ChannelMonitorMode: "v1"},
		&service.SystemSettings{ChannelMonitorMode: "v2"},
		nil, nil, UpdateSettingsRequest{},
	), "channel_monitor_mode")
}
