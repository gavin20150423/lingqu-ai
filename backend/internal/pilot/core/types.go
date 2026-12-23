package core

type HealthStatus string

const (
	HealthHealthy  HealthStatus = "healthy"
	HealthSuspect  HealthStatus = "suspect"
	HealthDisabled HealthStatus = "disabled"
	HealthProbing  HealthStatus = "probing"
)

type Decision string

const (
	DecisionSelected  Decision = "selected"
	DecisionNoChannel Decision = "no_channel"
)

type Reason string

const (
	ReasonHighestScore      Reason = "highest_score"
	ReasonSticky            Reason = "sticky"
	ReasonCostFirst         Reason = "cost_first"
	ReasonBalanced          Reason = "balanced"
	ReasonCostTieBreak      Reason = "cost_tie_break"
	ReasonTieSpread         Reason = "tie_spread"
	ReasonFallbackDegraded  Reason = "fallback_degraded"
	ReasonFallbackUnhealthy Reason = "fallback_unhealthy"
	ReasonLastResort        Reason = "last_resort"
	ReasonForcedAccount     Reason = "forced_account"
	// ReasonPreferredAccount 表示这次请求直选了组级"优先账号"（软锁）：候选通过
	// 全部硬性门槛且没有未恢复的调度失败。它失败后（DispatchFailureStreak>0）会
	// 自动让位给正常调度，直到 streak 被成功/探测恢复清零。
	ReasonPreferredAccount Reason = "preferred_account"
	ReasonLatencyFallback  Reason = "latency_fallback"
	ReasonExploration      Reason = "exploration"
	// ReasonCanary 表示这次请求是"有界金丝雀"：被隔离的账号在最近一次探测
	// 恢复后，按极小比例分到一次真实请求，用来重新积累真实流量证据。
	ReasonCanary                   Reason = "canary"
	ReasonForcedAccountUnavailable Reason = "forced_account_unavailable"
	ReasonNoDispatchableChannel    Reason = "no_dispatchable_channel"
)

type DispatchStrategy string

const (
	DispatchStrategyStableFirst DispatchStrategy = "stable_first"
	DispatchStrategyCostFirst   DispatchStrategy = "cost_first"
	DispatchStrategyBalanced    DispatchStrategy = "balanced"
)

type CandidateHealthGrade string

const (
	CandidateHealthHealthy   CandidateHealthGrade = "healthy"
	CandidateHealthDegraded  CandidateHealthGrade = "degraded"
	CandidateHealthUnhealthy CandidateHealthGrade = "unhealthy"
)

type ErrorType string

const (
	ErrAuthError          ErrorType = "auth_error"
	ErrQuotaExhausted     ErrorType = "quota_exhausted"
	ErrRateLimited        ErrorType = "rate_limited"
	ErrOverloaded         ErrorType = "overloaded"
	ErrConcurrencyLimited ErrorType = "concurrency_limited"
	ErrTimeout            ErrorType = "timeout"
	ErrNetworkError       ErrorType = "network_error"
	ErrServerError        ErrorType = "server_error"
	ErrModelError         ErrorType = "model_error"
	ErrClientError        ErrorType = "client_error"
	// ErrClientCanceled 表示调用方（客户端）主动断开或取消，不是上游/账号故障。
	// 该类型只用于观测，绝不能影响账号健康、粘性会话或重试预算。
	ErrClientCanceled ErrorType = "client_canceled"
	ErrUnknown        ErrorType = "unknown_error"
)

type ChannelCandidate struct {
	// Request-local, dimensionless. Never stored in a snapshot or billing record.
	purchaseRatio float64
	AccountID     string
	Name          string
	Platform      string
	AccountType   string
	GroupIDs      []string
	ModelPatterns []string
	Enabled       bool
	HealthStatus  HealthStatus
	// ClientType 是账号级的客户端类型标签（对应 subpilot_channel_configs.client_type）。
	// 空串 = 不限，两种客户端都可调度；这是既有账号的默认值。
	ClientType            string
	MaxConcurrency        int
	Inflight              int
	NativePriority        int
	ManualPriority        int
	CostCNYPerOfficialUSD *float64
	Requests24h           int
	SuccessRate24h        float64
	ErrorRate24h          float64
	ConsecutiveFailures   int
	ConsecutiveSlow       int
	// DispatchFailureStreak is an in-memory signal from the dispatch failure
	// overlay. It is deliberately separate from persisted metrics so repeated
	// failures are quarantined immediately, without changing the database.
	DispatchFailureStreak int
	TTFTP50MS             *int
	TTFTP90MS             *int
	LastSuccessAgeMS      *int64
	Metrics5m             WindowMetrics
	Metrics30m            WindowMetrics
	Metrics1h             WindowMetrics
	Metrics24h            WindowMetrics
	ProbeRecoveryReady    bool
	// LastSelectedAgeMS 是"距离上一次被真实调度选中"的毫秒数，由进程内的选择
	// 账本填充（数据库不持久化这个信号）。nil 表示本进程启动以来从未被选中过，
	// 探索轮转把它当成等待最久的候选，用来避免低流量分组里某个账号永远拿不到
	// 真实请求样本。
	LastSelectedAgeMS *int64

	// CooldownUntilMS 是旧版本兼容字段（Unix 毫秒）。当前调度策略不再生成或读取时间冷却。
	// 非空且大于当前时间时，select 会跳过该账号（硬禁用或短冷却）。
	CooldownUntilMS *int64
	// QuotaSuspendedUntilMS 是"配额耗尽挂起"的截止时间（Unix 毫秒，来自
	// subpilot_channel_configs.suspended_until_ms）。非空且大于当前时间时该账号
	// 被硬禁用；到期自动恢复。它同时用于面板展示"挂起至 …"。
	QuotaSuspendedUntilMS *int64
	// LastErrorType 是最近一次失败事件的错误分类，用于 UI 展示与诊断。
	LastErrorType ErrorType
}

type StickyState struct {
	AccountID   string
	UpdatedAtMS int64
}

type SelectPolicy struct {
	ForcedAccountID string
	// PreferredAccountID 是组级"优先账号"（软锁）：候选通过全部硬性门槛且没有
	// 未恢复的调度失败（DispatchFailureStreak == 0）时直选它；否则静默让位给
	// 正常打分调度（含调用方排除 / 冷却 / 并发），天然把失败的请求导去别的账号。
	// 与 ForcedAccountID 并存时 forced 优先，preferred 不生效。每组最多一个。
	PreferredAccountID string
	ForcedFallback     string
	StickyTTLMS        int64
	DispatchStrategy   DispatchStrategy
	OAuthPreference    OAuthPreferenceMode
	// Tuning 是策略偏好的可调参数（质量档宽度、粘滞溢价预算、探索与金丝雀
	// 比例等）。零值代表使用系统默认，见 DispatchTuning / EffectiveTuning。
	// 它允许按分组长相调整调度口味，而不必改代码：小分组可以更保守地探索、
	// 更宽地分散，大分组可以更严格地控制成本。
	Tuning DispatchTuning
}

type OAuthPreferenceMode string

const (
	OAuthPreferenceOff             OAuthPreferenceMode = "off"
	OAuthPreferenceHealthyTiebreak OAuthPreferenceMode = "healthy_tiebreak"
	OAuthPreferencePreferHealthy   OAuthPreferenceMode = "prefer_healthy"
)

// 账号级 / 请求级的客户端类型取值。用于把「仅限 Claude Code 客户端接入」的上游账号
// 与普通账号分流：这类上游对非 CC 请求直接 403，调度过去必然失败。
//
// 语义矩阵（账号标签 × 请求类型）：
//
//	账号标签         CC 请求   非 CC 请求
//	ClientTypeAny     可用      可用     ← 默认，行为与引入该特性前一致
//	ClientTypeClaudeCode 可用   排除
//	ClientTypeNormal  排除      可用
//
// 请求侧为 ClientTypeAny（即调用方没提供）时**不做任何过滤**，三种标签都可用。
const (
	ClientTypeAny        = ""
	ClientTypeClaudeCode = "claude_code"
	ClientTypeNormal     = "normal"
)

type SelectRequest struct {
	PurchaseLookup      PurchaseLookup `json:"-"`
	RequestID           string
	Platform            string
	GroupID             string
	Model               string
	SessionKey          string
	MaxAcceptableTTFTMS int
	// ClientType 是调用方声明的本次请求客户端类型（见 ClientTypeClaudeCode）。
	// 空串表示调用方未提供该信息 —— 此时调度器**不做**客户端类型过滤，保持与
	// 引入本字段之前完全一致的行为。这一点在滚动升级期间很关键：新调度器可能
	// 先上线而旧网关还不发送该字段，不能因此把账号排除掉。
	ClientType         string
	Candidates         []ChannelCandidate
	ExcludedAccountIDs map[string]struct{}
	// LeaseExcludedAccountIDs 是"本次选择中已经抢过 lease 但失败"的账号。它们
	// 并不是调用方排除的，只是在这个请求里已经被试过，所以单独分开，避免把
	// 它记成 caller_excluded 污染诊断。
	LeaseExcludedAccountIDs map[string]struct{}
	// RecoveryTrialAccountIDs 是探测从失败转为成功后等待一次真实请求验证的账号。
	// 这是服务端选择账本生成的一次性半开试探，不允许调用方直接伪造为普通候选。
	RecoveryTrialAccountIDs map[string]struct{}
	Sticky                  *StickyState
	Policy                  SelectPolicy
}

type ScoreComponents struct {
	Stability        float64
	Latency          float64
	CacheAffinity    float64
	NativePriority   float64
	ManualPriority   float64
	OAuthBonus       float64
	CostPenalty      float64
	SwitchingPenalty float64
	InflightPenalty  float64
	HealthPenalty    float64
}

type ScoreBreakdown struct {
	AccountID  string
	Total      float64
	Components ScoreComponents
}

type SelectDetails struct {
	Purchases       map[string]TokenPurchase `json:"-"`
	SkippedByReason map[string]int
	Scores          []ScoreBreakdown
	HealthGrades    map[string]CandidateHealthGrade
	// ExcludedAccounts 记录每个"硬条件合格、但没进入评分环节"的账号及其原因，
	// 例如 caller_excluded / lease_unavailable / concurrency_full / probing /
	// awaiting_probe_recovery / awaiting_real_request_proof。SkippedByReason 只有
	// 聚合计数，看板因此答不出"那个最便宜的账号为什么没被选中"；这份逐账号映射
	// 就是那个答案。
	ExcludedAccounts map[string]string
}

type SelectResult struct {
	Decision     Decision
	Reason       Reason
	AccountID    string
	HealthStatus HealthStatus
	Details      SelectDetails
}

type ErrorInput struct {
	StatusCode int
	Message    string
	Code       string
	// Cause 是这条错误背后的原始 Go error，可选。
	//
	// 为什么要传它：Message 在大多数调用点上只是 err.Error() 的字符串副本，
	// 而字符串会丢掉错误类型——包装过的错误、自定义错误、以及措辞随版本变化
	// 的上游文案都只能靠 contains 猜。凡是手上已经有 error 对象的调用点（例如
	// 探测的传输层失败）都应该把 Cause 一起带上，ClassifyError 会先用
	// errors.Is / errors.As 做结构化判定，再用文案兜底。
	Cause error
}

// WindowMetrics 表示某个时间窗口内的请求分布。
// Failed 包含明确失败；DegradedSuccesses 表示成功但体验较差的请求。
// SevereSlowSuccesses 是成功但已经接近客户端超时体验的超长请求。
type WindowMetrics struct {
	Requests            int
	Successes           int
	Failures            int
	DegradedSuccesses   int
	SevereSlowSuccesses int
}
