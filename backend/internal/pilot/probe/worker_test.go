package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

// TestWorkerRetriesProbeAfterTransportLevelEOF 复现"账号其实是通的、但探测失败"
// 的最常见形态：上游（或中间代理）把连接直接关掉，客户端只能读到 EOF。
// EOF 以前不匹配任何分类规则、落到 ErrUnknown，而探测的重试判定只重试
// timeout/network/overloaded/server，于是一次死连接就把健康账号记成探测失败。
func TestWorkerRetriesProbeAfterTransportLevelEOF(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = listener.Close() }()

	const body = `{"choices":[{"message":{"content":"ok"}}]}`
	go func() {
		for attempt := 0; ; attempt++ {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			buf := make([]byte, 4096)
			_, _ = conn.Read(buf)
			if attempt == 0 {
				// 读走请求后直接断开，不写任何响应：客户端侧表现为 EOF。
				_ = conn.Close()
				continue
			}
			_, _ = fmt.Fprintf(conn, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
			_ = conn.Close()
		}
	}()

	worker := NewWorker(Config{
		Timeout:    time.Second,
		RetryCount: 1,
		HTTPClient: &http.Client{Timeout: time.Second},
	})
	result := worker.RunAccount(context.Background(), Account{
		ID: "acct-eof", Platform: PlatformOpenAI, BaseURL: "http://" + listener.Addr().String(), APIKey: "key",
		AvailableModels: []string{"gpt-5-mini"},
	})
	if !result.Success {
		t.Fatalf("result = %+v, want success after retrying a transport-level EOF", result)
	}
	if result.ErrorType != "" {
		t.Fatalf("ErrorType = %q, want empty on success", result.ErrorType)
	}
}

// silentEOFCause 故意把 Error() 写成看不出是断连的文案，只通过 Unwrap 暴露
// io.EOF。这样字符串分类一定失败，只有结构化判定（errors.Is）能救它——
// 用它来证明探测确实把原始 error 传给了 ClassifyError，而不是只传了文案。
type silentEOFCause struct{}

func (silentEOFCause) Error() string { return "upstream returned no data" }
func (silentEOFCause) Unwrap() error { return io.EOF }

// opaqueEOFTransport 第一次请求返回一个措辞含糊的断连错误，第二次返回正常响应。
type opaqueEOFTransport struct {
	calls int32
}

func (t *opaqueEOFTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if atomic.AddInt32(&t.calls, 1) == 1 {
		return nil, silentEOFCause{}
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"ok"}}]}`)),
		Request:    req,
	}, nil
}

// TestWorkerRetriesOpaqueTransportFailure 覆盖"文案看不出来、但确实是死连接"的场景：
// 探测必须把 err 作为 Cause 交给 ClassifyError，并按网络类重试，
// 否则一个措辞变化就会让健康账号被记成探测失败。
func TestWorkerRetriesOpaqueTransportFailure(t *testing.T) {
	worker := NewWorker(Config{
		Timeout:    time.Second,
		RetryCount: 1,
		HTTPClient: &http.Client{Timeout: time.Second, Transport: &opaqueEOFTransport{}},
	})
	result := worker.RunAccount(context.Background(), Account{
		ID: "acct-opaque-eof", Platform: PlatformOpenAI, BaseURL: "https://api.example.com", APIKey: "key",
		AvailableModels: []string{"gpt-5-mini"},
	})
	if !result.Success {
		t.Fatalf("result = %+v, want success after retrying an opaque transport-level failure", result)
	}
	if result.ErrorType != "" {
		t.Fatalf("ErrorType = %q, want empty on success", result.ErrorType)
	}
}

// TestWorkerClassifiesOpaqueTransportFailureAsNetworkError 证明即使重试次数为 0，
// 这种失败也会被记成网络类（可重试、且不是账号问题），而不是 ErrUnknown。
func TestWorkerClassifiesOpaqueTransportFailureAsNetworkError(t *testing.T) {
	worker := NewWorker(Config{
		Timeout:    time.Second,
		RetryCount: 0,
		HTTPClient: &http.Client{Timeout: time.Second, Transport: &opaqueEOFTransport{}},
	})
	result := worker.RunAccount(context.Background(), Account{
		ID: "acct-opaque-eof-no-retry", Platform: PlatformOpenAI, BaseURL: "https://api.example.com", APIKey: "key",
		AvailableModels: []string{"gpt-5-mini"},
	})
	if result.Success {
		t.Fatal("probe must fail when the transport never returns a response")
	}
	if result.ErrorType != core.ErrNetworkError {
		t.Fatalf("ErrorType = %q, want %q", result.ErrorType, core.ErrNetworkError)
	}
	// 自证这条用例有意义：同一段文案单独拿去分类是认不出来的，
	// 只有把原始 error 作为 Cause 一起传下去才可能得到 ErrNetworkError。
	// 如果哪天有人把 Cause 去掉，上面的断言会失败，这里也会提醒原因。
	messageOnly := core.ClassifyError(core.ErrorInput{Message: "Post \"https://api.example.com/v1/chat/completions\": upstream returned no data"})
	if messageOnly == core.ErrNetworkError {
		t.Fatal("opaque message must not classify as a network error on its own: this test would no longer prove the structured path")
	}
}

func TestNewWorkerUsesDedicatedProbeTransport(t *testing.T) {
	worker := NewWorker(Config{})
	if worker.cfg.HTTPClient == nil || worker.cfg.HTTPClient == http.DefaultClient {
		t.Fatal("probe must not share http.DefaultClient with the rest of the process")
	}
	transport, ok := worker.cfg.HTTPClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport = %T, want *http.Transport", worker.cfg.HTTPClient.Transport)
	}
	if !transport.DisableKeepAlives {
		t.Fatal("probe transport must disable keep-alives: reused idle connections produce account-independent failures")
	}
	if transport.DialContext == nil || transport.TLSHandshakeTimeout <= 0 {
		t.Fatal("probe transport must bound dial and TLS handshake time")
	}
}

func TestRunAccountUsesRealImageGenerationForGPTImageModel(t *testing.T) {
	var requestPath string
	var requestBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"aGVsbG8="}]}`))
	}))
	defer server.Close()

	worker := NewWorker(Config{Timeout: time.Second, HTTPClient: server.Client()})
	result := worker.RunAccount(context.Background(), Account{
		ID: "image", Platform: PlatformOpenAI, BaseURL: server.URL, APIKey: "sk-image",
		AvailableModels: []string{"gpt-image-2"}, ProbeModelOverride: "gpt-image-2",
	})

	if !result.Success {
		t.Fatalf("result = %+v", result)
	}
	if requestPath != "/v1/images/generations" {
		t.Fatalf("request path = %q", requestPath)
	}
	if requestBody["model"] != "gpt-image-2" || requestBody["quality"] != "low" || requestBody["size"] != "1024x1024" || requestBody["response_format"] != "b64_json" {
		t.Fatalf("request body = %+v", requestBody)
	}
	if requestBody["n"] != float64(1) {
		t.Fatalf("request n = %#v", requestBody["n"])
	}
	if requestBody["prompt"] == "ping" || requestBody["prompt"] == "" {
		t.Fatalf("image prompt = %#v", requestBody["prompt"])
	}
}

func TestRunAccountUsesRealImageGenerationForImagenModel(t *testing.T) {
	var requestPath string
	var requestBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"url":"https://example.com/probe.png"}]}`))
	}))
	defer server.Close()

	worker := NewWorker(Config{Timeout: time.Second, HTTPClient: server.Client()})
	result := worker.RunAccount(context.Background(), Account{
		ID: "compatible-image", Platform: PlatformOpenAI, BaseURL: server.URL, APIKey: "sk-image",
		AvailableModels: []string{"imagen-3"}, ProbeModelOverride: "imagen-3",
	})

	if !result.Success {
		t.Fatalf("result = %+v", result)
	}
	if requestPath != "/v1/images/generations" || requestBody["model"] != "imagen-3" {
		t.Fatalf("request path=%q body=%+v", requestPath, requestBody)
	}
}

func TestRunAccountUsesNativeGeminiImageEndpoint(t *testing.T) {
	var requestPath string
	var requestBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"aGVsbG8="}}]}}]}`))
	}))
	defer server.Close()

	worker := NewWorker(Config{Timeout: time.Second, HTTPClient: server.Client()})
	result := worker.RunAccount(context.Background(), Account{
		ID: "gemini-image", Platform: PlatformOpenAI, BaseURL: server.URL, APIKey: "sk-image",
		AvailableModels: []string{"gemini-3.1-flash-image-preview"}, ProbeModelOverride: "gemini-3.1-flash-image-preview",
	})

	if !result.Success || requestPath != "/v1beta/models/gemini-3.1-flash-image-preview:generateContent" {
		t.Fatalf("result=%+v path=%q, want successful native Gemini image probe", result, requestPath)
	}
	contents, ok := requestBody["contents"].([]any)
	if !ok || len(contents) != 1 {
		t.Fatalf("contents=%#v", requestBody["contents"])
	}
	config, ok := requestBody["generationConfig"].(map[string]any)
	if !ok || config["responseModalities"] == nil || config["candidateCount"] != float64(1) {
		t.Fatalf("generationConfig=%#v", requestBody["generationConfig"])
	}
	modalities, ok := config["responseModalities"].([]any)
	if !ok || len(modalities) != 1 || modalities[0] != "IMAGE" {
		t.Fatalf("response modalities=%#v, want one IMAGE modality", config["responseModalities"])
	}
}

func TestRunAccountUsesImageSpecificTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(40 * time.Millisecond)
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"aGVsbG8="}}]}}]}`))
	}))
	defer server.Close()

	worker := NewWorker(Config{
		Timeout:      5 * time.Millisecond,
		ImageTimeout: 100 * time.Millisecond,
		HTTPClient:   server.Client(),
	})
	result := worker.RunAccount(context.Background(), Account{
		ID: "slow-gemini-image", Platform: PlatformOpenAI, BaseURL: server.URL, APIKey: "sk-image",
		AvailableModels: []string{"gemini-3-pro-image-preview"}, ProbeModelOverride: "gemini-3-pro-image-preview",
	})

	if !result.Success {
		t.Fatalf("image probe should use the image timeout: %+v", result)
	}
}

func TestRunAccountRejectsGeminiImageResponseWithoutInlineData(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"done"}]}}]}`))
	}))
	defer server.Close()

	worker := NewWorker(Config{Timeout: time.Second, HTTPClient: server.Client()})
	result := worker.RunAccount(context.Background(), Account{
		ID: "gemini-image", Platform: PlatformOpenAI, BaseURL: server.URL, APIKey: "sk-image",
		AvailableModels: []string{"gemini-3-pro-image-preview"}, ProbeModelOverride: "gemini-3-pro-image-preview",
	})
	if result.Success || !strings.HasPrefix(result.ErrorMessage, "gemini image probe returned no image data") {
		t.Fatalf("result=%+v", result)
	}
}

func TestValidateGeminiImageResponseAcceptsGatewayImageWrappers(t *testing.T) {
	tests := map[string]string{
		"top-level images":      `{"images":[{"data":"aGVsbG8="}]}`,
		"snake case file data":  `{"candidates":[{"content":{"parts":[{"file_data":{"file_uri":"https://example.com/probe.png"}}]}}]}`,
		"image mime and data":   `{"candidates":[{"content":{"parts":[{"mediaType":"image/png","data":"aGVsbG8="}]}}]}`,
		"response data wrapper": `{"response":{"data":{"inline_data":{"data":"aGVsbG8="}}}}`,
		"nested base64 data":    `{"candidates":[{"content":{"parts":[{"image":{"base64Data":"aGVsbG8="}}]}}]}`,
		"image token metadata":  `{"usageMetadata":{"completion_tokens_details":{"image_tokens":12}}}`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			if err := validateGeminiImageResponse([]byte(body)); err != nil {
				t.Fatalf("validateGeminiImageResponse() error = %v", err)
			}
		})
	}
	encodedText := `{"candidates":[{"content":{"parts":[{"text":"` + strings.Repeat("a", 4096) + `"}]}}]}`
	if err := validateGeminiImageResponse([]byte(encodedText)); err != nil {
		t.Fatalf("large encoded text should be accepted: %v", err)
	}
	if !isLikelyEncodedImageText(strings.Repeat("a", 1024) + "\n" + strings.Repeat("a", 1024)) {
		t.Fatal("base64 text with whitespace should be accepted")
	}
}

func TestValidateGeminiImageResponseRejectsTextAndMetadata(t *testing.T) {
	for _, body := range []string{
		`{"candidates":[{"content":{"parts":[{"text":"done"}]}}]}`,
		`{"usageMetadata":{"promptTokenCount":12,"candidatesTokenCount":1}}`,
		`{"images":[{}]}`,
	} {
		if err := validateGeminiImageResponse([]byte(body)); err == nil {
			t.Fatalf("validateGeminiImageResponse(%s) succeeded", body)
		}
	}
}

func TestSummarizeGeminiResponseShapeDoesNotExposeValues(t *testing.T) {
	var response any
	if err := json.Unmarshal([]byte(`{"candidates":[{"content":{"parts":[{"text":"sensitive response"}]}}]}`), &response); err != nil {
		t.Fatal(err)
	}
	shape := summarizeGeminiResponseShape(response)
	if strings.Contains(shape, "sensitive response") || !strings.Contains(shape, "$.candidates[].content.parts[].text:string(18)") {
		t.Fatalf("shape = %q", shape)
	}
}

func TestRunAccountRejectsSuccessfulImageResponseWithoutImageData(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()

	worker := NewWorker(Config{Timeout: time.Second, HTTPClient: server.Client()})
	result := worker.RunAccount(context.Background(), Account{
		ID: "image", Platform: PlatformOpenAI, BaseURL: server.URL, APIKey: "sk-image",
		AvailableModels: []string{"gpt-image-2"}, ProbeModelOverride: "gpt-image-2",
	})

	if result.Success || result.ErrorMessage != "image probe returned no image data" {
		t.Fatalf("result = %+v", result)
	}
}

func TestRunAccountDoesNotRetryBillableImageProbe(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, `{"error":{"message":"temporary unavailable"}}`, http.StatusBadGateway)
	}))
	defer server.Close()

	worker := NewWorker(Config{Timeout: time.Second, RetryCount: 3, HTTPClient: server.Client()})
	result := worker.RunAccount(context.Background(), Account{
		ID: "image-no-retry", Platform: PlatformOpenAI, BaseURL: server.URL, APIKey: "sk-image",
		AvailableModels: []string{"gemini-3-pro-image-preview"}, ProbeModelOverride: "gemini-3-pro-image-preview",
	})
	if result.Success || calls.Load() != 1 {
		t.Fatalf("result=%+v calls=%d, want one billable image attempt", result, calls.Load())
	}
}

func TestRunGroupProbesOnlyDueAccountsAndRecordsResults(t *testing.T) {
	now := time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	provider := staticProvider{accounts: []Account{
		{
			ID:              "due",
			Platform:        PlatformOpenAI,
			BaseURL:         server.URL,
			APIKey:          "sk-due",
			AvailableModels: []string{"gpt-4.1-nano"},
			LastProbedAt:    now.Add(-20 * time.Minute),
		},
		{
			ID:              "fresh",
			Platform:        PlatformOpenAI,
			BaseURL:         server.URL,
			APIKey:          "sk-fresh",
			AvailableModels: []string{"gpt-4.1-nano"},
			LastProbedAt:    now.Add(-2 * time.Minute),
		},
	}}
	recorder := &memoryRecorder{}
	worker := NewWorker(Config{Timeout: time.Second})
	worker.now = func() time.Time { return now }

	results, err := worker.RunGroup(context.Background(), provider, recorder, GroupConfig{
		ID:            "group-a",
		ProbeInterval: 10 * time.Minute,
	}, false)

	if err != nil {
		t.Fatalf("RunGroup error: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("results length = %d, want 1", len(results))
	}
	if results[0].AccountID != "due" {
		t.Fatalf("account = %q, want due", results[0].AccountID)
	}
	if results[0].GroupID != "group-a" {
		t.Fatalf("group = %q, want group-a", results[0].GroupID)
	}
	if len(recorder.results) != 1 {
		t.Fatalf("recorded results = %d, want 1", len(recorder.results))
	}
}

func TestRunAccountsProbesSharedAccountOnceAndRecordsPerGroup(t *testing.T) {
	now := time.Date(2026, 6, 20, 10, 0, 0, 0, time.UTC)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	provider := staticAccountListProvider{accounts: []Account{{
		ID:              "shared",
		GroupIDs:        []string{"speed", "stable"},
		Platform:        PlatformOpenAI,
		BaseURL:         server.URL,
		APIKey:          "sk-shared",
		AvailableModels: []string{"gpt-5.4-mini"},
		LastProbedAt:    now.Add(-20 * time.Minute),
	}}}
	recorder := &memoryRecorder{}
	worker := NewWorker(Config{Timeout: time.Second})
	worker.now = func() time.Time { return now }

	results, err := worker.RunAccounts(context.Background(), provider, recorder, 10*time.Minute, false)

	if err != nil {
		t.Fatalf("RunAccounts error: %v", err)
	}
	if requests != 1 {
		t.Fatalf("physical probe requests = %d, want 1", requests)
	}
	if len(results) != 2 {
		t.Fatalf("results length = %d, want 2", len(results))
	}
	gotGroups := map[string]bool{}
	for _, result := range results {
		if result.AccountID != "shared" || !result.Success {
			t.Fatalf("expanded result = %+v", result)
		}
		gotGroups[result.GroupID] = true
	}
	if !gotGroups["speed"] || !gotGroups["stable"] {
		t.Fatalf("expanded groups = %+v, want speed and stable", gotGroups)
	}
	if len(recorder.results) != 2 {
		t.Fatalf("recorded results = %d, want 2", len(recorder.results))
	}
}

func TestRunAccountsHonorsLongerAndShorterAccountIntervals(t *testing.T) {
	now := time.Date(2026, 6, 20, 10, 0, 0, 0, time.UTC)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	provider := staticAccountListProvider{accounts: []Account{{
		ID:              "acct-1",
		GroupIDs:        []string{"speed"},
		Platform:        PlatformOpenAI,
		BaseURL:         server.URL,
		APIKey:          "sk-test",
		AvailableModels: []string{"gpt-5.4-mini"},
		ProbeInterval:   time.Hour,
		LastProbedAt:    now.Add(-20 * time.Minute),
	}}}
	worker := NewWorker(Config{Timeout: time.Second})
	worker.now = func() time.Time { return now }

	results, err := worker.RunAccounts(context.Background(), provider, nil, 10*time.Minute, false)

	if err != nil {
		t.Fatalf("RunAccounts error: %v", err)
	}
	if requests != 0 || len(results) != 0 {
		t.Fatalf("longer account interval was ignored: %d requests, %d results", requests, len(results))
	}
	provider.accounts[0].ProbeInterval = time.Minute
	provider.accounts[0].LastProbedAt = now.Add(-2 * time.Minute)
	results, err = worker.RunAccounts(context.Background(), provider, nil, 15*time.Minute, false)
	if err != nil || requests != 1 || len(results) != 1 || !results[0].Success {
		t.Fatalf("shorter account interval was ignored: %d requests, results=%+v err=%v", requests, results, err)
	}
}

func TestRunAccountsUsesDedicatedImageInterval(t *testing.T) {
	now := time.Date(2026, 7, 23, 10, 0, 0, 0, time.UTC)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	provider := staticAccountListProvider{accounts: []Account{
		{
			ID: "text-due", GroupIDs: []string{"image"}, Platform: PlatformOpenAI,
			BaseURL: server.URL, APIKey: "sk-text", AvailableModels: []string{"gpt-5.4-mini"},
			ProbeModelOverride: "gpt-5.4-mini", LastProbedAt: now.Add(-10 * time.Minute),
		},
		{
			ID: "image-not-due", GroupIDs: []string{"image"}, Platform: PlatformOpenAI,
			BaseURL: server.URL, APIKey: "sk-image", AvailableModels: []string{"gpt-image-2"},
			ProbeModelOverride: " GPT-IMAGE-2 ", LastProbedAt: now.Add(-10 * time.Minute),
		},
		{
			ID: "compatible-image-not-due", GroupIDs: []string{"image"}, Platform: PlatformOpenAI,
			BaseURL: server.URL, APIKey: "sk-compatible-image", AvailableModels: []string{"jip-gemini-image"},
			ProbeModelOverride: "jip-gemini-image", LastProbedAt: now.Add(-10 * time.Minute),
		},
	}}
	worker := NewWorker(Config{Timeout: time.Second})
	worker.now = func() time.Time { return now }

	results, err := worker.RunAccountsWithIntervals(context.Background(), provider, nil, 5*time.Minute, 20*time.Minute, 0, false)
	if err != nil {
		t.Fatalf("RunAccountsWithIntervals error: %v", err)
	}
	if requests != 1 || len(results) != 1 || results[0].AccountID != "text-due" {
		t.Fatalf("requests=%d results=%+v, want only text account due", requests, results)
	}
}

func TestRunAccountsManualProbeIgnoresDedicatedGPTImage2Interval(t *testing.T) {
	now := time.Date(2026, 7, 23, 10, 0, 0, 0, time.UTC)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	provider := staticAccountListProvider{accounts: []Account{{
		ID: "image-fresh", GroupIDs: []string{"image"}, Platform: PlatformOpenAI,
		BaseURL: server.URL, APIKey: "sk-image", AvailableModels: []string{"gpt-image-2"},
		ProbeModelOverride: "gpt-image-2", LastProbedAt: now,
	}}}
	worker := NewWorker(Config{Timeout: time.Second})
	worker.now = func() time.Time { return now }

	results, err := worker.RunAccountsWithIntervals(context.Background(), provider, nil, 5*time.Minute, 20*time.Minute, 0, true)
	if err != nil {
		t.Fatalf("RunAccountsWithIntervals error: %v", err)
	}
	if requests != 1 || len(results) != 1 || results[0].AccountID != "image-fresh" {
		t.Fatalf("requests=%d results=%+v, want manual image probe", requests, results)
	}
}

func TestRunAccountsLimitsConcurrentPhysicalProbes(t *testing.T) {
	now := time.Date(2026, 6, 20, 10, 0, 0, 0, time.UTC)
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	var inFlight int32
	var maxInFlight int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current := atomic.AddInt32(&inFlight, 1)
		for {
			observed := atomic.LoadInt32(&maxInFlight)
			if current <= observed || atomic.CompareAndSwapInt32(&maxInFlight, observed, current) {
				break
			}
		}
		entered <- struct{}{}
		<-release
		atomic.AddInt32(&inFlight, -1)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	provider := staticAccountListProvider{accounts: []Account{
		dueProbeAccount("acct-1", server.URL, now),
		dueProbeAccount("acct-2", server.URL, now),
	}}
	recorder := &memoryRecorder{}
	worker := NewWorker(Config{Timeout: time.Second, MaxConcurrentAccounts: 2})
	worker.now = func() time.Time { return now }

	done := make(chan error, 1)
	go func() {
		_, err := worker.RunAccounts(context.Background(), provider, recorder, 10*time.Minute, false)
		done <- err
	}()

	waitForProbeEntry(t, entered)
	waitForProbeEntry(t, entered)
	close(release)

	if err := <-done; err != nil {
		t.Fatalf("RunAccounts error: %v", err)
	}
	if max := atomic.LoadInt32(&maxInFlight); max != 2 {
		t.Fatalf("max in-flight probes = %d, want 2", max)
	}
	if len(recorder.results) != 2 {
		t.Fatalf("recorded results = %d, want 2", len(recorder.results))
	}
}

func TestNewWorkerDefaultsProbeTimeoutToThirtySeconds(t *testing.T) {
	worker := NewWorker(Config{})

	if worker.cfg.Timeout != 30*time.Second {
		t.Fatalf("default timeout = %s, want 30s", worker.cfg.Timeout)
	}
	if worker.cfg.ImageTimeout != DefaultImageTimeout {
		t.Fatalf("default image timeout = %s, want %s", worker.cfg.ImageTimeout, DefaultImageTimeout)
	}
}

func TestWorkerRetriesTransientProbeFailure(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls == 1 {
			http.Error(w, `{"error":{"message":"temporary unavailable"}}`, http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	worker := NewWorker(Config{Timeout: time.Second, RetryCount: 1, HTTPClient: server.Client()})
	result := worker.RunAccount(context.Background(), Account{
		ID: "acct-retry", Platform: PlatformOpenAI, BaseURL: server.URL, APIKey: "key",
		AvailableModels: []string{"gpt-5-mini"},
	})
	if !result.Success || calls != 2 {
		t.Fatalf("result=%+v calls=%d, want success after one retry", result, calls)
	}
}

func TestWorkerDoesNotRetryRateLimitedProbe(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		http.Error(w, `{"error":{"message":"try again later"}}`, http.StatusTooManyRequests)
	}))
	defer server.Close()

	worker := NewWorker(Config{Timeout: time.Second, RetryCount: 3, HTTPClient: server.Client()})
	result := worker.RunAccount(context.Background(), Account{
		ID: "acct-rate-limited", Platform: PlatformOpenAI, BaseURL: server.URL, APIKey: "key",
		AvailableModels: []string{"gpt-5-mini"},
	})
	if result.Success || result.StatusCode != http.StatusTooManyRequests || calls != 1 {
		t.Fatalf("result=%+v calls=%d, want one rate-limited attempt", result, calls)
	}
}

func TestRunAccountsAcceleratesReprobeForRecoveryNeededAccounts(t *testing.T) {
	now := time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	// 两个账号都在 3 分钟前探测过：常规账号按 15 分钟节奏还不到期，而
	// RecoveryNeeded 的账号已在候选池外，必须被加速重探拿回来。
	base := Account{
		GroupIDs:        []string{"speed"},
		Platform:        PlatformOpenAI,
		BaseURL:         server.URL,
		APIKey:          "sk-test",
		AvailableModels: []string{"gpt-5.4-mini"},
		LastProbedAt:    now.Add(-3 * time.Minute),
	}
	recovering := base
	recovering.ID = "acct-recovering"
	recovering.ProbeInterval = time.Hour
	recovering.RecoveryNeeded = true
	recovering.ProbeFailureStreak = 1

	provider := staticAccountListProvider{accounts: []Account{
		func() Account { a := base; a.ID = "acct-healthy"; return a }(),
		recovering,
	}}
	worker := NewWorker(Config{Timeout: time.Second})
	worker.now = func() time.Time { return now }

	results, err := worker.RunAccounts(context.Background(), provider, nil, 15*time.Minute, false)
	if err != nil {
		t.Fatalf("RunAccounts error: %v", err)
	}
	if requests != 1 {
		t.Fatalf("probe requests = %d, want 1 (only the recovery account is due)", requests)
	}
	if len(results) != 1 || results[0].AccountID != "acct-recovering" {
		t.Fatalf("results = %+v, want only acct-recovering", results)
	}
}

func TestRecoveryProbeIntervalBacksOffAndCaps(t *testing.T) {
	cases := []struct {
		streak int
		want   time.Duration
	}{
		{streak: 0, want: 60 * time.Second},
		{streak: 1, want: 60 * time.Second},
		{streak: 2, want: 2 * time.Minute},
		{streak: 3, want: 4 * time.Minute},
		{streak: 9, want: probeRecoveryMaxInterval},
	}
	for _, tc := range cases {
		if got := recoveryProbeInterval(tc.streak); got != tc.want {
			t.Fatalf("recoveryProbeInterval(%d) = %s, want %s", tc.streak, got, tc.want)
		}
	}
}

func dueProbeAccount(id string, baseURL string, now time.Time) Account {
	return Account{
		ID:              id,
		GroupIDs:        []string{"speed"},
		Platform:        PlatformOpenAI,
		BaseURL:         baseURL,
		APIKey:          "sk-test",
		AvailableModels: []string{"gpt-5.4-mini"},
		LastProbedAt:    now.Add(-20 * time.Minute),
	}
}

func waitForProbeEntry(t *testing.T, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("timed out waiting for concurrent probe entry")
	}
}

type staticProvider struct {
	accounts []Account
}

func (p staticProvider) AccountsForGroup(ctx context.Context, groupID string) ([]Account, error) {
	return p.accounts, nil
}

type staticAccountListProvider struct {
	accounts []Account
}

func (p staticAccountListProvider) ProbeAccounts(ctx context.Context) ([]Account, error) {
	return p.accounts, nil
}

type memoryRecorder struct {
	results []Result
}

func (r *memoryRecorder) RecordProbeResult(ctx context.Context, result Result) error {
	r.results = append(r.results, result)
	return nil
}

// TestEndpointCoversVersionAwareBaseURL 覆盖 endpoint 的版本段去重：
// base_url 按 OpenAI SDK 惯例写成 https://host/v1 时，不得与硬编码的
// /v1 前缀叠加（1048 曾因此探测出 POST /v1/v1/chat/completions 404）。
func TestEndpointCoversVersionAwareBaseURL(t *testing.T) {
	cases := []struct {
		name string
		base string
		path string
		want string
	}{
		{name: "bare host keeps full path", base: "https://host.example", path: "/v1/chat/completions", want: "https://host.example/v1/chat/completions"},
		{name: "base with /v1 dedupes prefix", base: "https://host.example/v1", path: "/v1/chat/completions", want: "https://host.example/v1/chat/completions"},
		{name: "base with /v1 trailing slash", base: "https://host.example/v1/", path: "/v1/chat/completions", want: "https://host.example/v1/chat/completions"},
		{name: "base with /v1 responses", base: "https://host.example/v1", path: "/v1/responses", want: "https://host.example/v1/responses"},
		{name: "base with /v1 images", base: "https://host.example/v1", path: "/v1/images/generations", want: "https://host.example/v1/images/generations"},
		{name: "anthropic bare host unchanged", base: "https://cc.example", path: "/v1/messages", want: "https://cc.example/v1/messages"},
		{name: "gemini bare host keeps v1beta", base: "https://generativelanguage.googleapis.com", path: "/v1beta/models/gem:generateContent", want: "https://generativelanguage.googleapis.com/v1beta/models/gem:generateContent"},
		{name: "base with /v1beta dedupes v1beta", base: "https://host.example/v1beta", path: "/v1beta/models/gem:generateContent", want: "https://host.example/v1beta/models/gem:generateContent"},
		{name: "base v1 with v1beta path stays literal", base: "https://host.example/v1", path: "/v1beta/models/gem:generateContent", want: "https://host.example/v1/v1beta/models/gem:generateContent"},
		{name: "same trailing segment dedupes too", base: "https://host.example/ab", path: "/ab/cd", want: "https://host.example/ab/cd"},
		{name: "empty base returns path", base: "", path: "/v1/chat/completions", want: "/v1/chat/completions"},
		{name: "short path returned as is", base: "https://host.example", path: "/v1", want: "https://host.example/v1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := endpoint(tc.base, tc.path); got != tc.want {
				t.Fatalf("endpoint(%q, %q) = %q, want %q", tc.base, tc.path, got, tc.want)
			}
		})
	}
}
