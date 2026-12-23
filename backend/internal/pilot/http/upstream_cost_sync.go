package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	upstreamCostSyncHTTPTimeout        = 20 * time.Second
	maxUpstreamCostSyncIntervalMinutes = 10080
)

type upstreamCostSyncClient interface {
	Do(*http.Request) (*http.Response, error)
}

type upstreamHTTPError struct {
	StatusCode int
	Message    string
}

func (e *upstreamHTTPError) Error() string {
	detail := strings.TrimSpace(e.Message)
	withDetail := func(message string) string {
		if detail == "" {
			return message
		}
		return message + "：" + detail
	}
	switch e.StatusCode {
	case http.StatusBadRequest:
		return withDetail("上游拒绝请求（400），请确认访问令牌、用户 ID，或上游版本是否支持该用量接口")
	case http.StatusUnauthorized:
		return withDetail("上游认证失败（401），请更新登录访问令牌或账号密码")
	case http.StatusForbidden:
		return withDetail("上游拒绝访问（403），当前凭据没有读取余额或用量日志的权限")
	default:
		if detail != "" {
			return fmt.Sprintf("上游返回 HTTP %d：%s", e.StatusCode, detail)
		}
		return fmt.Sprintf("上游返回 HTTP %d", e.StatusCode)
	}
}

type upstreamCostSyncer struct {
	reviewOnly bool
	store      AdminStore
	client     upstreamCostSyncClient
	notifier   Notifier
	now        func() time.Time
}

func newUpstreamCostSyncer(store AdminStore, client upstreamCostSyncClient) *upstreamCostSyncer {
	if client == nil {
		client = operationClient(upstreamCostSyncHTTPTimeout)
	}
	return &upstreamCostSyncer{store: store, client: client, now: time.Now}
}

func (s *Server) handlePutUpstreamCostSyncSettings(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	var settings UpstreamCostSyncSettingsDTO
	if err := decodeJSON(r, &settings); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if settings.IntervalMinutes < 0 || settings.IntervalMinutes > maxUpstreamCostSyncIntervalMinutes {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("interval_minutes must be between 0 and %d", maxUpstreamCostSyncIntervalMinutes))
		return
	}
	if err := s.adminStore.SaveUpstreamCostSyncSettings(r.Context(), settings); err != nil {
		writeError(w, http.StatusServiceUnavailable, "upstream cost sync settings unavailable")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) RunUpstreamCostSync(ctx context.Context) ([]UpstreamCostSyncResultDTO, error) {
	return s.RunUpstreamCostSyncFor(ctx, 0)
}

func (s *Server) RunUpstreamCostSyncFor(ctx context.Context, balanceAccountID int64) ([]UpstreamCostSyncResultDTO, error) {
	if s.adminStore == nil {
		return nil, errors.New("admin store is not configured")
	}
	syncer := newUpstreamCostSyncer(s.adminStore, nil)
	syncer.notifier = s.notifier
	return syncer.RunFor(ctx, balanceAccountID)
}

type UpstreamCostSyncAutoRefreshConfig struct {
	CheckInterval time.Duration
	NewTicker     func(time.Duration) balanceRefreshTicker
	Logger        *log.Logger
}

func (s *Server) RunUpstreamCostSyncAutoRefresher(ctx context.Context, cfg UpstreamCostSyncAutoRefreshConfig) error {
	if s.adminStore == nil {
		return nil
	}
	interval := cfg.CheckInterval
	if interval <= 0 {
		interval = time.Minute
	}
	newTicker := cfg.NewTicker
	if newTicker == nil {
		newTicker = func(duration time.Duration) balanceRefreshTicker {
			return realBalanceRefreshTicker{Ticker: time.NewTicker(duration)}
		}
	}
	logger := cfg.Logger
	if logger == nil {
		logger = log.Default()
	}
	ticker := newTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C():
			s.runUpstreamCostSyncAutoRefreshOnce(ctx, logger)
		}
	}
}

func (s *Server) runUpstreamCostSyncAutoRefreshOnce(ctx context.Context, logger *log.Logger) {
	startedAt := time.Now()
	overview, err := s.adminStore.ChannelBalanceOverview(ctx)
	if err != nil {
		logger.Printf("upstream cost sync: load overview: %v", err)
		recordBackgroundTask(s.adminStore, ctx, "cost_sync", false, err.Error(), startedAt, logger)
		alertBackgroundTaskFailure(ctx, s.adminStore, s.notifier, "cost_sync", err.Error(), startedAt, logger)
		return
	}
	if overview.Settings.CostSyncIntervalMinutes <= 0 {
		return
	}
	now := time.Now().Unix()
	lastSync := int64(0)
	for _, item := range overview.Items {
		if item.CostSyncLastTime > lastSync {
			lastSync = item.CostSyncLastTime
		}
	}
	if lastSync > 0 && now < lastSync+int64(overview.Settings.CostSyncIntervalMinutes)*60 {
		return
	}
	results, err := s.RunUpstreamCostSync(ctx)
	if err != nil {
		logger.Printf("upstream cost sync: %v", err)
		recordBackgroundTask(s.adminStore, ctx, "cost_sync", false, err.Error(), startedAt, logger)
		alertBackgroundTaskFailure(ctx, s.adminStore, s.notifier, "cost_sync", err.Error(), startedAt, logger)
		return
	}
	failed := 0
	updated := 0
	firstFailure := ""
	for _, result := range results {
		if !result.Success {
			failed++
			if firstFailure == "" {
				firstFailure = result.Message
			}
		}
		if result.Updated {
			updated++
		}
	}
	logger.Printf("upstream cost sync completed: total=%d updated=%d failed=%d interval_minutes=%d", len(results), updated, failed, overview.Settings.CostSyncIntervalMinutes)
	message := firstFailure
	if message == "" {
		message = "同步完成"
	}
	recordBackgroundTask(s.adminStore, ctx, "cost_sync", failed == 0, message, startedAt, logger)
	if failed > 0 {
		alertBackgroundTaskFailure(ctx, s.adminStore, s.notifier, "cost_sync", message, startedAt, logger)
	}
}

func (u *upstreamCostSyncer) Run(ctx context.Context) ([]UpstreamCostSyncResultDTO, error) {
	return u.RunFor(ctx, 0)
}

func (u *upstreamCostSyncer) RunFor(ctx context.Context, balanceAccountID int64) ([]UpstreamCostSyncResultDTO, error) {
	overview, err := u.store.ChannelBalanceOverview(ctx)
	if err != nil {
		return nil, errors.New("channel balance overview unavailable")
	}
	sources, err := u.store.ListCostSyncSourceAccounts(ctx)
	if err != nil {
		return nil, errors.New("cost sync source accounts unavailable")
	}
	byBaseURL := map[string][]CostSyncSourceAccountDTO{}
	for _, source := range sources {
		if source.BaseURL == "" || source.APIKey == "" {
			continue
		}
		byBaseURL[normalizeBaseURL(source.BaseURL)] = append(byBaseURL[normalizeBaseURL(source.BaseURL)], source)
	}
	syncAccountCountByBaseURL := map[string]int{}
	for _, item := range overview.Items {
		// A single-source review must still recognize keys owned by another
		// account at this host and avoid writing false failures for them.
		if !u.reviewOnly && balanceAccountID > 0 && item.ID != balanceAccountID {
			continue
		}
		if item.Enabled && item.CostSyncEnabled {
			syncAccountCountByBaseURL[normalizeBaseURL(item.BaseURL)]++
		}
	}

	results := []UpstreamCostSyncResultDTO{}
	for _, item := range overview.Items {
		if balanceAccountID > 0 && item.ID != balanceAccountID {
			continue
		}
		if !item.Enabled || !item.CostSyncEnabled {
			continue
		}
		account, err := u.store.GetChannelBalanceAccount(ctx, item.ID)
		if err != nil {
			results = append(results, UpstreamCostSyncResultDTO{
				BalanceAccountID:   item.ID,
				BalanceAccountName: item.Name,
				BaseURL:            item.BaseURL,
				UpstreamType:       item.Type,
				Success:            false,
				Message:            err.Error(),
			})
			continue
		}
		matchedSources := byBaseURL[normalizeBaseURL(account.BaseURL)]
		if len(matchedSources) == 0 {
			result := UpstreamCostSyncResultDTO{
				BalanceAccountID:   account.ID,
				BalanceAccountName: account.Name,
				BaseURL:            account.BaseURL,
				UpstreamType:       account.Type,
				Success:            false,
				Message:            "没有找到 base_url 匹配的 Sub2API 渠道账号",
			}
			u.recordResult(ctx, account.ID, result)
			results = append(results, result)
			continue
		}
		sourceResults := u.syncBalanceAccount(ctx, account, matchedSources, syncAccountCountByBaseURL[normalizeBaseURL(account.BaseURL)] > 1)
		results = append(results, sourceResults...)
	}
	return results, nil
}

func (u *upstreamCostSyncer) syncBalanceAccount(ctx context.Context, upstream ChannelBalanceAccountDTO, sources []CostSyncSourceAccountDTO, ignoreUnmatched bool) []UpstreamCostSyncResultDTO {
	upstreamType := normalizeChannelBalanceType(upstream.Type)
	var resolver upstreamCostResolver
	var resolverErr error
	resolverLoaded := false
	if upstreamType != channelBalanceTypeSub2API {
		resolver, resolverErr = u.loadResolver(ctx, upstream, sources)
		resolverLoaded = true
		if resolverErr != nil {
			result := UpstreamCostSyncResultDTO{
				BalanceAccountID:   upstream.ID,
				BalanceAccountName: upstream.Name,
				BaseURL:            upstream.BaseURL,
				UpstreamType:       upstream.Type,
				Success:            false,
				Message:            resolverErr.Error(),
			}
			u.recordResult(ctx, upstream.ID, result)
			return []UpstreamCostSyncResultDTO{result}
		}
	}
	results := make([]UpstreamCostSyncResultDTO, 0, len(sources))
	for _, source := range sources {
		result := UpstreamCostSyncResultDTO{
			BalanceAccountID:   upstream.ID,
			BalanceAccountName: upstream.Name,
			AccountID:          source.AccountID,
			AccountName:        source.AccountName,
			APIKeyFingerprint:  apiKeyFingerprint(source.APIKey),
			BaseURL:            upstream.BaseURL,
			UpstreamType:       upstream.Type,
			RechargeMultiplier: upstream.RechargeMultiplier,
			Locked:             upstream.CostSyncLocked,
		}
		var group upstreamCostGroup
		var ok bool
		var directErr error
		if upstreamType == channelBalanceTypeSub2API {
			group, directErr = u.loadSub2APIKeyBilling(ctx, upstream, source)
			ok = directErr == nil
			if !ok {
				if !resolverLoaded {
					resolver, resolverErr = u.loadResolver(ctx, upstream, sources)
					resolverLoaded = true
				}
				if resolverErr == nil {
					group, ok = resolver.groupForAPIKey(source.APIKey, source.ProbeModel)
					directErr = nil
				}
				if !ok && resolverErr != nil {
					directErr = fmt.Errorf("Sub2API API key 倍率接口读取失败（%v）；兼容接口读取失败：%w", directErr, resolverErr)
				}
			}
		} else {
			group, ok = resolver.groupForAPIKey(source.APIKey, source.ProbeModel)
		}
		if !ok {
			if ignoreUnmatched && directErr == nil {
				if u.reviewOnly {
					continue
				}
				if err := u.store.DeleteCostSyncSnapshot(ctx, upstream.ID, source.AccountID); err != nil {
					log.Printf("delete unmatched cost sync snapshot: %v", err)
				}
				continue
			}
			result.Success = false
			result.Message = "未能从上游 API key 列表中匹配到该渠道的 API key"
			if directErr != nil {
				result.Message = directErr.Error()
			}
			u.recordResult(ctx, upstream.ID, result)
			results = append(results, result)
			continue
		}
		result.GroupID = group.ID
		result.GroupName = group.Name
		result.GroupMultiplier = group.EffectiveMultiplier
		result.NormalMultiplier = pointerIfPositive(group.NormalMultiplier)
		result.DedicatedMultiplier = pointerIfPositive(group.DedicatedMultiplier)
		result.MultiplierSource = group.MultiplierSource
		result.NewCost = roundCost(upstream.RechargeMultiplier * group.EffectiveMultiplier)
		if source.CostCNYPerOfficialUSD != nil {
			result.OldCost = *source.CostCNYPerOfficialUSD
		}
		if result.NewCost <= 0 {
			result.Success = false
			result.Message = "上游返回的倍率无效"
			u.recordResult(ctx, upstream.ID, result)
			results = append(results, result)
			continue
		}
		if upstream.CostSyncLocked {
			result.Success = true
			result.Message = "成本已锁定，仅记录最新倍率，不覆盖"
			u.recordResult(ctx, upstream.ID, result)
			results = append(results, result)
			continue
		}
		if u.reviewOnly {
			result.Success = true
			results = append(results, result)
			continue
		}
		config, err := u.store.GetChannelConfig(ctx, source.AccountID)
		if err != nil {
			result.Success = false
			result.Message = err.Error()
			u.recordResult(ctx, upstream.ID, result)
			results = append(results, result)
			continue
		}
		config.AccountID = source.AccountID
		cost := result.NewCost
		config.CostCNYPerOfficialUSD = &cost
		if err := u.store.SaveChannelConfig(ctx, config); err != nil {
			result.Success = false
			result.Message = err.Error()
			u.recordResult(ctx, upstream.ID, result)
			results = append(results, result)
			continue
		}
		result.Success = true
		result.Updated = result.OldCost != result.NewCost
		if result.Updated {
			result.Message = fmt.Sprintf("成本已更新为 %.4f 元/美元", result.NewCost)
		} else {
			result.Message = "成本无需更新"
		}
		u.recordResult(ctx, upstream.ID, result)
		results = append(results, result)
	}
	return results
}

func (u *upstreamCostSyncer) recordResult(ctx context.Context, balanceAccountID int64, result UpstreamCostSyncResultDTO) {
	if u.reviewOnly {
		return
	}
	if u.store == nil || balanceAccountID == 0 {
		return
	}
	message := result.Message
	if message == "" && result.Success {
		message = "同步成功"
	}
	if err := u.store.RecordUpstreamCostSyncResult(ctx, balanceAccountID, result.Success, message, u.now().Unix()); err != nil {
		log.Printf("record upstream cost sync result: %v", err)
	}
	snapshot := costManagementAccountFromSyncResult(result, message, u.now().Unix())
	notified := u.maybeSendCostChangeNotification(ctx, snapshot, result)
	if snapshot.BalanceAccountID != 0 {
		if err := u.store.RecordCostSyncSnapshot(ctx, snapshot, result.Success, notified); err != nil {
			log.Printf("record cost sync snapshot: %v", err)
		}
	}
}

type upstreamCostResolver struct {
	keys   map[string]string
	groups map[string]upstreamCostGroup
}

type upstreamCostGroup struct {
	ID                   string
	Name                 string
	NormalMultiplier     float64
	DedicatedMultiplier  float64
	EffectiveMultiplier  float64
	MultiplierSource     string
	ImageRateIndependent bool
	ImageRateMultiplier  float64
}

func (r upstreamCostResolver) groupForAPIKey(apiKey string, probeModel string) (upstreamCostGroup, bool) {
	groupID, ok := r.keys[normalizeAPIKey(apiKey)]
	if !ok {
		return upstreamCostGroup{}, false
	}
	group, ok := r.groups[groupID]
	if ok && isImageCostModel(probeModel) && group.ImageRateIndependent && group.ImageRateMultiplier > 0 {
		group.EffectiveMultiplier = group.ImageRateMultiplier
		group.MultiplierSource = "image"
	}
	return group, ok
}

func isImageCostModel(model string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "gpt-image-")
}

func (u *upstreamCostSyncer) loadResolver(ctx context.Context, account ChannelBalanceAccountDTO, sources []CostSyncSourceAccountDTO) (upstreamCostResolver, error) {
	switch normalizeChannelBalanceType(account.Type) {
	case channelBalanceTypeNewAPI:
		return u.loadNewAPIResolver(ctx, account, sources)
	case channelBalanceTypeSub2API:
		return u.loadSub2APIResolver(ctx, account)
	default:
		return upstreamCostResolver{}, errors.New("invalid upstream account type")
	}
}

// loadSub2APIKeyBilling reads the multiplier for one API key without requiring
// an administrative login. The upstream endpoint resolves user overrides and
// group defaults for the authenticated key itself.
func (u *upstreamCostSyncer) loadSub2APIKeyBilling(ctx context.Context, account ChannelBalanceAccountDTO, source CostSyncSourceAccountDTO) (upstreamCostGroup, error) {
	payload, err := u.getJSONMap(ctx, http.MethodGet, account.BaseURL+"/v1/sub2api/billing", source.APIKey, nil, nil)
	if err != nil {
		return upstreamCostGroup{}, err
	}
	if object := firstStringFromMap(payload, "object"); object != "sub2api.key_billing" {
		return upstreamCostGroup{}, fmt.Errorf("Sub2API 倍率接口返回对象无效：%q", object)
	}
	if schema := numberFromAny(payload["schema_version"]); schema != 1 {
		return upstreamCostGroup{}, fmt.Errorf("Sub2API 倍率接口版本不受支持：%v", schema)
	}
	if scope := firstStringFromMap(payload, "billing_scope"); scope != "token" {
		return upstreamCostGroup{}, fmt.Errorf("Sub2API 倍率接口作用域无效：%q", scope)
	}
	groupMultiplier := numberFromAny(payload["group_rate_multiplier"])
	resolvedMultiplier := numberFromAny(payload["resolved_rate_multiplier"])
	if !validBillingMultiplier(groupMultiplier) || !validBillingMultiplier(resolvedMultiplier) || resolvedMultiplier <= 0 {
		return upstreamCostGroup{}, errors.New("Sub2API 倍率接口未返回有效倍率")
	}

	groupID := firstStringFromMap(payload, "group_id")
	groupName := firstStringFromMap(payload, "group_name")
	if group := objectFromAny(payload["group"]); group != nil {
		if groupID == "" {
			groupID = firstStringFromMap(group, "id", "group_id")
		}
		if groupName == "" {
			groupName = firstStringFromMap(group, "name")
		}
	}
	result := upstreamCostGroup{
		ID:                  groupID,
		Name:                groupName,
		NormalMultiplier:    groupMultiplier,
		EffectiveMultiplier: resolvedMultiplier,
		MultiplierSource:    "key_billing",
	}
	if userMultiplier := numberFromAny(payload["user_rate_multiplier"]); validBillingMultiplier(userMultiplier) && userMultiplier > 0 && userMultiplier != groupMultiplier {
		result.DedicatedMultiplier = userMultiplier
		result.MultiplierSource = "key_billing_user"
	}
	return result, nil
}

func validBillingMultiplier(value float64) bool {
	return value >= 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func (u *upstreamCostSyncer) loadNewAPIResolver(ctx context.Context, account ChannelBalanceAccountDTO, sources []CostSyncSourceAccountDTO) (upstreamCostResolver, error) {
	headers := map[string]string{"New-Api-User": strconv.FormatInt(account.UpstreamUserID, 10)}
	var groupPayload map[string]any
	var groupErr error
	for _, path := range []string{"/api/user/self/groups", "/api/user/groups"} {
		groupPayload, groupErr = u.getJSONMap(ctx, http.MethodGet, account.BaseURL+path, account.Key, headers, nil)
		if groupErr == nil {
			break
		}
	}
	if groupErr != nil {
		return upstreamCostResolver{}, groupErr
	}
	keys := map[string]string{}
	for _, source := range sources {
		searchURL := account.BaseURL + "/api/token/search?token=" + url.QueryEscape(source.APIKey) + "&p=1&size=10"
		tokenPayload, err := u.getJSONMap(ctx, http.MethodGet, searchURL, account.Key, headers, nil)
		if err != nil {
			continue
		}
		for _, item := range extractObjectList(tokenPayload) {
			groupID := strings.TrimSpace(firstStringFromMap(item, "group", "group_id"))
			if groupID != "" {
				keys[normalizeAPIKey(source.APIKey)] = groupID
				break
			}
		}
	}
	groups := map[string]upstreamCostGroup{}
	for groupID, raw := range extractObjectMap(groupPayload, "data") {
		group := upstreamCostGroup{ID: groupID, Name: groupID, MultiplierSource: "normal"}
		if obj, ok := raw.(map[string]any); ok {
			group.NormalMultiplier = numberFromAny(obj["ratio"])
		} else {
			group.NormalMultiplier = numberFromAny(raw)
		}
		group.EffectiveMultiplier = group.NormalMultiplier
		if group.EffectiveMultiplier > 0 {
			groups[group.ID] = group
		}
	}
	if len(keys) == 0 {
		return upstreamCostResolver{}, errors.New("NewAPI 未返回可匹配的 API key 列表")
	}
	if len(groups) == 0 {
		return upstreamCostResolver{}, errors.New("NewAPI 未返回可用分组倍率")
	}
	return upstreamCostResolver{keys: keys, groups: groups}, nil
}

func (u *upstreamCostSyncer) loadSub2APIResolver(ctx context.Context, account ChannelBalanceAccountDTO) (upstreamCostResolver, error) {
	token, loginErr := u.loginSub2API(ctx, account)
	usedConfiguredToken := false
	if loginErr != nil {
		token = strings.TrimSpace(account.Key)
		if token == "" {
			return upstreamCostResolver{}, fmt.Errorf("Sub2API 登录失败：%w", loginErr)
		}
		usedConfiguredToken = true
	}
	keyPayload, err := u.getJSONMap(ctx, http.MethodGet, account.BaseURL+"/api/v1/keys?page=1&page_size=1000", token, nil, nil)
	if err != nil {
		if usedConfiguredToken {
			return upstreamCostResolver{}, fmt.Errorf("Sub2API 登录失败（%v）；已改用配置的访问令牌，但 API key 列表读取失败：%w", loginErr, err)
		}
		return upstreamCostResolver{}, fmt.Errorf("Sub2API API key 列表读取失败：%w", err)
	}
	groupPayload, err := u.getJSONMap(ctx, http.MethodGet, account.BaseURL+"/api/v1/groups/available", token, nil, nil)
	if err != nil {
		return upstreamCostResolver{}, fmt.Errorf("Sub2API 分组倍率读取失败：%w", err)
	}
	ratesPayload, _ := u.getJSONMap(ctx, http.MethodGet, account.BaseURL+"/api/v1/groups/rates", token, nil, nil)

	keys := map[string]string{}
	for _, item := range extractObjectList(keyPayload) {
		key := normalizeAPIKey(firstStringFromMap(item, "key", "api_key", "token"))
		groupID := strings.TrimSpace(firstStringFromMap(item, "group_id", "group"))
		if groupID == "" {
			if groupObj, ok := item["group"].(map[string]any); ok {
				groupID = trimFloatID(groupObj["id"])
			}
		}
		if key != "" && groupID != "" {
			keys[key] = groupID
		}
	}
	groups := map[string]upstreamCostGroup{}
	for _, item := range extractObjectList(groupPayload) {
		id := trimFloatID(item["id"])
		if id == "" {
			id = firstStringFromMap(item, "group_id", "name")
		}
		group := upstreamCostGroup{
			ID:                   id,
			Name:                 defaultIfBlank(firstStringFromMap(item, "name"), id),
			NormalMultiplier:     numberFromAny(item["rate_multiplier"]),
			MultiplierSource:     "normal",
			ImageRateIndependent: boolFromAny(item["image_rate_independent"]),
			ImageRateMultiplier:  numberFromAny(item["image_rate_multiplier"]),
		}
		group.EffectiveMultiplier = group.NormalMultiplier
		if ratesPayload != nil {
			if ratesData := objectFromAny(ratesPayload["data"]); ratesData != nil {
				if rate := numberFromAny(ratesData[id]); rate > 0 {
					group.DedicatedMultiplier = rate
					group.EffectiveMultiplier = rate
					group.MultiplierSource = "dedicated"
				}
			}
		}
		if group.ID != "" && group.EffectiveMultiplier > 0 {
			groups[group.ID] = group
		}
	}
	if len(keys) == 0 {
		return upstreamCostResolver{}, errors.New("Sub2API 未返回可匹配的 API key 列表")
	}
	if len(groups) == 0 {
		return upstreamCostResolver{}, errors.New("Sub2API 未返回可用分组倍率")
	}
	return upstreamCostResolver{keys: keys, groups: groups}, nil
}

func (u *upstreamCostSyncer) loginSub2API(ctx context.Context, account ChannelBalanceAccountDTO) (string, error) {
	if strings.TrimSpace(account.Sub2APIEmail) == "" || strings.TrimSpace(account.Sub2APIPassword) == "" {
		return "", errors.New("Sub2API 登录邮箱和密码未配置")
	}
	body := map[string]string{"email": account.Sub2APIEmail, "password": account.Sub2APIPassword}
	// A third-party account login must not receive the internal probe secret.
	payload, err := u.getJSONMap(ctx, http.MethodPost, account.BaseURL+"/api/v1/auth/login", "", nil, body)
	if err != nil {
		return "", err
	}
	data := objectFromAny(payload["data"])
	if requires2FA, _ := data["requires_2fa"].(bool); requires2FA {
		return "", errors.New("Sub2API 账号启用了 2FA，暂不支持自动登录同步倍率")
	}
	token := firstStringFromMap(data, "access_token", "token")
	if token == "" {
		token = firstStringFromMap(payload, "access_token", "token")
	}
	if token == "" {
		return "", errors.New("Sub2API 登录未返回 access_token")
	}
	return token, nil
}

func (u *upstreamCostSyncer) getJSONMap(ctx context.Context, method, url, bearer string, headers map[string]string, body any) (map[string]any, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := ""
		var errorPayload map[string]any
		if json.Unmarshal(raw, &errorPayload) == nil {
			message = firstStringFromMap(errorPayload, "message", "error", "detail")
		}
		return nil, &upstreamHTTPError{StatusCode: resp.StatusCode, Message: message}
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if success, ok := payload["success"].(bool); ok && !success {
		msg := firstStringFromMap(payload, "message", "error")
		if msg == "" {
			msg = "upstream response success=false"
		}
		return nil, errors.New(msg)
	}
	return payload, nil
}

func extractObjectList(payload map[string]any) []map[string]any {
	candidates := []any{payload["items"], payload["data"]}
	if data := objectFromAny(payload["data"]); data != nil {
		candidates = append(candidates, data["items"], data["data"], data["list"], data["records"])
	}
	for _, candidate := range candidates {
		list := objectsFromAny(candidate)
		if len(list) > 0 {
			return list
		}
	}
	return nil
}

func extractObjectMap(payload map[string]any, key string) map[string]any {
	if value, ok := payload[key].(map[string]any); ok {
		return value
	}
	return nil
}

func objectsFromAny(value any) []map[string]any {
	raw, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if obj, ok := item.(map[string]any); ok {
			out = append(out, obj)
		}
	}
	return out
}

func objectFromAny(value any) map[string]any {
	if obj, ok := value.(map[string]any); ok {
		return obj
	}
	return nil
}

func firstStringFromMap(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if values == nil {
			continue
		}
		value := strings.TrimSpace(fmt.Sprint(values[key]))
		if value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}

func numberFromAny(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case json.Number:
		v, _ := typed.Float64()
		return v
	case string:
		if strings.TrimSpace(typed) == "自动" {
			return 0
		}
		v, _ := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return v
	default:
		return 0
	}
}

func trimFloatID(value any) string {
	switch typed := value.(type) {
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case int64:
		return strconv.FormatInt(typed, 10)
	case int:
		return strconv.Itoa(typed)
	case string:
		return strings.TrimSpace(typed)
	default:
		return ""
	}
}

func boolFromAny(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		parsed, _ := strconv.ParseBool(strings.TrimSpace(typed))
		return parsed
	default:
		return false
	}
}

func normalizeAPIKey(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "Bearer ")
	value = strings.TrimPrefix(value, "sk-")
	return strings.TrimSpace(value)
}

func normalizeBaseURL(value string) string {
	return strings.TrimRight(strings.TrimSpace(strings.ToLower(value)), "/")
}

func defaultIfBlank(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func pointerIfPositive(value float64) *float64 {
	if value <= 0 {
		return nil
	}
	return &value
}

func costManagementAccountFromSyncResult(result UpstreamCostSyncResultDTO, message string, syncedAt int64) CostManagementAccountDTO {
	status := "failed"
	if result.Success {
		switch {
		case result.Locked:
			status = "locked"
		case result.NewCost > result.OldCost && result.OldCost > 0:
			status = "cost_increased"
		case result.NewCost < result.OldCost && result.OldCost > 0:
			status = "cost_decreased"
		default:
			status = "ok"
		}
	}
	changePercent := costChangePercent(result.OldCost, result.NewCost)
	return CostManagementAccountDTO{
		BalanceAccountID:    result.BalanceAccountID,
		BalanceAccountName:  result.BalanceAccountName,
		UpstreamType:        result.UpstreamType,
		BaseURL:             result.BaseURL,
		AccountID:           result.AccountID,
		AccountName:         result.AccountName,
		APIKeyFingerprint:   result.APIKeyFingerprint,
		GroupID:             result.GroupID,
		GroupName:           result.GroupName,
		NormalMultiplier:    result.NormalMultiplier,
		DedicatedMultiplier: result.DedicatedMultiplier,
		EffectiveMultiplier: result.GroupMultiplier,
		MultiplierSource:    defaultIfBlank(result.MultiplierSource, "unknown"),
		RechargeMultiplier:  result.RechargeMultiplier,
		CalculatedCost:      result.NewCost,
		PreviousCost:        result.OldCost,
		CurrentConfigCost:   result.OldCost,
		ChangePercent:       changePercent,
		Status:              status,
		Message:             message,
		Locked:              result.Locked,
		LastSyncTime:        syncedAt,
	}
}

func costChangePercent(oldCost, newCost float64) float64 {
	if oldCost <= 0 || newCost <= 0 {
		return 0
	}
	return roundCost((newCost - oldCost) / oldCost * 100)
}

func (u *upstreamCostSyncer) maybeSendCostChangeNotification(ctx context.Context, snapshot CostManagementAccountDTO, result UpstreamCostSyncResultDTO) bool {
	if u.store == nil || u.notifier == nil || snapshot.BalanceAccountID == 0 {
		return false
	}
	overview, err := u.store.CostManagementOverview(ctx)
	if err != nil {
		log.Printf("load cost management settings for notification: %v", err)
		return false
	}
	settings := overview.Settings
	if !settings.AlertEnabled {
		return false
	}
	if settings.AlertThresholdPercent <= 0 {
		settings.AlertThresholdPercent = 20
	}
	if !shouldNotifyCostChange(snapshot, settings) {
		return false
	}
	claimed, err := claimMergedAlert(ctx, u.store, fmt.Sprintf("cost:%d:%s:%s", snapshot.BalanceAccountID, snapshot.AccountID, snapshot.Status), u.now().Unix())
	if err != nil {
		log.Printf("claim cost notification dedup: %v", err)
		return false
	}
	if !claimed {
		return false
	}
	config, err := u.store.GetNotificationConfig(ctx)
	if err != nil {
		log.Printf("load notification config for cost change: %v", err)
		return false
	}
	message := costChangeNotificationMessage(snapshot, result)
	if err := u.notifier.Send(ctx, config, message); err != nil {
		log.Printf("send cost change notification: %v", err)
		return false
	}
	return true
}

func shouldNotifyCostChange(snapshot CostManagementAccountDTO, settings CostManagementSettingsDTO) bool {
	if !costSnapshotSuccessLike(snapshot) {
		return false
	}
	if snapshot.Status == "cost_increased" && snapshot.ChangePercent >= float64(settings.AlertThresholdPercent) {
		return true
	}
	return false
}

func costSnapshotSuccessLike(snapshot CostManagementAccountDTO) bool {
	return snapshot.Status == "ok" || snapshot.Status == "cost_increased" || snapshot.Status == "cost_decreased" || snapshot.Status == "locked"
}

func costChangeNotificationMessage(snapshot CostManagementAccountDTO, result UpstreamCostSyncResultDTO) NotificationMessage {
	title := "SubPilot 成本变更提醒"
	if snapshot.Status == "failed" {
		title = "SubPilot 成本同步失败"
	}
	body := fmt.Sprintf(
		"上游：%s\nBase URL：%s\n账号：%s\n分组：%s\n当前配置成本：%.4f\n最新计算成本：%.4f\n变化：%.2f%%\n说明：%s",
		defaultIfBlank(snapshot.BalanceAccountName, fmt.Sprintf("#%d", snapshot.BalanceAccountID)),
		snapshot.BaseURL,
		defaultIfBlank(snapshot.AccountName, snapshot.AccountID),
		defaultIfBlank(snapshot.GroupName, snapshot.GroupID),
		snapshot.CurrentConfigCost,
		snapshot.CalculatedCost,
		snapshot.ChangePercent,
		snapshot.Message,
	)
	if result.MultiplierSource != "" {
		body += "\n倍率来源：" + result.MultiplierSource
	}
	return NotificationMessage{Title: title, Body: body}
}

func apiKeyFingerprint(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])[:12]
}

func roundCost(value float64) float64 {
	rounded, _ := strconv.ParseFloat(fmt.Sprintf("%.8f", value), 64)
	return rounded
}
