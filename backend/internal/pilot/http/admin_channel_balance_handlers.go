package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	channelBalanceTypeNewAPI            = "newapi"
	channelBalanceTypeSub2API           = "sub2api"
	channelBalanceTypeFutureAPI         = "futureapi"
	defaultBalanceUnit                  = "USD"
	defaultBalanceAlertCooldownHours    = 24
	maxChannelBalanceAutoRefreshMinutes = 10080
	channelBalanceRefreshTimeout        = 15 * time.Second
)

type channelBalanceAccountRequest struct {
	Name                string   `json:"name"`
	Type                string   `json:"type"`
	BaseURL             string   `json:"base_url"`
	RechargeURL         string   `json:"recharge_url"`
	Key                 *string  `json:"key"`
	Sub2APIEmail        string   `json:"sub2api_email"`
	Sub2APIPassword     *string  `json:"sub2api_password"`
	RechargeMultiplier  *float64 `json:"recharge_multiplier"`
	BalanceExchangeRate *float64 `json:"balance_exchange_rate"`
	CostSyncEnabled     *bool    `json:"cost_sync_enabled"`
	CostSyncLocked      *bool    `json:"cost_sync_locked"`
	UpstreamUserID      *int64   `json:"upstream_user_id"`
	Enabled             *bool    `json:"enabled"`
	Threshold           *float64 `json:"threshold"`
	AlertEnabled        *bool    `json:"alert_enabled"`
	AlertCooldownHours  *int     `json:"alert_cooldown_hours"`
	ContactChannel      string   `json:"contact_channel"`
	ContactInfo         string   `json:"contact_info"`
	Remark              string   `json:"remark"`
	BillingIdentity     string   `json:"billing_identity"`
}

type sub2APIUsageResponse struct {
	Remaining *float64 `json:"remaining"`
	Balance   *float64 `json:"balance"`
	Unit      string   `json:"unit"`
}

type newAPIStatusResponse struct {
	Success bool `json:"success"`
	Data    struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
	} `json:"data"`
}

type newAPIUserSelfResponse struct {
	Success bool `json:"success"`
	Data    struct {
		Quota float64 `json:"quota"`
	} `json:"data"`
	Message string `json:"message"`
}

type futureAPIAuthResponse struct {
	Token        string `json:"token"`
	RefreshToken string `json:"refresh_token"`
	Data         *struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token"`
	} `json:"data,omitempty"`
}

type futureAPIUserSelfResponse struct {
	Balance float64 `json:"balance"`
	Data    *struct {
		Balance float64 `json:"balance"`
	} `json:"data,omitempty"`
}

func (s *Server) handleChannelBalanceOverview(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	overview, err := s.adminStore.ChannelBalanceOverview(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "channel balance overview unavailable")
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

func (s *Server) handlePutChannelBalanceSettings(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	var settings ChannelBalanceSettingsDTO
	if err := decodeJSON(r, &settings); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if settings.AutoRefreshMinutes < 0 || settings.AutoRefreshMinutes > maxChannelBalanceAutoRefreshMinutes {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("auto_refresh_minutes must be between 0 and %d", maxChannelBalanceAutoRefreshMinutes))
		return
	}
	if settings.CostSyncIntervalMinutes < 0 || settings.CostSyncIntervalMinutes > maxUpstreamCostSyncIntervalMinutes {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("cost_sync_interval_minutes must be between 0 and %d", maxUpstreamCostSyncIntervalMinutes))
		return
	}
	if err := s.adminStore.SaveChannelBalanceSettings(r.Context(), settings); err != nil {
		writeError(w, http.StatusServiceUnavailable, "channel balance settings unavailable")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleCreateChannelBalanceAccount(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	var req channelBalanceAccountRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	account, err := channelBalanceAccountFromRequest(req, true, ChannelBalanceAccountDTO{})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := s.adminStore.CreateChannelBalanceAccount(r.Context(), account)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, channelBalanceStoreErrorMessage(err))
		return
	}
	writeJSON(w, http.StatusOK, created)
}

func (s *Server) handleUpdateChannelBalanceAccount(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid account id")
		return
	}
	current, err := s.adminStore.GetChannelBalanceAccount(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "channel balance account not found")
		return
	}
	var req channelBalanceAccountRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	account, err := channelBalanceAccountFromRequest(req, false, current)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := s.adminStore.UpdateChannelBalanceAccount(r.Context(), id, account)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, channelBalanceStoreErrorMessage(err))
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteChannelBalanceAccount(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid account id")
		return
	}
	if err := s.adminStore.DeleteChannelBalanceAccount(r.Context(), id); err != nil {
		writeError(w, http.StatusServiceUnavailable, "channel balance account unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRefreshChannelBalanceAccount(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid account id")
		return
	}
	check, ok := s.checkNow(w, r, "balance", id)
	if !ok {
		return
	}
	if len(check.Balances) != 1 {
		writeError(w, http.StatusBadGateway, "balance unavailable")
		return
	}
	result := check.Balances[0]
	if !result.Success {
		writeError(w, http.StatusBadGateway, result.Message)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleRefreshAllChannelBalanceAccounts(w http.ResponseWriter, r *http.Request) {
	if check, ok := s.checkNow(w, r, "balance", 0); ok {
		writeJSON(w, http.StatusOK, check.Balances)
	}
}

func (s *Server) refreshChannelBalanceAccountContext(ctx context.Context, account ChannelBalanceAccountDTO) ChannelBalanceRefreshResultDTO {
	if p, ok := ctx.Value(manualBalanceKey{}).(*ManualBalancePolicy); ok &&
		(p == nil || p.AllowAccount == nil || !p.AllowAccount(account.ID, account.BaseURL)) {
		return ChannelBalanceRefreshResultDTO{ID: account.ID, Skipped: true}
	}
	balance, unit, err := queryChannelBalanceAccount(ctx, account)
	if err != nil {
		return ChannelBalanceRefreshResultDTO{ID: account.ID, Success: false, Message: err.Error()}
	}
	updatedAt := time.Now().Unix()
	updated, err := s.adminStore.UpdateChannelBalance(ctx, account.ID, balance, unit, updatedAt)
	if err != nil {
		return ChannelBalanceRefreshResultDTO{ID: account.ID, Success: false, Message: err.Error()}
	}
	alertSent, alertMessage := s.maybeSendLowBalanceAlert(ctx, updated, updatedAt)
	return ChannelBalanceRefreshResultDTO{ID: account.ID, Success: true, Balance: updated.Balance, ConvertedBalance: updated.ConvertedBalance, Unit: updated.Unit, LowBalanceAlertSent: alertSent, AlertMessage: alertMessage}
}

func (s *Server) RefreshAllChannelBalances(ctx context.Context) ([]ChannelBalanceRefreshResultDTO, error) {
	if s.adminStore == nil {
		return nil, errors.New("admin store is not configured")
	}
	overview, err := s.adminStore.ChannelBalanceOverview(ctx)
	if err != nil {
		return nil, errors.New("channel balance overview unavailable")
	}
	return s.RefreshBalanceTargets(ctx, overview)
}

func (s *Server) RefreshBalanceTargets(ctx context.Context, overview ChannelBalanceOverviewDTO) ([]ChannelBalanceRefreshResultDTO, error) {
	results := make([]ChannelBalanceRefreshResultDTO, 0, len(overview.Items))
	for _, item := range overview.Items {
		if !item.Enabled {
			continue
		}
		if err := ctx.Err(); err != nil {
			return results, err
		}
		account, err := s.adminStore.GetChannelBalanceAccount(ctx, item.ID)
		if err != nil {
			results = append(results, ChannelBalanceRefreshResultDTO{ID: item.ID, Success: false, Message: err.Error()})
			continue
		}
		if account.Enabled {
			results = append(results, s.refreshChannelBalanceAccountContext(ctx, account))
		}
	}
	return results, nil
}

type balanceRefreshTicker interface {
	C() <-chan time.Time
	Stop()
}

type realBalanceRefreshTicker struct {
	*time.Ticker
}

func (t realBalanceRefreshTicker) C() <-chan time.Time {
	return t.Ticker.C
}

type ChannelBalanceAutoRefreshConfig struct {
	CheckInterval time.Duration
	NewTicker     func(time.Duration) balanceRefreshTicker
	Logger        *log.Logger
}

func (s *Server) RunChannelBalanceAutoRefresher(ctx context.Context, cfg ChannelBalanceAutoRefreshConfig) error {
	if s.adminStore == nil {
		return nil
	}
	interval := cfg.CheckInterval
	if interval <= 0 {
		interval = time.Minute
	}
	newTicker := cfg.NewTicker
	if newTicker == nil {
		newTicker = func(duration time.Duration) balanceRefreshTicker {
			return realBalanceRefreshTicker{Ticker: time.NewTicker(duration)}
		}
	}
	logger := cfg.Logger
	if logger == nil {
		logger = log.Default()
	}
	ticker := newTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C():
			s.runChannelBalanceAutoRefreshOnce(ctx, logger)
		}
	}
}

func (s *Server) runChannelBalanceAutoRefreshOnce(ctx context.Context, logger *log.Logger) {
	startedAt := time.Now()
	overview, err := s.adminStore.ChannelBalanceOverview(ctx)
	if err != nil {
		logger.Printf("channel balance auto refresh: load overview: %v", err)
		recordBackgroundTask(s.adminStore, ctx, "balance_sync", false, err.Error(), startedAt, logger)
		alertBackgroundTaskFailure(ctx, s.adminStore, s.notifier, "balance_sync", err.Error(), startedAt, logger)
		return
	}
	if overview.Settings.AutoRefreshMinutes <= 0 {
		return
	}
	now := time.Now().Unix()
	nextDue := overview.Summary.LastRefreshTime + int64(overview.Settings.AutoRefreshMinutes)*60
	if overview.Summary.LastRefreshTime > 0 && now < nextDue {
		return
	}
	results, err := s.RefreshAllChannelBalances(ctx)
	if err != nil {
		logger.Printf("channel balance auto refresh: %v", err)
		recordBackgroundTask(s.adminStore, ctx, "balance_sync", false, err.Error(), startedAt, logger)
		alertBackgroundTaskFailure(ctx, s.adminStore, s.notifier, "balance_sync", err.Error(), startedAt, logger)
		return
	}
	failed := 0
	firstFailure := ""
	for _, result := range results {
		if !result.Success {
			failed++
			if firstFailure == "" {
				firstFailure = result.Message
			}
		}
	}
	logger.Printf("channel balance auto refresh completed: total=%d failed=%d interval_minutes=%d", len(results), failed, overview.Settings.AutoRefreshMinutes)
	message := firstFailure
	if message == "" {
		message = "同步完成"
	}
	recordBackgroundTask(s.adminStore, ctx, "balance_sync", failed == 0, message, startedAt, logger)
	if failed > 0 {
		alertBackgroundTaskFailure(ctx, s.adminStore, s.notifier, "balance_sync", message, startedAt, logger)
	}
}

func channelBalanceAccountFromRequest(req channelBalanceAccountRequest, isCreate bool, current ChannelBalanceAccountDTO) (ChannelBalanceAccountDTO, error) {
	account := current
	account.Name = strings.TrimSpace(req.Name)
	account.Type = normalizeChannelBalanceType(req.Type)
	account.BaseURL = strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	account.RechargeURL = strings.TrimSpace(req.RechargeURL)
	account.ContactChannel = normalizeContactChannel(req.ContactChannel)
	account.ContactInfo = strings.TrimSpace(req.ContactInfo)
	account.Remark = strings.TrimSpace(req.Remark)
	account.BillingIdentity = strings.TrimSpace(req.BillingIdentity)
	if req.Key != nil {
		nextKey := strings.TrimSpace(*req.Key)
		if nextKey != "" || isCreate {
			account.Key = nextKey
		}
	}
	if req.UpstreamUserID != nil {
		account.UpstreamUserID = *req.UpstreamUserID
	}
	account.Sub2APIEmail = strings.TrimSpace(req.Sub2APIEmail)
	if req.Sub2APIPassword != nil {
		nextPassword := strings.TrimSpace(*req.Sub2APIPassword)
		if nextPassword != "" || isCreate {
			account.Sub2APIPassword = nextPassword
		}
	}
	if req.RechargeMultiplier != nil {
		account.RechargeMultiplier = *req.RechargeMultiplier
	} else if isCreate && account.RechargeMultiplier <= 0 {
		account.RechargeMultiplier = 1
	}
	if req.BalanceExchangeRate != nil {
		account.BalanceExchangeRate = *req.BalanceExchangeRate
	} else if isCreate && account.BalanceExchangeRate <= 0 {
		account.BalanceExchangeRate = 1
	}
	if req.CostSyncEnabled != nil {
		account.CostSyncEnabled = *req.CostSyncEnabled
	}
	if req.CostSyncLocked != nil {
		account.CostSyncLocked = *req.CostSyncLocked
	}
	if req.Enabled != nil {
		account.Enabled = *req.Enabled
	} else if isCreate {
		account.Enabled = true
	}
	if req.Threshold != nil {
		account.Threshold = *req.Threshold
	}
	if req.AlertEnabled != nil {
		account.AlertEnabled = *req.AlertEnabled
	}
	if req.AlertCooldownHours != nil {
		account.AlertCooldownHours = *req.AlertCooldownHours
	} else if isCreate {
		account.AlertCooldownHours = defaultBalanceAlertCooldownHours
	}
	account.AlertCooldownHours = normalizeBalanceAlertCooldown(account.AlertCooldownHours)
	if account.Unit == "" {
		account.Unit = defaultBalanceUnit
	}
	if err := validateChannelBalanceAccount(account, isCreate); err != nil {
		return ChannelBalanceAccountDTO{}, err
	}
	return account, nil
}

func validateChannelBalanceAccount(account ChannelBalanceAccountDTO, isCreate bool) error {
	if account.Name == "" {
		return errors.New("name is required")
	}
	if account.Type == "" {
		return errors.New("type must be newapi or sub2api")
	}
	if account.BaseURL == "" {
		return errors.New("base_url is required")
	}
	if isCreate && account.Type != channelBalanceTypeFutureAPI && strings.TrimSpace(account.Key) == "" {
		return errors.New("key is required")
	}
	if account.Type == channelBalanceTypeNewAPI && account.UpstreamUserID <= 0 {
		return errors.New("upstream_user_id is required for newapi")
	}
	if account.Type == channelBalanceTypeFutureAPI && (strings.TrimSpace(account.Sub2APIEmail) == "" || strings.TrimSpace(account.Sub2APIPassword) == "") {
		return errors.New("email and password are required for futureapi")
	}
	if account.RechargeMultiplier <= 0 {
		return errors.New("recharge_multiplier must be greater than 0")
	}
	if account.BalanceExchangeRate <= 0 {
		return errors.New("balance_exchange_rate must be greater than 0")
	}
	if account.CostSyncEnabled {
		if account.Type == channelBalanceTypeSub2API && (strings.TrimSpace(account.Sub2APIEmail) == "" || strings.TrimSpace(account.Sub2APIPassword) == "") {
			return errors.New("sub2api_email and sub2api_password are required for sub2api cost sync")
		}
		if account.Type == channelBalanceTypeNewAPI && strings.TrimSpace(account.Key) == "" {
			return errors.New("key is required for newapi cost sync")
		}
		if account.Type == channelBalanceTypeFutureAPI {
			return errors.New("futureapi cost sync is not supported")
		}
	}
	if account.Threshold < 0 {
		return errors.New("threshold must be greater than or equal to 0")
	}
	return nil
}

func sanitizeChannelBalanceAccount(account ChannelBalanceAccountDTO) ChannelBalanceAccountDTO {
	account.HasKey = strings.TrimSpace(account.Key) != ""
	account.Key = ""
	account.HasSub2APIPassword = strings.TrimSpace(account.Sub2APIPassword) != ""
	account.Sub2APIPassword = ""
	account.AlertCooldownHours = normalizeBalanceAlertCooldown(account.AlertCooldownHours)
	if account.RechargeMultiplier <= 0 {
		account.RechargeMultiplier = 1
	}
	if account.BalanceExchangeRate <= 0 {
		account.BalanceExchangeRate = 1
	}
	account.ConvertedBalance = ConvertedChannelBalance(account.Balance, account.BalanceExchangeRate)
	account.LowBalance = account.Enabled && account.Threshold > 0 && account.ConvertedBalance < account.Threshold
	if account.Unit == "" {
		account.Unit = defaultBalanceUnit
	}
	return account
}

func ConvertedChannelBalance(balance float64, exchangeRate float64) float64 {
	if exchangeRate <= 0 {
		exchangeRate = 1
	}
	return balance / exchangeRate
}

func normalizeChannelBalanceType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case channelBalanceTypeNewAPI:
		return channelBalanceTypeNewAPI
	case channelBalanceTypeSub2API:
		return channelBalanceTypeSub2API
	case channelBalanceTypeFutureAPI:
		return channelBalanceTypeFutureAPI
	default:
		return ""
	}
}

func normalizeContactChannel(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "wechat", "qq", "telegram":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return ""
	}
}

func channelBalanceStoreErrorMessage(err error) string {
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "integer out of range") {
		return "NewAPI 用户 ID 超出数据库整数范围，请升级余额账户表 upstream_user_id 为 BIGINT"
	}
	return "channel balance account unavailable"
}

func normalizeBalanceAlertCooldown(hours int) int {
	if hours <= 0 {
		return defaultBalanceAlertCooldownHours
	}
	return hours
}

func parseInt64PathValue(r *http.Request, name string) (int64, error) {
	return strconv.ParseInt(r.PathValue(name), 10, 64)
}

func queryChannelBalanceAccount(ctx context.Context, account ChannelBalanceAccountDTO) (float64, string, error) {
	switch normalizeChannelBalanceType(account.Type) {
	case channelBalanceTypeSub2API:
		return querySub2APIAccountBalance(ctx, account)
	case channelBalanceTypeNewAPI:
		return queryNewAPIAccountBalance(ctx, account)
	case channelBalanceTypeFutureAPI:
		return queryFutureAPIAccountBalance(ctx, account)
	default:
		return 0, "", errors.New("invalid channel balance account type")
	}
}

func querySub2APIAccountBalance(ctx context.Context, account ChannelBalanceAccountDTO) (float64, string, error) {
	var response sub2APIUsageResponse
	if err := getAccountJSON(ctx, http.MethodGet, account.BaseURL+"/v1/usage", account, nil, &response); err != nil {
		return 0, "", err
	}
	unit := strings.TrimSpace(response.Unit)
	if unit == "" {
		unit = defaultBalanceUnit
	}
	if response.Remaining != nil {
		return *response.Remaining, unit, nil
	}
	if response.Balance != nil {
		return *response.Balance, unit, nil
	}
	return 0, unit, errors.New("sub2api usage response missing remaining or balance")
}

func queryNewAPIAccountBalance(ctx context.Context, account ChannelBalanceAccountDTO) (float64, string, error) {
	if account.UpstreamUserID <= 0 {
		return 0, "", errors.New("newapi upstream_user_id is required")
	}
	var status newAPIStatusResponse
	if err := getAccountJSON(ctx, http.MethodGet, account.BaseURL+"/api/status", account, nil, &status); err != nil {
		return 0, "", err
	}
	quotaPerUnit := status.Data.QuotaPerUnit
	if quotaPerUnit <= 0 {
		quotaPerUnit = 500000
	}

	var userSelf newAPIUserSelfResponse
	headers := map[string]string{"New-Api-User": strconv.FormatInt(account.UpstreamUserID, 10)}
	if err := getAccountJSON(ctx, http.MethodGet, account.BaseURL+"/api/user/self", account, headers, &userSelf); err != nil {
		return 0, "", err
	}
	if !userSelf.Success {
		message := strings.TrimSpace(userSelf.Message)
		if message == "" {
			message = "newapi user balance response failed"
		}
		return 0, "", errors.New(message)
	}
	return userSelf.Data.Quota / quotaPerUnit, defaultBalanceUnit, nil
}

func queryFutureAPIAccountBalance(ctx context.Context, account ChannelBalanceAccountDTO) (float64, string, error) {
	email := strings.TrimSpace(account.Sub2APIEmail)
	password := strings.TrimSpace(account.Sub2APIPassword)
	if email == "" || password == "" {
		return 0, "", errors.New("futureapi email and password are required")
	}
	loginBody, err := json.Marshal(map[string]string{"email": email, "password": password})
	if err != nil {
		return 0, "", err
	}
	var auth futureAPIAuthResponse
	if err := requestAccountJSON(ctx, http.MethodPost, account.BaseURL+"/api/v1/auth/login", loginBody, "", nil, &auth); err != nil {
		return 0, "", fmt.Errorf("futureapi login failed: %w", err)
	}
	token := strings.TrimSpace(auth.Token)
	if token == "" && auth.Data != nil {
		token = strings.TrimSpace(auth.Data.Token)
	}
	if token == "" {
		return 0, "", errors.New("futureapi login response missing token")
	}
	var user futureAPIUserSelfResponse
	if err := requestAccountJSON(ctx, http.MethodGet, account.BaseURL+"/api/v1/auth/me", nil, token, nil, &user); err != nil {
		return 0, "", fmt.Errorf("futureapi user balance failed: %w", err)
	}
	balance := user.Balance
	if user.Data != nil {
		balance = user.Data.Balance
	}
	return balance, defaultBalanceUnit, nil
}

func getAccountJSON(ctx context.Context, method, url string, account ChannelBalanceAccountDTO, headers map[string]string, dst any) error {
	return requestAccountJSON(ctx, method, url, nil, account.Key, headers, dst)
}

func requestAccountJSON(ctx context.Context, method, url string, body []byte, token string, headers map[string]string, dst any) error {
	request, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if len(body) > 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	if strings.TrimSpace(token) != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	client := operationClient(channelBalanceRefreshTimeout)
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("upstream status code: %d", response.StatusCode)
	}
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(responseBody, dst); err != nil {
		return err
	}
	return nil
}
