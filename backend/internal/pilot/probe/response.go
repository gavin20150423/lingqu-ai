package probe

import (
	"errors"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/tidwall/gjson"
)

var errProbeUpstream = errors.New("upstream returned an error instead of a probe result")

// A proxy may return a 2xx status for an upstream failure. Do not record its
// maintenance page, the error body, or a metadata-only object as a recovery.
func probeErrorEnvelope(body []byte) bool {
	if gjson.GetBytes(body, "error").Type != gjson.Null || gjson.GetBytes(body, "success").Type == gjson.False {
		return true
	}
	for _, key := range []string{"type", "status"} {
		switch strings.ToLower(gjson.GetBytes(body, key).String()) {
		case "error", "failed", "failure", "cancelled", "canceled", "response.failed":
			return true
		}
	}
	return false
}

func validateProbeResponse(account Account, model string, responses bool, body []byte) error {
	if probeErrorEnvelope(body) {
		return errProbeUpstream
	}
	if isImageProbeRequest(account.Platform, model) {
		if probeProvider(account) == domain.PlatformGemini || isGeminiImageProbe(account.Platform, model) {
			return validateGeminiImageResponse(body)
		}
		return validateOpenAIImageResponse(body)
	}
	if !gjson.ValidBytes(body) {
		return errors.New("invalid JSON probe response")
	}
	root := gjson.ParseBytes(body)
	switch {
	case probeProvider(account) == domain.PlatformGemini:
		for _, candidate := range root.Get("candidates").Array() {
			if hasProbeContent(candidate.Get("content.parts")) {
				return nil
			}
		}
	case account.Platform == PlatformAnthropic:
		if hasProbeContent(root.Get("content")) {
			return nil
		}
	case responses:
		if hasProbeText(root.Get("output_text")) {
			return nil
		}
		for _, output := range root.Get("output").Array() {
			if output.Get("type").String() == "message" && hasProbeContent(output.Get("content")) {
				return nil
			}
		}
		// With an eight-token budget a reasoning model may exhaust the full
		// allowance before producing visible text. Require actual output usage.
		if root.Get("status").String() == "incomplete" && root.Get("incomplete_details.reason").String() == "max_output_tokens" && root.Get("usage.output_tokens").Int() > 0 {
			return nil
		}
	default:
		for _, choice := range root.Get("choices").Array() {
			if choice.Get("error").Type != gjson.Null || choice.Get("finish_reason").String() == "error" {
				return errProbeUpstream
			}
			message := choice.Get("message")
			if hasProbeContent(message.Get("content")) || hasProbeText(message.Get("reasoning_content")) ||
				(message.IsObject() && choice.Get("finish_reason").String() == "length" && root.Get("usage.completion_tokens").Int() > 0) {
				return nil
			}
		}
	}
	return errors.New("probe response contains no model output")
}

func hasProbeText(value gjson.Result) bool {
	return value.Type == gjson.String && strings.TrimSpace(value.String()) != ""
}

func hasProbeContent(content gjson.Result) bool {
	if hasProbeText(content) {
		return true
	}
	for _, block := range content.Array() {
		if hasProbeText(block.Get("text")) || hasProbeText(block.Get("thinking")) {
			return true
		}
	}
	return false
}
