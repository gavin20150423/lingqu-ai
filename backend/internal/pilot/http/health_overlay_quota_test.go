package httpapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

// quotaExhaustedPayload 是 2026-10-08 实测到的真实错误体（账号 ccmax-tg/921）。
const quotaExhaustedMessage = "Enterprise pool quota is exhausted. Please add quota before retrying."

func TestQuotaExhausted402SuspendsAccount(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	if !overlay.markDispatchFailure("acct-ccmax", http.StatusPaymentRequired, core.ErrQuotaExhausted, "pool_quota_exhausted", quotaExhaustedMessage) {
		t.Fatal("配额耗尽应当被记录")
	}
	candidates := []core.ChannelCandidate{baseOverlayCandidate("acct-ccmax")}
	overlay.apply(candidates)
	if candidates[0].HealthStatus != core.HealthDisabled {
		t.Fatalf("配额耗尽后 health=%q, want disabled（必须立刻停止调度）", candidates[0].HealthStatus)
	}
}

func TestQuotaSuspensionIgnoresProbeSuccess(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	// 探测先失败（非真实流量），再成功：挂起都必须保留。
	overlay.markProbeFailure("acct-ccmax", http.StatusPaymentRequired, core.ErrQuotaExhausted, "pool_quota_exhausted", quotaExhaustedMessage)
	candidates := []core.ChannelCandidate{baseOverlayCandidate("acct-ccmax")}
	overlay.apply(candidates)
	if candidates[0].HealthStatus != core.HealthDisabled {
		t.Fatalf("探测失败触发配额挂起后 health=%q, want disabled", candidates[0].HealthStatus)
	}

	overlay.markProbeSuccess("acct-ccmax")
	candidates = []core.ChannelCandidate{baseOverlayCandidate("acct-ccmax")}
	overlay.apply(candidates)
	if candidates[0].HealthStatus != core.HealthDisabled {
		t.Fatalf("探测成功不得提前解除配额挂起，health=%q", candidates[0].HealthStatus)
	}
}

func TestQuotaSuspensionSurvivesOverlayTTLExpiry(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	overlay.markDispatchFailure("acct-ccmax", http.StatusPaymentRequired, core.ErrQuotaExhausted, "pool_quota_exhausted", quotaExhaustedMessage)

	// 把可见性窗口推到过去，模拟挂起期长于 5 分钟 TTL 的情形。
	overlay.mu.Lock()
	entry := overlay.entries["acct-ccmax"]
	entry.until = time.Now().Add(-time.Minute)
	overlay.entries["acct-ccmax"] = entry
	overlay.mu.Unlock()

	candidates := []core.ChannelCandidate{baseOverlayCandidate("acct-ccmax")}
	overlay.apply(candidates)
	if candidates[0].HealthStatus != core.HealthDisabled {
		t.Fatalf("可见性窗口过期不得提前解除挂起，health=%q", candidates[0].HealthStatus)
	}
	if _, ok := overlay.entries["acct-ccmax"]; !ok {
		t.Fatal("挂起期间 overlay 条目不得被过期清理删除")
	}
}

func TestQuotaSuspensionLiftsAfterResetTime(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	overlay.markDispatchFailure("acct-ccmax", http.StatusPaymentRequired, core.ErrQuotaExhausted, "pool_quota_exhausted", quotaExhaustedMessage)

	// 把重置时间推到过去，模拟到达次日 00:00。
	overlay.mu.Lock()
	entry := overlay.entries["acct-ccmax"]
	entry.suspendedUntil = time.Now().Add(-time.Second)
	entry.until = entry.suspendedUntil
	overlay.entries["acct-ccmax"] = entry
	overlay.mu.Unlock()

	candidates := []core.ChannelCandidate{baseOverlayCandidate("acct-ccmax")}
	overlay.apply(candidates)
	if candidates[0].HealthStatus == core.HealthDisabled {
		t.Fatal("到达重置时间后必须自动恢复调度")
	}
}

func TestNonQuotaFailureNotSuspended(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	overlay.markDispatchFailure("acct-other", http.StatusPaymentRequired, core.ErrServerError, "insufficient_balance", "account balance too low")
	candidates := []core.ChannelCandidate{baseOverlayCandidate("acct-other")}
	overlay.apply(candidates)
	if candidates[0].HealthStatus == core.HealthDisabled {
		t.Fatal("非配额耗尽的 402 不应触发硬禁用")
	}

	// 同样 402 但既没有配额特征、分类也不是配额错误，不得挂起。
	overlay2 := newDispatchHealthOverlay()
	overlay2.markDispatchFailure("acct-other2", http.StatusPaymentRequired, core.ErrServerError, "", "upstream rejected the request")
	candidates2 := []core.ChannelCandidate{baseOverlayCandidate("acct-other2")}
	overlay2.apply(candidates2)
	if candidates2[0].HealthStatus == core.HealthDisabled {
		t.Fatal("普通 402 不应触发硬禁用")
	}
}

func TestIsQuotaExhaustedFailure(t *testing.T) {
	cases := []struct {
		name       string
		statusCode int
		errorCode  string
		message    string
		want       bool
	}{
		{"实测 402 组合", http.StatusPaymentRequired, "pool_quota_exhausted", quotaExhaustedMessage, true},
		{"仅 message 命中", http.StatusPaymentRequired, "", quotaExhaustedMessage, true},
		{"429 + 配额文案", http.StatusTooManyRequests, "", "quota is exhausted", true},
		{"402 但无关文案", http.StatusPaymentRequired, "insufficient_balance", "account balance too low", false},
		{"配额文案但状态码不对", http.StatusInternalServerError, "pool_quota_exhausted", quotaExhaustedMessage, false},
		{"空输入", http.StatusPaymentRequired, "", "", false},
	}
	for _, tc := range cases {
		if got := isQuotaExhaustedFailure(tc.statusCode, tc.errorCode, tc.message); got != tc.want {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestNextQuotaResetAtIsNextShanghaiMidnight(t *testing.T) {
	zone := quotaResetZone
	// 23:30（+08）→ 次日 00:00
	late := time.Date(2026, 10, 8, 23, 30, 0, 0, zone)
	got := nextQuotaResetAt(late).In(zone)
	if got.Year() != 2026 || got.Month() != 10 || got.Day() != 9 ||
		got.Hour() != 0 || got.Minute() != 0 || got.Second() != 0 {
		t.Fatalf("23:30 之后应返回次日 00:00，实际 %s", got)
	}
	// 00:30（+08）→ 当天零点已过 → 次日 00:00
	early := time.Date(2026, 10, 8, 0, 30, 0, 0, zone)
	got = nextQuotaResetAt(early).In(zone)
	if got.Day() != 9 || got.Hour() != 0 {
		t.Fatalf("00:30 之后应返回次日 00:00，实际 %s", got)
	}
	// 换算到 UTC 应是前一日 16:00
	if utc := nextQuotaResetAt(late).UTC(); utc.Hour() != 16 || utc.Day() != 8 {
		t.Fatalf("UTC 换算应为 16:00 次日，实际 %s", utc)
	}
}

// TestQuotaSuspensionPersistsDeadlineToDB 锁定 v4.42 的持久化契约：
// 挂起必须把「截止时间戳」交给落库钩子，否则面板看不到、跨重启也会丢。
// 钩子是异步触发的（不能占着 overlay 锁、也不能拖慢失败上报），所以这里轮询等待。
func TestQuotaSuspensionPersistsDeadlineToDB(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	got := make(chan int64, 4)
	overlay.SetQuotaSuspensionHook(func(_ string, untilMS int64) { got <- untilMS })

	overlay.markDispatchFailure("acct-persist", http.StatusPaymentRequired, core.ErrQuotaExhausted, "pool_quota_exhausted", quotaExhaustedMessage)

	want := nextQuotaResetAt(time.Now()).UnixMilli()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case untilMS := <-got:
			if untilMS != want {
				t.Fatalf("落库时间戳=%d，期望=%d", untilMS, want)
			}
			return
		case <-deadline:
			t.Fatal("配额挂起没有触发落库钩子")
		}
	}
}

// TestNonQuotaFailureDoesNotTouchPersistence 确认普通失败不会误写挂起时间戳。
func TestNonQuotaFailureDoesNotTouchPersistence(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	hookCalled := make(chan struct{}, 1)
	overlay.SetQuotaSuspensionHook(func(string, int64) { hookCalled <- struct{}{} })

	overlay.markDispatchFailure("acct-normal", http.StatusInternalServerError, core.ErrServerError, "", "upstream 500")

	select {
	case <-hookCalled:
		t.Fatal("普通失败不应写配额挂起时间戳")
	case <-time.After(300 * time.Millisecond):
	}
}
