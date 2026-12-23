package probe

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

type Platform string

const (
	PlatformOpenAI    Platform = "openai"
	PlatformAnthropic Platform = "anthropic"
)

type Account struct {
	ID       string
	GroupIDs []string
	// Platform 只决定兼容请求的协议，不能用于选择上游供应商或默认地址。
	Platform Platform
	// RawPlatform 是 accounts.platform 的原始值（小写去空白，如 openai/gemini/grok）。
	RawPlatform string
	AccountType string
	APIProtocol string
	// LegacyEndpoint marks an explicit address stored under a legacy alias.
	// The host tester only understands base_url and would pick a vendor default.
	LegacyEndpoint     bool
	BaseURL            string
	APIKey             string
	AvailableModels    []string
	ProbeModelOverride string
	ProbePrompt        string
	ProbeAsClaudeCode  bool
	ProbeInterval      time.Duration
	LastProbedAt       time.Time
	// RecoveryNeeded 表示该账号最近一次被观测到的结果是失败：可能是探测失败，
	// 也可能是「最近一次成功探测之后」又发生了真实请求失败。调度侧会把这类账号
	// 移出正常轮转，而只有一次成功的探测（或真实请求成功）才能把它放回候选池，
	// 所以它们必须比常规节奏更快地被重新探测。
	RecoveryNeeded bool
	// ProbeFailureStreak 是自上次成功探测以来连续失败的探测次数，用于给加速重探
	// 做指数退避，避免对彻底不可用的账号形成探测风暴。
	ProbeFailureStreak int
	// IsOAuth 表示 OAuth/ChatGPT 账号（用 access_token 而非 api_key）。
	// 为 true 时探测委托给 Sub2API 内部 endpoint，SubPilot 不直接打上游。
	IsOAuth bool
	// Suspended 表示该账号当前不参与调度（配额耗尽挂起 / 管理员手动停调）。
	// 这类账号不该再被探测：余额不足的账号探一次必然 403，白烧一次上游往返、
	// 还会把失败灌进同组健康统计；管理员手动停调的本就不希望被碰。
	Suspended bool
}

type GroupConfig struct {
	ID            string
	ProbeInterval time.Duration
}

type Config struct {
	OpenAIModelCandidates    []string
	AnthropicModelCandidates []string
	ModelCosts               map[string]float64
	Timeout                  time.Duration
	ImageTimeout             time.Duration
	RetryCount               int
	DefaultProbeInterval     time.Duration
	MaxConcurrentAccounts    int
	HTTPClient               *http.Client
	// Sub2APIBaseURL 是 Sub2API 服务地址（如 http://sub2api:8080）。
	// OAuth、Claude Code 兼容探测及其它已登记供应商优先委托给宿主的协议适配器。
	Sub2APIBaseURL string
	// LocalProbe routes only delegated probe requests through the authenticated
	// host handler when embedded. It is never used to forward direct API keys.
	LocalProbe http.RoundTripper
	// Sub2APIProbeSecret 是调用 Sub2API 内部 probe endpoint 时携带的共享密钥，
	// 通过 X-SubPilot-Secret header 传递。必须与 Sub2API 端配置一致。
	// 为空则 Sub2API 会拒绝委托探测（问题6 安全：默认拒绝）。
	Sub2APIProbeSecret string
}

const DefaultImageTimeout = 2 * time.Minute

type CooldownKind string

const (
	CooldownNone  CooldownKind = "none"
	CooldownShort CooldownKind = "short"
	CooldownLong  CooldownKind = "long"
)

type CooldownSuggestion struct {
	Kind        CooldownKind
	Duration    time.Duration
	HardDisable bool
}

type Result struct {
	AccountID    string
	GroupID      string
	Platform     Platform
	Model        string
	Success      bool
	StatusCode   int
	ErrorMessage string
	ErrorType    core.ErrorType
	Cooldown     CooldownSuggestion
	Latency      time.Duration
	ProbedAt     time.Time
}

type AccountProvider interface {
	AccountsForGroup(ctx context.Context, groupID string) ([]Account, error)
}

type AccountListProvider interface {
	ProbeAccounts(ctx context.Context) ([]Account, error)
}

type ResultRecorder interface {
	RecordProbeResult(ctx context.Context, result Result) error
}

type Worker struct {
	cfg Config
	now func() time.Time
}

func NewWorker(cfg Config) *Worker {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.ImageTimeout <= 0 {
		cfg.ImageTimeout = DefaultImageTimeout
	}
	if cfg.DefaultProbeInterval <= 0 {
		cfg.DefaultProbeInterval = 15 * time.Minute
	}
	if cfg.MaxConcurrentAccounts <= 0 {
		cfg.MaxConcurrentAccounts = 8
	}
	if cfg.RetryCount < 0 {
		cfg.RetryCount = 0
	}
	if cfg.RetryCount > 5 {
		cfg.RetryCount = 5
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = newProbeHTTPClient()
	}
	return &Worker{cfg: cfg, now: time.Now}
}

// newProbeHTTPClient 给探测单独建一套连接设施，不再复用 http.DefaultClient。
//
// 两个动因：
//
//  1. 探测间隔通常 ≥60 秒，远长于上游和中间代理的空闲连接超时。共享的默认
//     连接池会把"对端早已静默关闭的空闲 keep-alive 连接"留到下一轮探测继续
//     使用，于是探测读到 EOF / broken pipe，被记成账号失败——但账号本身是通
//     的。用户看到的"探测失败、其实是通的""隔一会就冒一个失败"主要来自这里。
//     探测频率低，keep-alive 省下的握手成本可以忽略，因此直接关闭连接复用，
//     从根上消除这一类假失败。
//  2. 默认传输层还被进程内其他组件（通知、余额同步、Sub2API 委托）共用，
//     探测既不该受它们的连接池状态影响，也不该把自己的失败塞进公共池。
//
// 注意 Timeout 故意留 0：每次探测都在 doProbeRequest 之前用 context 设了
// 自己的截止时间（普通探测用 cfg.Timeout，图像探测用更长的 ImageTimeout）。
// 在 client 上再设一个统一 Timeout 会把 2 分钟的图像探测提前掐断。
func newProbeHTTPClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   10 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: time.Second,
			DisableKeepAlives:     true,
		},
	}
}
