package probe

import (
	"math"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
)

var defaultOpenAIProbeModels = []string{
	"gpt-5.4-mini",
	"gpt-5.4",
	"gpt-5.5",
}

var defaultAnthropicProbeModels = []string{
	"claude-3-haiku-20240307",
	"claude-3-5-haiku-20241022",
	"claude-3-sonnet-20240229",
}

func SelectProbeModel(account Account, cfg Config) (string, bool) {
	available := make(map[string]bool, len(account.AvailableModels))
	for _, model := range account.AvailableModels {
		available[model] = true
		available[NormalizeProbeModel(account.Platform, model)] = true
	}

	override := NormalizeProbeModel(account.Platform, account.ProbeModelOverride)
	if override != "" && (len(available) == 0 || available[override]) {
		return override, true
	}

	candidates := cfg.OpenAIModelCandidates
	if probeProvider(account) == domain.PlatformGemini {
		candidates = []string{geminicli.DefaultTestModel}
	} else if account.Platform == PlatformAnthropic {
		candidates = cfg.AnthropicModelCandidates
	}
	if len(candidates) == 0 {
		candidates = defaultOpenAIProbeModels
		if account.Platform == PlatformAnthropic {
			candidates = defaultAnthropicProbeModels
		}
	}

	bestModel := ""
	bestCost := math.Inf(1)
	for _, model := range candidates {
		if len(available) > 0 && !available[model] {
			continue
		}
		cost, ok := cfg.ModelCosts[model]
		if !ok {
			cost = unknownModelCost(model, candidates)
		}
		if bestModel == "" || cost < bestCost {
			bestModel = model
			bestCost = cost
		}
	}

	if bestModel != "" {
		return bestModel, true
	}
	if len(account.AvailableModels) == 0 {
		return "", false
	}

	for _, model := range account.AvailableModels {
		cost, ok := cfg.ModelCosts[model]
		if !ok {
			cost = math.Inf(1)
		}
		if bestModel == "" || cost < bestCost {
			bestModel = model
			bestCost = cost
		}
	}
	return bestModel, bestModel != ""
}

func NormalizeProbeModel(platform Platform, model string) string {
	model = strings.TrimSpace(model)
	if model == "" || platform != PlatformAnthropic {
		return model
	}
	lower := strings.ToLower(model)
	if !strings.HasPrefix(lower, "claude") {
		return model
	}
	normalized := strings.NewReplacer(" ", "-", "_", "-", ".", "-").Replace(lower)
	for strings.Contains(normalized, "--") {
		normalized = strings.ReplaceAll(normalized, "--", "-")
	}
	return strings.Trim(normalized, "-")
}

func unknownModelCost(model string, candidates []string) float64 {
	for i, candidate := range candidates {
		if model == candidate {
			return float64(i + 1)
		}
	}
	return math.Inf(1)
}
