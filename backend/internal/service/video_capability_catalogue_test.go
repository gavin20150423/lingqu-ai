package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVideoCapabilitiesMatchGroupModelCatalogue(t *testing.T) {
	repo := newVideoRepositoryStub()
	repo.tariffs = []VideoTariff{
		{Model: "public", Resolution: "720p", BillingUnit: "per_second", UnitPrice: 0.1, ReferenceVideoMultiplier: 1},
		{Model: "public", Resolution: "1080p", BillingUnit: "per_second", UnitPrice: 0.2, ReferenceVideoMultiplier: 1},
		{Model: "public", Resolution: "2160p", BillingUnit: "per_second", UnitPrice: 0.3, ReferenceVideoMultiplier: 1},
		{Model: "public", Resolution: "360p", BillingUnit: "per_second", UnitPrice: 0.4, ReferenceVideoMultiplier: 1},
		{Model: "alias", Resolution: "720p", BillingUnit: "per_request", UnitPrice: 0, ReferenceVideoMultiplier: 1},
		{Model: "other-group", Resolution: "480p", BillingUnit: "per_request", UnitPrice: 1, ReferenceVideoMultiplier: 1},
	}
	first := videoTestAccount(41, 7, "https://first.example.test")
	first.Credentials["model_mapping"] = map[string]any{"public": "private-one", "alias": "private-one"}
	first.Credentials[XiaoVideoPricingCredentialKey] = []XiaoVideoPricingRule{
		{Model: "public", Resolution: "720p", DefaultDuration: 4},
		{Model: "public", Resolution: "2160p", DefaultResolution: true}, // provider does not offer it
		{Model: "public", Resolution: "480p"},                           // no global price
		{Model: "alias", Resolution: "720p"},
	}
	second := videoTestAccount(42, 7, "https://second.example.test")
	second.Credentials["model_mapping"] = map[string]any{"public": "private-two"}
	second.Credentials[XiaoVideoPricingCredentialKey] = []XiaoVideoPricingRule{{Model: "public", Resolution: "1080p"}}
	other := videoTestAccount(43, 8, "https://third.example.test")
	other.Credentials["model_mapping"] = map[string]any{"public": "private-three", "other-group": "other-group"}
	other.Credentials[XiaoVideoPricingCredentialKey] = []XiaoVideoPricingRule{
		{Model: "public", Resolution: "360p"}, {Model: "other-group", Resolution: "480p"},
	}
	upstream := &videoHTTPUpstreamStub{do: func(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
		require.Contains(t, []string{"/v1/videos/capabilities", "/v1/models"}, req.URL.Path)
		var body string
		switch id {
		case first.ID:
			body = `{"schema_version":2,"data":[
				{"id":"47:private-one","resolutions":["360p","480p","720p"],"default_resolution":"360p",
				 "durations":[4],"max_references":{"image":1,"secret":"private-field"},"unit_price":999},
				{"id":"other-group","resolutions":["480p"]}]}`
		case second.ID:
			body = `{"schema_version":3,"data":[{"id":"private-two","resolutions":["1080p","2160p"],
				"durations_seconds":[8],"ratios":["9:16"],"max_images":3,"supports_audio":true,"cost_per_unit":1}]}`
		default:
			t.Fatal("queried a video account outside the owner's group")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	}}
	svc := newVideoServiceForTest(repo, &videoAccountRepoStub{accounts: []Account{first, second, other}}, upstream)
	ctx := context.Background()
	owner := VideoOwner{UserID: 11, APIKeyID: 22, GroupID: videoInt64Ptr(7)}
	version, got, err := svc.ListCapabilities(ctx, owner)
	require.NoError(t, err)
	require.Equal(t, 3, version)
	require.Len(t, got, 2)
	require.Equal(t, "alias", got[0]["id"])
	require.Equal(t, []string{"720p"}, got[0]["resolutions"])
	require.Equal(t, "public", got[1]["id"])
	require.Equal(t, []string{"1080p", "720p"}, got[1]["resolutions"])
	require.Equal(t, "720p", got[1]["default_resolution"])
	require.Equal(t, []float64{4, 8}, videoNumericValues(got[1]["durations"]))
	require.Equal(t, []string{"9:16"}, got[1]["aspect_ratios"])
	maxRefs, ok := got[1]["max_references"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "3", videoStringValue(maxRefs["image"]))
	require.Equal(t, false, got[1]["supports_audio"])
	require.Equal(t, false, got[1]["supports_uploads"])
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	for _, forbidden := range []string{"private", "other-group", "unit_price", "cost_per_unit", "price_offers", "pricing_variants", "account_id"} {
		require.NotContains(t, string(raw), forbidden)
	}

	models, err := svc.ListModels(ctx, owner)
	require.NoError(t, err)
	require.Len(t, models, len(got))
	for i, model := range models {
		for _, field := range []string{"id", "resolutions", "default_resolution"} {
			require.Equal(t, model[field], got[i][field], field)
		}
	}
}

func TestVideoCapabilitiesRequireGlobalTariff(t *testing.T) {
	repo := newVideoRepositoryStub()
	repo.tariffs = nil
	accounts := &videoAccountRepoStub{accounts: []Account{videoTestAccount(41, 7, "https://first.example.test")}}
	svc := newVideoServiceForTest(repo, accounts, &videoHTTPUpstreamStub{do: func(*http.Request, string, int64, int) (*http.Response, error) {
		t.Fatal("an account without a public price should be skipped")
		return nil, nil
	}})
	_, got, err := svc.ListCapabilities(context.Background(), VideoOwner{GroupID: videoInt64Ptr(7)})
	require.ErrorIs(t, err, ErrVideoPricingUnavailable)
	require.Empty(t, got)
}
