package httpapi

import (
	"encoding/json"
	"math"
	"testing"
)

func TestParseVideoUpstreamSpecsPreservesReferenceLimitsAndDescription(t *testing.T) {
	body := []byte(`{"data":[{"id":"minimax-h3-quantized-768p","resolution":"768p","max_images":4,"max_videos":0,"max_audios":0,"description":"H3 量化视频" ,"pricing":{"amount":0.04,"currency":"USD","mode":"second"}}]}`)
	specs, err := parseVideoUpstreamSpecs(body, "ctmoai")
	if err != nil || len(specs) != 1 {
		t.Fatalf("parseVideoUpstreamSpecs: specs=%+v err=%v", specs, err)
	}
	spec := specs[0]
	if spec.ReferenceImageCount == nil || *spec.ReferenceImageCount != 4 {
		t.Fatalf("image reference count = %v, want 4", spec.ReferenceImageCount)
	}
	if spec.ReferenceVideoCount == nil || *spec.ReferenceVideoCount != 0 || spec.ReferenceAudioCount == nil || *spec.ReferenceAudioCount != 0 {
		t.Fatalf("zero reference limits must be preserved: video=%v audio=%v", spec.ReferenceVideoCount, spec.ReferenceAudioCount)
	}
	if spec.Description != "H3 量化视频" {
		t.Fatalf("description = %q", spec.Description)
	}
}

func TestVideoReferenceCountReadsNestedMaxReferencesAndAIStartLabFields(t *testing.T) {
	var nested map[string]any
	if err := json.Unmarshal([]byte(`{"max_references":{"image":9,"video":3,"audio":null}}`), &nested); err != nil {
		t.Fatal(err)
	}
	if image := videoReferenceCount(nested, "image"); image == nil || *image != 9 {
		t.Fatalf("nested image reference count = %v", image)
	}
	if audio := videoReferenceCount(nested, "audio"); audio != nil {
		t.Fatalf("null audio reference count should be unknown, got %v", *audio)
	}
	var ai map[string]any
	if err := json.Unmarshal([]byte(`{"inputImagesMax":2,"inputVideosMax":1,"inputAudiosMax":0}`), &ai); err != nil {
		t.Fatal(err)
	}
	image, video, audio := aiStartLabReferenceCounts(ai)
	if image == nil || *image != 2 || video == nil || *video != 1 || audio == nil || *audio != 0 {
		t.Fatalf("AIStartLab reference counts = %v/%v/%v", image, video, audio)
	}
}

func TestCompareVideoPriceCarriesUpstreamMetadataIntoSnapshot(t *testing.T) {
	image, video, audio := 9, 3, 0
	source := VideoPriceMonitorSourceDTO{
		ID: "xiaoapi:metadata:model:720p", AccountID: "metadata", AccountName: "视频上游",
		Model: "model", UpstreamModel: "upstream-model", Resolution: "720p", BillingUnit: "per_second", LocalPrice: 0.2,
	}
	item := compareVideoPrice(source, []videoUpstreamSpec{{
		Model: "upstream-model", Resolution: "720p", Price: 0.2, Currency: "USD", Unit: "per_second",
		ReferenceImageCount: &image, ReferenceVideoCount: &video, ReferenceAudioCount: &audio, Description: "参考视频模型",
	}}, VideoPriceMonitorItemDTO{}, nil, 1)
	if item.ReferenceImageCount == nil || *item.ReferenceImageCount != 9 || item.ReferenceVideoCount == nil || *item.ReferenceVideoCount != 3 || item.ReferenceAudioCount == nil || *item.ReferenceAudioCount != 0 {
		t.Fatalf("snapshot reference metadata = %v/%v/%v", item.ReferenceImageCount, item.ReferenceVideoCount, item.ReferenceAudioCount)
	}
	if item.Description != "参考视频模型" {
		t.Fatalf("snapshot description = %q", item.Description)
	}
}

func TestParseVideoUpstreamSpecsKeepsGavinAIStarsLabCredits(t *testing.T) {
	specs, err := parseVideoUpstreamSpecs([]byte("{\"models\":[{\"model\":\"seedance-1\",\"resolution\":\"720p\",\"credits\":12,\"duration\":5}]}"), "openai_sora")
	if err != nil {
		t.Fatalf("parseVideoUpstreamSpecs: %v", err)
	}
	if len(specs) != 1 {
		t.Fatalf("specs = %+v", specs)
	}
	spec := specs[0]
	if spec.Model != "seedance-1" || spec.Resolution != "720p" || spec.Currency != "CREDITS" || spec.Unit != "per_request" {
		t.Fatalf("spec = %+v", spec)
	}
	if math.Abs(spec.Price-12) > 0.000001 {
		t.Fatalf("price = %f, want 12 credits", spec.Price)
	}
}

func TestParseVideoUpstreamSpecsKeepsCTMOAIResolutionPricesSeparate(t *testing.T) {
	body := []byte("{\"data\":[{\"id\":\"seedance-pro-720p\",\"resolution\":\"720p\",\"pricing\":{\"amount\":0.12,\"currency\":\"CNY\",\"mode\":\"second\"}},{\"id\":\"seedance-pro-1080p\",\"resolution\":\"1080p\",\"pricing\":{\"amount\":0.25,\"currency\":\"CNY\",\"mode\":\"second\"}}]}")
	specs, err := parseVideoUpstreamSpecs(body, "ctmoai")
	if err != nil {
		t.Fatalf("parseVideoUpstreamSpecs: %v", err)
	}
	if len(specs) != 2 {
		t.Fatalf("specs = %+v", specs)
	}
	if specs[0].Resolution != "720p" || specs[0].Price != 0.12 || specs[1].Resolution != "1080p" || specs[1].Price != 0.25 {
		t.Fatalf("specs = %+v", specs)
	}
}

func TestParseVideoUpstreamSpecsParsesGavin2APIAIStartLabConfig(t *testing.T) {
	body := []byte("{\"data\":{\"videoConfig\":[{\"channel\":\"47\",\"models\":[{\"model\":\"seedance-2.0\",\"duration\":{\"min\":4,\"max\":15},\"qualities\":[{\"quality\":\"720p\",\"pricing\":{\"type\":\"per_second\",\"credits\":52}},{\"quality\":\"1080p\",\"pricing\":{\"type\":\"fixed_total\",\"credits\":120}}]}]}]}}")
	specs, err := parseVideoUpstreamSpecs(body, "openai_sora")
	if err != nil {
		t.Fatalf("parseVideoUpstreamSpecs: %v", err)
	}
	if len(specs) != 2 {
		t.Fatalf("specs = %+v", specs)
	}
	if specs[0].Model != "47:seedance-2.0" || specs[0].Resolution != "720p" || specs[0].Price != 52 || specs[0].Unit != "per_second" || specs[0].Currency != "CREDITS" {
		t.Fatalf("specs[0] = %+v", specs[0])
	}
	if specs[1].Resolution != "1080p" || specs[1].Price != 120 || specs[1].Unit != "per_request" || specs[1].Currency != "CREDITS" {
		t.Fatalf("specs[1] = %+v", specs[1])
	}
}

func TestCompareVideoPriceDetectsUpstreamIncreaseAndDeduplicatesNotification(t *testing.T) {
	source := VideoPriceMonitorSourceDTO{
		ID: "xiaoapi:1:seedance:720p", AccountID: "1", AccountName: "视频上游",
		Platform: "xiaoapi", Model: "seedance", UpstreamModel: "seedance-v1",
		Resolution: "720p", BillingUnit: "per_second", LocalPrice: 0.10,
	}
	previous := VideoPriceMonitorItemDTO{ID: source.ID, UpstreamPrice: 0.08}
	item := compareVideoPrice(source, []videoUpstreamSpec{{
		Model: "seedance-v1", Resolution: "720p", Price: 0.12, Currency: "USD", Unit: "per_second",
	}}, previous, nil, 123)

	if item.Status != "increased" || item.PreviousPrice != 0.08 || item.ChangePercent != 20 {
		t.Fatalf("item = %+v", item)
	}
	if !shouldNotifyVideoPrice(item) {
		t.Fatal("expected price increase notification")
	}
	item.LastNotifiedPrice = item.UpstreamPrice
	if shouldNotifyVideoPrice(item) {
		t.Fatal("same price should not notify twice")
	}
}

func TestCompareVideoPriceFlagsFirstObservationAboveLocalConfig(t *testing.T) {
	source := VideoPriceMonitorSourceDTO{
		ID: "xiaoapi:2:model:1080p", AccountID: "2", AccountName: "视频上游",
		Model: "model", UpstreamModel: "upstream-model", Resolution: "1080p",
		BillingUnit: "per_request", LocalPrice: 0.25,
	}
	item := compareVideoPrice(source, []videoUpstreamSpec{{
		Model: "upstream-model", Resolution: "1080p", Price: 0.30, Currency: "USD", Unit: "per_request",
	}}, VideoPriceMonitorItemDTO{}, nil, 456)

	if item.Status != "above_config" || !shouldNotifyVideoPrice(item) {
		t.Fatalf("item = %+v", item)
	}
}

func TestCompareVideoPriceDoesNotCompareDifferentCurrencies(t *testing.T) {
	source := VideoPriceMonitorSourceDTO{
		ID: "xiaoapi:3:model:720p", AccountID: "3", AccountName: "CTMOAI",
		Model: "model", UpstreamModel: "upstream-model", Resolution: "720p",
		BillingUnit: "per_second", LocalPrice: 0.25, LocalCurrency: "USD",
	}
	item := compareVideoPrice(source, []videoUpstreamSpec{{
		Model: "upstream-model", Resolution: "720p", Price: 3.8, Currency: "CNY", Unit: "per_second",
	}}, VideoPriceMonitorItemDTO{}, nil, 789)

	if item.Status != "ok" || item.ChangePercent != 0 || shouldNotifyVideoPrice(item) {
		t.Fatalf("item = %+v", item)
	}

	previous := item
	item = compareVideoPrice(source, []videoUpstreamSpec{{
		Model: "upstream-model", Resolution: "720p", Price: 4.2, Currency: "CNY", Unit: "per_second",
	}}, previous, nil, 790)
	if item.Status != "increased" || !shouldNotifyVideoPrice(item) {
		t.Fatalf("item after increase = %+v", item)
	}
}

func TestVideoPriceAutoSyncUsesConfiguredMarkupOnlyAfterBaseline(t *testing.T) {
	source := VideoPriceMonitorSourceDTO{
		ID: "xiaoapi:4:model:720p", AccountID: "4", AccountName: "视频上游",
		Model: "model", UpstreamModel: "upstream-model", Resolution: "720p",
		BillingUnit: "per_second", LocalPrice: 0.11, MarkupMultiplier: 1.1,
	}
	baseline := compareVideoPrice(source, []videoUpstreamSpec{{Model: "upstream-model", Resolution: "720p", Price: 0.10, Currency: "USD", Unit: "per_second"}}, VideoPriceMonitorItemDTO{}, nil, 1)
	if upstreamVideoPriceChanged(VideoPriceMonitorItemDTO{}, baseline) {
		t.Fatal("first observation must establish a baseline")
	}
	changed := compareVideoPrice(source, []videoUpstreamSpec{{Model: "upstream-model", Resolution: "720p", Price: 0.12, Currency: "USD", Unit: "per_second"}}, baseline, nil, 2)
	if !upstreamVideoPriceChanged(baseline, changed) {
		t.Fatal("second observation should detect the upstream price change")
	}
	if got := roundVideoPrice(changed.UpstreamPrice * effectiveVideoMarkup(source.MarkupMultiplier)); got != 0.132 {
		t.Fatalf("synced local price = %v, want 0.132", got)
	}
}

func TestVideoPriceSyncTargetRepairsLocalPriceWhenUpstreamIsUnchanged(t *testing.T) {
	previous := VideoPriceMonitorItemDTO{
		LastCheckedAt: 1, UpstreamPrice: 4.5, Currency: "CNY",
	}
	current := previous
	current.LocalPrice = 3.85
	target, upstreamChanged := videoPriceSyncTarget(previous, current, 1.1)
	if upstreamChanged {
		t.Fatal("unchanged upstream price must not be marked as changed")
	}
	if target != 4.95 {
		t.Fatalf("target local price = %v, want 4.95", target)
	}
	if math.Abs(current.LocalPrice-target) < 1e-9 {
		t.Fatal("mismatched local price should require a sync")
	}
}

func TestVideoPriceStatusHelpersDistinguishRemovedAndMissingConfiguration(t *testing.T) {
	specs := []videoUpstreamSpec{{Model: "upstream-model", Resolution: "720p", Price: 0.10, Currency: "USD", Unit: "per_second"}}
	if !upstreamModelExists(specs, "upstream-model") {
		t.Fatal("expected upstream model to exist")
	}
	if upstreamModelExists(specs, "gone-model") {
		t.Fatal("unexpected removed upstream model")
	}
	matching := findVideoUpstreamSpecsForModel(specs, "upstream-model")
	if len(matching) != 1 || matching[0].Resolution != "720p" {
		t.Fatalf("matching specs = %+v", matching)
	}
}

func TestParseVideoUpstreamSpecsInheritsNestedModelDescription(t *testing.T) {
	body := []byte(`{"models":{"seedance-new":{"metadata":{"description":"上游模型简介"},"pricing":{"resolution":"720p","price":2.5,"unit":"request"}}}}`)
	specs, err := parseVideoUpstreamSpecs(body, "generic")
	if err != nil || len(specs) != 1 {
		t.Fatalf("parseVideoUpstreamSpecs: specs=%+v err=%v", specs, err)
	}
	if specs[0].Model != "seedance-new" || specs[0].Description != "上游模型简介" {
		t.Fatalf("spec = %+v", specs[0])
	}
}

func TestAppendVideoPriceCatalogAdditionsUsesMarkupAndDeduplicates(t *testing.T) {
	base := VideoPriceMonitorSourceDTO{
		ID: "xiaoapi:account:model:720p", AccountID: "account", AccountName: "视频账号",
		Endpoint: "https://upstream.example", Token: "token", Protocol: "ctmoai",
		Model: "existing", UpstreamModel: "existing", Resolution: "720p", BillingUnit: "per_second",
		LocalPrice: 1.1, LocalCurrency: "USD", LocalConfigured: true, MarkupMultiplier: 1.2,
	}
	sources := map[string][]VideoPriceMonitorSourceDTO{"account\x00https://upstream.example": {base}}
	catalogs := map[string][]videoUpstreamSpec{"account\x00https://upstream.example": {
		{Model: "new-model", Resolution: "1080p", Price: 2, Currency: "USD", Unit: "per_second", Description: "简介"},
	}}
	items := []VideoPriceMonitorItemDTO{}
	mutations := []VideoPriceMonitorMutationDTO{}
	history := []VideoPriceMonitorHistoryDTO{}
	appendVideoPriceCatalogAdditions(sources, catalogs, map[string]error{}, map[string]VideoPriceMonitorItemDTO{}, 123, &items, &mutations, &history)
	if len(items) != 1 || len(mutations) != 1 || len(history) != 1 {
		t.Fatalf("items=%d mutations=%d history=%d", len(items), len(mutations), len(history))
	}
	if mutations[0].Type != "add_rule" || mutations[0].Model != "new-model" || mutations[0].LocalPrice != 2.4 {
		t.Fatalf("mutation = %+v", mutations[0])
	}
	if items[0].Description != "简介" || items[0].Status != "ok" || !items[0].AutoUpdated {
		t.Fatalf("item = %+v", items[0])
	}
}
