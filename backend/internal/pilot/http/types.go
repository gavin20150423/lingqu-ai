package httpapi

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	"github.com/Wei-Shaw/sub2api/internal/pilot/runtime"
)

const (
	defaultLeaseTTLMS          = 60_000
	defaultStickyTTLMS         = 86_400_000
	defaultMaxAcceptableTTFTMS = 2500
)

type SnapshotQuery struct {
	APIKeyID string
	Platform string
	GroupID  string
	Model    string
}

type ChannelSnapshot struct {
	GroupID          string
	GroupName        string
	DispatchDisabled bool
	OAuthPreference  core.OAuthPreferenceMode
	GroupConfig      GroupConfigDTO
	Candidates       []core.ChannelCandidate
}

type SnapshotProvider interface {
	Snapshot(context.Context, SnapshotQuery) (ChannelSnapshot, error)
}

type SnapshotStatusProvider interface {
	SnapshotStatus() SnapshotStatusDTO
}

type SnapshotConfigUpdater interface {
	ApplyGroupConfig(GroupConfigDTO)
	ApplyRuntimeConfig(RuntimeConfigDTO)
	ApplyChannelScheduling(accountID string, enabled bool)
}

type SnapshotQuotaUpdater interface {
	ApplyChannelQuota(accountID string, blocked bool)
}

type SnapshotStatusDTO struct {
	Ready         bool      `json:"ready"`
	RefreshedAt   time.Time `json:"refreshed_at"`
	GroupCount    int       `json:"group_count"`
	LastError     string    `json:"last_error,omitempty"`
	Stale         bool      `json:"stale"`
	AgeSeconds    int64     `json:"age_seconds"`
	ExpiresAt     time.Time `json:"expires_at"`
	MaxAgeSeconds int64     `json:"max_age_seconds"`
}

type RuntimeStore interface {
	runtime.Store
}

type EventType string

const (
	EventSelected EventType = "selected"
	EventSuccess  EventType = "success"
	EventFailure  EventType = "failure"
	EventReleased EventType = "released"
)

type DispatchEvent struct {
	Type            EventType      `json:"type"`
	RequestID       string         `json:"request_id"`
	APIKeyID        string         `json:"api_key_id,omitempty"`
	AccountID       string         `json:"account_id"`
	Platform        string         `json:"platform"`
	GroupID         string         `json:"group_id"`
	Model           string         `json:"model"`
	SessionKey      string         `json:"session_key,omitempty"`
	LeaseID         string         `json:"lease_id"`
	LatencyMS       int            `json:"latency_ms,omitempty"`
	FirstTokenMS    int            `json:"first_token_ms,omitempty"`
	RequestType     string         `json:"request_type,omitempty"`
	Stream          *bool          `json:"stream,omitempty"`
	OfficialUSDUsed float64        `json:"official_usd_used,omitempty"`
	StatusCode      int            `json:"status_code,omitempty"`
	ErrorCode       string         `json:"error_code,omitempty"`
	ErrorText       string         `json:"error_message,omitempty"`
	ErrorType       core.ErrorType `json:"error_type,omitempty"`
	SelectionReason string         `json:"selection_reason,omitempty"`
	OccurredAt      time.Time      `json:"occurred_at"`
}

type EventSink interface {
	Publish(context.Context, DispatchEvent) error
}

type AdminStore interface {
	GetGroupConfig(context.Context, string) (GroupConfigDTO, error)
	SaveGroupConfig(context.Context, GroupConfigDTO) error
	CreateDynamicGroup(context.Context, DynamicGroupInput) (DynamicGroupDTO, error)
	UpdateDynamicGroup(context.Context, string, DynamicGroupInput) (DynamicGroupDTO, error)
	GetChannelConfig(context.Context, string) (ChannelConfigDTO, error)
	SaveChannelConfig(context.Context, ChannelConfigDTO) error
	SetChannelScheduling(context.Context, string, bool) error
	// SetChannelQuotaSuspension 持久化"配额耗尽挂起"截止时间（Unix 毫秒）。
	// 由调度失败上报里识别为配额耗尽时调用，让挂起跨重启、并在面板可见。
	SetChannelQuotaSuspension(context.Context, string, int64) error
	SetChannelDynamicGroupEnabled(context.Context, string, bool) error
	GetRuntimeConfig(context.Context) (RuntimeConfigDTO, error)
	SaveRuntimeConfig(context.Context, RuntimeConfigDTO) error
	DashboardSummary(context.Context) (DashboardSummaryDTO, error)
	DashboardData(context.Context) (DashboardDataDTO, error)
	DashboardGroupTimelines(context.Context, string) (DashboardGroupTimelinesDTO, error)
	ChannelBalanceOverview(context.Context) (ChannelBalanceOverviewDTO, error)
	SaveChannelBalanceSettings(context.Context, ChannelBalanceSettingsDTO) error
	CreateChannelBalanceAccount(context.Context, ChannelBalanceAccountDTO) (ChannelBalanceAccountDTO, error)
	GetChannelBalanceAccount(context.Context, int64) (ChannelBalanceAccountDTO, error)
	UpdateChannelBalanceAccount(context.Context, int64, ChannelBalanceAccountDTO) (ChannelBalanceAccountDTO, error)
	DeleteChannelBalanceAccount(context.Context, int64) error
	UpdateChannelBalance(context.Context, int64, float64, string, int64) (ChannelBalanceAccountDTO, error)
	GetNotificationConfig(context.Context) (NotificationConfigDTO, error)
	SaveNotificationConfig(context.Context, NotificationConfigDTO) error
	MarkChannelBalanceAlertSent(context.Context, int64, int64) error
	SaveUpstreamCostSyncSettings(context.Context, UpstreamCostSyncSettingsDTO) error
	RecordUpstreamCostSyncResult(context.Context, int64, bool, string, int64) error
	ListCostSyncSourceAccounts(context.Context) ([]CostSyncSourceAccountDTO, error)
	CostManagementOverview(context.Context) (CostManagementOverviewDTO, error)
	SaveCostManagementSettings(context.Context, CostManagementSettingsDTO) error
	RecordCostSyncSnapshot(context.Context, CostManagementAccountDTO, bool, bool) error
	DeleteCostSyncSnapshot(context.Context, int64, string) error
	ListRecentCostSyncHistory(context.Context, CostManagementHistoryQueryDTO) ([]CostManagementHistoryDTO, error)
	DailyProfitIncome(context.Context, DailyProfitQueryDTO) (DailyProfitIncomeDTO, error)
}

// VideoPriceMonitorStore keeps monitor configuration and observations separate
// from the broader AdminStore contract.
type VideoPriceMonitorStore interface {
	GetVideoPriceMonitorSettings(context.Context) (VideoPriceMonitorSettingsDTO, error)
	SaveVideoPriceMonitorSettings(context.Context, VideoPriceMonitorSettingsDTO) error
	ListVideoPriceMonitorSources(context.Context) ([]VideoPriceMonitorSourceDTO, error)
	GetVideoPriceMonitorState(context.Context) ([]VideoPriceMonitorItemDTO, error)
	SaveVideoPriceMonitorState(context.Context, []VideoPriceMonitorItemDTO) error
	ApplyVideoPriceMonitorMutations(context.Context, []VideoPriceMonitorMutationDTO) error
	GetVideoPriceMonitorHistory(context.Context) ([]VideoPriceMonitorHistoryDTO, error)
	SaveVideoPriceMonitorHistory(context.Context, []VideoPriceMonitorHistoryDTO) error
}

// DecisionStore persists the dispatch decision trail used by the operations
// dashboard. The server writes through this interface asynchronously so the
// dispatch selection path stays memory-only and low latency.
type DecisionStore interface {
	LoadDispatchDecisions(context.Context, time.Time, int) ([]DashboardDecisionDTO, error)
	SaveDispatchDecision(context.Context, DashboardDecisionDTO) error
	UpdateDispatchDecisionOutcome(context.Context, string, string, string, int, time.Time) error
}

type ManualProbeResultDTO struct {
	AccountID    string `json:"accountId"`
	GroupID      string `json:"groupId,omitempty"`
	Platform     string `json:"platform"`
	Model        string `json:"model"`
	Success      bool   `json:"success"`
	StatusCode   int    `json:"statusCode,omitempty"`
	ErrorType    string `json:"errorType,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
	LatencyMS    int64  `json:"latencyMs"`
	ProbedAt     string `json:"probedAt"`
}

type ManualProbeFunc func(context.Context, string) (ManualProbeResultDTO, error)

type DynamicGroupInput struct {
	Name                     string   `json:"name"`
	Platform                 string   `json:"platform"`
	RateMultiplier           float64  `json:"rateMultiplier"`
	AutoAssignAccountsByRate bool     `json:"autoAssignAccountsByRate"`
	AutoAssignMaxRate        *float64 `json:"autoAssignMaxRate,omitempty"`
}

type DynamicGroupDTO struct {
	ID                       string   `json:"id"`
	Name                     string   `json:"name"`
	Platform                 string   `json:"platform"`
	RateMultiplier           float64  `json:"rateMultiplier"`
	AutoAssignAccountsByRate bool     `json:"autoAssignAccountsByRate"`
	AutoAssignMaxRate        *float64 `json:"autoAssignMaxRate,omitempty"`
}

type RuntimeConfigDTO struct {
	DispatchEnabled            bool   `json:"dispatchEnabled"`
	DispatchOAuthPreference    string `json:"dispatchOAuthPreference"`
	DispatchFailOpen           bool   `json:"dispatchFailOpen"`
	DispatchSelectTimeoutMS    int    `json:"dispatchSelectTimeoutMs"`
	DispatchAutoBypassFailures int    `json:"dispatchAutoBypassFailures"`
	DispatchAutoRecover        bool   `json:"dispatchAutoRecover"`
	ProbeEnabled               bool   `json:"probeEnabled"`
	ProbeIntervalSeconds       int    `json:"probeIntervalSeconds"`
	ProbeImageIntervalSeconds  int    `json:"probeImageIntervalSeconds"`
	ProbeJitterSeconds         int    `json:"probeJitterSeconds"`
	ProbeMaxConcurrentAccounts int    `json:"probeMaxConcurrentAccounts"`
	ProbeTimeoutSeconds        int    `json:"probeTimeoutSeconds"`
	ProbeRetryCount            int    `json:"probeRetryCount"`
	AlertMergeWindowMinutes    int    `json:"alertMergeWindowMinutes"`
	DataRetentionDays          int    `json:"dataRetentionDays"`
}

type BackgroundTaskStatusDTO struct {
	Task      string `json:"task"`
	Label     string `json:"label"`
	LastRunAt int64  `json:"lastRunAt"`
	Success   bool   `json:"success"`
	Message   string `json:"message,omitempty"`
}

type StorageUsageDTO struct {
	Category string `json:"category"`
	Label    string `json:"label"`
	Bytes    int64  `json:"bytes"`
	Rows     int64  `json:"rows"`
}

type SystemDiagnosticsDTO struct {
	LastBalanceSyncAt int64                     `json:"lastBalanceSyncAt"`
	LastCostSyncAt    int64                     `json:"lastCostSyncAt"`
	LastProbeAt       int64                     `json:"lastProbeAt"`
	LatestFailure     string                    `json:"latestFailure,omitempty"`
	Tasks             []BackgroundTaskStatusDTO `json:"tasks"`
	Storage           []StorageUsageDTO         `json:"storage"`
	// DecisionLog 是调度决策日志自身的落库健康度。决策落库是尽力而为的后台写入，
	// 失败不会打断调度，但"最近决策"会退化成只有内存里的那一份，必须能被看到。
	DecisionLog *DecisionLogDiagnosticsDTO `json:"decisionLog,omitempty"`
}

// DecisionLogDiagnosticsDTO 暴露决策日志的内存水位和落库失败情况。
type DecisionLogDiagnosticsDTO struct {
	// InMemory 是当前内存里保留的决策条数。
	InMemory             int    `json:"inMemory"`
	PersistFailures      uint64 `json:"persistFailures"`
	LastPersistFailure   string `json:"lastPersistFailure,omitempty"`
	LastPersistFailureAt string `json:"lastPersistFailureAt,omitempty"`
	RestoreFailure       string `json:"restoreFailure,omitempty"`
	RestoreFailureAt     string `json:"restoreFailureAt,omitempty"`
}

type GroupConfigDTO struct {
	GroupID                    string `json:"group_id"`
	Enabled                    bool   `json:"enabled"`
	ForcedAccountID            string `json:"forced_account_id,omitempty"`
	PreferredAccountID         string `json:"preferred_account_id,omitempty"`
	ForcedFallback             string `json:"forced_fallback,omitempty"`
	StickyTTLMS                int64  `json:"sticky_ttl_ms,omitempty"`
	MaxAcceptableTTFTMS        int    `json:"max_acceptable_ttft_ms,omitempty"`
	ProbeIntervalSeconds       int    `json:"probe_interval_seconds,omitempty"`
	DispatchStrategy           string `json:"dispatch_strategy,omitempty"`
	IncludeNonStreamUsage      bool   `json:"include_non_stream_usage"`
	DispatchMaxAttempts        int    `json:"dispatch_max_attempts,omitempty"`
	DispatchRetryBudgetMS      int64  `json:"dispatch_retry_budget_ms,omitempty"`
	DispatchImageRetryBudgetMS int64  `json:"dispatch_image_retry_budget_ms,omitempty"`
	DispatchAdaptiveTimeout    bool   `json:"dispatch_adaptive_timeout"`
	// dispatchAdaptiveTimeoutConfigured distinguishes an explicit false from a
	// legacy group that predates adaptive timeout settings. It is intentionally
	// not serialized; storage loaders set it from the presence of the policy key.
	DispatchAdaptiveTimeoutConfigured bool                     `json:"-"`
	DispatchAdaptiveTimeoutMinMS      int64                    `json:"dispatch_adaptive_timeout_min_ms,omitempty"`
	DispatchAdaptiveTimeoutMaxMS      int64                    `json:"dispatch_adaptive_timeout_max_ms,omitempty"`
	DispatchAdaptiveTimeoutFactor     float64                  `json:"dispatch_adaptive_timeout_factor,omitempty"`
	DispatchModelPolicies             []DispatchModelPolicyDTO `json:"dispatch_model_policies,omitempty"`
	// DispatchTuning 是分组的调度口味覆盖。字段全部是指针：null / 缺省表示
	// "用系统默认"，这样"没调过"和"显式调成 0"不会混淆，存储里也只会留下
	// 真正被显式设置过的旋钮。
	DispatchTuning *DispatchTuningDTO `json:"dispatch_tuning,omitempty"`
}

type DispatchModelPolicyDTO struct {
	Pattern       string `json:"pattern"`
	MaxAttempts   int    `json:"max_attempts,omitempty"`
	RetryBudgetMS int64  `json:"retry_budget_ms,omitempty"`
}

// DispatchTuningDTO 暴露的是"策略口味"，不是健康判定口径。默认（全为 null）
// 与代码常量完全一致，所以不配置的分组行为不会因为这次改动发生任何变化。
//
// 常见调法：
//   - 更在意缓存、能接受偶尔切号：把 UnobservedExplorationModulo 调到 32~64，
//     StickyMaxRelativePremium 放宽到 0.8。
//   - 更在意成本、宁可多切号：把 UnobservedExplorationModulo 调到 8，
//     StickyMaxRelativePremium 收到 0.2，StickyMaxAbsolutePremium 收到 0.01。
//   - 想让同价账号更均匀分担：把 TieSpreadQualityGap 调大（如 40）。
type DispatchTuningDTO struct {
	StableFirstCostTieQualityGap       *float64 `json:"stable_first_cost_tie_quality_gap,omitempty"`
	BalancedCostQualityGap             *float64 `json:"balanced_cost_quality_gap,omitempty"`
	CostFirstDegradedQualityGap        *float64 `json:"cost_first_degraded_quality_gap,omitempty"`
	DegradedFallbackQualityGap         *float64 `json:"degraded_fallback_quality_gap,omitempty"`
	CostFirstBandRelativeTolerance     *float64 `json:"cost_first_band_relative_tolerance,omitempty"`
	CostFirstBandQualityGap            *float64 `json:"cost_first_band_quality_gap,omitempty"`
	TieSpreadQualityGap                *float64 `json:"tie_spread_quality_gap,omitempty"`
	OAuthPreferenceQualityGap          *float64 `json:"oauth_preference_quality_gap,omitempty"`
	StickyMaxAbsolutePremium           *float64 `json:"sticky_max_absolute_premium,omitempty"`
	StickyMaxRelativePremium           *float64 `json:"sticky_max_relative_premium,omitempty"`
	UnobservedExplorationModulo        *int     `json:"unobserved_exploration_modulo,omitempty"`
	UnobservedExplorationStarvedModulo *int     `json:"unobserved_exploration_starved_modulo,omitempty"`
	UnobservedExplorationStarvedWaitMS *int64   `json:"unobserved_exploration_starved_wait_ms,omitempty"`
	QuarantinedCanaryModulo            *int     `json:"quarantined_canary_modulo,omitempty"`
	QuarantinedCanaryStarvedModulo     *int     `json:"quarantined_canary_starved_modulo,omitempty"`
}

type ChannelConfigDTO struct {
	AccountID             string   `json:"account_id"`
	Enabled               bool     `json:"enabled"`
	ManualPriority        int      `json:"manual_priority"`
	MaxConcurrency        int      `json:"max_concurrency"`
	CostCNYPerOfficialUSD *float64 `json:"cost_cny_per_official_usd,omitempty"`
	ProbeIntervalSeconds  int      `json:"probe_interval_seconds,omitempty"`
	ProbeModel            string   `json:"probe_model,omitempty"`
	ProbePrompt           string   `json:"probe_prompt,omitempty"`
	ProbeAsClaudeCode     bool     `json:"probe_as_claude_code"`
	// ClientType 是账号级客户端类型标签：'' 不限 / 'claude_code' 仅 CC / 'normal' 仅非 CC。
	// 用于把只接受 Claude Code 请求的上游账号与普通账号分流（见 core.ClientTypeAny）。
	ClientType          string `json:"client_type,omitempty"`
	DynamicGroupEnabled bool   `json:"dynamic_group_enabled"`
}

type DashboardSummaryDTO struct {
	TotalChannels    int `json:"total_channels"`
	HealthyChannels  int `json:"healthy_channels"`
	SuspectChannels  int `json:"suspect_channels,omitempty"`
	DisabledChannels int `json:"disabled_channels,omitempty"`
	Inflight         int `json:"inflight"`
	RecentFailures   int `json:"recent_failures,omitempty"`
}

type DashboardDataDTO struct {
	Groups          []DashboardGroupDTO    `json:"groups"`
	Providers       []string               `json:"providers"`
	Channels        []DashboardChannelDTO  `json:"channels"`
	Runtime         RuntimeConfigDTO       `json:"runtime"`
	RecentDecisions []DashboardDecisionDTO `json:"recentDecisions"`
	UpdatedAt       string                 `json:"updatedAt"`
	HealthDataStale bool                   `json:"healthDataStale,omitempty"`
}

type DashboardGroupTimelinesDTO struct {
	GroupID   string                        `json:"groupId"`
	Channels  []DashboardChannelTimelineDTO `json:"channels"`
	UpdatedAt string                        `json:"updatedAt"`
}

type DashboardChannelTimelineDTO struct {
	AccountID     string                      `json:"accountId"`
	Loaded        bool                        `json:"loaded"`
	TTFTMS        *int                        `json:"ttftMs"`
	PingMS        *int                        `json:"pingMs"`
	ProbeLogs     []DashboardProbeLogDTO      `json:"probeLogs"`
	Timeline      []DashboardTimelinePointDTO `json:"timeline"`
	UsageTimeline []DashboardTimelinePointDTO `json:"usageTimeline"`
	ProbeTimeline []DashboardTimelinePointDTO `json:"probeTimeline"`
}

type ChannelBalanceAccountDTO struct {
	ID                  int64   `json:"id"`
	Name                string  `json:"name"`
	Type                string  `json:"type"`
	BaseURL             string  `json:"base_url"`
	RechargeURL         string  `json:"recharge_url"`
	Key                 string  `json:"key,omitempty"`
	UpstreamUserID      int64   `json:"upstream_user_id"`
	Enabled             bool    `json:"enabled"`
	Balance             float64 `json:"balance"`
	BalanceExchangeRate float64 `json:"balance_exchange_rate"`
	ConvertedBalance    float64 `json:"converted_balance"`
	Unit                string  `json:"unit"`
	BalanceUpdatedTime  int64   `json:"balance_updated_time"`
	Threshold           float64 `json:"threshold"`
	AlertEnabled        bool    `json:"alert_enabled"`
	AlertCooldownHours  int     `json:"alert_cooldown_hours"`
	LastAlertTime       int64   `json:"last_alert_time"`
	ContactChannel      string  `json:"contact_channel"`
	ContactInfo         string  `json:"contact_info"`
	Remark              string  `json:"remark"`
	BillingIdentity     string  `json:"billing_identity,omitempty"`
	Sub2APIEmail        string  `json:"sub2api_email,omitempty"`
	Sub2APIPassword     string  `json:"sub2api_password,omitempty"`
	RechargeMultiplier  float64 `json:"recharge_multiplier"`
	CostSyncEnabled     bool    `json:"cost_sync_enabled"`
	CostSyncLocked      bool    `json:"cost_sync_locked"`
	CostSyncLastTime    int64   `json:"cost_sync_last_time"`
	CostSyncLastSuccess bool    `json:"cost_sync_last_success"`
	CostSyncLastMessage string  `json:"cost_sync_last_message"`
	CreatedAt           string  `json:"created_at"`
	UpdatedAt           string  `json:"updated_at"`
	HasKey              bool    `json:"has_key"`
	HasSub2APIPassword  bool    `json:"has_sub2api_password"`
	LowBalance          bool    `json:"low_balance"`
}

type ChannelBalanceSummaryDTO struct {
	Total           int   `json:"total"`
	Monitored       int   `json:"monitored"`
	LowBalance      int   `json:"low_balance"`
	AlertEnabled    int   `json:"alert_enabled"`
	LastRefreshTime int64 `json:"last_refresh_time"`
}

type ChannelBalanceSettingsDTO struct {
	AutoRefreshMinutes      int `json:"auto_refresh_minutes"`
	CostSyncIntervalMinutes int `json:"cost_sync_interval_minutes"`
}

type ChannelBalanceOverviewDTO struct {
	Summary  ChannelBalanceSummaryDTO   `json:"summary"`
	Settings ChannelBalanceSettingsDTO  `json:"settings"`
	Items    []ChannelBalanceAccountDTO `json:"items"`
}

type ChannelBalanceRefreshResultDTO struct {
	Skipped             bool    `json:"skipped,omitempty"`
	ID                  int64   `json:"id"`
	Success             bool    `json:"success"`
	Message             string  `json:"message,omitempty"`
	Balance             float64 `json:"balance,omitempty"`
	ConvertedBalance    float64 `json:"converted_balance,omitempty"`
	Unit                string  `json:"unit,omitempty"`
	LowBalanceAlertSent bool    `json:"low_balance_alert_sent,omitempty"`
	AlertMessage        string  `json:"alert_message,omitempty"`
}

type UpstreamCostSyncSettingsDTO struct {
	IntervalMinutes int `json:"interval_minutes"`
}

type VideoPriceMonitorSettingsDTO struct {
	Enabled         bool `json:"enabled"`
	IntervalMinutes int  `json:"interval_minutes"`
	AlertEnabled    bool `json:"alert_enabled"`
}

type VideoPriceMonitorSourceDTO struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	AccountID        string            `json:"account_id"`
	AccountName      string            `json:"account_name"`
	Platform         string            `json:"platform"`
	Endpoint         string            `json:"-"`
	Token            string            `json:"-"`
	Protocol         string            `json:"-"`
	Model            string            `json:"model"`
	UpstreamModel    string            `json:"upstream_model"`
	Resolution       string            `json:"resolution"`
	BillingUnit      string            `json:"billing_unit"`
	LocalPrice       float64           `json:"local_price"`
	LocalCurrency    string            `json:"-"`
	LocalConfigured  bool              `json:"-"`
	MarkupMultiplier float64           `json:"markup_multiplier"`
	MultiplierSource string            `json:"multiplier_source"`
	GroupID          string            `json:"group_id"`
	GroupName        string            `json:"group_name"`
	ModelMapping     map[string]string `json:"-"`
}

type VideoPriceMonitorItemDTO struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	AccountID           string  `json:"account_id"`
	AccountName         string  `json:"account_name"`
	GroupID             string  `json:"group_id"`
	GroupName           string  `json:"group_name"`
	Platform            string  `json:"platform"`
	Model               string  `json:"model"`
	UpstreamModel       string  `json:"upstream_model"`
	Resolution          string  `json:"resolution"`
	BillingUnit         string  `json:"billing_unit"`
	Currency            string  `json:"currency"`
	LocalCurrency       string  `json:"local_currency"`
	LocalPrice          float64 `json:"local_price"`
	UpstreamPrice       float64 `json:"upstream_price"`
	PreviousPrice       float64 `json:"previous_price"`
	ChangePercent       float64 `json:"change_percent"`
	Status              string  `json:"status"`
	Message             string  `json:"message"`
	LastCheckedAt       int64   `json:"last_checked_at"`
	LastNotifiedPrice   float64 `json:"last_notified_price"`
	MarkupMultiplier    float64 `json:"markup_multiplier"`
	MultiplierSource    string  `json:"multiplier_source"`
	AutoUpdated         bool    `json:"auto_updated"`
	ReferenceImageCount *int    `json:"reference_image_count"`
	ReferenceVideoCount *int    `json:"reference_video_count"`
	ReferenceAudioCount *int    `json:"reference_audio_count"`
	Description         string  `json:"description"`
}

type VideoPriceMonitorMutationDTO struct {
	Type          string
	AccountID     string
	Model         string
	UpstreamModel string
	Resolution    string
	BillingUnit   string
	LocalPrice    float64
}

type VideoPriceMonitorHistoryDTO struct {
	ID               string  `json:"id"`
	Type             string  `json:"type"`
	AccountID        string  `json:"account_id"`
	AccountName      string  `json:"account_name"`
	Model            string  `json:"model"`
	UpstreamModel    string  `json:"upstream_model"`
	Resolution       string  `json:"resolution"`
	BillingUnit      string  `json:"billing_unit"`
	Currency         string  `json:"currency"`
	LocalCurrency    string  `json:"local_currency"`
	PreviousUpstream float64 `json:"previous_upstream_price"`
	CurrentUpstream  float64 `json:"current_upstream_price"`
	PreviousLocal    float64 `json:"previous_local_price"`
	CurrentLocal     float64 `json:"current_local_price"`
	MarkupMultiplier float64 `json:"markup_multiplier"`
	Message          string  `json:"message"`
	CreatedAt        int64   `json:"created_at"`
}

type VideoPriceMonitorOverviewDTO struct {
	Settings  VideoPriceMonitorSettingsDTO  `json:"settings"`
	Items     []VideoPriceMonitorItemDTO    `json:"items"`
	History   []VideoPriceMonitorHistoryDTO `json:"history"`
	UpdatedAt string                        `json:"updated_at"`
}

type UpstreamCostSyncResultDTO struct {
	BalanceAccountID    int64    `json:"balance_account_id"`
	BalanceAccountName  string   `json:"balance_account_name,omitempty"`
	AccountID           string   `json:"account_id,omitempty"`
	AccountName         string   `json:"account_name,omitempty"`
	APIKeyFingerprint   string   `json:"api_key_fingerprint,omitempty"`
	BaseURL             string   `json:"base_url,omitempty"`
	UpstreamType        string   `json:"upstream_type,omitempty"`
	Success             bool     `json:"success"`
	Message             string   `json:"message,omitempty"`
	GroupID             string   `json:"group_id,omitempty"`
	GroupName           string   `json:"group_name,omitempty"`
	GroupMultiplier     float64  `json:"group_multiplier,omitempty"`
	NormalMultiplier    *float64 `json:"normal_multiplier,omitempty"`
	DedicatedMultiplier *float64 `json:"dedicated_multiplier,omitempty"`
	MultiplierSource    string   `json:"multiplier_source,omitempty"`
	RechargeMultiplier  float64  `json:"recharge_multiplier,omitempty"`
	OldCost             float64  `json:"old_cost,omitempty"`
	NewCost             float64  `json:"new_cost,omitempty"`
	Updated             bool     `json:"updated"`
	Locked              bool     `json:"locked,omitempty"`
}

type CostSyncSourceAccountDTO struct {
	AccountID             string   `json:"account_id"`
	AccountName           string   `json:"account_name"`
	Platform              string   `json:"platform"`
	BaseURL               string   `json:"base_url"`
	APIKey                string   `json:"api_key"`
	ProbeModel            string   `json:"probe_model,omitempty"`
	CostCNYPerOfficialUSD *float64 `json:"cost_cny_per_official_usd,omitempty"`
}

type CostManagementSettingsDTO struct {
	IntervalMinutes       int  `json:"interval_minutes"`
	AlertEnabled          bool `json:"alert_enabled"`
	AlertThresholdPercent int  `json:"alert_threshold_percent"`
}

type CostManagementOverviewDTO struct {
	Settings      CostManagementSettingsDTO     `json:"settings"`
	Upstreams     []CostManagementUpstreamDTO   `json:"upstreams"`
	RecentChanges []CostManagementHistoryDTO    `json:"recent_changes"`
	CacheGroups   []CostManagementCacheGroupDTO `json:"cache_groups"`
	UpdatedAt     string                        `json:"updated_at"`
}

// CostManagementCacheGroupDTO contains cache telemetry derived from the
// project's own usage_logs. It is supplementary to cost synchronization.
type CostManagementCacheGroupDTO struct {
	GroupID                  string                        `json:"group_id"`
	GroupName                string                        `json:"group_name"`
	Requests24h              int                           `json:"requests_24h"`
	RequestsToday            int                           `json:"requests_today"`
	CacheHits24h             int                           `json:"cache_hits_24h"`
	CacheHitsToday           int                           `json:"cache_hits_today"`
	InputTokens24h           int64                         `json:"input_tokens_24h"`
	InputTokensToday         int64                         `json:"input_tokens_today"`
	OutputTokens24h          int64                         `json:"output_tokens_24h"`
	OutputTokensToday        int64                         `json:"output_tokens_today"`
	CacheCreationTokens24h   int64                         `json:"cache_creation_tokens_24h"`
	CacheCreationTokensToday int64                         `json:"cache_creation_tokens_today"`
	ReadTokens24h            int64                         `json:"read_tokens_24h"`
	ReadTokensToday          int64                         `json:"read_tokens_today"`
	CacheHitRate24h          float64                       `json:"cache_hit_rate_24h"`
	CacheHitRateToday        float64                       `json:"cache_hit_rate_today"`
	MaxCacheHitRate24h       float64                       `json:"max_cache_hit_rate_24h"`
	MinCacheHitRate24h       float64                       `json:"min_cache_hit_rate_24h"`
	MaxCacheHitRateToday     float64                       `json:"max_cache_hit_rate_today"`
	MinCacheHitRateToday     float64                       `json:"min_cache_hit_rate_today"`
	MaxReadTokens24h         int64                         `json:"max_read_tokens_24h"`
	MinReadTokens24h         int64                         `json:"min_read_tokens_24h"`
	AvgReadTokens24h         float64                       `json:"avg_read_tokens_24h"`
	MaxReadTokensToday       int64                         `json:"max_read_tokens_today"`
	MinReadTokensToday       int64                         `json:"min_read_tokens_today"`
	AvgReadTokensToday       float64                       `json:"avg_read_tokens_today"`
	Hourly                   []CostManagementCachePointDTO `json:"hourly"`
}

type CostManagementCachePointDTO struct {
	At                  string  `json:"at"`
	Requests            int     `json:"requests"`
	CacheHits           int     `json:"cache_hits"`
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	ReadTokens          int64   `json:"read_tokens"`
	CacheHitRate        float64 `json:"cache_hit_rate"`
	MaxReadTokens       int64   `json:"max_read_tokens"`
	MinReadTokens       int64   `json:"min_read_tokens"`
	AvgReadTokens       float64 `json:"avg_read_tokens"`
}

type CostManagementUpstreamDTO struct {
	BalanceAccountID   int64                      `json:"balance_account_id"`
	BalanceAccountName string                     `json:"balance_account_name"`
	UpstreamType       string                     `json:"upstream_type"`
	BaseURL            string                     `json:"base_url"`
	RechargeMultiplier float64                    `json:"recharge_multiplier"`
	Accounts           []CostManagementAccountDTO `json:"accounts"`
}

type CostManagementAccountDTO struct {
	BalanceAccountID    int64    `json:"balance_account_id"`
	BalanceAccountName  string   `json:"balance_account_name"`
	UpstreamType        string   `json:"upstream_type"`
	BaseURL             string   `json:"base_url"`
	AccountID           string   `json:"account_id"`
	AccountName         string   `json:"account_name"`
	APIKeyFingerprint   string   `json:"api_key_fingerprint"`
	GroupID             string   `json:"group_id"`
	GroupName           string   `json:"group_name"`
	NormalMultiplier    *float64 `json:"normal_multiplier,omitempty"`
	DedicatedMultiplier *float64 `json:"dedicated_multiplier,omitempty"`
	EffectiveMultiplier float64  `json:"effective_multiplier"`
	MultiplierSource    string   `json:"multiplier_source"`
	RechargeMultiplier  float64  `json:"recharge_multiplier"`
	CalculatedCost      float64  `json:"calculated_cost"`
	PreviousCost        float64  `json:"previous_cost"`
	CurrentConfigCost   float64  `json:"current_config_cost"`
	ChangePercent       float64  `json:"change_percent"`
	Status              string   `json:"status"`
	Message             string   `json:"message"`
	Locked              bool     `json:"locked"`
	LastSyncTime        int64    `json:"last_sync_time"`
}

type CostManagementHistoryDTO struct {
	ID                  int64    `json:"id,omitempty"`
	BalanceAccountID    int64    `json:"balance_account_id"`
	BalanceAccountName  string   `json:"balance_account_name"`
	UpstreamType        string   `json:"upstream_type"`
	BaseURL             string   `json:"base_url"`
	AccountID           string   `json:"account_id"`
	AccountName         string   `json:"account_name"`
	APIKeyFingerprint   string   `json:"api_key_fingerprint"`
	GroupID             string   `json:"group_id"`
	GroupName           string   `json:"group_name"`
	NormalMultiplier    *float64 `json:"normal_multiplier,omitempty"`
	DedicatedMultiplier *float64 `json:"dedicated_multiplier,omitempty"`
	EffectiveMultiplier float64  `json:"effective_multiplier"`
	MultiplierSource    string   `json:"multiplier_source"`
	RechargeMultiplier  float64  `json:"recharge_multiplier"`
	CalculatedCost      float64  `json:"calculated_cost"`
	PreviousCost        float64  `json:"previous_cost"`
	CurrentConfigCost   float64  `json:"current_config_cost"`
	ChangePercent       float64  `json:"change_percent"`
	Status              string   `json:"status"`
	Message             string   `json:"message"`
	Locked              bool     `json:"locked"`
	Success             bool     `json:"success"`
	Notified            bool     `json:"notified"`
	SyncTime            int64    `json:"sync_time"`
	CreatedAt           string   `json:"created_at"`
}

type CostManagementHistoryQueryDTO struct {
	BalanceAccountID int64
	AccountID        string
	Limit            int
}

type DailyProfitQueryDTO struct {
	Date     string `json:"date"`
	Timezone string `json:"timezone"`
}

type DailyProfitOverviewDTO struct {
	Date              string                       `json:"date"`
	Timezone          string                       `json:"timezone"`
	StartAt           string                       `json:"start_at"`
	EndAt             string                       `json:"end_at"`
	Complete          bool                         `json:"complete"`
	Summary           DailyProfitSummaryDTO        `json:"summary"`
	Income            DailyProfitIncomeDTO         `json:"income"`
	UpstreamCosts     []DailyProfitUpstreamCostDTO `json:"upstream_costs"`
	Warnings          []string                     `json:"warnings"`
	UpdatedAt         string                       `json:"updated_at"`
	AggregationStatus string                       `json:"aggregation_status,omitempty"`
	Stale             bool                         `json:"stale,omitempty"`
	RetryAfterSeconds int                          `json:"retry_after_seconds,omitempty"`
}

type DailyProfitTrendDTO struct {
	Date              string                  `json:"date"`
	Timezone          string                  `json:"timezone"`
	Days              int                     `json:"days"`
	Points            []DailyProfitTrendPoint `json:"points"`
	UpdatedAt         string                  `json:"updated_at"`
	AggregationStatus string                  `json:"aggregation_status,omitempty"`
	Stale             bool                    `json:"stale,omitempty"`
	RetryAfterSeconds int                     `json:"retry_after_seconds,omitempty"`
}

type DailyProfitTrendPoint struct {
	Date         string  `json:"date"`
	Income       float64 `json:"income"`
	UpstreamCost float64 `json:"upstream_cost"`
	Profit       float64 `json:"profit"`
	ProfitRate   float64 `json:"profit_rate"`
	Complete     bool    `json:"complete"`
}

type DailyProfitSummaryDTO struct {
	Income                float64 `json:"income"`
	NewAPIIncome          float64 `json:"newapi_income"`
	Sub2APIDirectIncome   float64 `json:"sub2api_direct_income"`
	UpstreamCost          float64 `json:"upstream_cost"`
	Profit                float64 `json:"profit"`
	ProfitRate            float64 `json:"profit_rate"`
	IncomeRequests        int64   `json:"income_requests"`
	UpstreamRequests      int64   `json:"upstream_requests"`
	IncomeTokens          int64   `json:"income_tokens"`
	UpstreamTokens        int64   `json:"upstream_tokens"`
	SuccessfulCostSources int     `json:"successful_cost_sources"`
	FailedCostSources     int     `json:"failed_cost_sources"`
}

type DailyProfitIncomeDTO struct {
	NewAPI        DailyProfitIncomeSourceDTO `json:"newapi"`
	Sub2APIDirect DailyProfitIncomeSourceDTO `json:"sub2api_direct"`
}

type DailyProfitIncomeSourceDTO struct {
	Name     string  `json:"name"`
	Status   string  `json:"status"`
	Message  string  `json:"message,omitempty"`
	Amount   float64 `json:"amount"`
	Requests int64   `json:"requests"`
	Tokens   int64   `json:"tokens"`
}

type DailyProfitUpstreamCostDTO struct {
	BalanceAccountID   int64   `json:"balance_account_id"`
	BalanceAccountName string  `json:"balance_account_name"`
	UpstreamType       string  `json:"upstream_type"`
	BaseURL            string  `json:"base_url"`
	Status             string  `json:"status"`
	Message            string  `json:"message,omitempty"`
	RechargeMultiplier float64 `json:"recharge_multiplier"`
	ActualCost         float64 `json:"actual_cost"`
	StandardCost       float64 `json:"standard_cost"`
	ConvertedCost      float64 `json:"converted_cost"`
	Requests           int64   `json:"requests"`
	Tokens             int64   `json:"tokens"`
}

type NotificationConfigDTO struct {
	BarkEnabled       bool   `json:"bark_enabled"`
	BarkServerURL     string `json:"bark_server_url"`
	BarkDeviceKey     string `json:"bark_device_key,omitempty"`
	BarkGroup         string `json:"bark_group,omitempty"`
	DingTalkEnabled   bool   `json:"dingtalk_enabled"`
	DingTalkWebhook   string `json:"dingtalk_webhook,omitempty"`
	DingTalkSecret    string `json:"dingtalk_secret,omitempty"`
	EmailEnabled      bool   `json:"email_enabled"`
	SMTPHost          string `json:"smtp_host,omitempty"`
	SMTPPort          int    `json:"smtp_port,omitempty"`
	SMTPTLSMode       string `json:"smtp_tls_mode,omitempty"`
	SMTPUsername      string `json:"smtp_username,omitempty"`
	SMTPPassword      string `json:"smtp_password,omitempty"`
	EmailFrom         string `json:"email_from,omitempty"`
	EmailRecipients   string `json:"email_recipients,omitempty"`
	LastTestTime      int64  `json:"last_test_time,omitempty"`
	LastTestSucceeded bool   `json:"last_test_succeeded,omitempty"`
	LastTestMessage   string `json:"last_test_message,omitempty"`
}

type NotificationTestResultDTO struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

type DashboardGroupDTO struct {
	ID                       string   `json:"id"`
	Name                     string   `json:"name"`
	Platform                 string   `json:"platform"`
	RateMultiplier           float64  `json:"rateMultiplier"`
	AutoAssignAccountsByRate bool     `json:"autoAssignAccountsByRate"`
	AutoAssignMaxRate        *float64 `json:"autoAssignMaxRate,omitempty"`
	Mode                     string   `json:"mode"`
	ForcedChannelID          string   `json:"forcedChannelId,omitempty"`
	PreferredChannelID       string   `json:"preferredChannelId,omitempty"`
	ProbeIntervalSec         int      `json:"probeIntervalSec"`
	MaxAcceptableTTFTMS      int      `json:"maxAcceptableTtftMs,omitempty"`
	StickyTTLMS              int64    `json:"stickyTtlMs,omitempty"`
	DispatchStrategy         string   `json:"dispatchStrategy,omitempty"`
	IncludeNonStreamUsage    bool     `json:"includeNonStreamUsage"`
	OfficialUSDToday         float64  `json:"officialUsdToday"`
	SpendCNYToday            float64  `json:"spendCnyToday"`
	CompositeCostToday       float64  `json:"compositeCostToday"`
	OfficialUSD24h           float64  `json:"officialUsd24h"`
	SpendCNY24h              float64  `json:"spendCny24h"`
	CompositeCost24h         float64  `json:"compositeCost24h"`
}

type DashboardTimelinePointDTO struct {
	Status    string `json:"status"`
	TTFTMS    *int   `json:"ttftMs"`
	PingMS    *int   `json:"pingMs"`
	CheckedAt string `json:"checkedAt"`
}

type DashboardScorePartDTO struct {
	Label string `json:"label"`
	Value int    `json:"value"`
	Max   int    `json:"max"`
	Tone  string `json:"tone"`
}

type DashboardDispatchScoreDTO struct {
	Total      float64                             `json:"total"`
	Components DashboardDispatchScoreComponentsDTO `json:"components"`
}

type DashboardDispatchScoreComponentsDTO struct {
	Stability        float64 `json:"stability"`
	Latency          float64 `json:"latency"`
	CacheAffinity    float64 `json:"cacheAffinity"`
	NativePriority   float64 `json:"nativePriority"`
	ManualPriority   float64 `json:"manualPriority"`
	OAuthBonus       float64 `json:"oauthBonus"`
	CostPenalty      float64 `json:"costPenalty"`
	SwitchingPenalty float64 `json:"switchingPenalty"`
	InflightPenalty  float64 `json:"inflightPenalty"`
	HealthPenalty    float64 `json:"healthPenalty"`
}

type DashboardHealthWindowDTO struct {
	Window          string  `json:"window"`
	Requests        int     `json:"requests"`
	Failures        int     `json:"failures"`
	SuccessRate     float64 `json:"successRate"`
	SlowRate        float64 `json:"slowRate"`
	SevereSlowCount int     `json:"severeSlowCount"`
}

type DashboardDecisionDTO struct {
	RequestID             string                                `json:"requestId"`
	GroupID               string                                `json:"groupId"`
	GroupName             string                                `json:"groupName,omitempty"`
	Platform              string                                `json:"platform"`
	Model                 string                                `json:"model"`
	Decision              core.Decision                         `json:"decision"`
	Reason                core.Reason                           `json:"reason"`
	ReasonText            string                                `json:"reasonText,omitempty"`
	SelectedAccountID     string                                `json:"selectedAccountId,omitempty"`
	SelectedAccountName   string                                `json:"selectedAccountName,omitempty"`
	PreviousAccountID     string                                `json:"previousAccountId,omitempty"`
	PreviousAccountName   string                                `json:"previousAccountName,omitempty"`
	SelectedCostCNYPerUSD *float64                              `json:"selectedCostCnyPerUsd,omitempty"`
	PreviousCostCNYPerUSD *float64                              `json:"previousCostCnyPerUsd,omitempty"`
	CostDeltaCNYPerUSD    *float64                              `json:"costDeltaCnyPerUsd,omitempty"`
	ChangeType            string                                `json:"changeType,omitempty"`
	SelectedScore         *float64                              `json:"selectedScore,omitempty"`
	PreviousScore         *float64                              `json:"previousScore,omitempty"`
	SelectionLatencyMS    int64                                 `json:"selectionLatencyMs,omitempty"`
	SwitchLatencyMS       int64                                 `json:"switchLatencyMs,omitempty"`
	RetryAttempt          int                                   `json:"retryAttempt,omitempty"`
	RequestSwitchCount    int                                   `json:"requestSwitchCount,omitempty"`
	FailureToSwitchMS     int64                                 `json:"failureToSwitchMs,omitempty"`
	Outcome               string                                `json:"outcome,omitempty"`
	OutcomeLatencyMS      int                                   `json:"outcomeLatencyMs,omitempty"`
	OutcomeReportedAt     string                                `json:"outcomeReportedAt,omitempty"`
	Scores                []DashboardDecisionScoreDTO           `json:"scores"`
	ExcludedAccounts      []DashboardDecisionExcludedAccountDTO `json:"excludedAccounts,omitempty"`
	SkippedByReason       map[string]int                        `json:"skippedByReason"`
	CreatedAt             string                                `json:"createdAt"`
}

// DashboardDecisionExcludedAccountDTO 回答"这个账号为什么没有出现在分数列表里"。
// scores 只包含真正参与评分的候选，而被调用方排除、并发已满、正在探测或等待探测
// 恢复的账号此前只体现在聚合计数里，看板因此无法解释"最便宜的那个为什么没选"。
type DashboardDecisionExcludedAccountDTO struct {
	AccountID     string   `json:"AccountID"`
	AccountName   string   `json:"accountName,omitempty"`
	CostCNYPerUSD *float64 `json:"costCnyPerUsd,omitempty"`
	Reason        string   `json:"reason"`
}

type DashboardDecisionScoreDTO struct {
	AccountID     string               `json:"AccountID"`
	AccountName   string               `json:"accountName,omitempty"`
	CostCNYPerUSD *float64             `json:"costCnyPerUsd,omitempty"`
	Total         float64              `json:"Total"`
	Components    core.ScoreComponents `json:"Components"`
}

type DispatchRecordReportDTO struct {
	GroupID     string                   `json:"groupId"`
	RangeHours  int                      `json:"rangeHours"`
	GeneratedAt string                   `json:"generatedAt"`
	Summary     DispatchRecordSummaryDTO `json:"summary"`
	Records     []DashboardDecisionDTO   `json:"records"`
}

type DispatchRecordSummaryDTO struct {
	TotalDecisions                   int                      `json:"totalDecisions"`
	Switches                         int                      `json:"switches"`
	CostDownSwitches                 int                      `json:"costDownSwitches"`
	CostUpSwitches                   int                      `json:"costUpSwitches"`
	NoChange                         int                      `json:"noChange"`
	SwitchesReported                 int                      `json:"switchesReported"`
	SwitchSuccesses                  int                      `json:"switchSuccesses"`
	SwitchSuccessRate                float64                  `json:"switchSuccessRate"`
	AverageSwitchLatency             float64                  `json:"averageSwitchLatencyMs"`
	RetrySwitches                    int                      `json:"retrySwitches"`
	RetriedRequests                  int                      `json:"retriedRequests"`
	MaxSwitchesPerRequest            int                      `json:"maxSwitchesPerRequest"`
	AverageSwitchesPerRetriedRequest float64                  `json:"averageSwitchesPerRetriedRequest"`
	AverageFailureToSwitchMS         float64                  `json:"averageFailureToSwitchMs"`
	P95FailureToSwitchMS             int                      `json:"p95FailureToSwitchMs"`
	RepeatedFailures                 int                      `json:"repeatedFailures"`
	RepeatedFailureRate              float64                  `json:"repeatedFailureRate"`
	P95LatencyMS                     int                      `json:"p95LatencyMs"`
	AverageSelectedCost              float64                  `json:"averageSelectedCost"`
	EstimatedCostDelta               float64                  `json:"estimatedCostDelta"`
	SelectedDecisions                int                      `json:"selectedDecisions"`
	UniqueSelectedAccounts           int                      `json:"uniqueSelectedAccounts"`
	TopSelectedAccountShare          float64                  `json:"topSelectedAccountShare"`
	SelectionHHI                     float64                  `json:"selectionHhi"`
	CanceledOutcomes                 int                      `json:"canceledOutcomes"`
	IgnoredOutcomes                  int                      `json:"ignoredOutcomes"`
	TopReasons                       []DispatchReasonCountDTO `json:"topReasons"`
}

type DispatchReasonCountDTO struct {
	Reason     string `json:"reason"`
	ReasonText string `json:"reasonText"`
	Count      int    `json:"count"`
}

type DashboardTrendPointDTO struct {
	Label   string `json:"label"`
	Success int    `json:"success"`
	Failed  int    `json:"failed"`
}

type DashboardProbeLogDTO struct {
	Time      string `json:"time"`
	Status    string `json:"status"`
	Model     string `json:"model"`
	LatencyMS *int   `json:"latencyMs"`
	Message   string `json:"message"`
}

type DashboardErrorDetailDTO struct {
	StatusCode   int    `json:"statusCode"`
	ErrorType    string `json:"errorType"`
	ErrorMessage string `json:"errorMessage"`
	Count30m     int    `json:"count30m"`
	LastSeenAt   string `json:"lastSeenAt"`
}

type DashboardChannelDTO struct {
	ID                  string            `json:"id"`
	Name                string            `json:"name"`
	Provider            string            `json:"provider"`
	ProviderLabel       string            `json:"providerLabel"`
	Model               string            `json:"model"`
	ProbeModel          string            `json:"probeModel"`
	ProbePrompt         string            `json:"probePrompt"`
	ProbeAsClaudeCode   bool              `json:"probeAsClaudeCode"`
	ClientType          string            `json:"clientType,omitempty"`
	AvailableModels     []string          `json:"availableModels,omitempty"`
	Group               DashboardGroupDTO `json:"group"`
	Enabled             bool              `json:"enabled"`
	Schedulable         bool              `json:"schedulable"`
	AccountStatus       string            `json:"accountStatus"`
	Status              string            `json:"status"`
	StatusText          string            `json:"statusText"`
	DispatchHealthGrade string            `json:"dispatchHealthGrade"`
	DispatchHealthText  string            `json:"dispatchHealthText"`
	// QuotaSuspendedUntilMs 是"配额耗尽挂起"的截止时间（Unix 毫秒）。非空且大于
	// 当前时间时该账号被硬禁用，到点自动恢复；前端可据此显示"挂起至 …"。
	QuotaSuspendedUntilMs  *int64                      `json:"quotaSuspendedUntilMs,omitempty"`
	DispatchHealthReasons  []string                    `json:"dispatchHealthReasons"`
	HealthDataAvailable    bool                        `json:"healthDataAvailable"`
	HealthDataUpdatedAt    string                      `json:"healthDataUpdatedAt,omitempty"`
	TTFTMS                 *int                        `json:"ttftMs"`
	PingMS                 *int                        `json:"pingMs"`
	Availability7d         float64                     `json:"availability7d"`
	CostCNYPerUSD          float64                     `json:"costCnyPerUsd"`
	ManualPriority         int                         `json:"manualPriority"`
	DynamicGroupEnabled    bool                        `json:"dynamicGroupEnabled"`
	Forced                 bool                        `json:"forced"`
	Preferred              bool                        `json:"preferred"`
	RequestToday           int                         `json:"requestToday"`
	OfficialUSDToday       float64                     `json:"officialUsdToday"`
	AvailabilityToday      float64                     `json:"availabilityToday"`
	CompositeCostToday     float64                     `json:"compositeCostToday"`
	Request24h             int                         `json:"request24h"`
	OfficialUSD24h         float64                     `json:"officialUsd24h"`
	CacheTokens24h         int                         `json:"cacheTokens24h"`
	CacheReadTokens24h     int                         `json:"cacheReadTokens24h"`
	CacheCreationTokens24h int                         `json:"cacheCreationTokens24h"`
	CacheHitRate24h        *float64                    `json:"cacheHitRate24h,omitempty"`
	CompositeCost24h       float64                     `json:"compositeCost24h"`
	Score                  int                         `json:"score"`
	ScoreParts             []DashboardScorePartDTO     `json:"scoreParts"`
	DispatchScore          *DashboardDispatchScoreDTO  `json:"dispatchScore,omitempty"`
	HealthWindows          []DashboardHealthWindowDTO  `json:"healthWindows"`
	IsDispatching          bool                        `json:"isDispatching"`
	ErrorTrend             map[string]int              `json:"errorTrend"`
	ErrorDetails           []DashboardErrorDetailDTO   `json:"errorDetails"`
	RequestTrend           []DashboardTrendPointDTO    `json:"requestTrend"`
	ProbeLogs              []DashboardProbeLogDTO      `json:"probeLogs"`
	Timeline               []DashboardTimelinePointDTO `json:"timeline"`
	UsageTimeline          []DashboardTimelinePointDTO `json:"usageTimeline"`
	ProbeTimeline          []DashboardTimelinePointDTO `json:"probeTimeline"`
}

type DashboardCacheMetricsDTO struct {
	AccountID         string   `json:"accountId"`
	GroupID           string   `json:"groupId"`
	ReadTokens24h     int64    `json:"readTokens24h"`
	CreationTokens24h int64    `json:"creationTokens24h"`
	TotalTokens24h    int64    `json:"totalTokens24h"`
	HitRate24h        *float64 `json:"hitRate24h,omitempty"`
	UpdatedAt         string   `json:"updatedAt"`
}

// CacheMetricsProvider is optional so deployments with older AdminStore
// implementations keep serving the main dashboard while cache telemetry is
// upgraded independently.
type CacheMetricsProvider interface {
	DashboardCacheMetrics(context.Context, string, string) (DashboardCacheMetricsDTO, error)
}

type ServerConfig struct {
	AdminToken           string
	Runtime              RuntimeStore
	SnapshotProvider     SnapshotProvider
	EventSink            EventSink
	AdminStore           AdminStore
	DecisionStore        DecisionStore
	ManualProbe          ManualProbeFunc
	ManualCheck          ManualCheckFunc
	Notifier             Notifier
	Sub2APIProbeSecret   string
	DispatchSharedSecret string
	LeaseTTLMS           int64
	StickyTTLMS          int64
	StaticDir            string
}

type noopEventSink struct{}

func (noopEventSink) Publish(context.Context, DispatchEvent) error {
	return nil
}
