package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	stdsync "sync"
	"time"
)

const (
	videoPriceMonitorInterval = 5 * time.Minute
	videoPriceResponseLimit   = 1 << 20
	videoPriceHTTPTimeout     = 20 * time.Second
)

var videoPriceMonitorRunMu stdsync.Mutex

type videoPriceMonitorClient interface {
	Do(*http.Request) (*http.Response, error)
}

type videoUpstreamSpec struct {
	Model               string
	Resolution          string
	Price               float64
	Currency            string
	Unit                string
	Duration            int
	ReferenceImageCount *int
	ReferenceVideoCount *int
	ReferenceAudioCount *int
	Description         string
}

func (s *Server) videoPriceStore() (VideoPriceMonitorStore, error) {
	store, ok := s.adminStore.(VideoPriceMonitorStore)
	if !ok {
		return nil, errors.New("video price monitor store is not configured")
	}
	return store, nil
}

func (s *Server) handleVideoPriceMonitorOverview(w http.ResponseWriter, r *http.Request) {
	store, err := s.videoPriceStore()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	settings, err := store.GetVideoPriceMonitorSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "video price monitor settings unavailable")
		return
	}
	items, err := store.GetVideoPriceMonitorState(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "video price monitor state unavailable")
		return
	}
	settings.IntervalMinutes = int(videoPriceMonitorInterval / time.Minute)
	if items == nil {
		items = []VideoPriceMonitorItemDTO{}
	}
	history, err := store.GetVideoPriceMonitorHistory(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "video price monitor history unavailable")
		return
	}
	writeJSON(w, http.StatusOK, VideoPriceMonitorOverviewDTO{
		Settings:  settings,
		Items:     items,
		History:   history,
		UpdatedAt: latestVideoPriceCheck(items),
	})
}

func (s *Server) handlePutVideoPriceMonitorSettings(w http.ResponseWriter, r *http.Request) {
	store, err := s.videoPriceStore()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	var settings VideoPriceMonitorSettingsDTO
	if err := decodeJSON(r, &settings); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	settings.IntervalMinutes = int(videoPriceMonitorInterval / time.Minute)
	if err := store.SaveVideoPriceMonitorSettings(r.Context(), settings); err != nil {
		writeError(w, http.StatusServiceUnavailable, "video price monitor settings unavailable")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) RunVideoPriceMonitor(ctx context.Context) (VideoPriceMonitorOverviewDTO, error) {
	videoPriceMonitorRunMu.Lock()
	defer videoPriceMonitorRunMu.Unlock()
	store, err := s.videoPriceStore()
	if err != nil {
		return VideoPriceMonitorOverviewDTO{}, err
	}
	settings, err := store.GetVideoPriceMonitorSettings(ctx)
	if err != nil {
		return VideoPriceMonitorOverviewDTO{}, errors.New("video price monitor settings unavailable")
	}
	sources, err := store.ListVideoPriceMonitorSources(ctx)
	if err != nil {
		return VideoPriceMonitorOverviewDTO{}, errors.New("gavin2api video pricing unavailable")
	}
	previousItems, err := store.GetVideoPriceMonitorState(ctx)
	if err != nil {
		return VideoPriceMonitorOverviewDTO{}, errors.New("video price monitor state unavailable")
	}
	previous := make(map[string]VideoPriceMonitorItemDTO, len(previousItems))
	for _, item := range previousItems {
		previous[item.ID] = item
	}
	history, err := store.GetVideoPriceMonitorHistory(ctx)
	if err != nil {
		return VideoPriceMonitorOverviewDTO{}, errors.New("video price monitor history unavailable")
	}

	client := operationClient(videoPriceHTTPTimeout)
	catalogs := make(map[string][]videoUpstreamSpec)
	catalogErrors := make(map[string]error)
	sourcesByCatalog := make(map[string][]VideoPriceMonitorSourceDTO)
	for _, source := range sources {
		key := source.AccountID + "\x00" + source.Endpoint
		sourcesByCatalog[key] = append(sourcesByCatalog[key], source)
	}
	items := make([]VideoPriceMonitorItemDTO, 0, len(sources))
	mutations := make([]VideoPriceMonitorMutationDTO, 0)
	newHistory := make([]VideoPriceMonitorHistoryDTO, 0)
	checkedAt := time.Now().Unix()
	for _, source := range sources {
		key := source.AccountID + "\x00" + source.Endpoint
		specs, loaded := catalogs[key]
		catalogErr, failed := catalogErrors[key]
		if !loaded && !failed {
			specs, catalogErr = fetchVideoUpstreamSpecs(ctx, client, source)
			if catalogErr != nil {
				catalogErrors[key] = catalogErr
			} else {
				catalogs[key] = specs
			}
		}
		if !source.LocalConfigured {
			// Catalog-only sentinel sources keep accounts with no local rules
			// discoverable. Their additions are handled after the catalog pass.
			if strings.TrimSpace(source.Model) == "" && strings.TrimSpace(source.UpstreamModel) == "" {
				if catalogErr != nil {
					item := compareVideoPrice(source, specs, previous[source.ID], catalogErr, checkedAt)
					item.Status = "upstream_error"
					item.Message = catalogErr.Error()
					items = append(items, item)
				}
				continue
			}
			matching := findVideoUpstreamSpecsForModel(specs, source.UpstreamModel)
			if catalogErr != nil {
				item := compareVideoPrice(source, specs, previous[source.ID], catalogErr, checkedAt)
				item.Status = "upstream_error"
				item.Message = catalogErr.Error()
				items = append(items, item)
				continue
			}
			if len(matching) == 0 {
				item := compareVideoPrice(source, specs, previous[source.ID], nil, checkedAt)
				item.Status = "upstream_model_removed"
				item.Message = "本地有模型映射，但上游已没有这个模型"
				mutations = append(mutations, VideoPriceMonitorMutationDTO{Type: "remove_model", AccountID: source.AccountID, Model: source.Model, UpstreamModel: source.UpstreamModel})
				if previous[source.ID].Status != "upstream_model_removed" {
					newHistory = append(newHistory, videoPriceHistoryForItem(item, "model_removed", "已从本地移除上游已下架模型", checkedAt))
				}
				items = append(items, item)
				continue
			}
			// A mapping without a pricing rule is completed automatically by the
			// catalog-difference pass below. Do not leave a permanent "missing"
			// row that suggests manual action is required.
			continue
		}

		previousItem := previous[source.ID]
		item := compareVideoPrice(source, specs, previousItem, catalogErr, checkedAt)
		if catalogErr == nil {
			if _, found := findVideoUpstreamSpec(specs, source); !found {
				if upstreamModelExists(specs, source.UpstreamModel) {
					item.Status = "upstream_spec_removed"
					item.Message = "上游仍有这个模型，但已没有本地配置的分辨率或计费规格"
					mutations = append(mutations, VideoPriceMonitorMutationDTO{Type: "remove_rule", AccountID: source.AccountID, Model: source.Model, UpstreamModel: source.UpstreamModel, Resolution: source.Resolution, BillingUnit: source.BillingUnit})
					if previousItem.Status != "upstream_spec_removed" {
						newHistory = append(newHistory, videoPriceHistoryForItem(item, "spec_removed", "已从本地移除上游已下架规格", checkedAt))
					}
				} else {
					item.Status = "upstream_model_removed"
					item.Message = "上游已没有这个模型，已从本地配置移除"
					mutations = append(mutations, VideoPriceMonitorMutationDTO{Type: "remove_model", AccountID: source.AccountID, Model: source.Model, UpstreamModel: source.UpstreamModel})
					if previousItem.Status != "upstream_model_removed" {
						newHistory = append(newHistory, videoPriceHistoryForItem(item, "model_removed", "已从本地移除上游已下架模型", checkedAt))
					}
				}
			} else {
				markupMultiplier := effectiveVideoMarkup(source.MarkupMultiplier)
				expectedLocalPrice, upstreamChanged := videoPriceSyncTarget(previousItem, item, markupMultiplier)
				localPriceNeedsSync := item.UpstreamPrice > 0 && math.Abs(item.LocalPrice-expectedLocalPrice) > 1e-9
				if !upstreamChanged && !localPriceNeedsSync {
					items = append(items, item)
					continue
				}
				newLocalPrice := expectedLocalPrice
				mutations = append(mutations, VideoPriceMonitorMutationDTO{Type: "update_price", AccountID: source.AccountID, Model: source.Model, Resolution: source.Resolution, BillingUnit: source.BillingUnit, LocalPrice: newLocalPrice})
				oldLocalPrice := item.LocalPrice
				item.LocalPrice = newLocalPrice
				item.AutoUpdated = true
				message := "本地价格与配置倍率不一致，已按配置倍率自动修正本地价格"
				historyMessage := message
				if upstreamChanged {
					message = "上游价格变动，已按配置倍率自动更新本地价格"
					historyMessage = message
				}
				item.Message = appendVideoPriceMessage(item.Message, fmt.Sprintf("%s（%s × %.4f）", message, item.Currency, markupMultiplier))
				newHistory = append(newHistory, videoPriceHistoryForItemWithLocal(item, "price_updated", oldLocalPrice, newLocalPrice, historyMessage, checkedAt))
			}
		}
		items = append(items, item)
	}
	appendVideoPriceCatalogAdditions(sourcesByCatalog, catalogs, catalogErrors, previous, checkedAt, &items, &mutations, &newHistory)
	if err := store.ApplyVideoPriceMonitorMutations(ctx, mutations); err != nil {
		return VideoPriceMonitorOverviewDTO{}, fmt.Errorf("apply video price monitor changes: %w", err)
	}
	for i := range items {
		item := &items[i]
		if settings.AlertEnabled && shouldNotifyVideoPrice(*item) {
			if err := s.sendVideoPriceIncreaseNotification(ctx, *item); err != nil {
				item.Message = appendVideoPriceMessage(item.Message, "钉钉通知失败："+err.Error())
			} else {
				item.LastNotifiedPrice = item.UpstreamPrice
				item.Message = appendVideoPriceMessage(item.Message, "已发送钉钉涨价通知")
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].AccountName != items[j].AccountName {
			return items[i].AccountName < items[j].AccountName
		}
		if items[i].Model != items[j].Model {
			return items[i].Model < items[j].Model
		}
		return items[i].Resolution < items[j].Resolution
	})
	if err := store.SaveVideoPriceMonitorState(ctx, items); err != nil {
		return VideoPriceMonitorOverviewDTO{}, errors.New("save video price monitor state")
	}
	if len(newHistory) > 0 {
		history = append(history, newHistory...)
		sort.SliceStable(history, func(i, j int) bool { return history[i].CreatedAt > history[j].CreatedAt })
		if len(history) > 200 {
			history = history[:200]
		}
		if err := store.SaveVideoPriceMonitorHistory(ctx, history); err != nil {
			return VideoPriceMonitorOverviewDTO{}, errors.New("save video price monitor history")
		}
	}
	settings.IntervalMinutes = int(videoPriceMonitorInterval / time.Minute)
	return VideoPriceMonitorOverviewDTO{
		Settings:  settings,
		Items:     items,
		History:   history,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// appendVideoPriceCatalogAdditions reconciles the complete upstream catalog
// against local rules. It covers both a new model and a new resolution on an
// existing model, and schedules an add_rule mutation using the configured
// account/group markup multiplier.
func appendVideoPriceCatalogAdditions(
	sourcesByCatalog map[string][]VideoPriceMonitorSourceDTO,
	catalogs map[string][]videoUpstreamSpec,
	catalogErrors map[string]error,
	previous map[string]VideoPriceMonitorItemDTO,
	checkedAt int64,
	items *[]VideoPriceMonitorItemDTO,
	mutations *[]VideoPriceMonitorMutationDTO,
	history *[]VideoPriceMonitorHistoryDTO,
) {
	scheduled := make(map[string]struct{})
	for catalogKey, specs := range catalogs {
		if len(specs) == 0 || catalogErrors[catalogKey] != nil {
			continue
		}
		sources := sourcesByCatalog[catalogKey]
		if len(sources) == 0 {
			continue
		}
		base := sources[0]
		for _, candidate := range sources {
			if strings.TrimSpace(candidate.Endpoint) != "" && strings.TrimSpace(candidate.Token) != "" {
				base = candidate
				break
			}
		}
		configured := make(map[string]struct{})
		for _, source := range sources {
			if !source.LocalConfigured {
				continue
			}
			upstreamModel := strings.TrimSpace(source.UpstreamModel)
			if upstreamModel == "" {
				upstreamModel = strings.TrimSpace(source.Model)
			}
			configured[videoPriceCatalogSpecKey(upstreamModel, source.Resolution, source.BillingUnit)] = struct{}{}
		}
		for _, spec := range specs {
			model := strings.TrimSpace(spec.Model)
			resolution := strings.TrimSpace(spec.Resolution)
			if model == "" || resolution == "" {
				continue
			}
			specKey := videoPriceCatalogSpecKey(model, resolution, spec.Unit)
			if _, exists := configured[specKey]; exists {
				continue
			}
			// Prefer the existing local rule for this upstream model so a new
			// resolution inherits its public model name and multiplier source.
			localModel := model
			addBase := base
			for _, source := range sources {
				if source.LocalConfigured && strings.EqualFold(strings.TrimSpace(source.UpstreamModel), model) {
					localModel = strings.TrimSpace(source.Model)
					addBase = source
					break
				}
			}
			if localModel == model {
				for _, source := range sources {
					if !source.LocalConfigured && strings.EqualFold(strings.TrimSpace(source.UpstreamModel), model) && strings.TrimSpace(source.Model) != "" {
						localModel = strings.TrimSpace(source.Model)
						addBase = source
						break
					}
				}
			}
			if strings.TrimSpace(addBase.AccountID) == "" {
				continue
			}
			mutationKey := strings.Join([]string{addBase.AccountID, strings.ToLower(localModel), strings.ToLower(resolution)}, "\x00")
			if _, exists := scheduled[mutationKey]; exists {
				continue
			}
			scheduled[mutationKey] = struct{}{}
			markup := effectiveVideoMarkup(addBase.MarkupMultiplier)
			localPrice := roundVideoPrice(spec.Price * markup)
			addedSource := addBase
			addedSource.ID = videoAutoAddedSourceID(addBase, localModel, resolution)
			addedSource.Name = addBase.AccountName + " / " + localModel + " / " + resolution
			if addBase.GroupName != "" {
				addedSource.Name = addBase.AccountName + " / " + addBase.GroupName + " / " + localModel + " / " + resolution
			}
			addedSource.Model = localModel
			addedSource.UpstreamModel = model
			addedSource.Resolution = resolution
			addedSource.BillingUnit = spec.Unit
			addedSource.LocalPrice = localPrice
			addedSource.LocalConfigured = true
			addedSource.LocalCurrency = defaultVideoCurrency(addedSource.LocalCurrency)
			item := compareVideoPrice(addedSource, []videoUpstreamSpec{spec}, previous[addedSource.ID], nil, checkedAt)
			item.LocalPrice = localPrice
			item.Status = "ok"
			item.AutoUpdated = true
			item.Message = fmt.Sprintf("上游新增模型，已按配置倍率自动加入本地价格配置（%s × %.4f）", spec.Currency, markup)
			*items = append(*items, item)
			*mutations = append(*mutations, VideoPriceMonitorMutationDTO{
				Type: "add_rule", AccountID: addBase.AccountID, Model: localModel, UpstreamModel: model,
				Resolution: resolution, BillingUnit: spec.Unit, LocalPrice: localPrice,
			})
			prior, observed := previous[addedSource.ID]
			if !observed || prior.Status == "upstream_model_removed" || prior.Status == "upstream_spec_removed" {
				*history = append(*history, videoPriceHistoryForItemWithLocal(item, "model_added", 0, localPrice, item.Message, checkedAt))
			}
			configured[specKey] = struct{}{}
		}
	}
}

func videoPriceCatalogSpecKey(model, resolution, unit string) string {
	return strings.ToLower(strings.TrimSpace(model)) + "\x00" + strings.ToLower(strings.TrimSpace(resolution)) + "\x00" + normalizedConfiguredBillingUnit(unit)
}

func videoAutoAddedSourceID(source VideoPriceMonitorSourceDTO, model, resolution string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(source.ID)), "group:") {
		return strings.Join([]string{"group", source.AccountID, source.GroupID, model, resolution}, ":")
	}
	return strings.Join([]string{"xiaoapi", source.AccountID, model, resolution}, ":")
}

func (s *Server) RunVideoPriceMonitorAutoRefresher(ctx context.Context, logger *log.Logger) error {
	store, err := s.videoPriceStore()
	if err != nil {
		return nil
	}
	if logger == nil {
		logger = log.Default()
	}
	ticker := time.NewTicker(videoPriceMonitorInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			settings, err := store.GetVideoPriceMonitorSettings(ctx)
			if err != nil {
				logger.Printf("video price monitor: load settings: %v", err)
				continue
			}
			if !settings.Enabled {
				continue
			}
			overview, err := s.RunVideoPriceMonitor(ctx)
			if err != nil {
				logger.Printf("video price monitor: %v", err)
				continue
			}
			logger.Printf("video price monitor completed: items=%d", len(overview.Items))
		}
	}
}

func fetchVideoUpstreamSpecs(ctx context.Context, client videoPriceMonitorClient, source VideoPriceMonitorSourceDTO) ([]videoUpstreamSpec, error) {
	if strings.TrimSpace(source.Token) == "" {
		return nil, errors.New("视频上游 API key 未配置")
	}
	endpoint, err := videoPriceEndpoint(source)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(source.Token))
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, videoPriceResponseLimit+1))
	if err != nil {
		return nil, err
	}
	if len(body) > videoPriceResponseLimit {
		return nil, errors.New("上游价格响应超过 1MB")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("上游返回 HTTP %d", response.StatusCode)
	}
	specs, err := parseVideoUpstreamSpecs(body, source.Protocol)
	if err != nil {
		return nil, err
	}
	if len(specs) == 0 {
		return nil, errors.New("上游没有返回可识别的视频价格")
	}
	// ctmoai 的 /v1/models.pricing 与实际结算不一致：币种标 CNY，数值也是另一套口径
	// （768p=0.1 / 1080p=0.15）。真实计价在 /api/pricing 的 model_price（USD、按秒）：
	// 768p=0.15 / 1080p=0.25 / cf-2k=0.35，与上游消费明细吻合（5 秒扣 $0.75、9 秒扣 $1.35）。
	//
	// 必须用真实价覆盖 UpstreamPrice，否则自动同步会按「错误基准 × 倍率」把本地价改回去
	// （曾把 0.1725 改回 0.115，造成本地单价长期低于成本）。
	// 该接口失败时不阻断采集，保留 /v1/models 的原值。
	if strings.EqualFold(source.Protocol, "ctmoai") {
		if prices, priceErr := fetchCTMOAIModelPrices(ctx, client, source); priceErr == nil {
			for i := range specs {
				if p, ok := prices[strings.ToLower(strings.TrimSpace(specs[i].Model))]; ok && p > 0 {
					specs[i].Price = p
					specs[i].Currency = videoUpstreamPriceCurrency(source.Platform, specs[i].Currency)
				}
			}
		}
	}
	return specs, nil
}

// fetchCTMOAIModelPrices 取 ctmoai 平台 /api/pricing 的 model_price（USD/秒）。
// 该接口返回全平台模型目录，这里只抽出「模型名 → 单价」，由调用方按需覆盖。
func fetchCTMOAIModelPrices(ctx context.Context, client videoPriceMonitorClient, source VideoPriceMonitorSourceDTO) (map[string]float64, error) {
	endpoint, err := videoPricingCatalogEndpoint(source)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(source.Token))
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, videoPriceResponseLimit))
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("上游 pricing 返回 HTTP %d", response.StatusCode)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var root struct {
		Data []struct {
			ModelName  string      `json:"model_name"`
			QuotaType  int         `json:"quota_type"`
			ModelPrice json.Number `json:"model_price"`
		} `json:"data"`
	}
	if err := decoder.Decode(&root); err != nil {
		return nil, err
	}
	prices := make(map[string]float64, len(root.Data))
	for _, row := range root.Data {
		name := strings.ToLower(strings.TrimSpace(row.ModelName))
		if name == "" {
			continue
		}
		if value, convErr := row.ModelPrice.Float64(); convErr == nil && value > 0 {
			prices[name] = value
		}
	}
	return prices, nil
}

// videoPricingCatalogEndpoint 拼 {base}/api/pricing（注意该接口不在 /v1 下）。
func videoPricingCatalogEndpoint(source VideoPriceMonitorSourceDTO) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(source.Endpoint))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return "", errors.New("视频上游 base_url 无效")
	}
	parsed.Fragment = ""
	parsed.RawQuery = ""
	basePath := strings.TrimSuffix(strings.TrimRight(parsed.Path, "/"), "/v1")
	parsed.Path = basePath + "/api/pricing"
	return parsed.String(), nil
}

func videoPriceEndpoint(source VideoPriceMonitorSourceDTO) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(source.Endpoint))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return "", errors.New("视频上游 base_url 无效")
	}
	parsed.Fragment = ""
	if strings.EqualFold(source.Protocol, "openai_sora") {
		parsed.Path = "/openapi/generation/config"
		parsed.RawQuery = ""
		return parsed.String(), nil
	}
	basePath := strings.TrimRight(parsed.Path, "/")
	if strings.HasSuffix(basePath, "/v1") {
		parsed.Path = basePath + "/models"
	} else {
		parsed.Path = basePath + "/v1/models"
	}
	parsed.RawQuery = ""
	return parsed.String(), nil
}

func parseVideoUpstreamSpecs(body []byte, protocol string) ([]videoUpstreamSpec, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var root any
	if err := decoder.Decode(&root); err != nil {
		return nil, errors.New("上游价格响应不是有效 JSON")
	}
	specs := make([]videoUpstreamSpec, 0)
	if strings.EqualFold(protocol, "ctmoai") {
		specs = parseCTMOAIVideoSpecs(root)
	} else if strings.EqualFold(protocol, "openai_sora") {
		specs = parseAIStartLabVideoSpecs(root)
		if len(specs) == 0 {
			walkVideoPriceCatalog(root, "", "", "", &specs)
		}
	} else {
		walkVideoPriceCatalog(root, "", "", "", &specs)
	}
	seen := make(map[string]int, len(specs))
	out := make([]videoUpstreamSpec, 0, len(specs))
	for _, spec := range specs {
		if strings.EqualFold(protocol, "openai_sora") {
			if spec.Currency == "" {
				spec.Currency = "CREDITS"
			}
			if spec.Unit == "" && spec.Duration > 0 {
				spec.Unit = "per_request"
			}
		}
		if strings.EqualFold(protocol, "ctmoai") && spec.Currency == "" {
			spec.Currency = "CNY"
		}
		if spec.Currency == "" {
			spec.Currency = "USD"
		}
		key := strings.ToLower(spec.Model + "\x00" + spec.Resolution + "\x00" + spec.Unit)
		if spec.Model == "" || spec.Price < 0 {
			continue
		}
		if index, exists := seen[key]; exists {
			mergeVideoUpstreamSpecMetadata(&out[index], spec)
			continue
		}
		seen[key] = len(out)
		out = append(out, spec)
	}
	return out, nil
}

func mergeVideoUpstreamSpecMetadata(target *videoUpstreamSpec, candidate videoUpstreamSpec) {
	if target == nil {
		return
	}
	if target.ReferenceImageCount == nil {
		target.ReferenceImageCount = candidate.ReferenceImageCount
	}
	if target.ReferenceVideoCount == nil {
		target.ReferenceVideoCount = candidate.ReferenceVideoCount
	}
	if target.ReferenceAudioCount == nil {
		target.ReferenceAudioCount = candidate.ReferenceAudioCount
	}
	if strings.TrimSpace(target.Description) == "" {
		target.Description = candidate.Description
	}
}

func parseCTMOAIVideoSpecs(root any) []videoUpstreamSpec {
	object, _ := root.(map[string]any)
	rawItems, _ := object["data"].([]any)
	specs := make([]videoUpstreamSpec, 0, len(rawItems))
	for _, raw := range rawItems {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		model := firstVideoString(item, "id", "model", "model_id", "name")
		if model == "" {
			continue
		}
		resolution := firstVideoString(item, "resolution", "default_resolution", "defaultResolution")
		if resolution == "" {
			resolution = inferCTMOAIVideoResolution(model)
		}
		pricing, _ := item["pricing"].(map[string]any)
		price, found := firstVideoFloat(pricing, "amount", "price", "cost", "unit_price", "price_per_second", "cost_per_second")
		if !found {
			price, found = firstVideoFloat(item, "amount", "price", "cost", "unit_price", "price_per_second", "cost_per_second")
		}
		if !found {
			continue
		}
		unit := normalizeVideoPriceUnit(firstVideoString(pricing, "mode", "type", "billing_unit", "billingUnit", "unit"), pricing)
		if unit == "" {
			unit = normalizeVideoPriceUnit(firstVideoString(item, "billing_unit", "billingUnit", "cost_unit", "costUnit", "unit"), item)
		}
		currency := strings.ToUpper(firstVideoString(pricing, "currency", "currency_code", "currencyCode"))
		if currency == "" {
			currency = strings.ToUpper(firstVideoString(item, "currency", "currency_code", "currencyCode"))
		}
		description := videoDescription(item)
		if description == "" {
			description = videoDescription(pricing)
		}
		specs = append(specs, videoUpstreamSpec{
			Model: model, Resolution: resolution, Price: price, Currency: currency, Unit: unit,
			Duration:            firstVideoInt(item, "default_duration", "defaultDuration", "default_seconds", "defaultSeconds"),
			ReferenceImageCount: videoReferenceCount(item, "image"),
			ReferenceVideoCount: videoReferenceCount(item, "video"),
			ReferenceAudioCount: videoReferenceCount(item, "audio"),
			Description:         description,
		})
	}
	return specs
}

// parseAIStartLabVideoSpecs mirrors gavin2api's AIStartLab adapter: the
// generation config keeps video prices under data.videoConfig, grouped by
// channel and model quality. Image config entries are intentionally ignored.
func parseAIStartLabVideoSpecs(root any) []videoUpstreamSpec {
	rootMap, _ := root.(map[string]any)
	data, _ := rootMap["data"].(map[string]any)
	groups, _ := data["videoConfig"].([]any)
	if len(groups) == 0 {
		groups, _ = data["video_config"].([]any)
	}
	specs := make([]videoUpstreamSpec, 0)
	for _, rawGroup := range groups {
		group, ok := rawGroup.(map[string]any)
		if !ok {
			continue
		}
		channel := firstVideoString(group, "channel", "channel_code", "channelCode")
		rawModels, _ := group["models"].([]any)
		for _, rawModel := range rawModels {
			model, ok := rawModel.(map[string]any)
			if !ok {
				continue
			}
			modelID := firstVideoString(model, "model", "model_id", "modelId", "id")
			if modelID == "" {
				continue
			}
			if channel != "" && !strings.Contains(modelID, ":") {
				modelID = channel + ":" + modelID
			}
			duration := aiStartLabVideoDuration(model)
			rawQualities, _ := model["qualities"].([]any)
			for _, rawQuality := range rawQualities {
				quality, ok := rawQuality.(map[string]any)
				if !ok {
					continue
				}
				resolution := firstVideoString(quality, "quality", "resolution", "size")
				pricing, _ := quality["pricing"].(map[string]any)
				if pricing == nil {
					continue
				}
				price, found := firstVideoFloat(pricing, "price_per_second", "pricePerSecond", "cost_per_second", "costPerSecond", "unit_price", "unitPrice", "price", "cost", "amount", "credit", "credits", "point", "points")
				if !found || price < 0 {
					continue
				}
				unit := normalizeVideoPriceUnit(firstVideoString(pricing, "type", "mode", "billing_unit", "billingUnit", "unit"), pricing)
				if unit == "" && duration > 0 {
					unit = "per_request"
				}
				currency := strings.ToUpper(firstVideoString(pricing, "currency", "currency_code", "currencyCode"))
				if currency == "" {
					currency = "CREDITS"
				}
				imageCount, videoCount, audioCount := aiStartLabReferenceCounts(model)
				description := videoDescription(model)
				if description == "" {
					description = videoDescription(quality)
				}
				specs = append(specs, videoUpstreamSpec{
					Model: modelID, Resolution: resolution, Price: price, Currency: currency, Unit: unit, Duration: duration,
					ReferenceImageCount: imageCount, ReferenceVideoCount: videoCount, ReferenceAudioCount: audioCount,
					Description: description,
				})
			}
		}
	}
	return specs
}

func aiStartLabVideoDuration(model map[string]any) int {
	if value := firstVideoInt(model, "default_duration", "defaultDuration", "default_seconds", "defaultSeconds"); value > 0 {
		return value
	}
	if duration, ok := model["duration"].(map[string]any); ok {
		if value := firstVideoInt(duration, "default", "default_duration", "defaultDuration", "default_seconds", "defaultSeconds"); value > 0 {
			return value
		}
		if options, ok := duration["options"].([]any); ok {
			for _, option := range options {
				if value, ok := videoFloat(option); ok && value > 0 && value <= 3600 {
					return int(value)
				}
			}
		}
		if min, ok := videoFloat(duration["min"]); ok && min > 0 && min <= 3600 {
			return int(min)
		}
	}
	return 0
}

func inferCTMOAIVideoResolution(model string) string {
	for _, token := range strings.Split(strings.ToLower(model), "-") {
		if token == "2k" || token == "4k" {
			return strings.ToUpper(token)
		}
		if strings.HasSuffix(token, "p") {
			if _, err := strconv.Atoi(strings.TrimSuffix(token, "p")); err == nil {
				return token
			}
		}
	}
	return ""
}

func walkVideoPriceCatalog(value any, inheritedModel, contextKey, inheritedDescription string, specs *[]videoUpstreamSpec) {
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			walkVideoPriceCatalog(child, inheritedModel, contextKey, inheritedDescription, specs)
		}
	case map[string]any:
		description := videoDescription(node)
		if description == "" {
			description = inheritedDescription
		}
		model := firstVideoString(node, "model", "model_id", "modelId", "model_code", "modelCode")
		if model == "" && videoCatalogHasPricing(node) {
			model = firstVideoString(node, "id", "name")
		}
		if model == "" {
			model = inheritedModel
		}
		if model != "" && videoCatalogHasPricing(node) {
			price, ok := firstVideoFloat(node, "price_per_second", "pricePerSecond", "cost_per_second", "costPerSecond", "unit_price", "unitPrice", "price", "cost", "amount", "credit", "credits", "point", "points")
			if ok {
				resolutions := videoCatalogResolutions(node, contextKey)
				for _, resolution := range resolutions {
					*specs = append(*specs, videoUpstreamSpec{
						Model:               strings.TrimPrefix(strings.TrimSpace(model), "models/"),
						Resolution:          resolution,
						Price:               price,
						Currency:            strings.ToUpper(firstVideoString(node, "currency", "currency_code", "currencyCode")),
						Unit:                normalizeVideoPriceUnit(firstVideoString(node, "price_unit", "priceUnit", "billing_unit", "billingUnit", "cost_unit", "costUnit", "unit"), node),
						Duration:            firstVideoInt(node, "default_duration", "defaultDuration", "duration", "seconds", "default_seconds", "defaultSeconds"),
						ReferenceImageCount: videoReferenceCount(node, "image"),
						ReferenceVideoCount: videoReferenceCount(node, "video"),
						ReferenceAudioCount: videoReferenceCount(node, "audio"),
						Description:         description,
					})
				}
			}
		}
		for key, child := range node {
			childModel := model
			if childModel == "" && strings.Contains(strings.ToLower(contextKey), "model") && !videoCatalogContainerKey(key) {
				childModel = strings.TrimSpace(key)
			}
			walkVideoPriceCatalog(child, childModel, key, description, specs)
		}
	}
}

// videoUpstreamPriceCurrency 修正「上游价格」的币种标注。
//
// 背景（2026-11-11 实测）：ctmoai（platform=xiaoapi）的 GET /v1/models 返回
//
//	pricing: {"mode":"per_second","amount":0.15,"currency":"CNY"}
//
// 但实际按 **USD** 结算——上游消费明细可证：768p 5 秒扣 $0.75、9 秒扣 $1.35，
// 即 $0.15/秒，数值与 amount 一致、币种却是 USD。
//
// 照抄 CNY 的后果：
//  1. 监控页把上游价显示成 ¥0.15/秒，与本地 USD 价币种不一致；
//  2. compareVideoPrice 的 currenciesMatch 判定为 false → 差额百分比被整段跳过（恒 0），
//     连带 above_config 告警永不触发，导致本地单价长期低于成本（-24% 毛利率）都没被发现。
//
// 因此对已知以 USD 结算的平台强制 USD；其余平台沿用上游返回值，缺省 USD。
func videoUpstreamPriceCurrency(platform, upstream string) string {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "xiaoapi":
		return "USD"
	}
	if code := strings.ToUpper(strings.TrimSpace(upstream)); code != "" {
		return code
	}
	return "USD"
}

func compareVideoPrice(source VideoPriceMonitorSourceDTO, specs []videoUpstreamSpec, previous VideoPriceMonitorItemDTO, catalogErr error, checkedAt int64) VideoPriceMonitorItemDTO {
	item := VideoPriceMonitorItemDTO{
		ID: source.ID, Name: source.Name, AccountID: source.AccountID, AccountName: source.AccountName,
		GroupID: source.GroupID, GroupName: source.GroupName,
		Platform: source.Platform, Model: source.Model, UpstreamModel: source.UpstreamModel,
		Resolution: source.Resolution, BillingUnit: normalizedConfiguredBillingUnit(source.BillingUnit),
		LocalPrice: source.LocalPrice, LocalCurrency: defaultVideoCurrency(source.LocalCurrency), PreviousPrice: previous.UpstreamPrice,
		LastCheckedAt: checkedAt, LastNotifiedPrice: previous.LastNotifiedPrice,
		MarkupMultiplier: effectiveVideoMarkup(source.MarkupMultiplier), MultiplierSource: source.MultiplierSource,
		ReferenceImageCount: previous.ReferenceImageCount, ReferenceVideoCount: previous.ReferenceVideoCount,
		ReferenceAudioCount: previous.ReferenceAudioCount, Description: previous.Description,
	}
	if catalogErr != nil {
		item.UpstreamPrice = previous.UpstreamPrice
		item.PreviousPrice = previous.PreviousPrice
		item.Status = "upstream_error"
		item.Message = catalogErr.Error()
		return item
	}
	spec, ok := findVideoUpstreamSpec(specs, source)
	if !ok {
		item.Status = "failed"
		item.Message = "上游未返回该模型和分辨率的价格"
		return item
	}
	item.UpstreamPrice = spec.Price
	item.Currency = videoUpstreamPriceCurrency(source.Platform, spec.Currency)
	item.ReferenceImageCount = spec.ReferenceImageCount
	item.ReferenceVideoCount = spec.ReferenceVideoCount
	item.ReferenceAudioCount = spec.ReferenceAudioCount
	if strings.TrimSpace(spec.Description) != "" {
		item.Description = spec.Description
	}
	if item.BillingUnit == "" {
		item.BillingUnit = spec.Unit
	}
	currenciesMatch := strings.EqualFold(item.Currency, item.LocalCurrency)
	previousObserved := previous.LastCheckedAt > 0 || previous.Status != "" || previous.UpstreamPrice != 0 || previous.Currency != ""
	if source.LocalPrice > 0 && currenciesMatch {
		item.ChangePercent = roundVideoPercent((item.UpstreamPrice - source.LocalPrice) / source.LocalPrice * 100)
	}
	switch {
	case previousObserved && (previous.Currency == "" || strings.EqualFold(previous.Currency, item.Currency)) && item.UpstreamPrice > previous.UpstreamPrice:
		item.Status = "increased"
		item.Message = "上游价格较上次上涨"
	case currenciesMatch && item.UpstreamPrice > source.LocalPrice:
		item.Status = "above_config"
		item.Message = "上游价格高于当前配置"
	case previousObserved && item.UpstreamPrice < previous.UpstreamPrice:
		item.Status = "decreased"
		item.Message = "上游价格较上次下降"
	default:
		item.Status = "ok"
		item.Message = "价格稳定"
	}
	return item
}

func effectiveVideoMarkup(value float64) float64 {
	if value < 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 1
	}
	return value
}

func videoPriceSyncTarget(previous, item VideoPriceMonitorItemDTO, markupMultiplier float64) (float64, bool) {
	markupMultiplier = effectiveVideoMarkup(markupMultiplier)
	return roundVideoPrice(item.UpstreamPrice * markupMultiplier), upstreamVideoPriceChanged(previous, item)
}

func roundVideoPrice(value float64) float64 {
	if value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	return math.Round(value*1_000_000) / 1_000_000
}

func upstreamVideoPriceChanged(previous VideoPriceMonitorItemDTO, item VideoPriceMonitorItemDTO) bool {
	return (previous.LastCheckedAt > 0 || previous.Status != "" || previous.UpstreamPrice != 0 || previous.Currency != "") && math.Abs(previous.UpstreamPrice-item.UpstreamPrice) > 1e-9
}

func upstreamModelExists(specs []videoUpstreamSpec, upstreamModel string) bool {
	model := strings.TrimSpace(upstreamModel)
	for _, spec := range specs {
		if strings.EqualFold(strings.TrimSpace(spec.Model), model) {
			return true
		}
	}
	return false
}

func findVideoUpstreamSpecsForModel(specs []videoUpstreamSpec, upstreamModel string) []videoUpstreamSpec {
	model := strings.TrimSpace(upstreamModel)
	matching := make([]videoUpstreamSpec, 0)
	for _, spec := range specs {
		if strings.EqualFold(strings.TrimSpace(spec.Model), model) {
			matching = append(matching, spec)
		}
	}
	return matching
}

func videoPriceHistoryForItem(item VideoPriceMonitorItemDTO, eventType, message string, createdAt int64) VideoPriceMonitorHistoryDTO {
	return videoPriceHistoryForItemWithLocal(item, eventType, item.LocalPrice, item.LocalPrice, message, createdAt)
}

func videoPriceHistoryForItemWithLocal(item VideoPriceMonitorItemDTO, eventType string, previousLocal, currentLocal float64, message string, createdAt int64) VideoPriceMonitorHistoryDTO {
	return VideoPriceMonitorHistoryDTO{
		ID: fmt.Sprintf("%s:%s:%d", item.ID, eventType, createdAt), Type: eventType,
		AccountID: item.AccountID, AccountName: item.AccountName, Model: item.Model, UpstreamModel: item.UpstreamModel,
		Resolution: item.Resolution, BillingUnit: item.BillingUnit, Currency: item.Currency, LocalCurrency: item.LocalCurrency,
		PreviousUpstream: item.PreviousPrice, CurrentUpstream: item.UpstreamPrice,
		PreviousLocal: previousLocal, CurrentLocal: currentLocal, MarkupMultiplier: effectiveVideoMarkup(item.MarkupMultiplier),
		Message: message, CreatedAt: createdAt,
	}
}

func findVideoUpstreamSpec(specs []videoUpstreamSpec, source VideoPriceMonitorSourceDTO) (videoUpstreamSpec, bool) {
	model := strings.TrimSpace(source.UpstreamModel)
	if model == "" {
		model = strings.TrimSpace(source.Model)
	}
	exactResolutionFound := false
	for _, spec := range specs {
		if strings.EqualFold(spec.Model, model) && strings.EqualFold(spec.Resolution, source.Resolution) {
			exactResolutionFound = true
		}
		if strings.EqualFold(spec.Model, model) && strings.EqualFold(spec.Resolution, source.Resolution) && videoUnitsMatch(spec.Unit, source.BillingUnit) {
			return spec, true
		}
	}
	if exactResolutionFound {
		return videoUpstreamSpec{}, false
	}
	for _, spec := range specs {
		if strings.EqualFold(spec.Model, model) && spec.Resolution == "" && videoUnitsMatch(spec.Unit, source.BillingUnit) {
			return spec, true
		}
	}
	return videoUpstreamSpec{}, false
}

func shouldNotifyVideoPrice(item VideoPriceMonitorItemDTO) bool {
	if item.UpstreamPrice <= 0 || item.UpstreamPrice == item.LastNotifiedPrice {
		return false
	}
	return item.Status == "increased" || item.Status == "above_config"
}

func (s *Server) sendVideoPriceIncreaseNotification(ctx context.Context, item VideoPriceMonitorItemDTO) error {
	config, err := s.adminStore.GetNotificationConfig(ctx)
	if err != nil {
		return err
	}
	if !config.DingTalkEnabled {
		return errors.New("钉钉通知未启用")
	}
	config.BarkEnabled = false
	config.EmailEnabled = false
	change := ""
	if item.PreviousPrice > 0 {
		change = fmt.Sprintf("\n上次上游价格：%.6f", item.PreviousPrice)
	}
	body := fmt.Sprintf(
		"渠道：%s\n模型：%s\n分辨率：%s\n当前上游价格：%.6f %s/%s%s\n本地配置价格：%.6f %s/%s",
		item.AccountName, item.Model, item.Resolution, item.UpstreamPrice, item.Currency,
		videoUnitLabel(item.BillingUnit), change, item.LocalPrice, item.LocalCurrency, videoUnitLabel(item.BillingUnit),
	)
	return s.notifier.Send(ctx, config, NotificationMessage{Title: "视频上游价格上涨", Body: body})
}

func latestVideoPriceCheck(items []VideoPriceMonitorItemDTO) string {
	var latest int64
	for _, item := range items {
		if item.LastCheckedAt > latest {
			latest = item.LastCheckedAt
		}
	}
	if latest == 0 {
		return ""
	}
	return time.Unix(latest, 0).UTC().Format(time.RFC3339)
}

func videoCatalogHasPricing(node map[string]any) bool {
	_, ok := firstVideoFloat(node, "price_per_second", "pricePerSecond", "cost_per_second", "costPerSecond", "unit_price", "unitPrice", "price", "cost", "amount", "credit", "credits", "point", "points")
	return ok
}

func videoCatalogResolutions(node map[string]any, contextKey string) []string {
	values := []string{}
	for _, key := range []string{"resolution", "quality", "size"} {
		if value := strings.TrimSpace(videoString(node[key])); value != "" {
			values = append(values, value)
		}
	}
	if raw, ok := node["resolutions"].([]any); ok {
		for _, value := range raw {
			if resolution := strings.TrimSpace(videoString(value)); resolution != "" {
				values = append(values, resolution)
			}
		}
	}
	if len(values) == 0 && looksLikeVideoResolution(contextKey) {
		values = append(values, strings.TrimSpace(contextKey))
	}
	if len(values) == 0 {
		values = append(values, "")
	}
	return values
}

func firstVideoString(node map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(videoString(node[key])); value != "" {
			return value
		}
	}
	return ""
}

func videoString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	default:
		return ""
	}
}

func videoFloat(value any) (float64, bool) {
	switch typed := value.(type) {
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil && parsed >= 0 && !math.IsInf(parsed, 0) && !math.IsNaN(parsed)
	case float64:
		return typed, typed >= 0 && !math.IsInf(typed, 0) && !math.IsNaN(typed)
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed, err == nil && parsed >= 0 && !math.IsInf(parsed, 0) && !math.IsNaN(parsed)
	default:
		return 0, false
	}
}

func firstVideoFloat(node map[string]any, keys ...string) (float64, bool) {
	for _, key := range keys {
		switch value := node[key].(type) {
		case json.Number:
			parsed, err := value.Float64()
			if err == nil && parsed >= 0 && !math.IsInf(parsed, 0) && !math.IsNaN(parsed) {
				return parsed, true
			}
		case float64:
			if value >= 0 && !math.IsInf(value, 0) && !math.IsNaN(value) {
				return value, true
			}
		case string:
			parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err == nil && parsed >= 0 {
				return parsed, true
			}
		}
	}
	return 0, false
}

func firstVideoInt(node map[string]any, keys ...string) int {
	value, ok := firstVideoFloat(node, keys...)
	if !ok || value <= 0 || value > 3600 {
		return 0
	}
	return int(value)
}

// videoReferenceCount preserves an explicit zero (the provider declares that
// a reference kind is unsupported) while returning nil when the catalog did
// not publish that capability at all.
func videoReferenceCount(node map[string]any, kind string) *int {
	direct := map[string][]string{
		"image": {"max_images", "maxImages", "inputImagesMax", "input_images_max"},
		"video": {"max_videos", "maxVideos", "inputVideosMax", "input_videos_max"},
		"audio": {"max_audios", "maxAudios", "inputAudiosMax", "input_audios_max"},
	}
	if keys := direct[kind]; len(keys) > 0 {
		if value, ok := firstVideoIntPointer(node, keys...); ok {
			return value
		}
	}
	for _, key := range []string{"max_references", "maxReferences"} {
		nested, ok := node[key].(map[string]any)
		if !ok {
			continue
		}
		keys := []string{kind, kind + "s"}
		if value, ok := firstVideoIntPointer(nested, keys...); ok {
			return value
		}
	}
	return nil
}

func firstVideoIntPointer(node map[string]any, keys ...string) (*int, bool) {
	for _, key := range keys {
		value, exists := node[key]
		if !exists {
			continue
		}
		parsed, ok := videoFloat(value)
		if !ok || parsed < 0 || parsed > 3600 || math.Trunc(parsed) != parsed {
			continue
		}
		result := int(parsed)
		return &result, true
	}
	return nil, false
}

func aiStartLabReferenceCounts(model map[string]any) (*int, *int, *int) {
	return videoReferenceCount(model, "image"), videoReferenceCount(model, "video"), videoReferenceCount(model, "audio")
}

func videoDescription(node map[string]any) string {
	if node == nil {
		return ""
	}
	if value := firstVideoString(node, "description", "desc", "summary", "introduction", "intro", "model_description", "modelDescription", "display_name", "displayName", "title", "remark", "remarks"); value != "" {
		return value
	}
	for _, key := range []string{"metadata", "meta", "details", "model", "model_data", "model_info", "modelInfo", "capability", "capabilities", "info"} {
		if nested, ok := node[key].(map[string]any); ok {
			if value := firstVideoString(nested, "description", "desc", "summary", "introduction", "intro", "model_description", "modelDescription", "display_name", "displayName", "title", "remark", "remarks"); value != "" {
				return value
			}
		}
	}
	return ""
}

func normalizeVideoPriceUnit(value string, node map[string]any) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	switch normalized {
	case "second", "seconds", "per_second", "per-second":
		return "per_second"
	case "request", "task", "per_request", "per-request", "per_task", "per-task", "fixed", "fixed_total", "fixed-total", "generation", "per_generation", "per-generation":
		return "per_request"
	}
	for _, key := range []string{"price_per_second", "pricePerSecond", "cost_per_second", "costPerSecond"} {
		if _, exists := node[key]; exists {
			return "per_second"
		}
	}
	return ""
}

func normalizedConfiguredBillingUnit(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), "per_request") {
		return "per_request"
	}
	return "per_second"
}

func videoUnitsMatch(upstream, configured string) bool {
	return upstream == "" || normalizedConfiguredBillingUnit(upstream) == normalizedConfiguredBillingUnit(configured)
}

func videoCatalogContainerKey(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "data", "items", "list", "models", "model_list", "modelconfig", "model_config", "configs", "options":
		return true
	default:
		return false
	}
}

func looksLikeVideoResolution(value string) bool {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if strings.HasSuffix(normalized, "p") {
		_, err := strconv.Atoi(strings.TrimSuffix(normalized, "p"))
		return err == nil
	}
	return false
}

func roundVideoPercent(value float64) float64 {
	return math.Round(value*100) / 100
}

func appendVideoPriceMessage(current, extra string) string {
	if strings.TrimSpace(current) == "" {
		return extra
	}
	return current + "；" + extra
}

func videoUnitLabel(value string) string {
	if normalizedConfiguredBillingUnit(value) == "per_request" {
		return "次"
	}
	return "秒"
}

func defaultVideoCurrency(value string) string {
	if value = strings.ToUpper(strings.TrimSpace(value)); value != "" {
		return value
	}
	return "USD"
}
