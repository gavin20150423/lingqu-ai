package probe

import (
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

func SuggestCooldown(errorType core.ErrorType) CooldownSuggestion {
	switch errorType {
	case core.ErrAuthError, core.ErrQuotaExhausted:
		return CooldownSuggestion{Kind: CooldownLong, Duration: time.Hour, HardDisable: true}
	case core.ErrRateLimited, core.ErrOverloaded:
		return CooldownSuggestion{Kind: CooldownShort, Duration: 2 * time.Minute}
	case core.ErrConcurrencyLimited, core.ErrModelError, core.ErrClientError:
		return CooldownSuggestion{Kind: CooldownNone}
	case core.ErrTimeout, core.ErrNetworkError, core.ErrServerError:
		return CooldownSuggestion{Kind: CooldownShort, Duration: time.Minute}
	default:
		return CooldownSuggestion{Kind: CooldownShort, Duration: time.Minute}
	}
}
