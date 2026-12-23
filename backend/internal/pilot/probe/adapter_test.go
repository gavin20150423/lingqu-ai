package probe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

func TestOpenAIProbeUsesChatCompletionsWithProbeMaxTokens(t *testing.T) {
	var gotPath string
	var gotAuth string
	var body struct {
		Model    string `json:"model"`
		MaxToken int    `json:"max_tokens"`
		Messages []any  `json:"messages"`
		Stream   bool   `json:"stream"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	worker := NewWorker(Config{Timeout: time.Second})
	result := worker.RunAccount(context.Background(), Account{
		ID:              "acct-openai",
		Platform:        PlatformOpenAI,
		BaseURL:         server.URL,
		APIKey:          "sk-test",
		AvailableModels: []string{"gpt-4.1-nano"},
	})

	if !result.Success {
		t.Fatalf("success = false, error = %q", result.ErrorMessage)
	}
	if gotPath != "/v1/chat/completions" {
		t.Fatalf("path = %q, want /v1/chat/completions", gotPath)
	}
	if gotAuth != "Bearer sk-test" {
		t.Fatalf("authorization = %q, want bearer key", gotAuth)
	}
	if body.Model != "gpt-4.1-nano" {
		t.Fatalf("model = %q, want gpt-4.1-nano", body.Model)
	}
	if body.MaxToken != probeMaxTokens {
		t.Fatalf("max_tokens = %d, want %d", body.MaxToken, probeMaxTokens)
	}
	if len(body.Messages) != 2 {
		t.Fatalf("messages length = %d, want 2", len(body.Messages))
	}
	if body.Stream {
		t.Fatal("stream = true, want false")
	}
}

func TestOpenAIProbeFallsBackToResponsesWhenChatModelIsUnsupported(t *testing.T) {
	var paths []string
	var responsesBody struct {
		Model           string `json:"model"`
		Input           string `json:"input"`
		MaxOutputTokens int    `json:"max_output_tokens"`
		Stream          bool   `json:"stream"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/chat/completions" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"unknown provider for model gpt-5.5"}}`))
			return
		}
		if r.URL.Path != "/v1/responses" {
			t.Fatalf("unexpected probe path %q", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&responsesBody); err != nil {
			t.Fatalf("decode responses body: %v", err)
		}
		_, _ = w.Write([]byte(`{"id":"resp_probe","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}`))
	}))
	defer server.Close()

	result := NewWorker(Config{Timeout: time.Second, HTTPClient: server.Client()}).RunAccount(context.Background(), Account{
		ID:                 "acct-responses",
		Platform:           PlatformOpenAI,
		BaseURL:            server.URL,
		APIKey:             "sk-test",
		ProbeModelOverride: "gpt-5.5",
	})

	if !result.Success {
		t.Fatalf("success = false, result = %+v", result)
	}
	if got, want := strings.Join(paths, ","), "/v1/chat/completions,/v1/responses"; got != want {
		t.Fatalf("probe paths = %q, want %q", got, want)
	}
	if responsesBody.Model != "gpt-5.5" || responsesBody.Input != "ping" || responsesBody.MaxOutputTokens != probeMaxTokens || responsesBody.Stream {
		t.Fatalf("responses body = %+v", responsesBody)
	}
}

func TestOpenAIProbeDoesNotFallbackOnRateLimit(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected fallback path %q", r.URL.Path)
		}
		http.Error(w, `{"error":{"message":"rate limited"}}`, http.StatusTooManyRequests)
	}))
	defer server.Close()

	result := NewWorker(Config{Timeout: time.Second, HTTPClient: server.Client()}).RunAccount(context.Background(), Account{
		ID:                 "acct-rate-limit",
		Platform:           PlatformOpenAI,
		BaseURL:            server.URL,
		APIKey:             "sk-test",
		ProbeModelOverride: "gpt-5.5",
	})

	if result.Success || result.ErrorType != core.ErrRateLimited {
		t.Fatalf("result = %+v, want rate-limited failure", result)
	}
	if requests != 1 {
		t.Fatalf("requests = %d, want one chat request without protocol fallback", requests)
	}
}

func TestOpenAIProbeDefaultsToGPT54MiniWhenNoModelList(t *testing.T) {
	var body struct {
		Model string `json:"model"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	worker := NewWorker(Config{Timeout: time.Second})
	result := worker.RunAccount(context.Background(), Account{
		ID:       "acct-openai",
		Platform: PlatformOpenAI,
		BaseURL:  server.URL,
		APIKey:   "sk-test",
	})

	if !result.Success {
		t.Fatalf("success = false, error = %q", result.ErrorMessage)
	}
	if body.Model != "gpt-5.4-mini" {
		t.Fatalf("model = %q, want gpt-5.4-mini", body.Model)
	}
	if result.Model != "gpt-5.4-mini" {
		t.Fatalf("result model = %q, want gpt-5.4-mini", result.Model)
	}
}

func TestAnthropicProbeUsesMessagesWithinProtocolTokenFloor(t *testing.T) {
	var gotPath string
	var gotKey string
	var body struct {
		Model    string `json:"model"`
		MaxToken int    `json:"max_tokens"`
		Messages []any  `json:"messages"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-api-key")
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}]}`))
	}))
	defer server.Close()

	worker := NewWorker(Config{Timeout: time.Second})
	result := worker.RunAccount(context.Background(), Account{
		ID:              "acct-claude",
		Platform:        PlatformAnthropic,
		BaseURL:         server.URL,
		APIKey:          "claude-key",
		AvailableModels: []string{"claude-3-haiku-20240307"},
	})

	if !result.Success {
		t.Fatalf("success = false, error = %q", result.ErrorMessage)
	}
	if gotPath != "/v1/messages" {
		t.Fatalf("path = %q, want /v1/messages", gotPath)
	}
	if gotKey != "claude-key" {
		t.Fatalf("x-api-key = %q, want claude-key", gotKey)
	}
	if body.Model != "claude-3-haiku-20240307" {
		t.Fatalf("model = %q, want claude-3-haiku-20240307", body.Model)
	}
	if body.MaxToken != probeMaxTokens {
		t.Fatalf("max_tokens = %d, want %d", body.MaxToken, probeMaxTokens)
	}
	// 回归护栏：Anthropic Messages API 明确要求 max_tokens > 2。历史上一度
	// 硬编码为 1，导致所有 anthropic 平台账号的探测被上游 400 拒绝
	// （"max_tokens must be greater than 2"），健康账号被误判为故障。
	if body.MaxToken <= 2 {
		t.Fatalf("max_tokens = %d violates Anthropic floor (must be > 2)", body.MaxToken)
	}
	if len(body.Messages) != 1 {
		t.Fatalf("messages length = %d, want 1", len(body.Messages))
	}
}

func TestAnthropicDirectProbeUsesConfiguredPrompt(t *testing.T) {
	var body struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"READY"}]}`))
	}))
	defer server.Close()

	result := NewWorker(Config{Timeout: time.Second}).RunAccount(context.Background(), Account{
		ID:                 "acct-claude",
		Platform:           PlatformAnthropic,
		BaseURL:            server.URL,
		APIKey:             "claude-key",
		ProbeModelOverride: "claude-haiku-4-5-20251001",
		ProbePrompt:        "reply only READY",
	})

	if !result.Success {
		t.Fatalf("success = false, error = %q", result.ErrorMessage)
	}
	if len(body.Messages) != 1 || body.Messages[0].Content != "reply only READY" {
		t.Fatalf("messages = %+v, want configured prompt", body.Messages)
	}
}

func TestProbeFailureIsClassifiedAndSuggestsCooldown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"rate limit exceeded"}}`, http.StatusTooManyRequests)
	}))
	defer server.Close()

	worker := NewWorker(Config{Timeout: time.Second})
	result := worker.RunAccount(context.Background(), Account{
		ID:              "acct-rate",
		Platform:        PlatformOpenAI,
		BaseURL:         server.URL,
		APIKey:          "sk-test",
		AvailableModels: []string{"gpt-4.1-nano"},
	})

	if result.Success {
		t.Fatal("success = true, want false")
	}
	if result.ErrorType != core.ErrRateLimited {
		t.Fatalf("error type = %q, want %q", result.ErrorType, core.ErrRateLimited)
	}
	if result.Cooldown.Kind != CooldownShort {
		t.Fatalf("cooldown = %q, want %q", result.Cooldown.Kind, CooldownShort)
	}
	if result.Cooldown.HardDisable {
		t.Fatal("hard disable = true, want false")
	}
}

func TestConcurrencyCooldownDoesNotHardDisable(t *testing.T) {
	got := SuggestCooldown(core.ErrConcurrencyLimited)

	if got.Kind != CooldownNone {
		t.Fatalf("cooldown = %q, want %q", got.Kind, CooldownNone)
	}
	if got.HardDisable {
		t.Fatal("hard disable = true, want false")
	}
}
