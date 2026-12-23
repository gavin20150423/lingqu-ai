//go:build unit

package service

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestSubPilotDelegatedProbeRequiresActualModelOutput(t *testing.T) {
	const text = `data:{"candidates":[{"content":{"parts":[{"text":"pong"}]},"finishReason":"STOP"}]}` + "\n\n"
	const image = `data: {"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"QUJD"}}]},"finishReason":"STOP"}]}` + "\n\n"
	for _, tc := range []struct {
		name, model, upstream, status string
	}{
		{"html", "gemini-test", "<html>maintenance</html>", "failed"},
		{"empty", "gemini-test", "", "failed"},
		{"error JSON", "gemini-test", `{"error":{"message":"denied"}}`, "failed"},
		{"error SSE", "gemini-test", `data: {"error":{"message":"denied"}}` + "\n\n", "failed"},
		{"done only", "gemini-test", "data: [DONE]\n\n", "failed"},
		{"text", "gemini-test", text, "success"},
		{"image", "gemini-2.5-flash-image", image, "success"},
		{"image with only text", "gemini-2.5-flash-image", text, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := &Account{ID: 91, Type: AccountTypeAPIKey, Platform: PlatformGemini, Credentials: map[string]any{"api_key": "placeholder"}}
			repo := &openAIAccountTestRepo{mockAccountRepoForGemini: mockAccountRepoForGemini{accountsByID: map[int64]*Account{91: account}}}
			upstream := &queuedHTTPUpstream{responses: []*http.Response{newJSONResponse(http.StatusOK, tc.upstream)}}
			svc := &AccountTestService{accountRepo: repo, httpUpstream: upstream, cfg: &config.Config{}}
			result, err := svc.RunTestBackgroundWithPrompt(context.Background(), 91, tc.model, "ping", 0, "")
			require.NoError(t, err)
			require.Len(t, upstream.requests, 1)
			require.Equal(t, "generativelanguage.googleapis.com", upstream.requests[0].URL.Hostname())
			require.Equal(t, "placeholder", upstream.requests[0].Header.Get("x-goog-api-key"))
			require.Equal(t, tc.status, result.Status, result.ErrorMessage)
			if result.Status == "failed" {
				require.NotEmpty(t, result.ErrorMessage)
			}
		})
	}
}

func TestSubPilotDelegatedProbeRejectsUnknownProvider(t *testing.T) {
	account := &Account{ID: 92, Type: AccountTypeAPIKey, Platform: "unknown", Credentials: map[string]any{"api_key": "placeholder"}}
	repo := &openAIAccountTestRepo{mockAccountRepoForGemini: mockAccountRepoForGemini{accountsByID: map[int64]*Account{92: account}}}
	upstream := &queuedHTTPUpstream{}
	svc := &AccountTestService{accountRepo: repo, httpUpstream: upstream, cfg: &config.Config{}}
	result, err := svc.RunTestBackgroundWithPrompt(context.Background(), 92, "", "ping", 0, "")
	require.NoError(t, err)
	require.Equal(t, "failed", result.Status)
	require.Empty(t, upstream.requests)
}

func TestSubPilotDelegatedProbeValidatesResponsesAndMedia(t *testing.T) {
	svc := &AccountTestService{}
	for _, tc := range []struct {
		stream, wantText string
		success          bool
	}{
		{`data: {"type":"response.completed","response":{"output":[{"content":[{"type":"output_text","text":"pong"}]}]}}`, "pong", true},
		{`data: {"type":"response.completed","response":{"error":{"message":"denied"}}}`, "", false},
		{`data: {"type":"response.completed"}`, "", false},
	} {
		ctx, recorder := newTestContext()
		ctx.Set(accountTestDelegatedProbeKey, true)
		err := svc.processOpenAIStream(ctx, strings.NewReader(tc.stream+"\n\n"))
		text, msg := parseAccountTestOutput(recorder.Body.String(), true)
		require.Equal(t, tc.success, err == nil && msg == "")
		require.Equal(t, tc.wantText, text)
	}
	const done = `data: {"type":"test_complete","success":true}`
	_, msg := parseTestSSEOutput(done)
	require.Empty(t, msg, "ordinary account test output parsing is unchanged")
	for _, media := range []string{
		`data: {"type":"image","image_url":"https://example.invalid/a.png"}`,
		`data: {"type":"video","video_url":"https://example.invalid/a.mp4"}`,
		`data: {"type":"audio","audio_url":"data:audio/mpeg;base64,QUJD"}`,
	} {
		_, msg = parseAccountTestOutput(media+"\n\n"+done, true)
		require.Empty(t, msg)
	}
}

func TestSubPilotDelegatedProbeTypeSafeAnswer(t *testing.T) {
	for _, tc := range []struct{ body, status string }{
		{`{"error":"denied"}`, "failed"},
		{`{"answers":{"connection_test":{"type":"noul"}}}`, "success"},
	} {
		svc, _, _, _, _ := newTypeSafeAccountTestFixture(t, http.StatusOK, tc.body)
		result, err := svc.RunTestBackgroundWithPrompt(context.Background(), 31, "", "ping", 0, "")
		require.NoError(t, err)
		require.Equal(t, tc.status, result.Status, result.ErrorMessage)
	}
}
