package probe

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

type probeTransportFunc func(*http.Request) (*http.Response, error)

func (f probeTransportFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestProviderDelegationDoesNotExposeAccountKey(t *testing.T) {
	for _, provider := range []string{"gemini", "grok", "deepseek", "kimi", "minimax", "antigravity", "typesafe", "xiaoapi"} {
		t.Run(provider, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: probeTransportFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				b, _ := io.ReadAll(r.Body)
				if r.URL.String() != "https://host.invalid/api/v1/internal/subpilot/probe/11" ||
					r.Header.Get("X-SubPilot-Secret") != "internal-secret" ||
					r.Header.Get("Authorization")+r.Header.Get("x-api-key")+r.Header.Get("x-goog-api-key") != "" ||
					strings.Contains(string(b), "provider-key") || strings.Contains(string(b), "gpt-") {
					t.Fatal("delegation sent a provider credential, wrong route or incorrect default model")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"account_id":11}`))}, nil
			})}
			w := NewWorker(Config{Sub2APIBaseURL: "https://host.invalid", Sub2APIProbeSecret: "internal-secret", HTTPClient: client})
			for _, base := range []string{"", "https://api.openai.com", "https://relay.invalid"} {
				a := Account{ID: "11", Platform: PlatformOpenAI, RawPlatform: provider, APIKey: "provider-key", BaseURL: base}
				if result := w.RunAccount(context.Background(), a); !result.Success {
					t.Fatalf("delegated result: %+v", result)
				}
			}
			if calls != 3 {
				t.Fatalf("host received %d calls, want 3", calls)
			}
		})
	}
}

func TestProbeRejectsUnsafeProviderBeforeTransport(t *testing.T) {
	client := &http.Client{Transport: probeTransportFunc(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("unexpected network request to %s", r.URL.Hostname())
		return nil, nil
	})}
	for _, tc := range []struct {
		raw, base, host string
		oauth           bool
	}{
		{"gemini", "", "", false},
		{"grok", "https://API.OpenAI.com.:443/v1", "", false},
		{"deepseek", "https://api.anthropic.com", "", false},
		{"unknown", "", "https://host.invalid", false},
		{"unknown", "https://relay.invalid", "https://host.invalid", false},
		{"openai", "https://relay.invalid", "", true},
	} {
		w := NewWorker(Config{HTTPClient: client, Sub2APIBaseURL: tc.host})
		a := Account{ID: "11", Platform: PlatformOpenAI, RawPlatform: tc.raw, APIKey: "provider-key", BaseURL: tc.base, IsOAuth: tc.oauth}
		if result := w.RunAccount(context.Background(), a); result.Success || result.ErrorType != core.ErrClientError {
			t.Fatalf("%s expected a local configuration error, got %+v", tc.raw, result)
		}
	}
}

func TestDirectGeminiUsesConfiguredEndpointAndNativeProtocol(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/custom/v1beta/models/gemini-test:generateContent" || r.Header.Get("x-goog-api-key") != "provider-key" || r.Header.Get("Authorization") != "" {
			t.Errorf("wrong Gemini path or credentials: %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`)
	}))
	defer server.Close()
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("must not delegate an unrecognized legacy address to the host")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer host.Close()
	result := NewWorker(Config{Sub2APIBaseURL: host.URL}).RunAccount(context.Background(), Account{
		ID: "11", Platform: PlatformOpenAI, RawPlatform: "gemini", APIKey: "provider-key",
		LegacyEndpoint:     true,
		ProbeModelOverride: "gemini-test", BaseURL: server.URL + "/custom/v1beta",
	})
	if !result.Success {
		t.Fatalf("native Gemini result: %+v", result)
	}
}

func TestProbeHostCredentialsAndResponseIdentity(t *testing.T) {
	legacy := Account{Platform: PlatformOpenAI, RawPlatform: "gemini", BaseURL: "https://relay.invalid", IsOAuth: true, LegacyEndpoint: true}
	if shouldDelegateProbe(legacy, Config{Sub2APIBaseURL: "https://host.invalid"}) || validateDirectProbe(legacy) == nil {
		t.Fatal("legacy OAuth endpoint must not be replaced or receive a direct request")
	}
	for _, kind := range []string{domain.AccountTypeBedrock, domain.AccountTypeServiceAccount, domain.AccountTypeSetupToken, domain.AccountTypeOAuth} {
		account := Account{ID: "42", Platform: PlatformAnthropic, AccountType: kind, APIKey: "test", BaseURL: "https://api.anthropic.com"}
		if !shouldDelegateProbe(account, Config{Sub2APIBaseURL: "https://host.invalid"}) || validateDirectProbe(account) == nil {
			t.Fatalf("account type %s must use host authentication", kind)
		}
	}
	for _, body := range []string{
		"<html>maintenance</html>",
		`{"success":true}`,
		`{"success":true,"account_id":43}`,
		`{"success":true,"account_id":42,"error":{"message":"maintenance"}}`,
		`{"success":true,"account_id":42,"error_message":"denied"}`,
	} {
		client := &http.Client{Transport: probeTransportFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		w := NewWorker(Config{Sub2APIBaseURL: "https://host.invalid", HTTPClient: client})
		if result := w.RunAccount(context.Background(), oauthAccount()); result.Success || result.ErrorMessage == "" {
			t.Fatalf("invalid delegated success: %+v", result)
		}
	}
}

func TestSweepCadenceUsesSelectedImageModel(t *testing.T) {
	worker := NewWorker(Config{})
	a := Account{Platform: PlatformOpenAI, AvailableModels: []string{"dall-e-3"}}
	if got := worker.probeSweepInterval(a, time.Minute, time.Hour); got != time.Hour {
		t.Fatalf("image without override got %v", got)
	}
	a.ProbeInterval = 20 * time.Minute
	if got := worker.probeSweepInterval(a, time.Minute, time.Hour); got != a.ProbeInterval {
		t.Fatalf("image account override got %v", got)
	}
}

func TestProbeRequiresProtocolOutputForHTTP200(t *testing.T) {
	for _, tc := range []struct {
		name, provider, protocol, model, body string
		success                               bool
	}{
		{"html", "openai", "", "", "<html>maintenance</html>", false},
		{"empty", "openai", "", "", "", false},
		{"ok-only", "openai", "", "", `{"ok":true}`, false},
		{"error", "openai", "", "", `{"error":{"message":"invalid api key"},"choices":[{"message":{"content":"ok"}}]}`, false},
		{"empty choices", "openai", "", "", `{"choices":[{}]}`, false},
		{"unsupported shape", "anthropic", "", "", `{"choices":[{"message":{"content":"ok"}}]}`, false},
		{"anthropic error", "anthropic", "", "", `{"type":"error","content":[{"text":"error"}]}`, false},
		{"image error", "openai", "", "gpt-image-2", `{"error":"failed","data":[{"url":"https://example.invalid"}]}`, false},
		{"responses failed", "deepseek", domain.APIProtocolResponses, "", `{"status":"failed","output_text":"something"}`, false},
		{"responses incomplete", "deepseek", domain.APIProtocolResponses, "", `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"output_tokens":8}}`, true},
		{"chat length", "openai", "", "", `{"choices":[{"message":{"content":""},"finish_reason":"length"}],"usage":{"completion_tokens":8}}`, true},
		{"chat reasoning", "openai", "", "", `{"choices":[{"message":{"reasoning_content":"thinking"}}]}`, true},
		{"large", "openai", "", "", `{"padding":"` + strings.Repeat("x", 5000) + `","choices":[{"message":{"content":"ok"}}]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := Account{ID: "11", Platform: PlatformOpenAI, RawPlatform: tc.provider, BaseURL: "https://provider.invalid", APIKey: "test", ProbeModelOverride: tc.model, APIProtocol: tc.protocol}
			if tc.provider == "anthropic" {
				account.Platform = PlatformAnthropic
			}
			client := &http.Client{Transport: probeTransportFunc(func(r *http.Request) (*http.Response, error) {
				if tc.protocol == domain.APIProtocolResponses && r.URL.Path != "/responses" {
					t.Errorf("unexpected Responses request path %q", r.URL.Path)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			result := NewWorker(Config{HTTPClient: client}).RunAccount(context.Background(), account)
			if result.Success != tc.success || result.StatusCode != 200 || (!tc.success && result.ErrorMessage == "") {
				t.Fatalf("result = %+v", result)
			}
		})
	}
}

func TestSharedFailureWritesSameStartToEachGroupAndRetriesAfterOneMinute(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: probeTransportFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("<html>maintenance</html>"))}, nil
	})}
	w := NewWorker(Config{HTTPClient: client})
	now := time.Now()
	w.now = func() time.Time { return now }
	a := Account{ID: "11", GroupIDs: []string{"1", "2", "3", "4"}, Platform: PlatformOpenAI, APIKey: "test", BaseURL: "https://provider.invalid"}
	recorder := &memoryRecorder{}
	run := func() {
		t.Helper()
		if _, err := w.RunAccounts(context.Background(), staticAccountListProvider{accounts: []Account{a}}, recorder, time.Hour, false); err != nil {
			t.Fatal(err)
		}
	}
	run()
	starts := map[time.Time]bool{}
	for _, r := range recorder.results {
		if r.Success {
			t.Fatal("maintenance response marked healthy")
		}
		starts[r.ProbedAt] = true
	}
	if len(starts) != 1 || calls != 1 || len(recorder.results) != 4 {
		t.Fatalf("calls=%d, results=%+v", calls, recorder.results)
	}
	a.RecoveryNeeded, a.LastProbedAt, a.ProbeFailureStreak = true, now, len(starts)
	now = now.Add(65 * time.Second)
	run()
	if calls != 2 {
		t.Fatalf("first shared failure should be retried after one minute, got %d calls", calls)
	}
}
