package probe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

func newDelegationWorker(t *testing.T, sub2apiURL string) *Worker {
	t.Helper()
	return &Worker{
		cfg: Config{
			Timeout:              2 * time.Second,
			HTTPClient:           &http.Client{Timeout: 2 * time.Second},
			Sub2APIBaseURL:       sub2apiURL,
			DefaultProbeInterval: 15 * time.Minute,
		},
		now: func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) },
	}
}

func oauthAccount() Account {
	return Account{
		ID:       "42",
		Platform: PlatformOpenAI,
		// APIKey 为空 → OAuth 类型，应委托给 Sub2API
	}
}

func apiKeyAccount(t *testing.T) Account {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Error("missing direct account request")
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	t.Cleanup(server.Close)
	return Account{
		ID:       "43",
		Platform: PlatformOpenAI,
		APIKey:   "sk-test",
		BaseURL:  server.URL,
	}
}

// sub2apiProbeServer 模拟 Sub2API 内部 probe endpoint。
func sub2apiProbeServer(t *testing.T, mode string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "success":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success":       true,
				"account_id":    42,
				"latency_ms":    120,
				"error_message": "",
			})
		case "failure":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success":       false,
				"account_id":    42,
				"latency_ms":    200,
				"error_message": "invalid api key: authentication failed",
			})
		case "500":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

// TestDelegationForOAuthAccount 证明无 APIKey 的 OAuth 账号会委托给 Sub2API 探测，成功时返回 Success。
func TestDelegationForOAuthAccount(t *testing.T) {
	srv := sub2apiProbeServer(t, "success")
	defer srv.Close()
	worker := newDelegationWorker(t, srv.URL)

	result := worker.RunAccount(context.Background(), oauthAccount())

	if !result.Success {
		t.Fatalf("OAuth account via Sub2API delegation should succeed: %+v", result)
	}
	if result.AccountID != "42" {
		t.Fatalf("AccountID = %q, want 42", result.AccountID)
	}
}

// TestDelegationFailureReportsError 证明委托探测失败时正确分类错误。
func TestDelegationFailureReportsError(t *testing.T) {
	srv := sub2apiProbeServer(t, "failure")
	defer srv.Close()
	worker := newDelegationWorker(t, srv.URL)

	result := worker.RunAccount(context.Background(), oauthAccount())

	if result.Success {
		t.Fatalf("should not succeed: %+v", result)
	}
	// "401 Unauthorized" 应被分类为 auth_error。
	if result.ErrorType != core.ErrAuthError {
		t.Fatalf("ErrorType = %q, want auth_error", result.ErrorType)
	}
	if result.Cooldown.HardDisable != true {
		t.Fatalf("auth error should hard disable: %+v", result.Cooldown)
	}
}

// TestDelegationServerError 证明 Sub2API 返回 500 时正确分类。
func TestDelegationServerError(t *testing.T) {
	srv := sub2apiProbeServer(t, "500")
	defer srv.Close()
	worker := newDelegationWorker(t, srv.URL)

	result := worker.RunAccount(context.Background(), oauthAccount())

	if result.Success {
		t.Fatalf("should not succeed on 500: %+v", result)
	}
	if result.ErrorType != core.ErrServerError {
		t.Fatalf("ErrorType = %q, want server_error", result.ErrorType)
	}
}

// TestDelegationSub2APIUnreachable 证明 Sub2API 不可达时不 panic，返回网络错误。
func TestDelegationSub2APIUnreachable(t *testing.T) {
	worker := newDelegationWorker(t, "http://127.0.0.1:1")

	result := worker.RunAccount(context.Background(), oauthAccount())

	if result.Success {
		t.Fatalf("should not succeed when Sub2API unreachable: %+v", result)
	}
}

// TestAPIKeyAccountNotDelegated 证明有 APIKey 的 OpenAI 账号直接探测。
func TestAPIKeyAccountNotDelegated(t *testing.T) {
	// 配一个会拒绝所有请求的 Sub2API mock，证明 APIKey 账号根本不调它。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("APIKey account should NOT call Sub2API probe endpoint, but got request to %s", r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	worker := newDelegationWorker(t, srv.URL)

	if result := worker.RunAccount(context.Background(), apiKeyAccount(t)); !result.Success {
		t.Fatalf("direct OpenAI probe failed: %+v", result)
	}
}

// TestDelegationDisabledWhenNoSub2APIURL 证明未配 Sub2APIBaseURL 时，OAuth 账号探测不委托。
func TestDelegationDisabledWhenNoSub2APIURL(t *testing.T) {
	worker := &Worker{
		cfg: Config{Timeout: 2 * time.Second, HTTPClient: &http.Client{Timeout: 2 * time.Second}},
		now: func() time.Time { return time.Now() },
	}

	result := worker.RunAccount(context.Background(), oauthAccount())

	// 无委托地址时在本地拒绝请求。
	if result.Success {
		t.Fatalf("OAuth account with empty key should fail without delegation, got success")
	}
}

// TestOAuthAccountWithAccessTokenIsDelegated 证明 IsOAuth=true 的账号（有 access_token 无 api_key）
// 会委托给 Sub2API，而不是用 access_token 直接打上游。问题4 核心修复。
func TestOAuthAccountWithAccessTokenIsDelegated(t *testing.T) {
	srv := sub2apiProbeServer(t, "success")
	defer srv.Close()
	worker := newDelegationWorker(t, srv.URL)

	// 模拟 OAuth 账号：IsOAuth=true（由 parseProbeCredentials 从 access_token 判定）
	oauthAcct := oauthAccount()
	oauthAcct.IsOAuth = true

	result := worker.RunAccount(context.Background(), oauthAcct)

	if !result.Success {
		t.Fatalf("OAuth account with IsOAuth=true should delegate to Sub2API and succeed: %+v", result)
	}
}

// TestAPIKeyAccountWithExplicitIsOAuthFalseNotDelegated 证明有 APIKey 且 IsOAuth=false
// 的标准账号不被委托。
func TestAPIKeyAccountWithExplicitIsOAuthFalseNotDelegated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("standard API key account should NOT call Sub2API probe, got %s", r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	worker := newDelegationWorker(t, srv.URL)

	acct := apiKeyAccount(t)
	acct.IsOAuth = false

	if result := worker.RunAccount(context.Background(), acct); !result.Success {
		t.Fatalf("direct OpenAI probe failed: %+v", result)
	}
	// 如果 Sub2API mock 被调用，上面 t.Errorf 会触发失败。
}

func TestAnthropicAPIKeyAccountDelegatesToSub2APIWhenClaudeCodeCompatibilityEnabled(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success":    true,
			"account_id": 44,
			"latency_ms": 120,
			"model_id":   "claude-haiku-4-5-20251001",
		})
	}))
	defer srv.Close()

	worker := newDelegationWorker(t, srv.URL)
	result := worker.RunAccount(context.Background(), Account{
		ID:                 "44",
		Platform:           PlatformAnthropic,
		APIKey:             "sk-ant-test",
		BaseURL:            "https://restricted.example",
		ProbeModelOverride: "claude-haiku-4-5-20251001",
		ProbeAsClaudeCode:  true,
	})

	if !result.Success {
		t.Fatalf("Anthropic API-key delegation should succeed: %+v", result)
	}
	if gotPath != "/api/v1/internal/subpilot/probe/44" {
		t.Fatalf("delegation path = %q, want account-specific internal probe", gotPath)
	}
}

// TestDelegationSendsProbeSecretHeader 证明委托探测时携带 X-SubPilot-Secret header。
// 问题6 安全要求：SubPilot 调用 Sub2API 内部 probe endpoint 必须带共享密钥。
func TestDelegationSendsProbeSecretHeader(t *testing.T) {
	const secret = "shared-secret-xyz"
	var gotSecret string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSecret = r.Header.Get("X-SubPilot-Secret")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success":       true,
			"account_id":    42,
			"latency_ms":    100,
			"error_message": "",
		})
	}))
	defer srv.Close()

	worker := &Worker{
		cfg: Config{
			Timeout:              2 * time.Second,
			HTTPClient:           &http.Client{Timeout: 2 * time.Second},
			Sub2APIBaseURL:       srv.URL,
			Sub2APIProbeSecret:   secret,
			DefaultProbeInterval: 15 * time.Minute,
		},
		now: func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) },
	}

	result := worker.RunAccount(context.Background(), oauthAccount())
	if !result.Success {
		t.Fatalf("delegation should succeed: %+v", result)
	}
	if gotSecret != secret {
		t.Fatalf("X-SubPilot-Secret header = %q, want %q", gotSecret, secret)
	}
}

func TestDelegationSendsProbeModelOverride(t *testing.T) {
	var gotBody struct {
		ModelID string `json:"model_id"`
		Prompt  string `json:"prompt"`
		Mode    string `json:"mode"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success":    true,
			"account_id": 42,
			"latency_ms": 100,
			"model_id":   gotBody.ModelID,
		})
	}))
	defer srv.Close()

	worker := newDelegationWorker(t, srv.URL)
	account := oauthAccount()
	account.ProbeModelOverride = "gpt-5.5-mini"
	account.ProbePrompt = "reply only READY"

	result := worker.RunAccount(context.Background(), account)
	if !result.Success {
		t.Fatalf("delegation should succeed: %+v", result)
	}
	if gotBody.ModelID != "gpt-5.5-mini" {
		t.Fatalf("model_id = %q, want gpt-5.5-mini", gotBody.ModelID)
	}
	if gotBody.Prompt != "reply only READY" {
		t.Fatalf("prompt = %q, want custom probe prompt", gotBody.Prompt)
	}
	if result.Model != "gpt-5.5-mini" {
		t.Fatalf("result model = %q, want gpt-5.5-mini", result.Model)
	}
}

func TestDelegationNormalizesClaudeDisplayModelOverride(t *testing.T) {
	var gotBody struct {
		ModelID string `json:"model_id"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success":    true,
			"account_id": 42,
			"latency_ms": 100,
			"model_id":   gotBody.ModelID,
		})
	}))
	defer srv.Close()

	worker := newDelegationWorker(t, srv.URL)
	account := oauthAccount()
	account.Platform = PlatformAnthropic
	account.ProbeModelOverride = "Claude Sonnet 4.6"
	account.ProbeAsClaudeCode = true

	result := worker.RunAccount(context.Background(), account)
	if !result.Success {
		t.Fatalf("delegation should succeed: %+v", result)
	}
	if gotBody.ModelID != "claude-sonnet-4-6" {
		t.Fatalf("model_id = %q, want claude-sonnet-4-6", gotBody.ModelID)
	}
	if result.Model != "claude-sonnet-4-6" {
		t.Fatalf("result model = %q, want claude-sonnet-4-6", result.Model)
	}
}

// TestDelegationWithoutSecretOmitsHeader 证明未配置 secret 时不发 header
// （Sub2API 端会因此拒绝，符合默认拒绝策略）。
func TestDelegationWithoutSecretOmitsHeader(t *testing.T) {
	var gotSecret string
	var headerSet bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSecret = r.Header.Get("X-SubPilot-Secret")
		headerSet = gotSecret != ""
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true, "account_id": 42, "latency_ms": 100,
		})
	}))
	defer srv.Close()

	worker := newDelegationWorker(t, srv.URL) // 未配 Sub2APIProbeSecret
	_ = worker.RunAccount(context.Background(), oauthAccount())

	if headerSet {
		t.Fatalf("X-SubPilot-Secret should be absent when secret unconfigured, got %q", gotSecret)
	}
}
