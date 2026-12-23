package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	"github.com/Wei-Shaw/sub2api/internal/pilot/transport"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type pilotTrialInput struct {
	Group    string   `json:"group"`
	Platform string   `json:"platform"`
	Model    string   `json:"model"`
	Client   string   `json:"client"`
	Exclude  []string `json:"exclude"`
	Outcome  string   `json:"outcome"`
}

func pilotTrialID(s string) bool {
	id, err := strconv.ParseInt(s, 10, 64)
	return err == nil && id > 0 && strconv.FormatInt(id, 10) == s
}

func (in pilotTrialInput) valid() bool {
	if !pilotTrialID(in.Group) || !pilotPlatform.MatchString(in.Platform) || in.Model == "" || len(in.Model) > 256 || strings.IndexFunc(in.Model, unicode.IsControl) >= 0 ||
		len(in.Exclude) > 500 || (in.Client != "" && in.Client != "normal" && in.Client != "claude_code") ||
		(in.Outcome != "success" && in.Outcome != "failure" && in.Outcome != "release") {
		return false
	}
	for _, s := range in.Exclude {
		if !pilotTrialID(s) {
			return false
		}
	}
	return true
}

// Bypass the external client and every possible redirect. Only the local
// handler can see the lease and the trial-only dispatch override.
func trialPost(ctx context.Context, local transport.Local, path string, body gin.H, result any) bool {
	data, err := json.Marshal(body)
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://pilot.internal/v1/dispatch/"+path, bytes.NewReader(data))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := local.RoundTrip(req)
	if err != nil {
		return false
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return false
	}
	return result == nil || json.NewDecoder(res.Body).Decode(result) == nil
}

func trialReason(reason core.Reason) core.Reason {
	switch reason {
	case core.ReasonHighestScore, core.ReasonSticky, core.ReasonCostFirst, core.ReasonBalanced, core.ReasonCostTieBreak, core.ReasonTieSpread, core.ReasonFallbackDegraded,
		core.ReasonFallbackUnhealthy, core.ReasonLastResort, core.ReasonForcedAccount, core.ReasonPreferredAccount, core.ReasonLatencyFallback, core.ReasonExploration,
		core.ReasonCanary, core.ReasonForcedAccountUnavailable, core.ReasonNoDispatchableChannel:
		return reason
	}
	return ""
}

func (p *PilotAdmin) Trial(c *gin.Context) {
	if !p.isolated || p.local == nil || p.local.dispatch || p.client == nil || c.Request.Method != http.MethodPost {
		response.Forbidden(c, "试运行仅限本地隔离预览")
		return
	}
	local, ok := p.client.Transport.(transport.Local)
	if !ok || local.Handler == nil {
		response.Forbidden(c, "仅允许内置调度引擎试运行")
		return
	}
	local.Trial = true
	var in pilotTrialInput
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "请检查试运行参数")
		return
	}
	in.Model = strings.TrimSpace(in.Model)
	if !in.valid() {
		response.BadRequest(c, "请选择分组、平台、模型和回报方式")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()
	requestID := "local-demo-" + uuid.NewString()
	var selected struct {
		Decision core.Decision `json:"decision"`
		Reason   core.Reason   `json:"reason"`
		GroupID  string        `json:"group_id"`
		Account  struct {
			ID string `json:"id"`
		} `json:"account"`
		Lease struct {
			ID        string `json:"id"`
			AccountID string `json:"account_id"`
		} `json:"lease"`
		Skipped    map[string]int `json:"skipped_by_reason"`
		RetryAfter int            `json:"retry_after_ms"`
	}
	ok = trialPost(ctx, local, "select", gin.H{
		"request_id": requestID, "platform": in.Platform, "group_id": in.Group, "model": in.Model,
		"client_type": in.Client, "excluded_account_ids": in.Exclude,
	}, &selected)
	closed := false
	lease := gin.H{"request_id": requestID, "lease_id": selected.Lease.ID, "account_id": selected.Lease.AccountID}
	if selected.Lease.ID != "" {
		defer func() {
			if closed {
				return
			}
			cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer stop()
			trialPost(cleanup, local, "release-lease", lease, nil)
		}()
	}
	if !ok || (selected.GroupID != "" && selected.GroupID != in.Group) {
		pilotFailure(c)
		return
	}
	skipped := map[string]int{}
	for k, n := range selected.Skipped {
		switch k {
		case "group_disabled", "dispatch_disabled", "platform_mismatch", "group_mismatch", "model_unsupported", "caller_excluded", "lease_unavailable", "concurrency_full",
			"probing", "awaiting_probe_recovery", "awaiting_real_request_proof", "disabled", "model_not_supported", "retry_budget_exhausted", "model_mismatch",
			"cooldown", "client_type_mismatch", "quota_exhausted", "excluded", "rate_limited", "forced_account_unavailable", "preferred_recent_failure":
			if n > 0 {
				skipped[k] = n
			}
		}
	}
	result := gin.H{"request_id": requestID, "decision": selected.Decision, "reason": trialReason(selected.Reason), "skipped": skipped}
	switch selected.Decision {
	case core.DecisionNoChannel:
		if selected.RetryAfter > 0 && selected.RetryAfter <= 2000 {
			result["retry_after_ms"] = selected.RetryAfter
		}
	case core.DecisionSelected:
		if selected.Lease.ID == "" || selected.Account.ID != selected.Lease.AccountID || !pilotTrialID(selected.Account.ID) {
			pilotFailure(c)
			return
		}
		if in.Outcome == "release" {
			closed = trialPost(ctx, local, "release-lease", lease, nil)
		} else {
			report := gin.H{"request_id": requestID, "lease_id": selected.Lease.ID, "account_id": selected.Account.ID,
				"group_id": in.Group, "platform": in.Platform, "model": in.Model, "latency_ms": 1200}
			if in.Outcome == "success" {
				report["first_token_ms"] = 350
			} else {
				report["status_code"] = 503
				report["error_code"] = "local_demo_failure"
				report["error_message"] = "本地隔离试运行模拟 503"
			}
			closed = trialPost(ctx, local, "report-"+in.Outcome, report, nil)
		}
		if !closed {
			response.Error(c, 502, "试运行未收到确认，请刷新后核对本地记录")
			return
		}
		result["id"] = selected.Account.ID
		result["outcome"] = in.Outcome
	default:
		pilotFailure(c)
		return
	}
	response.Success(c, result)
}
