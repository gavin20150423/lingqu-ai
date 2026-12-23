package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGroupHandlerPriceCenterFields(t *testing.T) {
	svc := newStubAdminService()
	h := NewGroupHandler(svc, nil, nil)
	r := gin.New()
	r.POST("/groups", h.Create)
	r.PUT("/groups/:id", h.Update)
	call := func(method, path, body string) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}

	const price = `{"name":"group","long_context_pricing_enabled":true,
		"model_pricing":[{"models":["chat"],"billing_mode":"token","input_price":0,"fast_multiplier":2}],
		"video_model_prices":{"grok-imagine-video":{"720p":0.12}},
		"search_price_per_1k":0.15,"audio_realtime_price_per_min":0,
		"audio_tts_price_per_million_chars":0.17,"audio_stt_price_per_hour":0.18}`
	call(http.MethodPost, "/groups", price)
	created := svc.createdGroups[0]
	require.True(t, created.LongContextPricingEnabled)
	require.Len(t, created.ModelPricing, 1)
	require.Equal(t, 2.0, *created.ModelPricing[0].FastMultiplier)
	require.Equal(t, 0.0, *created.ModelPricing[0].InputPrice)
	require.Equal(t, 0.12, created.VideoModelPrices["grok-imagine-video"]["720p"])
	require.Equal(t, 0.15, *created.SearchPricePer1k)
	require.Equal(t, 0.0, *created.AudioRealtimePricePerMin)
	require.Equal(t, 0.17, *created.AudioTTSPricePerMillionChars)
	require.Equal(t, 0.18, *created.AudioSTTPricePerHour)

	call(http.MethodPut, "/groups/1", price)
	updated := svc.updatedGroups[0]
	require.True(t, *updated.LongContextPricingEnabled)
	require.Equal(t, created.ModelPricing, *updated.ModelPricing)
	require.Equal(t, created.VideoModelPrices, updated.VideoModelPrices)
	require.Equal(t, created.SearchPricePer1k, updated.SearchPricePer1k)
	require.Equal(t, created.AudioRealtimePricePerMin, updated.AudioRealtimePricePerMin)
	require.Equal(t, created.AudioTTSPricePerMillionChars, updated.AudioTTSPricePerMillionChars)
	require.Equal(t, created.AudioSTTPricePerHour, updated.AudioSTTPricePerHour)

	call(http.MethodPut, "/groups/1", `{"name":"renamed"}`)
	renamed := svc.updatedGroups[1]
	require.Nil(t, renamed.ExpectedUpdatedAt)
	require.Nil(t, renamed.LongContextPricingEnabled)
	require.Nil(t, renamed.ModelPricing)
	require.Nil(t, renamed.VideoModelPrices)
	require.Nil(t, renamed.SearchPricePer1k)
	require.Nil(t, renamed.AudioRealtimePricePerMin)
	require.Nil(t, renamed.AudioTTSPricePerMillionChars)
	require.Nil(t, renamed.AudioSTTPricePerHour)

	call(http.MethodPut, "/groups/1", `{"model_pricing":[],"video_model_prices":{},"long_context_pricing_enabled":false,"audio_stt_price_per_hour":-1}`)
	cleared := svc.updatedGroups[2]
	require.NotNil(t, cleared.ModelPricing)
	require.Empty(t, *cleared.ModelPricing)
	require.NotNil(t, cleared.VideoModelPrices)
	require.Empty(t, cleared.VideoModelPrices)
	require.False(t, *cleared.LongContextPricingEnabled)
	require.Equal(t, -1.0, *cleared.AudioSTTPricePerHour)

	call(http.MethodPut, "/groups/1", `{"rate_multiplier":1.2,"expected_updated_at":"2026-08-20T15:30:10.123456+08:00"}`)
	versioned := svc.updatedGroups[3]
	require.NotNil(t, versioned.ExpectedUpdatedAt)
	require.Equal(t, "2026-08-20T07:30:10.123456Z", versioned.ExpectedUpdatedAt.UTC().Format(time.RFC3339Nano))
}
