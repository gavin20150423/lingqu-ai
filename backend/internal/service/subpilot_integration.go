package service

import (
	"context"
	"log/slog"
	"sort"
	"strconv"
	"strings"
)

func (s *GatewayService) subPilotClient() *subPilotClient {
	if s == nil {
		return nil
	}
	return newSubPilotClient(subPilotConfigFrom(s.cfg))
}

func (s *OpenAIGatewayService) subPilotClient() *subPilotClient {
	if s == nil {
		return nil
	}
	return newSubPilotClient(subPilotConfigFrom(s.cfg))
}

func (s *GatewayService) trySubPilotRecommend(ctx context.Context, groupID *int64, platform string, sessionKey string, requestedModel string, excludedIDs map[int64]struct{}, accounts []Account, useMixed bool) (*AccountSelectionResult, bool, error) {
	if SubPilotDisabledFromContext(ctx) {
		return nil, false, nil
	}
	client := s.subPilotClient()
	if client == nil || groupID == nil || requestedModel == "" {
		return nil, false, nil
	}
	dispatchCtx := ctx
	if client.embedded {
		dispatchCtx = s.channelService.pilotPurchaseContext(ctx, *groupID, platform, requestedModel, accounts)
	}
	localExcluded := cloneSubPilotExcludedIDs(excludedIDs)
	for {
		req := newSubPilotSelectRequest(ctx, platform, *groupID, requestedModel, sessionKey)
		req.ExcludedAccountIDs = subPilotExcludedAccountIDs(localExcluded)
		rec, handled, err := client.recommendAccountWithOwnership(dispatchCtx, req)
		if err != nil || !handled {
			return nil, handled, err
		}
		if rec == nil {
			return nil, true, ErrNoAvailableAccounts
		}
		mergeSubPilotExcludedIDs(localExcluded, rec.ClientDeniedIDs)
		mergeSubPilotExcludedIDs(excludedIDs, rec.ClientDeniedIDs)
		if rec.AccountID <= 0 {
			if rec.StopFallback || subPilotDecisionIsExclusive(rec.Decision) {
				return nil, true, ErrNoAvailableAccounts
			}
			mergeSubPilotExcludedIDs(excludedIDs, localExcluded)
			logSubPilotNativeFallback("gateway", groupID, requestedModel, rec.Decision, rec.Reason, len(localExcluded))
			return nil, false, nil
		}
		if _, excluded := localExcluded[rec.AccountID]; excluded {
			if !rec.LastResort {
				releaseSubPilotRecommendation(client, rec)
				mergeSubPilotExcludedIDs(excludedIDs, localExcluded)
				logSubPilotNativeFallback("gateway", groupID, requestedModel, rec.Decision, "recommended_account_already_excluded", len(localExcluded))
				return nil, false, nil
			}
		}
		account := s.validateSubPilotGatewayAccount(ctx, rec.AccountID, groupID, platform, requestedModel, accounts, useMixed, rec.LastResort)
		if account == nil {
			releaseSubPilotRecommendation(client, rec)
			localExcluded[rec.AccountID] = struct{}{}
			if rec.LastResort {
				mergeSubPilotExcludedIDs(excludedIDs, localExcluded)
				logSubPilotNativeFallback("gateway", groupID, requestedModel, rec.Decision, "last_resort_account_rejected", len(localExcluded))
				return nil, false, nil
			}
			continue
		}
		result, acquireErr := s.tryAcquireAccountSlot(ctx, account.ID, account.Concurrency)
		if acquireErr != nil {
			releaseSubPilotRecommendation(client, rec)
			return nil, true, acquireErr
		}
		if result == nil || !result.Acquired {
			releaseSubPilotRecommendation(client, rec)
			if rec.LastResort {
				mergeSubPilotExcludedIDs(excludedIDs, localExcluded)
				logSubPilotNativeFallback("gateway", groupID, requestedModel, rec.Decision, "last_resort_slot_unavailable", len(localExcluded))
				return nil, false, nil
			}
			localExcluded[rec.AccountID] = struct{}{}
			continue
		}
		if !s.checkAndRegisterSession(ctx, account, sessionKey) {
			result.ReleaseFunc()
			releaseSubPilotRecommendation(client, rec)
			if rec.LastResort {
				mergeSubPilotExcludedIDs(excludedIDs, localExcluded)
				logSubPilotNativeFallback("gateway", groupID, requestedModel, rec.Decision, "last_resort_session_limit", len(localExcluded))
				return nil, false, nil
			}
			localExcluded[rec.AccountID] = struct{}{}
			continue
		}
		if !rec.LastResort && sessionKey != "" && s.cache != nil {
			_ = s.bindGatewayStickySessionDuringSelection(ctx, groupID, sessionKey, account.ID)
		}
		selection, selectionErr := s.newSelectionResult(ctx, groupID, account, true, result.ReleaseFunc, nil)
		if selectionErr != nil {
			releaseSubPilotRecommendation(client, rec)
			return nil, true, selectionErr
		}
		selection.SubPilotLeaseID = rec.LeaseID
		selection.SubPilotRequestID = rec.RequestID
		selection.SubPilotAttemptTimeout = rec.AttemptTimeout
		selection.SubPilotRemainingBudget = rec.RemainingBudget
		selection.SubPilotLastResort = rec.LastResort
		return selection, true, nil
	}
}

func (s *GatewayService) validateSubPilotGatewayAccount(ctx context.Context, accountID int64, groupID *int64, platform string, requestedModel string, accounts []Account, useMixed bool, lastResort bool) *Account {
	var account *Account
	for i := range accounts {
		if accounts[i].ID == accountID {
			account = &accounts[i]
			break
		}
	}

	loadedDirectly := false
	if lastResort && s.accountRepo != nil && (account == nil || s.schedulerSnapshot != nil) {
		fresh, err := s.accountRepo.GetByID(ctx, accountID)
		if err != nil || fresh == nil || fresh.ID != accountID {
			return nil
		}
		account = fresh
		loadedDirectly = true
	}
	if !isSubPilotHardEligibleAccount(account) || !s.gatewayAccountVisible(ctx, account, groupID) {
		return nil
	}
	if (loadedDirectly || len(account.GroupIDs) > 0 || len(account.AccountGroups) > 0) &&
		!s.subPilotGatewayAccountMatchesGroup(account, groupID) {
		return nil
	}
	if !s.gatewaySchedulingPlatformMatchesAccount(ctx, account, platform, useMixed) ||
		!s.gatewaySchedulingModelSupported(ctx, account, requestedModel) ||
		s.isStickyAccountUpstreamRestricted(ctx, groupID, account, requestedModel) ||
		!s.isGatewayAccountProfitEligible(ctx, account) {
		return nil
	}
	if lastResort {
		if s.isAccountBlockedBySchedulingThreshold(ctx, account) {
			return nil
		}
		return account
	}
	if !s.isAccountSchedulableForSelection(account) {
		return nil
	}
	if !s.isAccountSchedulableForModelSelection(ctx, account, requestedModel) {
		return nil
	}
	if !s.isAccountSchedulableForWindowCost(ctx, account, false) {
		return nil
	}
	if !s.isAccountSchedulableForRPM(ctx, account, false) {
		return nil
	}
	return account
}

func (s *GatewayService) subPilotGatewayAccountMatchesGroup(account *Account, groupID *int64) bool {
	if s != nil && s.cfg.UsesSharedSimpleModePool() {
		return account != nil
	}
	return s.isAccountInGroup(account, groupID)
}

func isSubPilotHardEligibleAccount(account *Account) bool {
	return account.IsSchedulableIgnoringCooldowns()
}

func (s *OpenAIGatewayService) trySubPilotRecommend(ctx context.Context, groupID *int64, platform string, sessionKey string, requestedModel string, excludedIDs map[int64]struct{}, requireCompact bool, requiredCapability OpenAIEndpointCapability, requiredTransport OpenAIUpstreamTransport, requiredImageCapability OpenAIImagesCapability, accounts []Account) (*AccountSelectionResult, bool, error) {
	if SubPilotDisabledFromContext(ctx) {
		return nil, false, nil
	}
	client := s.subPilotClient()
	if client == nil || groupID == nil || requestedModel == "" {
		return nil, false, nil
	}
	dispatchCtx := ctx
	if client.embedded && !requireCompact && requiredImageCapability == "" {
		dispatchCtx = s.channelService.pilotPurchaseContext(ctx, *groupID, normalizeOpenAICompatiblePlatform(platform), requestedModel, accounts)
	}
	localExcluded := cloneSubPilotExcludedIDs(excludedIDs)
	for {
		req := newSubPilotSelectRequest(ctx, normalizeOpenAICompatiblePlatform(platform), *groupID, requestedModel, sessionKey)
		req.ExcludedAccountIDs = subPilotExcludedAccountIDs(localExcluded)
		rec, handled, err := client.recommendAccountWithOwnership(dispatchCtx, req)
		if err != nil || !handled {
			return nil, handled, err
		}
		if rec == nil {
			return nil, true, ErrNoAvailableAccounts
		}
		mergeSubPilotExcludedIDs(localExcluded, rec.ClientDeniedIDs)
		mergeSubPilotExcludedIDs(excludedIDs, rec.ClientDeniedIDs)
		if rec.AccountID <= 0 {
			if rec.StopFallback || subPilotDecisionIsExclusive(rec.Decision) {
				return nil, true, ErrNoAvailableAccounts
			}
			mergeSubPilotExcludedIDs(excludedIDs, localExcluded)
			logSubPilotNativeFallback("openai", groupID, requestedModel, rec.Decision, rec.Reason, len(localExcluded))
			return nil, false, nil
		}
		if _, excluded := localExcluded[rec.AccountID]; excluded {
			if !rec.LastResort {
				releaseSubPilotRecommendation(client, rec)
				mergeSubPilotExcludedIDs(excludedIDs, localExcluded)
				logSubPilotNativeFallback("openai", groupID, requestedModel, rec.Decision, "recommended_account_already_excluded", len(localExcluded))
				return nil, false, nil
			}
		}
		account := s.validateSubPilotOpenAIAccount(ctx, rec.AccountID, groupID, platform, requestedModel, requireCompact, requiredCapability, requiredTransport, requiredImageCapability, accounts, rec.LastResort)
		if account == nil {
			releaseSubPilotRecommendation(client, rec)
			localExcluded[rec.AccountID] = struct{}{}
			if rec.LastResort {
				mergeSubPilotExcludedIDs(excludedIDs, localExcluded)
				logSubPilotNativeFallback("openai", groupID, requestedModel, rec.Decision, "last_resort_account_rejected", len(localExcluded))
				return nil, false, nil
			}
			continue
		}
		result, acquireErr := s.tryAcquireAccountSlot(ctx, account.ID, account.Concurrency)
		if acquireErr != nil {
			releaseSubPilotRecommendation(client, rec)
			return nil, true, acquireErr
		}
		if result == nil || !result.Acquired {
			releaseSubPilotRecommendation(client, rec)
			if rec.LastResort {
				mergeSubPilotExcludedIDs(excludedIDs, localExcluded)
				logSubPilotNativeFallback("openai", groupID, requestedModel, rec.Decision, "last_resort_slot_unavailable", len(localExcluded))
				return nil, false, nil
			}
			localExcluded[rec.AccountID] = struct{}{}
			continue
		}
		if !rec.LastResort && sessionKey != "" {
			_ = s.bindOpenAIStickySessionDuringSelection(ctx, groupID, sessionKey, account.ID)
		}
		selection, selectionErr := s.newAcquiredSelectionResult(ctx, groupID, account, result.ReleaseFunc)
		if selectionErr != nil {
			releaseSubPilotRecommendation(client, rec)
			return nil, true, selectionErr
		}
		selection.SubPilotLeaseID = rec.LeaseID
		selection.SubPilotRequestID = rec.RequestID
		selection.SubPilotAttemptTimeout = rec.AttemptTimeout
		selection.SubPilotRemainingBudget = rec.RemainingBudget
		selection.SubPilotLastResort = rec.LastResort
		return selection, true, nil
	}
}

func (s *OpenAIGatewayService) validateSubPilotOpenAIAccount(ctx context.Context, accountID int64, groupID *int64, platform string, requestedModel string, requireCompact bool, requiredCapability OpenAIEndpointCapability, requiredTransport OpenAIUpstreamTransport, requiredImageCapability OpenAIImagesCapability, accounts []Account, lastResort bool) *Account {
	var account *Account
	for i := range accounts {
		if accounts[i].ID == accountID {
			account = &accounts[i]
			break
		}
	}

	loadedDirectly := false
	if lastResort && s.accountRepo != nil && (account == nil || s.schedulerSnapshot != nil) {
		fresh, err := s.accountRepo.GetByID(ctx, accountID)
		if err != nil || fresh == nil || fresh.ID != accountID {
			return nil
		}
		account = fresh
		loadedDirectly = true
	}
	if account == nil || !IsAccountVisibleToRequestUser(ctx, account) || !pilotAccountClientAllowed(ctx, s.cfg, groupID, account) {
		return nil
	}
	if (loadedDirectly || len(account.GroupIDs) > 0 || len(account.AccountGroups) > 0) &&
		!s.openAIAccountMatchesSchedulingGroup(account, groupID) {
		return nil
	}
	if lastResort {
		if !s.subPilotOpenAILastResortEligible(ctx, account, groupID, platform, requestedModel, requireCompact, requiredCapability, requiredTransport, requiredImageCapability) {
			return nil
		}
		return account
	}

	fresh := s.resolveFreshSchedulableOpenAIAccount(ctx, account, platform, requestedModel, requireCompact, requiredCapability)
	if fresh == nil {
		return nil
	}
	fresh = s.recheckSelectedOpenAIAccountFromDB(ctx, fresh, groupID, platform, requestedModel, requireCompact, requiredCapability)
	if fresh == nil || !IsAccountVisibleToRequestUser(ctx, fresh) ||
		(s.needsUpstreamChannelRestrictionCheck(ctx, groupID) && s.isUpstreamModelRestrictedByChannel(ctx, *groupID, fresh, requestedModel, requireCompact)) {
		return nil
	}
	if !s.isOpenAIAccountTransportCompatible(fresh, requiredTransport) || !accountSupportsOpenAICapabilities(fresh, requiredCapability, requiredImageCapability) {
		return nil
	}
	return fresh
}

// Last resort relaxes only the transient scheduling windows. Reuse the
// native model, privacy, quota and pricing gates on both selection and dispatch.
func (s *OpenAIGatewayService) subPilotOpenAILastResortEligible(ctx context.Context, account *Account, groupID *int64, platform, model string, compact bool, capability OpenAIEndpointCapability, transport OpenAIUpstreamTransport, images OpenAIImagesCapability) bool {
	return isSubPilotHardEligibleAccount(account) &&
		(!s.openAIGroupRequiresPrivacySet(ctx, groupID) || account.IsPrivacySet()) &&
		isOpenAICompatibleAccountEligibleForRequest(withIgnoreAccountCooldowns(ctx), account, platform, model, compact, capability) &&
		!s.isOpenAIAccountBlockedBySchedulingThreshold(ctx, account) &&
		(!s.needsUpstreamChannelRestrictionCheck(ctx, groupID) || !s.isUpstreamModelRestrictedByChannel(ctx, *groupID, account, model, compact)) &&
		parentHealthyForShadow(account, s.parentAccountLookup(ctx)) &&
		s.isOpenAIAccountTransportCompatible(account, transport) &&
		accountSupportsOpenAICapabilities(account, capability, images)
}

func cloneSubPilotExcludedIDs(excludedIDs map[int64]struct{}) map[int64]struct{} {
	cloned := make(map[int64]struct{}, len(excludedIDs))
	for accountID := range excludedIDs {
		cloned[accountID] = struct{}{}
	}
	return cloned
}

func mergeSubPilotExcludedIDs(target map[int64]struct{}, source map[int64]struct{}) {
	if target == nil {
		return
	}
	for accountID := range source {
		if accountID > 0 {
			target[accountID] = struct{}{}
		}
	}
}

func subPilotDecisionIsExclusive(decision string) bool {
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case "disabled", "rejected":
		return true
	default:
		return false
	}
}

func logSubPilotNativeFallback(platform string, groupID *int64, model string, decision string, reason string, excludedCount int) {
	slog.Warn("subpilot dispatch fell back to native scheduler",
		"platform", platform,
		"group_id", derefGroupID(groupID),
		"model", model,
		"decision", strings.TrimSpace(decision),
		"reason", strings.TrimSpace(reason),
		"excluded_count", excludedCount)
}

func subPilotExcludedAccountIDs(excludedIDs map[int64]struct{}) []string {
	ids := make([]int64, 0, len(excludedIDs))
	for accountID := range excludedIDs {
		if accountID > 0 {
			ids = append(ids, accountID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	result := make([]string, 0, len(ids))
	for _, accountID := range ids {
		result = append(result, strconv.FormatInt(accountID, 10))
	}
	return result
}

// A stateful first turn must never acquire a lease for a different account.
// Dispatch-disabled groups and configured fail-open errors retain the native pin.
func (client *subPilotClient) attachPreviousResponseLease(ctx context.Context, owner *AccountSelectionResult, groupID int64, model, sessionKey string) error {
	req := newSubPilotSelectRequest(ctx, owner.Account.Platform, groupID, model, sessionKey)
	req.ForcedAccountID = strconv.FormatInt(owner.Account.ID, 10)
	req.ForcedFallback = "reject"
	rec, handled, err := client.recommendAccountWithOwnership(ctx, req)
	if err != nil || !handled {
		return err
	}
	if rec == nil {
		return ErrNoAvailableAccounts
	}
	if _, denied := rec.ClientDeniedIDs[owner.Account.ID]; denied || rec.StopFallback || subPilotDecisionIsExclusive(rec.Decision) {
		releaseSubPilotRecommendation(client, rec)
		return ErrNoAvailableAccounts
	}
	if rec.AccountID == 0 {
		// Pilot may not manage this group. An already validated native pin is
		// still the only permitted fallback, including for a scheduled wait.
		return nil
	}
	if rec.AccountID != owner.Account.ID {
		releaseSubPilotRecommendation(client, rec)
		return ErrNoAvailableAccounts
	}
	owner.SubPilotRequestID = rec.RequestID
	owner.SubPilotLeaseID = rec.LeaseID
	owner.SubPilotAttemptTimeout = rec.AttemptTimeout
	owner.SubPilotRemainingBudget = rec.RemainingBudget
	return nil
}

// AcquireSubPilotWSTurnLease gives an already admitted WebSocket turn its own
// feedback lease. It never picks a replacement account, binds a session or takes
// another native concurrency slot. The connection's existing admission wins if
// the feedback service is unavailable.
func (s *OpenAIGatewayService) AcquireSubPilotWSTurnLease(ctx context.Context, initial *AccountSelectionResult, groupID *int64, model, sessionKey string) *AccountSelectionResult {
	if initial == nil || initial.Account == nil || initial.SubPilotLeaseID == "" || groupID == nil || model == "" || SubPilotDisabledFromContext(ctx) {
		return nil
	}
	client := s.subPilotClient()
	if client == nil || ctx == nil || ctx.Err() != nil {
		return nil
	}
	req := newSubPilotSelectRequest(ctx, initial.Account.Platform, *groupID, model, sessionKey)
	req.RequestID = generateRequestID()
	req.ForcedAccountID = strconv.FormatInt(initial.Account.ID, 10)
	req.ForcedFallback = "reject"
	rec, err := client.recommendAccount(ctx, req)
	if err != nil || rec == nil || rec.AccountID != initial.Account.ID || rec.LeaseID == "" {
		releaseSubPilotRecommendation(client, rec)
		return nil
	}
	return &AccountSelectionResult{
		Account:                 initial.Account,
		SubPilotRequestID:       rec.RequestID,
		SubPilotLeaseID:         rec.LeaseID,
		SubPilotAttemptTimeout:  rec.AttemptTimeout,
		SubPilotRemainingBudget: rec.RemainingBudget,
	}
}

func releaseSubPilotRecommendation(client *subPilotClient, rec *subPilotSelectResult) {
	if client == nil || rec == nil || rec.AccountID <= 0 || rec.LeaseID == "" {
		return
	}
	client.releaseLease(context.Background(), subPilotReleaseLeaseRequest{
		RequestID: rec.RequestID,
		LeaseID:   rec.LeaseID,
		AccountID: strconv.FormatInt(rec.AccountID, 10),
	})
}

func subPilotGroupIDString(apiKey *APIKey) string {
	if apiKey == nil || apiKey.GroupID == nil {
		return ""
	}
	return strconv.FormatInt(*apiKey.GroupID, 10)
}

func subPilotAPIKeyIDString(apiKey *APIKey) string {
	if apiKey == nil {
		return ""
	}
	return strconv.FormatInt(apiKey.ID, 10)
}

func subPilotAPIKeyIDFromRequestContext(ctx context.Context) string {
	apiKeyID, ok := SubPilotAPIKeyIDFromContext(ctx)
	if !ok || apiKeyID <= 0 {
		return ""
	}
	return strconv.FormatInt(apiKeyID, 10)
}

func newSubPilotSelectRequest(ctx context.Context, platform string, groupID int64, model string, sessionKey string) subPilotSelectRequest {
	return subPilotSelectRequest{
		RequestID:  subPilotRequestID(ctx),
		APIKeyID:   subPilotAPIKeyIDFromRequestContext(ctx),
		Platform:   platform,
		GroupID:    strconv.FormatInt(groupID, 10),
		Model:      model,
		SessionKey: sessionKey,
		ClientType: subPilotClientType(ctx),
	}
}

// subPilotClientType 把"这个请求是不是 Claude Code 客户端发的"传给调度器。
//
// 调度器需要它来分流账号：部分上游账号是"仅限 Claude Code 客户端接入"的
// （非 CC 请求会直接被上游 403），另一些账号则只服务普通请求。识别结果本身
// 已经由本仓库的 claude_code_validator（基于 User-Agent 解析）写进 context，
// 这里只做取值映射。
//
// 已接入的网关显式区分普通客户端。空值仅留给旧协议调用者。
func subPilotClientType(ctx context.Context) string {
	if ctx != nil && IsClaudeCodeClient(ctx) {
		return subPilotClientTypeClaudeCode
	}
	return subPilotClientTypeNormal
}

func subPilotReportAPIKeyID(ctx context.Context, apiKey *APIKey) string {
	if apiKeyID := subPilotAPIKeyIDString(apiKey); apiKeyID != "" {
		return apiKeyID
	}
	return subPilotAPIKeyIDFromRequestContext(ctx)
}

func subPilotPlatformFromAPIKey(apiKey *APIKey, fallback string) string {
	if apiKey != nil && apiKey.Group != nil && apiKey.Group.Platform != "" {
		return apiKey.Group.Platform
	}
	if fallback != "" {
		return fallback
	}
	return PlatformAnthropic
}

func subPilotReportModel(model string, upstreamModel string) string {
	if model != "" {
		return model
	}
	if upstreamModel != "" {
		return upstreamModel
	}
	return "unknown"
}

func subPilotReportRequestID(ctx context.Context, requestID string) string {
	if requestID != "" {
		return requestID
	}
	return subPilotRequestID(ctx)
}

func subPilotOfficialUSD(totalCost float64, accountRateMultiplier float64) float64 {
	if totalCost <= 0 || accountRateMultiplier <= 0 {
		return 0
	}
	return totalCost / accountRateMultiplier
}
