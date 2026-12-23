//go:build unit

package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestModelCenterRequiresAuthentication(t *testing.T) {
	h := &ModelPlazaHandler{}
	for _, handle := range []gin.HandlerFunc{h.Center(nil, nil), h.CenterMetrics(nil, nil, nil)} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/model-center", nil)
		handle(c)
		require.Equal(t, http.StatusUnauthorized, w.Code)
		require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	}
}

func TestModelCenterDTOUsesRetailWhitelist(t *testing.T) {
	group := service.PlazaGroup{
		ID: 19, RateMultiplier: 1.4, Models: []service.PlazaModel{{
			Name: "public", Platform: service.PlatformOpenAI, ContextWindow: 64000,
			Pricing: &service.ChannelModelPricing{Models: []string{"internal-mapping"}, BillingMode: service.BillingModeToken},
		}, {
			Name: "video", Platform: service.PlatformXiaoAPI,
			VideoTariffs: []service.PlazaVideoTariff{{Resolution: "1080p", BillingUnit: "per_request", UnitPrice: 1.5}},
		}},
	}
	dto := toLocalizedModelPlazaGroups([]service.PlazaGroup{group}, map[int64]float64{19: 0.7}, "zh-CN")
	require.Len(t, dto, 1)
	require.NotNil(t, dto[0].UserRateMultiplier)
	require.Equal(t, 0.7, *dto[0].UserRateMultiplier)
	encoded, err := json.Marshal(dto)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "internal-mapping")
	require.Contains(t, string(encoded), `"context_window":64000`)
	require.Contains(t, string(encoded), `"video_tariffs":[{"resolution":"1080p"`)
}
