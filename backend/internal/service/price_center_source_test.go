package service

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPriceSourceEndpoints(t *testing.T) {
	for _, tc := range []struct {
		source PriceSource
		want   string
	}{
		{PriceSource{Kind: "basellm"}, "https://basellm.github.io/llm-metadata/api/all.json"},
		{PriceSource{Kind: "models"}, "https://models.dev/api.json"},
		{PriceSource{Kind: "openrouter"}, "https://openrouter.ai/api/v1/models"},
		{PriceSource{Kind: "newapi", URL: "https://Prices.Example.com:443/"}, "https://prices.example.com/api/pricing"},
		{PriceSource{Kind: "ratio", URL: "https://example.com/api/ratio_config"}, "https://example.com/api/ratio_config"},
	} {
		u, err := priceSourceEndpoint(tc.source)
		require.NoError(t, err)
		require.Equal(t, tc.want, u.String())
	}
	require.Error(t, ValidatePriceSource(PriceSource{Kind: "models", URL: "https://example.com"}))
	require.Error(t, ValidatePriceSource(PriceSource{Kind: "other", URL: "https://example.com"}))
	for _, url := range []string{
		"", "http://example.com", "https://example.com:444", "https://example.com:", "https://localhost", "https://a.local",
		"https://metadata.google.internal", "https://127.0.0.1", "https://[::1]", "https://[::ffff:127.0.0.1]", "https://8.8.8.8",
		"https://user@example.com", "https://example.com?a", "https://example.com#", "https://example.com/api/ratio_config",
		"https://example.com/api/%70ricing", "https://example.com//api/pricing", "https://example.com/other",
	} {
		require.Error(t, ValidatePriceSource(PriceSource{Kind: "newapi", URL: url}), url)
	}
}

func TestPriceSourceRejectsMixedAndNonpublicDNS(t *testing.T) {
	public := net.IPAddr{IP: net.ParseIP("8.8.8.8")}
	require.True(t, publicPriceAddresses([]net.IPAddr{public, {IP: net.ParseIP("2606:4700:4700::1111")}}))
	require.False(t, publicPriceAddresses(nil))
	for _, ip := range []string{
		"127.0.0.1", "10.1.2.3", "172.16.1.2", "192.168.0.1", "169.254.169.254", "100.100.100.200",
		"168.63.129.16", "0.0.0.0", "198.18.0.1", "224.0.0.1", "240.0.0.1",
		"::", "::1", "::ffff:10.0.0.1", "fe80::1", "fc00::1234", "64:ff9b::7f00:1", "2002:7f00:1::",
	} {
		require.False(t, publicPriceAddresses([]net.IPAddr{public, {IP: net.ParseIP(ip)}}), ip)
	}
}

func TestPriceSourceAnonymousNoRedirectAndBoundedBody(t *testing.T) {
	for _, tc := range []struct {
		status int
		size   int64
		body   string
		ok     bool
	}{
		{200, 2, "{}", true}, {200, 3, "{}", false}, {200, -1, "{} ", false}, {302, 2, "{}", false}, {500, 2, "{}", false},
	} {
		calls := 0
		transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			require.Equal(t, http.MethodGet, req.Method)
			require.Equal(t, http.Header{"Accept": {"application/json"}}, req.Header)
			return &http.Response{
				StatusCode: tc.status, ContentLength: tc.size, Body: io.NopCloser(strings.NewReader(tc.body)),
				Header: http.Header{"Location": {"https://redirect.example.com"}},
			}, nil
		})
		body, err := readPriceSource(context.Background(), transport, "https://example.com/api/pricing", 2)
		require.Equal(t, 1, calls)
		if tc.ok {
			require.NoError(t, err)
			require.Equal(t, tc.body, string(body))
		} else {
			require.Error(t, err)
			require.Nil(t, body)
		}
	}
}

func TestPriceSourceMetadataPreservesProviderAndCurrency(t *testing.T) {
	rows, err := parsePriceCatalog("basellm", "", []byte(`{
		"deepseek":{"models":{
			"DS-Flash":{"cost":{"input":0.15,"output":0.6,"cache_read":0.003,"reasoning":0.6,
				"currency_options":{"CNY":{"input":1,"output":4,"cache_read":0.02}},
				"schedule":{"timezone":"UTC","fallback":"off_peak","windows":[
					{"name":"peak","weekdays":[1,2,3,4,5],"hours":["06:00-10:00","01:00-04:00"],
					 "input":0.3,"output":1.2,"cache_read":0.006}]}}},
			"image":{"modalities":{"output":["image"]},"cost":{"input":1,"output":2}},
			"DS-*":{"cost":{"input":1,"output":2}},
			"bad\u200bname":{"cost":{"input":1,"output":2}}
		}},
		"second":{"models":{"DS-Flash":{"cost":{"input":1.25,"output":2,"cache_write":0}}}}
	}`))
	require.NoError(t, err)
	require.Len(t, rows, 3)
	for _, q := range rows {
		require.Empty(t, q.Issue)
		require.Equal(t, []string{"DS-Flash"}, q.Price.Models)
		require.Equal(t, BillingModeToken, q.Price.BillingMode)
		require.Empty(t, q.Price.Platform)
	}
	require.Equal(t, "deepseek", rows[0].Provider)
	require.Equal(t, "USD", rows[0].Currency)
	require.Equal(t, 0.15e-6, *rows[0].Price.InputPrice)
	require.Equal(t, 0.003e-6, *rows[0].Price.CacheReadPrice)
	require.Equal(t, &ChannelTimePricing{
		Timezone: "Asia/Shanghai", WeekdaysOnly: true,
		Periods: []ChannelTimePricingPeriod{
			{StartTime: "09:00:00", EndTime: "12:00:00", Multiplier: 2},
			{StartTime: "14:00:00", EndTime: "18:00:00", Multiplier: 2},
		},
	}, rows[0].Price.TimePricing)
	require.Equal(t, "CNY", rows[1].Currency)
	require.Equal(t, 1e-6, *rows[1].Price.InputPrice)
	require.Equal(t, 4e-6, *rows[1].Price.OutputPrice)
	require.Nil(t, rows[1].Price.TimePricing)
	require.Equal(t, "second", rows[2].Provider)
	require.Equal(t, 1.25e-6, *rows[2].Price.InputPrice)
	require.Nil(t, rows[2].Price.CacheReadPrice)
	require.Zero(t, *rows[2].Price.CacheWritePrice)
}

func TestPriceSourceMetadataContextBreakpoints(t *testing.T) {
	rows, err := parsePriceCatalog("models", "", []byte(`{"provider":{"models":{"a":{"cost":{
		"input":1,"output":5,"context_over_200k":{"input":100,"output":500},
		"tiers":[
			{"input":2,"output":10,"cache_write":2.5,"tier":{"type":"context","size":524288}},
			{"input":3,"output":15,"tier":{"type":"context","size":1048576}}
		]}}}}}`))
	require.NoError(t, err)
	require.Empty(t, rows[0].Issue)
	p := rows[0].Price
	require.Len(t, p.Intervals, 2)
	require.NoError(t, ValidateIntervals(p.Intervals, p.BillingMode))
	require.Nil(t, p.GetIntervalForContext(524288))
	require.Equal(t, 2.5e-6, *p.GetIntervalForContext(524289).CacheWritePrice)
	require.Equal(t, 2e-6, *p.GetIntervalForContext(1048576).InputPrice)
	require.Equal(t, 3e-6, *p.GetIntervalForContext(1048577).InputPrice)
}

func TestPriceSourceRejectsAmbiguousMetadata(t *testing.T) {
	const schedule = `"schedule":{"timezone":"UTC","fallback":"off_peak","windows":[{"name":"peak","weekdays":[1,2,3,4,5],"hours":["01:00-04:00"],"input":2,"output":10}]}`
	for _, tc := range []struct{ field, issue string }{
		{`"reasoning":4`, "reasoning"},
		{`"cache_read":-0.1`, "amount"},
		{`"cache_read":0.0000001`, "amount"},
		{`"context_over_200k":{"input":2,"output":10}`, "tiers"},
		{`"tiers":[{"input":2,"output":3,"tier":{"type":"context","size":8}},{"input":3,"output":9,"tier":{"type":"context","size":4}}]`, "tiers"},
		{schedule + `,"tiers":[{"input":2,"output":3,"tier":{"type":"context","size":8}}]`, "tiers"},
		{strings.Replace(schedule, "01:00-04:00", "14:00-18:00", 1), "schedule"},
		{strings.Replace(schedule, "01:00-04:00", `01:00-04:00","03:00-05:00`, 1), "schedule"},
		{strings.Replace(schedule, `"output":10`, `"output":7`, 1), "schedule"},
		{strings.Replace(schedule, "1,2,3,4,5", "1,2", 1), "schedule"},
	} {
		body := fmt.Sprintf(`{"p":{"models":{"m":{"cost":{"input":1,"output":5,%s}}}}}`, tc.field)
		rows, err := parsePriceCatalog("models", "", []byte(body))
		require.NoError(t, err)
		require.Equal(t, tc.issue, rows[0].Issue, tc.field)
		require.Nil(t, rows[0].Price.InputPrice)
	}
}

func TestPriceSourceOpenRouterPerToken(t *testing.T) {
	rows, err := parsePriceCatalog("openrouter", "", []byte(`{"data":[
		{"id":"lab/Model:variant","pricing":{"prompt":"0.00000015","completion":"0.0000006","input_cache_read":"3e-9","input_cache_write":"5e-7","input_cache_write_1h":"7e-7"}},
		{"id":"lab/free","pricing":{"prompt":"0","completion":"0"}},
		{"id":"lab/request","pricing":{"prompt":"1e-6","completion":"2e-6","request":"0.01"}},
		{"id":"lab/tier","pricing":{"prompt":"1e-6","completion":"2e-6","overrides":[{"min_prompt_tokens":100}]}}
	]}`))
	require.NoError(t, err)
	require.Len(t, rows, 4)
	require.Equal(t, "lab", rows[0].Provider)
	require.Equal(t, "lab/Model:variant", rows[0].Model)
	require.Empty(t, rows[0].Issue)
	require.Equal(t, 1.5e-7, *rows[0].Price.InputPrice)
	require.Equal(t, 6e-7, *rows[0].Price.OutputPrice)
	require.Equal(t, 3e-9, *rows[0].Price.CacheReadPrice)
	require.Equal(t, 5e-7, *rows[0].Price.CacheWritePrice)
	require.Equal(t, 7e-7, *rows[0].Price.CacheWrite1hPrice)
	require.Equal(t, "amount", rows[1].Issue)
	require.Equal(t, "unsupported", rows[2].Issue)
	require.Equal(t, "tiers", rows[3].Issue)
}

func TestPriceSourceNewAPITokenRatios(t *testing.T) {
	for kind, body := range map[string]string{
		"newapi": `{"success":true,"data":[
			{"model_name":"a","quota_type":0,"model_ratio":0.75,"completion_ratio":4,"cache_ratio":0.1,"create_cache_ratio":1.25},
			{"model_name":"b","quota_type":0,"model_ratio":2,"completion_ratio":4,"billing_expr":"untrusted"},
			{"model_name":"c","quota_type":1,"model_ratio":1,"completion_ratio":4,"model_price":1},
			{"model_name":"d","quota_type":0,"model_ratio":2},
			{"model_name":"e","quota_type":0,"model_ratio":2,"completion_ratio":4,"billing_mode":"tiered_expr"}
		]}`,
		"ratio": `{"success":true,"data":{
			"model_ratio":{"a":0.75,"b":2,"c":1,"d":2,"e":2},"completion_ratio":{"a":4,"b":4,"c":4,"e":4},
			"cache_ratio":{"a":0.1},"create_cache_ratio":{"a":1.25},"billing_expr":{"b":"untrusted"},
			"model_price":{"c":1},"billing_mode":{"e":"tiered_expr"}
		}}`,
	} {
		rows, err := parsePriceCatalog(kind, "example.com", []byte(body))
		require.NoError(t, err)
		require.Len(t, rows, 5)
		require.Equal(t, "example.com", rows[0].Provider)
		require.Empty(t, rows[0].Issue)
		require.Equal(t, 1.5e-6, *rows[0].Price.InputPrice)
		require.Equal(t, 6e-6, *rows[0].Price.OutputPrice)
		require.Equal(t, 0.15e-6, *rows[0].Price.CacheReadPrice)
		require.Equal(t, 1.875e-6, *rows[0].Price.CacheWritePrice)
		require.Equal(t, "unsupported", rows[1].Issue)
		require.Equal(t, "unsupported", rows[2].Issue)
		require.Equal(t, "amount", rows[3].Issue)
		require.Equal(t, "unsupported", rows[4].Issue)
	}
}

func TestPriceSourceInvalidCatalogAndCaseConflict(t *testing.T) {
	for _, body := range []string{`{}`, `null`, `{"success":true,"data":[]}`, `{"success":false,"data":[{"model_name":"id"}]}`, `{"success":true}{}`} {
		_, err := parsePriceCatalog("newapi", "example.com", []byte(body))
		require.Error(t, err)
	}
	rows, err := parsePriceCatalog("newapi", "example.com", []byte(`{"success":true,"data":[
		{"model_name":"Alpha","quota_type":0,"model_ratio":1,"completion_ratio":2},
		{"model_name":"ALPHA","quota_type":0,"model_ratio":2,"completion_ratio":2}
	]}`))
	require.NoError(t, err)
	require.Len(t, rows, 2)
	for _, q := range rows {
		require.Equal(t, "duplicate", q.Issue)
		require.Nil(t, q.Price.InputPrice)
	}
}
