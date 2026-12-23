package httpapi

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const dailyProfitTimezone = "Asia/Shanghai"
const newAPILogPageSize = 100
const newAPIDefaultQuotaPerUnit = 500000
const dailyProfitCacheTTL = 30 * time.Second
const dailyProfitStaleTTL = 10 * time.Minute

type dailyProfitCache struct {
	ctx           context.Context
	workers       sync.WaitGroup
	mu            sync.Mutex
	entries       map[string]dailyProfitCacheEntry
	inflight      map[string]bool
	trends        map[string]dailyProfitTrendCacheEntry
	trendInflight map[string]bool
}

type dailyProfitCacheEntry struct {
	value      DailyProfitOverviewDTO
	expiresAt  time.Time
	staleUntil time.Time
}

type dailyProfitTrendCacheEntry struct {
	value      DailyProfitTrendDTO
	expiresAt  time.Time
	staleUntil time.Time
}

func newDailyProfitCache() *dailyProfitCache {
	return &dailyProfitCache{
		ctx:           context.Background(),
		entries:       make(map[string]dailyProfitCacheEntry),
		inflight:      make(map[string]bool),
		trends:        make(map[string]dailyProfitTrendCacheEntry),
		trendInflight: make(map[string]bool),
	}
}

func (c *dailyProfitCache) get(date string, summaryOnly bool, now time.Time) (DailyProfitOverviewDTO, bool) {
	if c == nil {
		return DailyProfitOverviewDTO{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key := dailyProfitCacheKey(date, summaryOnly)
	entry, ok := c.entries[key]
	if !ok || !entry.expiresAt.After(now) {
		return DailyProfitOverviewDTO{}, false
	}
	return entry.value, true
}

func (c *dailyProfitCache) getStale(date string, summaryOnly bool, now time.Time) (DailyProfitOverviewDTO, bool) {
	if c == nil {
		return DailyProfitOverviewDTO{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[dailyProfitCacheKey(date, summaryOnly)]
	if !ok || !entry.staleUntil.After(now) {
		return DailyProfitOverviewDTO{}, false
	}
	return entry.value, true
}

func (c *dailyProfitCache) begin(date string, summaryOnly bool) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key := dailyProfitCacheKey(date, summaryOnly)
	if c.inflight[key] {
		return false
	}
	c.inflight[key] = true
	return true
}

func (c *dailyProfitCache) finish(date string, summaryOnly bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.inflight, dailyProfitCacheKey(date, summaryOnly))
	c.mu.Unlock()
}

func (c *dailyProfitCache) getTrend(date string, days int, now time.Time) (DailyProfitTrendDTO, bool) {
	if c == nil {
		return DailyProfitTrendDTO{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.trends[dailyProfitTrendCacheKey(date, days)]
	if !ok || !entry.expiresAt.After(now) {
		return DailyProfitTrendDTO{}, false
	}
	return entry.value, true
}

func (c *dailyProfitCache) getStaleTrend(date string, days int, now time.Time) (DailyProfitTrendDTO, bool) {
	if c == nil {
		return DailyProfitTrendDTO{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.trends[dailyProfitTrendCacheKey(date, days)]
	if !ok || !entry.staleUntil.After(now) {
		return DailyProfitTrendDTO{}, false
	}
	return entry.value, ok
}

func (c *dailyProfitCache) beginTrend(date string, days int) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key := dailyProfitTrendCacheKey(date, days)
	if c.trendInflight[key] {
		return false
	}
	c.trendInflight[key] = true
	return true
}

func (c *dailyProfitCache) finishTrend(date string, days int) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.trendInflight, dailyProfitTrendCacheKey(date, days))
	c.mu.Unlock()
}

func (c *dailyProfitCache) putTrend(date string, days int, value DailyProfitTrendDTO, now time.Time) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.trends[dailyProfitTrendCacheKey(date, days)] = dailyProfitTrendCacheEntry{value: value, expiresAt: now.Add(dailyProfitCacheTTL), staleUntil: now.Add(dailyProfitStaleTTL)}
	c.mu.Unlock()
}

func dailyProfitTrendCacheKey(date string, days int) string {
	return fmt.Sprintf("%s:%d", date, days)
}

func (c *dailyProfitCache) put(date string, summaryOnly bool, value DailyProfitOverviewDTO, now time.Time) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries[dailyProfitCacheKey(date, summaryOnly)] = dailyProfitCacheEntry{value: value, expiresAt: now.Add(dailyProfitCacheTTL), staleUntil: now.Add(dailyProfitStaleTTL)}
	c.mu.Unlock()
}

func dailyProfitCacheKey(date string, summaryOnly bool) string {
	if summaryOnly {
		return date + ":summary"
	}
	return date + ":full"
}

type dailyProfitReporter struct {
	store        AdminStore
	client       upstreamCostSyncClient
	now          func() time.Time
	summaryOnly  bool
	quotaPerUnit map[int64]float64
	quotaMu      *sync.Mutex
	cache        *dailyProfitCache
}

func (s *Server) handleDailyProfitOverview(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	reporter := dailyProfitReporter{
		store:  s.adminStore,
		client: operationClient(upstreamCostSyncHTTPTimeout),
		now:    time.Now,
	}
	query, start, end, err := dailyProfitQuery(r.URL.Query().Get("date"), time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if overview, ok := s.dailyProfitCache.get(query.Date, false, time.Now()); ok {
		overview.AggregationStatus = "ready"
		overview.Stale = false
		overview.RetryAfterSeconds = 0
		writeJSON(w, http.StatusOK, overview)
		return
	}
	if overview, ok := s.dailyProfitCache.getStale(query.Date, false, time.Now()); ok {
		overview.AggregationStatus = "refreshing"
		overview.Stale = true
		overview.RetryAfterSeconds = 2
		s.startDailyProfitOverview(reporter, query.Date)
		writeJSON(w, http.StatusOK, overview)
		return
	}
	s.startDailyProfitOverview(reporter, query.Date)
	w.Header().Set("Retry-After", "2")
	writeJSON(w, http.StatusAccepted, DailyProfitOverviewDTO{
		Date: query.Date, Timezone: query.Timezone, StartAt: start.Format(time.RFC3339), EndAt: end.Format(time.RFC3339),
		Complete: false, UpstreamCosts: []DailyProfitUpstreamCostDTO{}, Warnings: []string{},
		AggregationStatus: "refreshing", RetryAfterSeconds: 2,
	})
}

func (s *Server) handleDailyProfitTrend(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	reporter := dailyProfitReporter{
		store:  s.adminStore,
		client: operationClient(upstreamCostSyncHTTPTimeout),
		now:    time.Now,
	}
	days := 7
	if rawDays := strings.TrimSpace(r.URL.Query().Get("days")); rawDays != "" {
		parsed, err := strconv.Atoi(rawDays)
		if err != nil {
			writeError(w, http.StatusBadRequest, "days must be a number")
			return
		}
		days = parsed
	}
	if days < 2 {
		days = 2
	}
	if days > 14 {
		days = 14
	}
	query, _, _, err := dailyProfitQuery(r.URL.Query().Get("date"), time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if trend, ok := s.dailyProfitCache.getTrend(query.Date, days, time.Now()); ok {
		trend.AggregationStatus = "ready"
		trend.Stale = false
		trend.RetryAfterSeconds = 0
		writeJSON(w, http.StatusOK, trend)
		return
	}
	if trend, ok := s.dailyProfitCache.getStaleTrend(query.Date, days, time.Now()); ok {
		trend.AggregationStatus = "refreshing"
		trend.Stale = true
		trend.RetryAfterSeconds = 2
		s.startDailyProfitTrend(reporter, query.Date, days)
		writeJSON(w, http.StatusOK, trend)
		return
	}
	s.startDailyProfitTrend(reporter, query.Date, days)
	w.Header().Set("Retry-After", "2")
	writeJSON(w, http.StatusAccepted, DailyProfitTrendDTO{
		Date: query.Date, Timezone: query.Timezone, Days: days, Points: []DailyProfitTrendPoint{},
		AggregationStatus: "refreshing", RetryAfterSeconds: 2,
	})
}

func (s *Server) startDailyProfitOverview(reporter dailyProfitReporter, date string) {
	if !s.dailyProfitCache.begin(date, false) {
		return
	}
	s.dailyProfitCache.workers.Go(func() {
		defer s.dailyProfitCache.finish(date, false)
		ctx, cancel := context.WithTimeout(s.dailyProfitCache.ctx, 2*time.Minute)
		defer cancel()
		reporter.cache = nil
		overview, err := reporter.Overview(ctx, date)
		if err != nil {
			return
		}
		overview.AggregationStatus = "ready"
		overview.Stale = false
		overview.RetryAfterSeconds = 0
		s.dailyProfitCache.put(date, false, overview, time.Now())
	})
}

func (s *Server) startDailyProfitTrend(reporter dailyProfitReporter, date string, days int) {
	if !s.dailyProfitCache.beginTrend(date, days) {
		return
	}
	s.dailyProfitCache.workers.Go(func() {
		defer s.dailyProfitCache.finishTrend(date, days)
		ctx, cancel := context.WithTimeout(s.dailyProfitCache.ctx, 3*time.Minute)
		defer cancel()
		reporter.cache = s.dailyProfitCache
		trend, err := reporter.Trend(ctx, date, days)
		if err != nil {
			return
		}
		trend.AggregationStatus = "ready"
		trend.Stale = false
		trend.RetryAfterSeconds = 0
		s.dailyProfitCache.putTrend(date, days, trend, time.Now())
	})
}

func (r dailyProfitReporter) Overview(ctx context.Context, date string) (DailyProfitOverviewDTO, error) {
	if r.store == nil {
		return DailyProfitOverviewDTO{}, errors.New("admin store is not configured")
	}
	if r.client == nil {
		r.client = operationClient(upstreamCostSyncHTTPTimeout)
	}
	if r.now == nil {
		r.now = time.Now
	}
	query, start, end, err := dailyProfitQuery(date, r.now())
	if err != nil {
		return DailyProfitOverviewDTO{}, err
	}
	if cached, ok := r.cache.get(query.Date, r.summaryOnly, r.now()); ok {
		return cached, nil
	}

	var income DailyProfitIncomeDTO
	var incomeErr error
	var costs []DailyProfitUpstreamCostDTO
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		income, incomeErr = r.store.DailyProfitIncome(ctx, query)
	}()
	go func() {
		defer wg.Done()
		costs = r.upstreamCosts(ctx, query)
	}()
	wg.Wait()
	err = incomeErr
	if err != nil {
		income = DailyProfitIncomeDTO{
			NewAPI:        DailyProfitIncomeSourceDTO{Name: "NewAPI", Status: "error", Message: err.Error()},
			Sub2APIDirect: DailyProfitIncomeSourceDTO{Name: "Sub2API 直连下游", Status: "error", Message: err.Error()},
		}
	}
	overview := DailyProfitOverviewDTO{
		Date:          query.Date,
		Timezone:      query.Timezone,
		StartAt:       start.Format(time.RFC3339),
		EndAt:         end.Format(time.RFC3339),
		Complete:      true,
		Income:        income,
		UpstreamCosts: costs,
		Warnings:      []string{},
		UpdatedAt:     r.now().UTC().Format(time.RFC3339),
	}
	overview.Summary.NewAPIIncome = roundMoney(income.NewAPI.Amount)
	overview.Summary.Sub2APIDirectIncome = roundMoney(income.Sub2APIDirect.Amount)
	overview.Summary.Income = roundMoney(overview.Summary.NewAPIIncome + overview.Summary.Sub2APIDirectIncome)
	overview.Summary.IncomeRequests = income.NewAPI.Requests + income.Sub2APIDirect.Requests
	overview.Summary.IncomeTokens = income.NewAPI.Tokens + income.Sub2APIDirect.Tokens
	if !dailyProfitSourceOK(income.NewAPI) {
		overview.Complete = false
		overview.Warnings = append(overview.Warnings, fmt.Sprintf("%s：%s", defaultIfBlank(income.NewAPI.Name, "NewAPI"), defaultIfBlank(income.NewAPI.Message, income.NewAPI.Status)))
	}
	if !dailyProfitSourceOK(income.Sub2APIDirect) {
		overview.Complete = false
		overview.Warnings = append(overview.Warnings, fmt.Sprintf("%s：%s", defaultIfBlank(income.Sub2APIDirect.Name, "Sub2API 直连下游"), defaultIfBlank(income.Sub2APIDirect.Message, income.Sub2APIDirect.Status)))
	}
	for _, cost := range costs {
		switch cost.Status {
		case "ok":
			overview.Summary.UpstreamCost = roundMoney(overview.Summary.UpstreamCost + cost.ConvertedCost)
			overview.Summary.UpstreamRequests += cost.Requests
			overview.Summary.UpstreamTokens += cost.Tokens
			overview.Summary.SuccessfulCostSources++
			continue
		case "duplicate":
			continue
		case "unsupported":
			overview.Complete = false
			continue
		}
		overview.Complete = false
		overview.Summary.FailedCostSources++
		overview.Warnings = append(overview.Warnings, fmt.Sprintf("%s：%s", defaultIfBlank(cost.BalanceAccountName, cost.BaseURL), defaultIfBlank(cost.Message, cost.Status)))
	}
	overview.Summary.Profit = roundMoney(overview.Summary.Income - overview.Summary.UpstreamCost)
	if overview.Summary.Income > 0 {
		overview.Summary.ProfitRate = roundMoney(overview.Summary.Profit / overview.Summary.Income * 100)
	}
	r.cache.put(query.Date, r.summaryOnly, overview, r.now())
	return overview, nil
}

func (r dailyProfitReporter) Trend(ctx context.Context, date string, days int) (DailyProfitTrendDTO, error) {
	if days < 2 {
		days = 2
	}
	if days > 14 {
		days = 14
	}
	query, start, _, err := dailyProfitQuery(date, r.nowOrDefault()())
	if err != nil {
		return DailyProfitTrendDTO{}, err
	}
	trend := DailyProfitTrendDTO{
		Date:      query.Date,
		Timezone:  query.Timezone,
		Days:      days,
		Points:    make([]DailyProfitTrendPoint, days),
		UpdatedAt: r.nowOrDefault()().UTC().Format(time.RFC3339),
	}
	var wg sync.WaitGroup
	limit := make(chan struct{}, 3)
	errs := make(chan error, days)
	quotaPerUnit := map[int64]float64{}
	quotaMu := &sync.Mutex{}
	for index := 0; index < days; index++ {
		index := index
		day := start.AddDate(0, 0, index-(days-1)).Format(time.DateOnly)
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case limit <- struct{}{}:
				defer func() { <-limit }()
			case <-ctx.Done():
				errs <- ctx.Err()
				return
			}
			worker := r
			worker.summaryOnly = true
			worker.quotaPerUnit = quotaPerUnit
			worker.quotaMu = quotaMu
			overview, overviewErr := worker.Overview(ctx, day)
			if overviewErr != nil {
				errs <- overviewErr
				return
			}
			trend.Points[index] = DailyProfitTrendPoint{
				Date: overview.Date, Income: overview.Summary.Income, UpstreamCost: overview.Summary.UpstreamCost,
				Profit: overview.Summary.Profit, ProfitRate: overview.Summary.ProfitRate, Complete: overview.Complete,
			}
		}()
	}
	wg.Wait()
	close(errs)
	if err := <-errs; err != nil {
		return DailyProfitTrendDTO{}, err
	}
	return trend, nil
}

func (r dailyProfitReporter) nowOrDefault() func() time.Time {
	if r.now != nil {
		return r.now
	}
	return time.Now
}

func dailyProfitQuery(date string, now time.Time) (DailyProfitQueryDTO, time.Time, time.Time, error) {
	location := dailyProfitLocation()
	date = strings.TrimSpace(date)
	if date == "" {
		date = now.In(location).Format(time.DateOnly)
	}
	day, err := time.ParseInLocation(time.DateOnly, date, location)
	if err != nil {
		return DailyProfitQueryDTO{}, time.Time{}, time.Time{}, errors.New("date must use YYYY-MM-DD")
	}
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, location)
	end := start.AddDate(0, 0, 1)
	return DailyProfitQueryDTO{Date: start.Format(time.DateOnly), Timezone: dailyProfitTimezone}, start, end, nil
}

func dailyProfitLocation() *time.Location {
	location, err := time.LoadLocation(dailyProfitTimezone)
	if err == nil {
		return location
	}
	return time.FixedZone(dailyProfitTimezone, 8*60*60)
}

func (r dailyProfitReporter) upstreamCosts(ctx context.Context, query DailyProfitQueryDTO) []DailyProfitUpstreamCostDTO {
	overview, err := r.store.ChannelBalanceOverview(ctx)
	if err != nil {
		return []DailyProfitUpstreamCostDTO{{
			Status:  "error",
			Message: "读取上游账户失败：" + err.Error(),
		}}
	}
	costs := []DailyProfitUpstreamCostDTO{}
	accounts := []ChannelBalanceAccountDTO{}
	seenBilling := map[string]DailyProfitUpstreamCostDTO{}
	for _, item := range overview.Items {
		if !item.Enabled {
			continue
		}
		account, err := r.store.GetChannelBalanceAccount(ctx, item.ID)
		if err != nil {
			costs = append(costs, DailyProfitUpstreamCostDTO{
				BalanceAccountID:   item.ID,
				BalanceAccountName: item.Name,
				UpstreamType:       item.Type,
				BaseURL:            item.BaseURL,
				Status:             "error",
				Message:            err.Error(),
			})
			continue
		}
		if key := dailyProfitBillingKey(account); key != "" {
			if first, ok := seenBilling[key]; ok {
				costs = append(costs, duplicateDailyProfitUpstreamCost(account, first))
				continue
			}
			seenBilling[key] = DailyProfitUpstreamCostDTO{
				BalanceAccountID:   account.ID,
				BalanceAccountName: account.Name,
				UpstreamType:       account.Type,
				BaseURL:            account.BaseURL,
			}
		}
		accounts = append(accounts, account)
		costs = append(costs, DailyProfitUpstreamCostDTO{})
	}
	var wg sync.WaitGroup
	limit := make(chan struct{}, 4)
	accountIndex := 0
	for index := range costs {
		if costs[index].Status != "" {
			continue
		}
		account := accounts[accountIndex]
		accountIndex++
		wg.Add(1)
		go func(resultIndex int, item ChannelBalanceAccountDTO) {
			defer wg.Done()
			select {
			case limit <- struct{}{}:
				defer func() { <-limit }()
			case <-ctx.Done():
				costs[resultIndex] = DailyProfitUpstreamCostDTO{
					BalanceAccountID: item.ID, BalanceAccountName: item.Name, UpstreamType: item.Type,
					BaseURL: item.BaseURL, Status: "error", Message: ctx.Err().Error(),
				}
				return
			}
			costs[resultIndex] = r.queryUpstreamCost(ctx, query, item)
		}(index, account)
	}
	wg.Wait()
	return costs
}

func dailyProfitBillingKey(account ChannelBalanceAccountDTO) string {
	accountType := normalizeChannelBalanceType(account.Type)
	if billingIdentity := strings.ToLower(strings.TrimSpace(account.BillingIdentity)); billingIdentity != "" {
		return accountType + ":billing:" + billingIdentity
	}
	if baseURL := normalizeBaseURLForBilling(account.BaseURL); baseURL != "" {
		return accountType + ":base_url:" + baseURL
	}
	return ""
}

func normalizeBaseURLForBilling(value string) string {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" {
		return normalizeBaseURL(value)
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Host))
	if parsed.User != nil {
		host = strings.TrimPrefix(host, parsed.User.String()+"@")
	}
	hostname := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		hostname = h
	} else if strings.Count(host, ":") == 0 {
		hostname = host
	}
	if ip := net.ParseIP(strings.Trim(hostname, "[]")); ip != nil {
		parsed.Host = ip.String()
		if parsed.Path == "" {
			parsed.Path = ""
		}
		parsed.RawQuery = ""
		parsed.Fragment = ""
		return normalizeBaseURL(parsed.String())
	}
	return normalizeBaseURL(value)
}

func duplicateDailyProfitUpstreamCost(account ChannelBalanceAccountDTO, first DailyProfitUpstreamCostDTO) DailyProfitUpstreamCostDTO {
	rechargeMultiplier := account.RechargeMultiplier
	if rechargeMultiplier <= 0 {
		rechargeMultiplier = 1
	}
	return DailyProfitUpstreamCostDTO{
		BalanceAccountID:   account.ID,
		BalanceAccountName: account.Name,
		UpstreamType:       account.Type,
		BaseURL:            account.BaseURL,
		Status:             "duplicate",
		Message:            fmt.Sprintf("同一上游计费账户已由 %s 统计，本入口不重复计入成本", defaultIfBlank(first.BalanceAccountName, first.BaseURL)),
		RechargeMultiplier: rechargeMultiplier,
	}
}

func (r dailyProfitReporter) queryUpstreamCost(ctx context.Context, query DailyProfitQueryDTO, account ChannelBalanceAccountDTO) DailyProfitUpstreamCostDTO {
	result := DailyProfitUpstreamCostDTO{
		BalanceAccountID:   account.ID,
		BalanceAccountName: account.Name,
		UpstreamType:       account.Type,
		BaseURL:            account.BaseURL,
		RechargeMultiplier: account.RechargeMultiplier,
		Status:             "ok",
	}
	if result.RechargeMultiplier <= 0 {
		result.RechargeMultiplier = 1
	}
	switch normalizeChannelBalanceType(account.Type) {
	case channelBalanceTypeNewAPI:
		return r.queryNewAPIUpstreamCost(ctx, query, account, result)
	case channelBalanceTypeSub2API:
		return r.querySub2APIUpstreamCost(ctx, query, account, result)
	default:
		result.Status = "unsupported"
		result.Message = "暂不支持从该类型上游读取真实使用日志"
		return result
	}
}

func (r dailyProfitReporter) querySub2APIUpstreamCost(ctx context.Context, query DailyProfitQueryDTO, account ChannelBalanceAccountDTO, result DailyProfitUpstreamCostDTO) DailyProfitUpstreamCostDTO {
	syncer := newUpstreamCostSyncer(r.store, r.client)
	token, err := syncer.loginSub2API(ctx, account)
	if err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}
	statsURL := strings.TrimRight(account.BaseURL, "/") + "/api/v1/usage/stats"
	params := url.Values{}
	params.Set("start_date", query.Date)
	params.Set("end_date", query.Date)
	params.Set("timezone", query.Timezone)
	params.Set("nocache", "1")
	payload, err := syncer.getJSONMap(ctx, http.MethodGet, statsURL+"?"+params.Encode(), token, nil, nil)
	if err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}
	data := objectFromAny(payload["data"])
	if data == nil {
		data = payload
	}
	result.Requests = int64(numberFromAny(data["total_requests"]))
	result.Tokens = int64(numberFromAny(data["total_tokens"]))
	result.StandardCost = numberFromAny(data["total_cost"])
	result.ActualCost = numberFromAny(data["total_actual_cost"])
	result.ConvertedCost = roundMoney(result.ActualCost * result.RechargeMultiplier)
	result.Message = "使用上游真实用量日志"
	return result
}

func (r dailyProfitReporter) queryNewAPIUpstreamCost(ctx context.Context, query DailyProfitQueryDTO, account ChannelBalanceAccountDTO, result DailyProfitUpstreamCostDTO) DailyProfitUpstreamCostDTO {
	if account.UpstreamUserID <= 0 {
		result.Status = "error"
		result.Message = "NewAPI 用户 ID 未配置"
		return result
	}
	headers := map[string]string{"New-Api-User": strconv.FormatInt(account.UpstreamUserID, 10)}
	syncer := newUpstreamCostSyncer(r.store, r.client)

	quotaPerUnit, err := r.queryNewAPIQuotaPerUnit(ctx, syncer, account)
	if err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}
	startTimestamp, endTimestamp, err := dailyProfitUnixRange(query)
	if err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}

	params := newAPIUsageParams(startTimestamp, endTimestamp)
	statURL := strings.TrimRight(account.BaseURL, "/") + "/api/log/self/stat?" + params.Encode()
	statPayload, err := syncer.getJSONMap(ctx, http.MethodGet, statURL, account.Key, headers, nil)
	if isUpstreamHTTPStatus(err, http.StatusBadRequest) {
		params.Del("type")
		statURL = strings.TrimRight(account.BaseURL, "/") + "/api/log/self/stat?" + params.Encode()
		statPayload, err = syncer.getJSONMap(ctx, http.MethodGet, statURL, account.Key, headers, nil)
	}
	if err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}
	statData := objectFromAny(statPayload["data"])
	if statData == nil {
		statData = statPayload
	}
	quota := numberFromAny(statData["quota"])
	result.ActualCost = roundMoney(quota / quotaPerUnit)
	result.StandardCost = result.ActualCost
	result.ConvertedCost = roundMoney(result.ActualCost * result.RechargeMultiplier)

	if r.summaryOnly {
		result.Message = "使用 NewAPI 汇总用量"
		return result
	}
	requests, tokens, err := r.queryNewAPIUsageLogTotals(ctx, syncer, account, headers, startTimestamp, endTimestamp)
	if err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}
	result.Requests = requests
	result.Tokens = tokens
	result.Message = "使用 NewAPI 真实用量日志"
	return result
}

func (r dailyProfitReporter) queryNewAPIQuotaPerUnit(ctx context.Context, syncer *upstreamCostSyncer, account ChannelBalanceAccountDTO) (float64, error) {
	if r.quotaMu != nil {
		r.quotaMu.Lock()
		defer r.quotaMu.Unlock()
	}
	if cached := r.quotaPerUnit[account.ID]; cached > 0 {
		return cached, nil
	}
	statusURL := strings.TrimRight(account.BaseURL, "/") + "/api/status"
	payload, err := syncer.getJSONMap(ctx, http.MethodGet, statusURL, account.Key, nil, nil)
	if err != nil {
		return 0, err
	}
	data := objectFromAny(payload["data"])
	if data == nil {
		data = payload
	}
	quotaPerUnit := numberFromAny(data["quota_per_unit"])
	if quotaPerUnit <= 0 {
		quotaPerUnit = newAPIDefaultQuotaPerUnit
	}
	if r.quotaPerUnit != nil {
		r.quotaPerUnit[account.ID] = quotaPerUnit
	}
	return quotaPerUnit, nil
}

func (r dailyProfitReporter) queryNewAPIUsageLogTotals(ctx context.Context, syncer *upstreamCostSyncer, account ChannelBalanceAccountDTO, headers map[string]string, startTimestamp, endTimestamp int64) (int64, int64, error) {
	var requests int64
	var tokens int64
	for page := 1; ; page++ {
		params := newAPIUsageParams(startTimestamp, endTimestamp)
		params.Set("p", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(newAPILogPageSize))
		logURL := strings.TrimRight(account.BaseURL, "/") + "/api/log/self?" + params.Encode()
		payload, err := syncer.getJSONMap(ctx, http.MethodGet, logURL, account.Key, headers, nil)
		if isUpstreamHTTPStatus(err, http.StatusBadRequest) {
			params.Del("type")
			logURL = strings.TrimRight(account.BaseURL, "/") + "/api/log/self?" + params.Encode()
			payload, err = syncer.getJSONMap(ctx, http.MethodGet, logURL, account.Key, headers, nil)
		}
		if err != nil {
			return 0, 0, err
		}
		data := objectFromAny(payload["data"])
		if data == nil {
			data = payload
		}
		items := extractObjectList(payload)
		if len(items) == 0 {
			return requests, tokens, nil
		}
		if requests == 0 {
			requests = int64(numberFromAny(data["total"]))
			if requests == 0 {
				requests = int64(numberFromAny(payload["total"]))
			}
		}
		for _, item := range items {
			tokens += int64(numberFromAny(item["prompt_tokens"]) + numberFromAny(item["completion_tokens"]))
		}
		if requests <= 0 {
			requests += int64(len(items))
			continue
		}
		if int64(page*newAPILogPageSize) >= requests {
			return requests, tokens, nil
		}
	}
}

func newAPIUsageParams(startTimestamp, endTimestamp int64) url.Values {
	params := url.Values{}
	params.Set("type", "2")
	params.Set("start_timestamp", strconv.FormatInt(startTimestamp, 10))
	params.Set("end_timestamp", strconv.FormatInt(endTimestamp, 10))
	return params
}

func isUpstreamHTTPStatus(err error, status int) bool {
	var upstreamErr *upstreamHTTPError
	return errors.As(err, &upstreamErr) && upstreamErr.StatusCode == status
}

func dailyProfitUnixRange(query DailyProfitQueryDTO) (int64, int64, error) {
	location, err := time.LoadLocation(defaultIfBlank(query.Timezone, dailyProfitTimezone))
	if err != nil {
		return 0, 0, err
	}
	start, err := time.ParseInLocation("2006-01-02", query.Date, location)
	if err != nil {
		return 0, 0, err
	}
	end := start.Add(24 * time.Hour).Add(-time.Second)
	return start.Unix(), end.Unix(), nil
}

func dailyProfitSourceOK(source DailyProfitIncomeSourceDTO) bool {
	return source.Status == "" || source.Status == "ok"
}

func roundMoney(value float64) float64 {
	return math.Round(value*10000) / 10000
}
