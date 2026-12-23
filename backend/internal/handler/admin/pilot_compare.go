package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type pilotSnapshot struct {
	Schema          int                `json:"schema"`
	Request         core.SelectRequest `json:"request"`
	ObservedAt      string             `json:"observedAt"`
	Stale           bool               `json:"stale"`
	DispatchEnabled bool               `json:"dispatchEnabled"`
	GroupEnabled    bool               `json:"groupEnabled"`
}

type pilotComparison struct {
	Strategy  core.DispatchStrategy                `json:"strategy"`
	Decision  core.Decision                        `json:"decision"`
	Reason    core.Reason                          `json:"reason"`
	ID        string                               `json:"id"`
	Skipped   map[string]int                       `json:"skipped"`
	Grades    map[string]core.CandidateHealthGrade `json:"grades"`
	Excluded  map[string]string                    `json:"excluded"`
	Scores    []core.ScoreBreakdown                `json:"scores"`
	Purchases map[string]core.TokenPurchase        `json:"purchases,omitempty"`
}

var pilotPlatform = regexp.MustCompile("^[a-z0-9_][a-z0-9_-]{0,63}$")

// A user-selected, deterministic fixture available only inside the isolated
// local preview. Never augment actual snapshots with simulated candidates.
func pilotExample() pilotSnapshot {
	req := core.SelectRequest{GroupID: "example", Platform: "openai", MaxAcceptableTTFTMS: 2500,
		Policy: core.SelectPolicy{DispatchStrategy: core.DispatchStrategyStableFirst}}
	add := func(id, name string, cost float64, ttft, inflight int) {
		age := int64(60_000)
		req.Candidates = append(req.Candidates, core.ChannelCandidate{
			AccountID: id, Name: name, GroupIDs: []string{req.GroupID}, Platform: req.Platform,
			Enabled: true, HealthStatus: core.HealthHealthy, MaxConcurrency: 10, Inflight: inflight,
			CostCNYPerOfficialUSD: &cost, TTFTP90MS: &ttft, LastSuccessAgeMS: &age,
			Requests24h: 160, SuccessRate24h: 1,
			Metrics5m:  core.WindowMetrics{Requests: 20, Successes: 20},
			Metrics30m: core.WindowMetrics{Requests: 80, Successes: 80},
			Metrics1h:  core.WindowMetrics{Requests: 160, Successes: 160},
		})
	}
	add("A", "低延迟", 0.12, 500, 0)
	add("B", "低成本", 0.04, 2400, 0)
	add("C", "并发已满", 0.02, 300, 10)
	return pilotSnapshot{Schema: 1, Request: req, GroupEnabled: true, ObservedAt: time.Now().Format(time.RFC3339)}
}

// Compare is a hypothetical first request. The only remote operation is a GET
// for a private copy of the candidate snapshot. It never tries a real /select,
// acquires a gateway slot, calls an upstream, changes sticky state or bills.
func (p *PilotAdmin) Compare(c *gin.Context) {
	p.CompareWithPricing(c, nil, nil)
}

func (p *PilotAdmin) CompareWithPricing(c *gin.Context, channels *ChannelHandler, accounts *AccountHandler) {
	var in struct {
		Group    string   `json:"group"`
		Platform string   `json:"platform"`
		Model    string   `json:"model"`
		Client   string   `json:"client"`
		Exclude  []string `json:"exclude"`
		Example  bool     `json:"example"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	if c.ShouldBindJSON(&in) != nil {
		response.BadRequest(c, "请检查试算参数")
		return
	}
	id, err := strconv.ParseInt(in.Group, 10, 64)
	in.Model = strings.TrimSpace(in.Model)
	if (!in.Example && (err != nil || id <= 0)) || !pilotPlatform.MatchString(in.Platform) || in.Model == "" || len(in.Model) > 256 || len(in.Exclude) > 500 ||
		(in.Client != "" && in.Client != "normal" && in.Client != "claude_code") {
		response.BadRequest(c, "请选择分组、平台和模型")
		return
	}
	var snap pilotSnapshot
	if in.Example {
		if !p.isolated || in.Group != "example" || in.Platform != "openai" {
			response.Forbidden(c, "示例仅用于本地隔离预览")
			return
		}
		snap = pilotExample()
	} else {
		raw, err := p.request(c.Request.Context(), http.MethodGet, "groups/"+strconv.FormatInt(id, 10)+"/candidates", url.Values{"platform": {in.Platform}}.Encode(), nil)
		if err == errPilotMissing {
			response.Error(c, 503, "当前调度服务未提供只读候选快照，无法试算")
			return
		}
		if err != nil || json.Unmarshal(raw, &snap) != nil || snap.Schema != 1 || snap.Request.GroupID != in.Group || snap.Request.Platform != in.Platform {
			pilotFailure(c)
			return
		}
	}
	req := snap.Request
	req.RequestID = "preview/" + in.Group + "/" + in.Model
	req.ClientType = in.Client
	req.Model = in.Model
	if !in.Example && !p.isolated && p.local != nil && p.local.dispatch {
		req.PurchaseLookup = previewPurchaseLookup(c.Request.Context(), channels, accounts, id, req)
	}
	req.SessionKey = ""
	req.Sticky = nil
	req.ExcludedAccountIDs = map[string]struct{}{}
	for _, account := range in.Exclude {
		req.ExcludedAccountIDs[account] = struct{}{}
	}
	type item struct {
		ID       string   `json:"id"`
		Name     string   `json:"name"`
		Enabled  bool     `json:"enabled"`
		Cost     *float64 `json:"cost"`
		Inflight int      `json:"inflight"`
		Limit    int      `json:"limit"`
		TTFT     *int     `json:"ttftMs"`
	}
	items := make([]item, 0, len(req.Candidates))
	for _, v := range req.Candidates {
		name, _ := p.sanitize(v.Name).(string)
		items = append(items, item{v.AccountID, name, v.Enabled && v.HealthStatus != core.HealthDisabled, v.CostCNYPerOfficialUSD, v.Inflight, core.EffectiveConcurrency(v.MaxConcurrency), v.TTFTP90MS})
	}
	current := req.Policy.DispatchStrategy
	lines := make([]pilotComparison, 0, 3)
	for _, strategy := range []core.DispatchStrategy{core.DispatchStrategyStableFirst, core.DispatchStrategyBalanced, core.DispatchStrategyCostFirst} {
		req.Policy.DispatchStrategy = strategy
		result := core.SelectChannel(req)
		lines = append(lines, pilotComparison{strategy, result.Decision, result.Reason, result.AccountID, result.Details.SkippedByReason, result.Details.HealthGrades, result.Details.ExcludedAccounts, result.Details.Scores, result.Details.Purchases})
	}
	response.Success(c, gin.H{"observedAt": snap.ObservedAt, "stale": snap.Stale, "dispatchEnabled": snap.DispatchEnabled, "groupEnabled": snap.GroupEnabled, "current": current, "candidates": items, "results": lines})
}

func previewPurchaseLookup(ctx context.Context, channels *ChannelHandler, accounts *AccountHandler, id int64, req core.SelectRequest) core.PurchaseLookup {
	if channels == nil || channels.channelService == nil || accounts == nil || accounts.adminService == nil || len(req.Candidates) < 2 {
		return nil
	}
	ch, err := channels.channelService.GetChannelForGroup(ctx, id)
	if err != nil || ch == nil || len(ch.AccountStatsPricingRules) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(req.Candidates))
	for _, c := range req.Candidates {
		if accountID, err := strconv.ParseInt(c.AccountID, 10, 64); err == nil && accountID > 0 {
			ids = append(ids, accountID)
		}
	}
	rows, err := accounts.adminService.GetAccountsByIDs(ctx, ids)
	if err != nil {
		return nil
	}
	values := make([]service.Account, 0, len(rows))
	for _, row := range rows {
		if row != nil {
			values = append(values, *row)
		}
	}
	return channels.channelService.PilotPurchaseLookup(ctx, id, req.Platform, req.Model, values, time.Now())
}
