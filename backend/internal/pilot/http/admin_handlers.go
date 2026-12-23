package httpapi

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

func (s *Server) handleGetGroupConfig(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	groupID := r.PathValue("group_id")
	config, err := s.adminStore.GetGroupConfig(r.Context(), groupID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "group config unavailable")
		return
	}
	if config.GroupID == "" {
		config.GroupID = groupID
	}
	writeJSON(w, http.StatusOK, config)
}

func (s *Server) handlePutGroupConfig(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	var payload struct {
		GroupID                       string                    `json:"group_id"`
		Enabled                       *bool                     `json:"enabled,omitempty"`
		ForcedAccountID               *string                   `json:"forced_account_id,omitempty"`
		PreferredAccountID            *string                   `json:"preferred_account_id,omitempty"`
		ForcedFallback                *string                   `json:"forced_fallback,omitempty"`
		StickyTTLMS                   *int64                    `json:"sticky_ttl_ms,omitempty"`
		MaxAcceptableTTFTMS           *int                      `json:"max_acceptable_ttft_ms,omitempty"`
		ProbeIntervalSeconds          *int                      `json:"probe_interval_seconds,omitempty"`
		DispatchStrategy              *string                   `json:"dispatch_strategy,omitempty"`
		IncludeNonStreamUsage         *bool                     `json:"include_non_stream_usage,omitempty"`
		DispatchMaxAttempts           *int                      `json:"dispatch_max_attempts,omitempty"`
		DispatchRetryBudgetMS         *int64                    `json:"dispatch_retry_budget_ms,omitempty"`
		DispatchImageRetryBudgetMS    *int64                    `json:"dispatch_image_retry_budget_ms,omitempty"`
		DispatchAdaptiveTimeout       *bool                     `json:"dispatch_adaptive_timeout,omitempty"`
		DispatchAdaptiveTimeoutMinMS  *int64                    `json:"dispatch_adaptive_timeout_min_ms,omitempty"`
		DispatchAdaptiveTimeoutMaxMS  *int64                    `json:"dispatch_adaptive_timeout_max_ms,omitempty"`
		DispatchAdaptiveTimeoutFactor *float64                  `json:"dispatch_adaptive_timeout_factor,omitempty"`
		DispatchModelPolicies         *[]DispatchModelPolicyDTO `json:"dispatch_model_policies,omitempty"`
		DispatchTuning                *DispatchTuningDTO        `json:"dispatch_tuning,omitempty"`
	}
	if err := decodeJSON(r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	current, err := s.adminStore.GetGroupConfig(r.Context(), r.PathValue("group_id"))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "group config unavailable")
		return
	}
	config := current
	if payload.Enabled != nil {
		config.Enabled = *payload.Enabled
	}
	if payload.ForcedAccountID != nil {
		config.ForcedAccountID = *payload.ForcedAccountID
	}
	if payload.PreferredAccountID != nil {
		config.PreferredAccountID = *payload.PreferredAccountID
	}
	if payload.ForcedFallback != nil {
		config.ForcedFallback = *payload.ForcedFallback
	}
	if payload.StickyTTLMS != nil {
		config.StickyTTLMS = *payload.StickyTTLMS
	}
	if payload.MaxAcceptableTTFTMS != nil {
		config.MaxAcceptableTTFTMS = *payload.MaxAcceptableTTFTMS
	}
	if payload.ProbeIntervalSeconds != nil {
		config.ProbeIntervalSeconds = *payload.ProbeIntervalSeconds
	}
	if payload.DispatchStrategy != nil {
		config.DispatchStrategy = *payload.DispatchStrategy
	}
	if payload.IncludeNonStreamUsage != nil {
		config.IncludeNonStreamUsage = *payload.IncludeNonStreamUsage
	} else if payload.Enabled != nil || payload.ForcedAccountID != nil || payload.ForcedFallback != nil || payload.StickyTTLMS != nil || payload.MaxAcceptableTTFTMS != nil || payload.ProbeIntervalSeconds != nil || payload.DispatchStrategy != nil {
		// Older clients omitted this field and relied on the historical default.
		// A policy-only PATCH, in contrast, keeps the persisted value above.
		config.IncludeNonStreamUsage = true
	}
	if payload.DispatchMaxAttempts != nil {
		config.DispatchMaxAttempts = *payload.DispatchMaxAttempts
	}
	if payload.DispatchRetryBudgetMS != nil {
		config.DispatchRetryBudgetMS = *payload.DispatchRetryBudgetMS
	}
	if payload.DispatchImageRetryBudgetMS != nil {
		config.DispatchImageRetryBudgetMS = *payload.DispatchImageRetryBudgetMS
	}
	if payload.DispatchAdaptiveTimeout != nil {
		config.DispatchAdaptiveTimeout = *payload.DispatchAdaptiveTimeout
		config.DispatchAdaptiveTimeoutConfigured = true
	}
	if payload.DispatchAdaptiveTimeoutMinMS != nil {
		config.DispatchAdaptiveTimeoutMinMS = *payload.DispatchAdaptiveTimeoutMinMS
	}
	if payload.DispatchAdaptiveTimeoutMaxMS != nil {
		config.DispatchAdaptiveTimeoutMaxMS = *payload.DispatchAdaptiveTimeoutMaxMS
	}
	if payload.DispatchAdaptiveTimeoutFactor != nil {
		config.DispatchAdaptiveTimeoutFactor = *payload.DispatchAdaptiveTimeoutFactor
	}
	if payload.DispatchModelPolicies != nil {
		config.DispatchModelPolicies = *payload.DispatchModelPolicies
	}
	if payload.DispatchTuning != nil {
		// 整个对象覆盖：传 `{}` 等于清空覆盖、回到系统默认；传部分字段时未出现
		// 的旋钮保持默认（normalizeDispatchTuning 会把它们丢掉，不落库）。
		config.DispatchTuning = normalizeDispatchTuning(payload.DispatchTuning)
	}
	config = normalizeGroupDispatchPolicy(config)
	config.GroupID = r.PathValue("group_id")
	if config.ForcedFallback == "" {
		config.ForcedFallback = "smart"
	}
	if err := s.adminStore.SaveGroupConfig(r.Context(), config); err != nil {
		// 别再只回 "group config unavailable"：503 会把 NOT NULL 冲突、连接失败、
		// 超时等完全不同的根因压成同一句话，排障时无从下手（2026-10-10 踩过）。
		log.Printf("admin: save group config failed: group_id=%s err=%v", config.GroupID, err)
		writeError(w, http.StatusServiceUnavailable, "group config unavailable")
		return
	}
	if updater, ok := s.snapshotProvider.(SnapshotConfigUpdater); ok {
		updater.ApplyGroupConfig(config)
	}
	s.dashboardCache.invalidate()
	writeJSON(w, http.StatusOK, config)
}

func (s *Server) handleCreateDynamicGroup(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	var input DynamicGroupInput
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	group, err := s.adminStore.CreateDynamicGroup(r.Context(), input)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.dashboardCache.invalidate()
	writeJSON(w, http.StatusCreated, group)
}

func (s *Server) handleUpdateDynamicGroup(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	var input DynamicGroupInput
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	group, err := s.adminStore.UpdateDynamicGroup(r.Context(), r.PathValue("group_id"), input)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.dashboardCache.invalidate()
	writeJSON(w, http.StatusOK, group)
}

func (s *Server) handleGetChannelConfig(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	accountID := r.PathValue("account_id")
	config, err := s.adminStore.GetChannelConfig(r.Context(), accountID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "channel config unavailable")
		return
	}
	if config.AccountID == "" {
		config.AccountID = accountID
	}
	writeJSON(w, http.StatusOK, config)
}

func (s *Server) handlePutChannelConfig(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	var config ChannelConfigDTO
	if err := decodeJSON(r, &config); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	config.AccountID = r.PathValue("account_id")
	if err := s.adminStore.SaveChannelConfig(r.Context(), config); err != nil {
		writeError(w, http.StatusServiceUnavailable, "channel config unavailable")
		return
	}
	s.dashboardCache.invalidate()
	writeJSON(w, http.StatusOK, config)
}

func (s *Server) handlePutChannelScheduling(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	var request struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	accountID := r.PathValue("account_id")
	if err := s.adminStore.SetChannelScheduling(r.Context(), accountID, request.Enabled); err != nil {
		writeError(w, http.StatusServiceUnavailable, "channel scheduling unavailable")
		return
	}
	if updater, ok := s.snapshotProvider.(SnapshotConfigUpdater); ok {
		updater.ApplyChannelScheduling(accountID, request.Enabled)
	}
	s.dashboardCache.invalidate()
	writeJSON(w, http.StatusOK, map[string]any{"accountId": accountID, "enabled": request.Enabled})
}

func (s *Server) handlePutChannelDynamicGroup(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	var request struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	accountID := r.PathValue("account_id")
	if err := s.adminStore.SetChannelDynamicGroupEnabled(r.Context(), accountID, request.Enabled); err != nil {
		writeError(w, http.StatusServiceUnavailable, "dynamic group preference unavailable")
		return
	}
	s.dashboardCache.invalidate()
	writeJSON(w, http.StatusOK, map[string]any{"accountId": accountID, "enabled": request.Enabled})
}

func (s *Server) handleGetRuntimeConfig(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	config, err := s.adminStore.GetRuntimeConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "runtime config unavailable")
		return
	}
	writeJSON(w, http.StatusOK, config)
}

func (s *Server) handlePutRuntimeConfig(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	current, err := s.adminStore.GetRuntimeConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "runtime config unavailable")
		return
	}
	var patch runtimeConfigPatchDTO
	if err := decodeJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	config := current
	if patch.DispatchEnabled != nil {
		config.DispatchEnabled = *patch.DispatchEnabled
	}
	if patch.DispatchOAuthPreference != nil {
		switch core.OAuthPreferenceMode(strings.TrimSpace(*patch.DispatchOAuthPreference)) {
		case core.OAuthPreferenceOff, core.OAuthPreferenceHealthyTiebreak, core.OAuthPreferencePreferHealthy:
			config.DispatchOAuthPreference = strings.TrimSpace(*patch.DispatchOAuthPreference)
		default:
			writeError(w, http.StatusBadRequest, "dispatchOAuthPreference must be one of off, healthy_tiebreak, prefer_healthy")
			return
		}
	}
	if patch.DispatchFailOpen != nil {
		config.DispatchFailOpen = *patch.DispatchFailOpen
	}
	if patch.DispatchSelectTimeoutMS != nil {
		if *patch.DispatchSelectTimeoutMS < 20 || *patch.DispatchSelectTimeoutMS > 5000 {
			writeError(w, http.StatusBadRequest, "dispatchSelectTimeoutMs must be between 20 and 5000")
			return
		}
		config.DispatchSelectTimeoutMS = *patch.DispatchSelectTimeoutMS
	}
	if patch.DispatchAutoBypassFailures != nil {
		if *patch.DispatchAutoBypassFailures < 1 || *patch.DispatchAutoBypassFailures > 100 {
			writeError(w, http.StatusBadRequest, "dispatchAutoBypassFailures must be between 1 and 100")
			return
		}
		config.DispatchAutoBypassFailures = *patch.DispatchAutoBypassFailures
	}
	if patch.DispatchAutoRecover != nil {
		config.DispatchAutoRecover = *patch.DispatchAutoRecover
	}
	if patch.ProbeEnabled != nil {
		config.ProbeEnabled = *patch.ProbeEnabled
	}
	if patch.ProbeIntervalSeconds != nil {
		config.ProbeIntervalSeconds = *patch.ProbeIntervalSeconds
	}
	if patch.ProbeImageIntervalSeconds != nil {
		if *patch.ProbeImageIntervalSeconds < 60 || *patch.ProbeImageIntervalSeconds > 86400 {
			writeError(w, http.StatusBadRequest, "probeImageIntervalSeconds must be between 60 and 86400")
			return
		}
		config.ProbeImageIntervalSeconds = *patch.ProbeImageIntervalSeconds
	}
	if patch.ProbeJitterSeconds != nil {
		if *patch.ProbeJitterSeconds < 0 || *patch.ProbeJitterSeconds > 3600 {
			writeError(w, http.StatusBadRequest, "probeJitterSeconds must be between 0 and 3600")
			return
		}
		config.ProbeJitterSeconds = *patch.ProbeJitterSeconds
	}
	if patch.ProbeMaxConcurrentAccounts != nil {
		if *patch.ProbeMaxConcurrentAccounts < 1 || *patch.ProbeMaxConcurrentAccounts > 64 {
			writeError(w, http.StatusBadRequest, "probeMaxConcurrentAccounts must be between 1 and 64")
			return
		}
		config.ProbeMaxConcurrentAccounts = *patch.ProbeMaxConcurrentAccounts
	}
	if patch.ProbeTimeoutSeconds != nil {
		if *patch.ProbeTimeoutSeconds < 1 || *patch.ProbeTimeoutSeconds > 300 {
			writeError(w, http.StatusBadRequest, "probeTimeoutSeconds must be between 1 and 300")
			return
		}
		config.ProbeTimeoutSeconds = *patch.ProbeTimeoutSeconds
	}
	if patch.ProbeRetryCount != nil {
		if *patch.ProbeRetryCount < 0 || *patch.ProbeRetryCount > 5 {
			writeError(w, http.StatusBadRequest, "probeRetryCount must be between 0 and 5")
			return
		}
		config.ProbeRetryCount = *patch.ProbeRetryCount
	}
	if patch.AlertMergeWindowMinutes != nil {
		if *patch.AlertMergeWindowMinutes < 0 || *patch.AlertMergeWindowMinutes > 1440 {
			writeError(w, http.StatusBadRequest, "alertMergeWindowMinutes must be between 0 and 1440")
			return
		}
		config.AlertMergeWindowMinutes = *patch.AlertMergeWindowMinutes
	}
	if patch.DataRetentionDays != nil {
		if !isSupportedDataRetentionDays(*patch.DataRetentionDays) {
			writeError(w, http.StatusBadRequest, "dataRetentionDays must be one of 1, 3, 7")
			return
		}
		config.DataRetentionDays = *patch.DataRetentionDays
	}
	if err := s.adminStore.SaveRuntimeConfig(r.Context(), config); err != nil {
		writeError(w, http.StatusServiceUnavailable, "runtime config unavailable")
		return
	}
	if updater, ok := s.snapshotProvider.(SnapshotConfigUpdater); ok {
		updater.ApplyRuntimeConfig(config)
	}
	s.dashboardCache.invalidate()
	writeJSON(w, http.StatusOK, config)
}

type systemDiagnosticsStore interface {
	SystemDiagnostics(context.Context) (SystemDiagnosticsDTO, error)
}

func (s *Server) handleSystemDiagnostics(w http.ResponseWriter, r *http.Request) {
	store, ok := s.adminStore.(systemDiagnosticsStore)
	if !ok || store == nil {
		writeJSON(w, http.StatusOK, s.withDecisionLogDiagnostics(SystemDiagnosticsDTO{Tasks: []BackgroundTaskStatusDTO{}, Storage: []StorageUsageDTO{}}))
		return
	}
	diagnostics, err := store.SystemDiagnostics(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "system diagnostics unavailable")
		return
	}
	writeJSON(w, http.StatusOK, s.withDecisionLogDiagnostics(diagnostics))
}

// withDecisionLogDiagnostics 把决策日志自身的水位挂到系统诊断响应上。数据来源是
// 进程内的计数器（不是数据库），所以即使数据库不可用也能报出来——这恰好是它最需
// 要被看到的场景。
func (s *Server) withDecisionLogDiagnostics(diagnostics SystemDiagnosticsDTO) SystemDiagnosticsDTO {
	log := s.decisions.diagnostics()
	diagnostics.DecisionLog = &log
	return diagnostics
}

func (s *Server) handleDispatchRuntimeConfig(w http.ResponseWriter, r *http.Request) {
	if s.sub2APISecret == "" || !constantTimeTokenEqual(strings.TrimSpace(r.Header.Get("X-SubPilot-Secret")), s.sub2APISecret) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "runtime config unavailable")
		return
	}
	config, err := s.adminStore.GetRuntimeConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "runtime config unavailable")
		return
	}
	writeJSON(w, http.StatusOK, config)
}

func (s *Server) handleSnapshotStatus(w http.ResponseWriter, _ *http.Request) {
	provider, ok := s.snapshotProvider.(SnapshotStatusProvider)
	if !ok || provider == nil {
		writeJSON(w, http.StatusOK, SnapshotStatusDTO{})
		return
	}
	writeJSON(w, http.StatusOK, provider.SnapshotStatus())
}

type runtimeConfigPatchDTO struct {
	DispatchEnabled            *bool   `json:"dispatchEnabled,omitempty"`
	DispatchOAuthPreference    *string `json:"dispatchOAuthPreference,omitempty"`
	DispatchFailOpen           *bool   `json:"dispatchFailOpen,omitempty"`
	DispatchSelectTimeoutMS    *int    `json:"dispatchSelectTimeoutMs,omitempty"`
	DispatchAutoBypassFailures *int    `json:"dispatchAutoBypassFailures,omitempty"`
	DispatchAutoRecover        *bool   `json:"dispatchAutoRecover,omitempty"`
	ProbeEnabled               *bool   `json:"probeEnabled,omitempty"`
	ProbeIntervalSeconds       *int    `json:"probeIntervalSeconds,omitempty"`
	ProbeImageIntervalSeconds  *int    `json:"probeImageIntervalSeconds,omitempty"`
	ProbeJitterSeconds         *int    `json:"probeJitterSeconds,omitempty"`
	ProbeMaxConcurrentAccounts *int    `json:"probeMaxConcurrentAccounts,omitempty"`
	ProbeTimeoutSeconds        *int    `json:"probeTimeoutSeconds,omitempty"`
	ProbeRetryCount            *int    `json:"probeRetryCount,omitempty"`
	AlertMergeWindowMinutes    *int    `json:"alertMergeWindowMinutes,omitempty"`
	DataRetentionDays          *int    `json:"dataRetentionDays,omitempty"`
}

func isSupportedDataRetentionDays(days int) bool {
	return days == 1 || days == 3 || days == 7
}

func (s *Server) handleDashboardSummary(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	summary, err := s.adminStore.DashboardSummary(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard summary unavailable")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleDashboardData(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	dashboard, err := s.dashboardCache.get(r.Context(), s.adminStore)
	if err != nil {
		log.Printf("dashboard unavailable: %v", err)
		writeError(w, http.StatusServiceUnavailable, "dashboard unavailable")
		return
	}
	markDispatchingChannels(dashboard.Channels, s.decisions.latestSelectedByGroup())
	// The full decision ledger remains available from /v1/admin/dispatch-records.
	// Keep the bootstrap dashboard compact: each decision can contain hundreds of
	// score entries, and embedding all 2,000 entries made the response several MB.
	dashboard.RecentDecisions = s.decisions.list(200)
	writeJSON(w, http.StatusOK, dashboard)
}

func (s *Server) handleDashboardGroupTimelines(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	groupID := strings.TrimSpace(r.PathValue("group_id"))
	if groupID == "" {
		writeError(w, http.StatusBadRequest, "group_id is required")
		return
	}
	details, err := s.adminStore.DashboardGroupTimelines(r.Context(), groupID)
	if err != nil {
		log.Printf("dashboard group timelines unavailable for group %s: %v", groupID, err)
		writeError(w, http.StatusServiceUnavailable, "dashboard group timelines unavailable")
		return
	}
	writeJSON(w, http.StatusOK, details)
}

func (s *Server) handleDashboardCacheMetrics(w http.ResponseWriter, r *http.Request) {
	provider, ok := s.adminStore.(CacheMetricsProvider)
	if !ok {
		writeError(w, http.StatusNotImplemented, "cache metrics are not available")
		return
	}
	accountID := strings.TrimSpace(r.PathValue("account_id"))
	groupID := strings.TrimSpace(r.URL.Query().Get("group_id"))
	if accountID == "" || groupID == "" {
		writeError(w, http.StatusBadRequest, "account_id and group_id are required")
		return
	}
	metrics, err := provider.DashboardCacheMetrics(r.Context(), accountID, groupID)
	if err != nil {
		log.Printf("dashboard cache metrics unavailable for %s/%s: %v", accountID, groupID, err)
		writeError(w, http.StatusServiceUnavailable, "dashboard cache metrics unavailable")
		return
	}
	writeJSON(w, http.StatusOK, metrics)
}

func markDispatchingChannels(channels []DashboardChannelDTO, selectedByGroup map[string]string) {
	if len(selectedByGroup) == 0 {
		for index := range channels {
			channels[index].IsDispatching = false
		}
		return
	}
	for index := range channels {
		groupID := channels[index].Group.ID
		channels[index].IsDispatching = selectedByGroup[groupID] != "" && selectedByGroup[groupID] == channels[index].ID
	}
}

func (s *Server) handleDispatchRecords(w http.ResponseWriter, r *http.Request) {
	groupID := r.URL.Query().Get("group_id")
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	report := s.decisions.reportCompact(groupID, hours, time.Now())
	writeJSON(w, http.StatusOK, report)
}
