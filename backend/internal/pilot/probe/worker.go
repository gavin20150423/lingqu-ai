package probe

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

func (w *Worker) RunAccount(ctx context.Context, account Account) Result {
	result := w.runAccountOnce(ctx, account)
	for attempt := 0; attempt < w.cfg.RetryCount && shouldRetryProbe(result); attempt++ {
		select {
		case <-ctx.Done():
			return result
		case <-time.After(time.Duration(attempt+1) * 100 * time.Millisecond):
		}
		result = w.runAccountOnce(ctx, account)
	}
	return result
}

func (w *Worker) runAccountOnce(ctx context.Context, account Account) Result {
	probedAt := w.now()
	start := probedAt
	result := Result{
		AccountID: account.ID,
		Platform:  account.Platform,
		ProbedAt:  probedAt,
	}

	// Delegate before choosing a default model. The host knows each registered
	// provider's protocol, model mapping and credential refresh rules.
	if shouldDelegateProbe(account, w.cfg) {
		return w.delegateToSub2API(ctx, account, probedAt, start)
	}
	if err := validateDirectProbe(account); err != nil {
		result.ErrorMessage = err.Error()
		result.ErrorType = core.ErrClientError
		result.Cooldown = SuggestCooldown(result.ErrorType)
		return result
	}

	model, ok := SelectProbeModel(account, w.cfg)
	if !ok {
		result.ErrorMessage = "no probe model available"
		result.ErrorType = core.ErrModelError
		result.Cooldown = SuggestCooldown(result.ErrorType)
		return result
	}
	result.Model = model

	probeTimeout := w.cfg.Timeout
	if isImageProbeRequest(account.Platform, model) && w.cfg.ImageTimeout > probeTimeout {
		probeTimeout = w.cfg.ImageTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	responses := account.APIProtocol == domain.APIProtocolResponses
	statusCode, body, err := w.doProbeRequest(reqCtx, account, model, responses)
	if err != nil {
		result.ErrorMessage = err.Error()
		// Cause 一起传下去：传输层断连靠字符串匹配会漏（自定义错误类型、
		// 措辞变化），ClassifyError 会优先用 errors.Is/As 结构化判定。
		result.ErrorType = core.ClassifyError(core.ErrorInput{Message: err.Error(), Cause: err})
		result.Cooldown = SuggestCooldown(result.ErrorType)
		return result
	}
	// Some OpenAI-compatible upstreams expose the Responses API for newer
	// models but reject the legacy Chat Completions probe with an opaque
	// "unknown provider"/unsupported-model 4xx. Retry only that narrow class
	// of protocol mismatch; real rate limits, auth failures and server errors
	// must retain their original health semantics.
	if !responses && shouldFallbackToResponses(account, model, statusCode, body) {
		responses = true
		statusCode, body, err = w.doProbeRequest(reqCtx, account, model, true)
		if err != nil {
			result.ErrorMessage = err.Error()
			result.ErrorType = core.ClassifyError(core.ErrorInput{Message: err.Error(), Cause: err})
			result.Cooldown = SuggestCooldown(result.ErrorType)
			return result
		}
	}
	result.Latency = time.Since(start)
	result.StatusCode = statusCode
	if statusCode < 200 || statusCode >= 300 {
		result.ErrorMessage = string(body)
		result.ErrorType = core.ClassifyError(core.ErrorInput{
			StatusCode: statusCode,
			Message:    extractErrorMessage(body),
		})
		result.Cooldown = SuggestCooldown(result.ErrorType)
		return result
	}

	if err := validateProbeResponse(account, model, responses, body); err != nil {
		result.ErrorMessage = err.Error()
		result.ErrorType = core.ErrUnknown
		if err == errProbeUpstream {
			result.ErrorType = core.ClassifyError(core.ErrorInput{Message: extractErrorMessage(body)})
		}
		result.Cooldown = SuggestCooldown(result.ErrorType)
		return result
	}

	result.Success = true
	return result
}

func (w *Worker) doProbeRequest(ctx context.Context, account Account, model string, responses bool) (int, []byte, error) {
	req, err := buildProbeRequestWithMode(ctx, account, model, responses)
	if err != nil {
		return 0, nil, err
	}
	resp, err := w.cfg.HTTPClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	readLimit := int64(4096)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		readLimit = 256 << 10
		if isImageProbeRequest(account.Platform, model) {
			readLimit = 16 << 20
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, readLimit))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}

func shouldFallbackToResponses(account Account, model string, statusCode int, body []byte) bool {
	if account.Platform != PlatformOpenAI || probeProvider(account) == domain.PlatformGemini || isImageProbeRequest(account.Platform, model) {
		return false
	}
	if statusCode != http.StatusBadRequest && statusCode != http.StatusNotFound && statusCode != http.StatusMethodNotAllowed && statusCode != http.StatusUnprocessableEntity {
		return false
	}
	message := strings.ToLower(extractErrorMessage(body) + " " + string(body))
	for _, marker := range []string{
		"unknown provider",
		"unknown model",
		"unsupported model",
		"model not found",
		"chat completions not supported",
		"chat completions unsupported",
	} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

func probeProvider(account Account) string {
	if raw := strings.TrimSpace(account.RawPlatform); raw != "" {
		return strings.ToLower(raw)
	}
	// Legacy callers set only the wire protocol. Storage leaves both fields
	// blank for a missing platform, so that case still fails closed.
	return string(account.Platform)
}

func requiresProbeHost(account Account) bool {
	// Bedrock, service-account and setup-token credentials are not plain
	// provider API keys, even when a credential happens to be named api_key.
	switch account.AccountType {
	case "", domain.AccountTypeAPIKey, domain.AccountTypeUpstream:
	default:
		return true
	}
	return account.IsOAuth || strings.TrimSpace(account.APIKey) == "" || (account.Platform == PlatformAnthropic && account.ProbeAsClaudeCode)
}

func shouldDelegateProbe(account Account, cfg Config) bool {
	// A host tester that cannot see the configured address must not fall
	// back to a vendor's endpoint. Host-only credentials then fail closed.
	if account.LegacyEndpoint || (strings.TrimSpace(cfg.Sub2APIBaseURL) == "" && cfg.LocalProbe == nil) {
		return false
	}
	switch provider := probeProvider(account); provider {
	case domain.PlatformAnthropic, "claude", domain.PlatformOpenAI:
		return requiresProbeHost(account)
	default:
		// The host's general-purpose tester defaults unknown platforms to
		// Claude. Never let an unregistered provider reach that fallback.
		return domain.IsConcretePlatform(provider)
	}
}

func validateDirectProbe(account Account) error {
	provider := probeProvider(account)
	if !domain.IsConcretePlatform(provider) && provider != "claude" {
		return fmt.Errorf("unsupported probe provider")
	}
	if requiresProbeHost(account) {
		return fmt.Errorf("probe requires host delegation")
	}
	base, err := url.Parse(strings.TrimSpace(account.BaseURL))
	if err != nil || base.Hostname() == "" || (base.Scheme != "http" && base.Scheme != "https") || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return fmt.Errorf("probe requires host delegation or an explicit HTTP endpoint")
	}
	// Older providers may have filled the default URL from the compatibility
	// protocol. Never pass another provider's key to that default.
	switch strings.TrimSuffix(strings.ToLower(base.Hostname()), ".") {
	case "api.openai.com":
		if provider != domain.PlatformOpenAI {
			return fmt.Errorf("probe provider does not match OpenAI endpoint")
		}
	case "api.anthropic.com":
		if provider != domain.PlatformAnthropic && provider != "claude" {
			return fmt.Errorf("probe provider does not match Anthropic endpoint")
		}
	}
	return nil
}

func shouldRetryProbe(result Result) bool {
	if result.Success {
		return false
	}
	// Image probes are billable and can create real artifacts. A retry would
	// generate a second image for the same scheduled probe, so one failed image
	// attempt is enough to mark the account for the normal recovery path.
	if isImageProbeRequest(result.Platform, result.Model) {
		return false
	}
	// A 429 is an explicit upstream back-pressure signal. Retrying after
	// 100ms only creates another rate-limited request and can prolong the
	// account's cooldown. Let the scheduler honor the classified cooldown.
	if result.StatusCode >= http.StatusInternalServerError {
		return true
	}
	switch result.ErrorType {
	case core.ErrTimeout, core.ErrNetworkError, core.ErrOverloaded, core.ErrServerError:
		return true
	default:
		return false
	}
}

func (w *Worker) RunGroup(ctx context.Context, provider AccountProvider, recorder ResultRecorder, group GroupConfig, manual bool) ([]Result, error) {
	accounts, err := provider.AccountsForGroup(ctx, group.ID)
	if err != nil {
		return nil, err
	}

	results := make([]Result, 0, len(accounts))
	now := w.now()
	for _, account := range accounts {
		if !ShouldProbe(now, account, group, manual) {
			continue
		}
		result := w.RunAccount(ctx, account)
		result.GroupID = group.ID
		results = append(results, result)
		if recorder != nil {
			if err := recorder.RecordProbeResult(ctx, result); err != nil {
				return results, err
			}
		}
	}
	return results, nil
}

func (w *Worker) RunAccounts(ctx context.Context, provider AccountListProvider, recorder ResultRecorder, interval time.Duration, manual bool) ([]Result, error) {
	return w.RunAccountsWithJitter(ctx, provider, recorder, interval, 0, manual)
}

func (w *Worker) RunAccountsWithJitter(ctx context.Context, provider AccountListProvider, recorder ResultRecorder, interval time.Duration, jitter time.Duration, manual bool) ([]Result, error) {
	return w.RunAccountsWithIntervals(ctx, provider, recorder, interval, interval, jitter, manual)
}

func (w *Worker) RunAccountsWithIntervals(ctx context.Context, provider AccountListProvider, recorder ResultRecorder, interval time.Duration, imageInterval time.Duration, jitter time.Duration, manual bool) ([]Result, error) {
	accounts, err := provider.ProbeAccounts(ctx)
	if err != nil {
		return nil, err
	}
	if interval <= 0 {
		interval = w.cfg.DefaultProbeInterval
	}
	if imageInterval <= 0 {
		imageInterval = 20 * time.Minute
	}

	now := w.now()
	seen := make(map[string]struct{}, len(accounts))
	dueAccounts := make([]Account, 0, len(accounts))
	for _, account := range accounts {
		if _, ok := seen[account.ID]; ok {
			continue
		}
		seen[account.ID] = struct{}{}
		accountInterval := w.probeSweepInterval(account, interval, imageInterval)
		// 最近一次观测为失败的账号（探测失败，或成功探测之后又发生真实请求失败）
		// 已被调度侧移出正常轮转，只有一次成功的探测才能把它放回来。若仍按常规
		// 节奏（默认 15～20 分钟）重探，账号会白白缺席一整个周期，所以这里对它
		// 们做加速重探，并按连续失败次数指数退避，避免对彻底不可用的账号反复打。
		if account.RecoveryNeeded {
			if recovery := recoveryProbeInterval(account.ProbeFailureStreak); recovery < accountInterval {
				accountInterval = recovery
			}
		}
		if accountInterval < probeMinimumInterval {
			accountInterval = probeMinimumInterval
		}
		account.ProbeInterval = accountInterval
		if !ShouldProbeWithJitter(now, account, GroupConfig{}, jitter, manual) {
			continue
		}
		dueAccounts = append(dueAccounts, account)
	}
	if len(dueAccounts) == 0 {
		return nil, nil
	}

	concurrency := w.cfg.MaxConcurrentAccounts
	if concurrency > len(dueAccounts) {
		concurrency = len(dueAccounts)
	}

	jobs := make(chan Account)
	results := make([]Result, 0, len(dueAccounts))
	var mu sync.Mutex
	var firstErr error
	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for account := range jobs {
				accountResults, err := w.runAccountForGroups(ctx, account, recorder)
				mu.Lock()
				results = append(results, accountResults...)
				if err != nil && firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}()
	}
	for _, account := range dueAccounts {
		select {
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return results, ctx.Err()
		case jobs <- account:
		}
	}
	close(jobs)
	wg.Wait()
	return results, firstErr
}

// 存储层按账号、分组顺序继承显式配置。未设置时区分图像和普通探测的全局间隔。
func (w *Worker) probeSweepInterval(account Account, interval time.Duration, imageInterval time.Duration) time.Duration {
	if account.ProbeInterval > 0 {
		return account.ProbeInterval
	}
	model := account.ProbeModelOverride
	if !shouldDelegateProbe(account, w.cfg) {
		model, _ = SelectProbeModel(account, w.cfg)
	}
	if isImageProbeRequest(account.Platform, model) {
		return imageInterval
	}
	return interval
}

func (w *Worker) runAccountForGroups(ctx context.Context, account Account, recorder ResultRecorder) ([]Result, error) {
	base := w.RunAccount(ctx, account)
	groupIDs := uniqueGroupIDs(account.GroupIDs)
	if len(groupIDs) == 0 {
		groupIDs = []string{""}
	}
	results := make([]Result, 0, len(groupIDs))
	for _, groupID := range groupIDs {
		result := base
		result.GroupID = groupID
		results = append(results, result)
		if recorder != nil {
			if err := recorder.RecordProbeResult(ctx, result); err != nil {
				return results, err
			}
		}
	}
	return results, nil
}

func uniqueGroupIDs(groupIDs []string) []string {
	if len(groupIDs) == 0 {
		return nil
	}
	out := make([]string, 0, len(groupIDs))
	seen := make(map[string]struct{}, len(groupIDs))
	for _, groupID := range groupIDs {
		groupID = strings.TrimSpace(groupID)
		if groupID == "" {
			continue
		}
		if _, ok := seen[groupID]; ok {
			continue
		}
		seen[groupID] = struct{}{}
		out = append(out, groupID)
	}
	return out
}

func buildProbeRequestWithMode(ctx context.Context, account Account, model string, responses bool) (*http.Request, error) {
	switch account.Platform {
	case PlatformOpenAI:
		return buildOpenAIRequestWithMode(ctx, account, model, responses)
	case PlatformAnthropic:
		return buildAnthropicRequest(ctx, account, model)
	default:
		return nil, fmt.Errorf("unsupported probe platform %q", account.Platform)
	}
}

// probeMaxTokens 是探测请求的输出上限。探测只需要模型开口回应一个 token
// 就能判定账号可用，所以取值刻意压到最小可行值，而不是常见的 16/64。
//
// 下限由上游协议决定，不能各平台统一取 1：
//   - Anthropic Messages API 要求 max_tokens > 2，传 1 会被直接拒成
//     400 invalid_request（"max_tokens must be greater than 2"），
//     账号会被误判为故障并跌出轮转。
//   - OpenAI 兼容端点接受 1，但部分网关对极小值有隐式取整或校验差异，
//     统一取 8 既在所有平台合法，又把成本保持在可忽略的量级。
const probeMaxTokens = 8

func buildOpenAIRequestWithMode(ctx context.Context, account Account, model string, responses bool) (*http.Request, error) {
	prompt := probePrompt(account, model)
	if probeProvider(account) == domain.PlatformGemini || isGeminiImageProbe(account.Platform, model) {
		config := map[string]any{"candidateCount": 1}
		if isImageProbeRequest(account.Platform, model) {
			config["responseModalities"] = []string{"IMAGE"}
		} else {
			config["maxOutputTokens"] = probeMaxTokens
		}
		body := map[string]any{
			"contents": []map[string]any{{
				"role":  "user",
				"parts": []map[string]string{{"text": prompt}},
			}},
			"generationConfig": config,
		}
		path := "/v1beta/models/" + url.PathEscape(model) + ":generateContent"
		header := "Authorization"
		if probeProvider(account) == domain.PlatformGemini {
			header = "x-goog-api-key"
		}
		return buildJSONRequest(ctx, http.MethodPost, endpoint(account.BaseURL, path), account.APIKey, header, body)
	}
	if isOpenAIImageProbe(account.Platform, model) {
		body := map[string]any{
			"model":           model,
			"prompt":          prompt,
			"n":               1,
			"size":            "1024x1024",
			"quality":         "low",
			"response_format": "b64_json",
		}
		return buildJSONRequest(ctx, http.MethodPost, endpoint(account.BaseURL, "/v1/images/generations"), account.APIKey, "Authorization", body)
	}
	if responses {
		body := map[string]any{
			"model":             model,
			"input":             prompt,
			"max_output_tokens": probeMaxTokens,
			"stream":            false,
		}
		path := "/v1/responses"
		if probeProvider(account) == domain.PlatformDeepseek {
			path = "/responses"
		}
		return buildJSONRequest(ctx, http.MethodPost, endpoint(account.BaseURL, path), account.APIKey, "Authorization", body)
	}
	body := map[string]any{
		"model":      model,
		"max_tokens": probeMaxTokens,
		"stream":     false,
		"messages": []map[string]string{
			{"role": "system", "content": "OK"},
			{"role": "user", "content": prompt},
		},
	}
	return buildJSONRequest(ctx, http.MethodPost, endpoint(account.BaseURL, "/v1/chat/completions"), account.APIKey, "Authorization", body)
}

func buildAnthropicRequest(ctx context.Context, account Account, model string) (*http.Request, error) {
	prompt := probePrompt(account, model)
	// Anthropic Messages API 强制要求 max_tokens > 2，这里不能像 OpenAI
	// 路径那样压到 1 —— 详见 probeMaxTokens 的说明。
	body := map[string]any{
		"model":      model,
		"max_tokens": probeMaxTokens,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	}
	req, err := buildJSONRequest(ctx, http.MethodPost, endpoint(account.BaseURL, "/v1/messages"), account.APIKey, "x-api-key", body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("anthropic-version", "2023-06-01")
	return req, nil
}

func probePrompt(account Account, model string) string {
	if prompt := strings.TrimSpace(account.ProbePrompt); prompt != "" {
		return prompt
	}
	if isImageProbeRequest(account.Platform, model) {
		return "Generate a simple solid blue square on a white background."
	}
	return "ping"
}

func isOpenAIImageProbe(platform Platform, model string) bool {
	if platform != PlatformOpenAI {
		return false
	}
	// Only OpenAI's native image models (and Imagen-compatible aliases) use
	// /v1/images/generations. Gemini image-preview models are exposed by some
	// OpenAI-compatible gateways through /v1/chat/completions instead.
	// 判定与调度侧共用 core.IsImageGenerationModel（按词元切分），
	// 避免出现调度按图像口径给预算、探测却按对话口径发请求的错位。
	return core.IsImageGenerationModel(model)
}

func isGeminiImageProbe(platform Platform, model string) bool {
	if platform != PlatformOpenAI {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(model))
	return strings.Contains(lower, "gemini") && core.IsImageGenerationModel(model)
}

func isImageProbeRequest(platform Platform, model string) bool {
	return isOpenAIImageProbe(platform, model) || isGeminiImageProbe(platform, model)
}

func validateOpenAIImageResponse(body []byte) error {
	var envelope struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return fmt.Errorf("image probe response parse failed: %w", err)
	}
	for _, image := range envelope.Data {
		if strings.TrimSpace(image.B64JSON) != "" || strings.TrimSpace(image.URL) != "" {
			return nil
		}
	}
	return fmt.Errorf("image probe returned no image data")
}

func validateGeminiImageResponse(body []byte) error {
	var envelope any
	if err := json.Unmarshal(body, &envelope); err != nil {
		return fmt.Errorf("gemini image probe response parse failed: %w", err)
	}
	if hasGeminiImagePayload(envelope) {
		return nil
	}
	return fmt.Errorf("gemini image probe returned no image data (response shape: %s)", summarizeGeminiResponseShape(envelope))
}

// hasGeminiImagePayload accepts the native Gemini shape and the small set of
// image wrappers emitted by OpenAI-compatible gateways. It deliberately does
// not treat arbitrary text or usage metadata as a successful image response.
func hasGeminiImagePayload(value any) bool {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if hasGeminiImagePayload(item) {
				return true
			}
		}
	case map[string]any:
		imageMime, imageData := false, false
		for key, item := range typed {
			normalized := normalizeGeminiResponseKey(key)
			switch normalized {
			case "mimetype", "mediatype":
				if text, ok := item.(string); ok && strings.HasPrefix(strings.ToLower(strings.TrimSpace(text)), "image/") {
					imageMime = true
				}
			case "data", "base64", "base64data", "b64json", "encodeddata", "imagebytes":
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					imageData = true
				} else if hasGeminiImagePayload(item) {
					return true
				}
			case "text":
				if text, ok := item.(string); ok && isLikelyEncodedImageText(text) {
					return true
				}
			case "imagetokens", "imageoutputtokens":
				if number, ok := item.(float64); ok && number > 0 {
					return true
				}
			case "inlinedata", "filedata", "imagedata", "image", "images", "imageurl", "media":
				if hasGeminiImageContainer(item) {
					return true
				}
			case "candidates", "content", "parts", "choices", "message", "output", "result", "response", "body", "payload", "usagemetadata", "billingusage", "openaiusage", "completiontokensdetails", "outputtokensdetails":
				if hasGeminiImagePayload(item) {
					return true
				}
			}
		}
		if imageMime && imageData {
			return true
		}
	}
	return false
}

func hasGeminiImageContainer(value any) bool {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed) != ""
	case []any:
		for _, item := range typed {
			if hasGeminiImageContainer(item) {
				return true
			}
		}
	case map[string]any:
		for key, item := range typed {
			switch normalizeGeminiResponseKey(key) {
			case "data", "base64", "base64data", "b64json", "encodeddata", "imagebytes", "fileuri", "uri", "url":
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					return true
				}
				if hasGeminiImageContainer(item) {
					return true
				}
			case "inlinedata", "filedata", "imagedata", "image", "images", "imageurl", "media":
				if hasGeminiImageContainer(item) {
					return true
				}
			}
		}
	}
	return false
}

func normalizeGeminiResponseKey(key string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), "_", ""))
}

func isLikelyEncodedImageText(value string) bool {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "data:image/") {
		return true
	}
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, trimmed)
	if len(compact) < 1024 {
		return false
	}
	for _, encoding := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding,
	} {
		if _, err := encoding.DecodeString(compact); err == nil {
			return true
		}
	}
	// Some gateways place a large, non-standard image encoding in the text
	// field. A quarter-megabyte response is far beyond a normal probe reply.
	return len(compact) >= 256*1024
}

func summarizeGeminiResponseShape(value any) string {
	const maxEntries = 24
	entries := make([]string, 0, maxEntries)
	var visit func(any, string, int)
	visit = func(current any, path string, depth int) {
		if len(entries) >= maxEntries || depth > 8 {
			return
		}
		switch typed := current.(type) {
		case map[string]any:
			keys := make([]string, 0, len(typed))
			for key := range typed {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				visit(typed[key], path+"."+key, depth+1)
			}
		case []any:
			if len(typed) == 0 {
				entries = append(entries, path+":array(0)")
				return
			}
			visit(typed[0], path+"[]", depth+1)
		case string:
			entries = append(entries, path+":string("+strconv.Itoa(len(typed))+")")
		case nil:
			entries = append(entries, path+":null")
		default:
			entries = append(entries, path+":"+fmt.Sprintf("%T", current))
		}
	}
	visit(value, "$", 0)
	if len(entries) == 0 {
		return "empty"
	}
	return strings.Join(entries, ", ")
}

func buildJSONRequest(ctx context.Context, method, url, key, authHeader string, body any) (*http.Request, error) {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(body); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, url, &buf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		if authHeader == "Authorization" {
			req.Header.Set(authHeader, "Bearer "+key)
		} else {
			req.Header.Set(authHeader, key)
		}
	}
	return req, nil
}

// endpoint 拼接探测请求的完整 URL。
//
// base_url 的书写习惯不统一：有人写 https://host，有人按 OpenAI SDK 惯例写
// https://host/v1。而本函数的 path 参数硬编码了版本前缀（/v1、/v1beta），
// 裸拼接会把后者拼成 /v1/v1/...，被上游 404（账号 1048 实际踩过：
// base_url=https://us-gm.gavinteam.store/v1 → POST /v1/v1/chat/completions）。
// 因此当 base 的末段与 path 的首段相同（同为 /v1、/v1beta 这类版本段）时，
// 去掉 path 的首段，只追加余下部分；其余情况保持原拼接行为。
func endpoint(baseURL, path string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(base, path) {
		return base
	}
	if len(path) > 1 {
		if i := strings.IndexByte(path[1:], '/'); i >= 0 {
			head := path[:i+1]
			if strings.HasSuffix(base, head) {
				return base + path[len(head):]
			}
		}
	}
	return base + path
}

func extractErrorMessage(body []byte) string {
	var envelope struct {
		Error struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil {
		if envelope.Error.Message != "" {
			return envelope.Error.Message + " " + envelope.Error.Code
		}
		if envelope.Message != "" {
			return envelope.Message
		}
	}
	return string(body)
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// sub2APIProbeResponse 对应 Sub2API /api/v1/internal/subpilot/probe/:id 的响应。
type sub2APIProbeResponse struct {
	Success      bool   `json:"success"`
	AccountID    int64  `json:"account_id"`
	LatencyMS    int64  `json:"latency_ms"`
	ModelID      string `json:"model_id"`
	ErrorMessage string `json:"error_message"`
	ResponseText string `json:"response_text"`
}

// delegateToSub2API 把 OAuth/ChatGPT 账号的探测委托给 Sub2API 内部 probe endpoint。
// 由 Sub2API 用自己的 token 刷新、headers、平台分发逻辑完成真实探测，
// SubPilot 只解析结构化结果，避免硬模拟 ChatGPT token 请求。
func (w *Worker) delegateToSub2API(ctx context.Context, account Account, probedAt time.Time, start time.Time) Result {
	model := NormalizeProbeModel(account.Platform, account.ProbeModelOverride)
	result := Result{
		AccountID: account.ID,
		Platform:  account.Platform,
		ProbedAt:  probedAt,
		Model:     defaultString(model, "sub2api-delegated"),
	}

	timeout := w.cfg.Timeout
	if isImageProbeRequest(account.Platform, model) && w.cfg.ImageTimeout > timeout {
		timeout = w.cfg.ImageTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	base := strings.TrimSpace(w.cfg.Sub2APIBaseURL)
	client := w.cfg.HTTPClient
	if base == "" {
		// Only the injected in-process handler may serve this path. Never
		// resolve an address, follow a redirect, or use the direct API client.
		id, err := strconv.ParseInt(account.ID, 10, 64)
		if w.cfg.LocalProbe == nil || w.cfg.Sub2APIProbeSecret == "" || err != nil || id <= 0 || strconv.FormatInt(id, 10) != account.ID {
			result.ErrorType = core.ErrClientError
			result.ErrorMessage = "invalid local probe configuration"
			result.Cooldown = SuggestCooldown(result.ErrorType)
			return result
		}
		base = "http://probe.invalid"
		client = &http.Client{Transport: w.cfg.LocalProbe, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	url := strings.TrimRight(base, "/") + "/api/v1/internal/subpilot/probe/" + account.ID
	requestBody := map[string]string{
		"model_id": model,
		"prompt":   probePrompt(account, model),
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(requestBody); err != nil {
		result.ErrorMessage = err.Error()
		result.ErrorType = core.ErrUnknown
		result.Cooldown = SuggestCooldown(result.ErrorType)
		return result
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, &buf)
	if err != nil {
		result.ErrorMessage = err.Error()
		result.ErrorType = core.ErrUnknown
		result.Cooldown = SuggestCooldown(result.ErrorType)
		return result
	}
	req.Header.Set("Content-Type", "application/json")
	// 问题6：内部 probe endpoint 共享密钥鉴权。Sub2API 端校验 X-SubPilot-Secret；
	// 未配置 secret 时 Sub2API 会返回 401 拒绝委托探测（默认拒绝）。
	if w.cfg.Sub2APIProbeSecret != "" {
		req.Header.Set("X-SubPilot-Secret", w.cfg.Sub2APIProbeSecret)
	}

	resp, err := client.Do(req)
	result.Latency = time.Since(start)
	if err != nil {
		result.ErrorMessage = err.Error()
		result.ErrorType = core.ClassifyError(core.ErrorInput{Message: err.Error(), Cause: err})
		result.Cooldown = SuggestCooldown(result.ErrorType)
		return result
	}
	defer func() { _ = resp.Body.Close() }()

	limit := int64(4096)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		limit = 256 << 10
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, limit))
	if readErr != nil {
		result.ErrorMessage = "sub2api probe response read failed"
		result.ErrorType = core.ErrNetworkError
		result.Cooldown = SuggestCooldown(result.ErrorType)
		return result
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		result.StatusCode = resp.StatusCode
		result.ErrorMessage = extractErrorMessage(body)
		result.ErrorType = core.ClassifyError(core.ErrorInput{StatusCode: resp.StatusCode, Message: result.ErrorMessage})
		result.Cooldown = SuggestCooldown(result.ErrorType)
		return result
	}

	// 解析 Sub2API 返回的结构化探测结果。
	var probeResult sub2APIProbeResponse
	if err := json.Unmarshal(body, &probeResult); err != nil {
		result.ErrorMessage = "sub2api probe response parse failed: " + err.Error()
		result.ErrorType = core.ErrUnknown
		result.Cooldown = SuggestCooldown(result.ErrorType)
		return result
	}
	// A generic {"success":true} from a proxy is not an account test.
	if probeResult.Success && (probeResult.AccountID <= 0 || strconv.FormatInt(probeResult.AccountID, 10) != account.ID) {
		result.ErrorMessage = "sub2api probe response account mismatch"
		result.ErrorType = core.ErrUnknown
		result.Cooldown = SuggestCooldown(result.ErrorType)
		return result
	}

	if probeResult.Success && strings.TrimSpace(probeResult.ErrorMessage) == "" && !probeErrorEnvelope(body) {
		if probeResult.ModelID != "" {
			result.Model = probeResult.ModelID
		}
		result.Success = true
		return result
	}

	if probeResult.ModelID != "" {
		result.Model = probeResult.ModelID
	}
	result.ErrorMessage = defaultString(probeResult.ErrorMessage, "sub2api probe failed")
	result.ErrorType = core.ClassifyError(core.ErrorInput{Message: probeResult.ErrorMessage})
	result.Cooldown = SuggestCooldown(result.ErrorType)
	return result
}
