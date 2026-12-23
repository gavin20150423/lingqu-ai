package admin

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// ChannelHandler handles admin channel management
type ChannelHandler struct {
	pilotDB        *sql.DB
	center         *service.PriceCenter
	channelService *service.ChannelService
	billingService *service.BillingService
	pricingService *service.PricingService
}

// NewChannelHandler creates a new admin channel handler
func NewChannelHandler(channelService *service.ChannelService, billingService *service.BillingService, pricingService *service.PricingService, db *sql.DB) *ChannelHandler {
	return &ChannelHandler{pilotDB: db, channelService: channelService, billingService: billingService, pricingService: pricingService, center: service.NewPriceCenter(db, channelService, billingService, pricingService)}
}

// --- Request / Response types ---

type createChannelRequest struct {
	Name                       string                           `json:"name" binding:"required,max=100"`
	Description                string                           `json:"description"`
	GroupIDs                   []int64                          `json:"group_ids"`
	ModelPricing               []channelModelPricingRequest     `json:"model_pricing"`
	ModelMapping               map[string]map[string]string     `json:"model_mapping"`
	BillingModelSource         string                           `json:"billing_model_source" binding:"omitempty,oneof=requested upstream channel_mapped response_model"`
	RestrictModels             bool                             `json:"restrict_models"`
	Features                   string                           `json:"features"`
	FeaturesConfig             map[string]any                   `json:"features_config"`
	ApplyPricingToAccountStats bool                             `json:"apply_pricing_to_account_stats"`
	AccountStatsPricingRules   []accountStatsPricingRuleRequest `json:"account_stats_pricing_rules"`
}

type updateChannelRequest struct {
	Version                    *time.Time                        `json:"version"`
	Name                       string                            `json:"name" binding:"omitempty,max=100"`
	Description                *string                           `json:"description"`
	Status                     string                            `json:"status" binding:"omitempty,oneof=active disabled"`
	GroupIDs                   *[]int64                          `json:"group_ids"`
	ModelPricing               *[]channelModelPricingRequest     `json:"model_pricing"`
	ModelMapping               map[string]map[string]string      `json:"model_mapping"`
	BillingModelSource         string                            `json:"billing_model_source" binding:"omitempty,oneof=requested upstream channel_mapped response_model"`
	RestrictModels             *bool                             `json:"restrict_models"`
	Features                   *string                           `json:"features"`
	FeaturesConfig             map[string]any                    `json:"features_config"`
	ApplyPricingToAccountStats *bool                             `json:"apply_pricing_to_account_stats"`
	AccountStatsPricingRules   *[]accountStatsPricingRuleRequest `json:"account_stats_pricing_rules"`
	// 空数组在「全量替换」语义下等价于「清空全部」。这两个开关要求调用方显式声明
	// 清空意图，避免客户端漏发内容时静默删光已有配置（见 Update 中的守卫）。
	ClearModelPricing             *bool `json:"clear_model_pricing"`
	ClearAccountStatsPricingRules *bool `json:"clear_account_stats_pricing_rules"`
}

// replaceIntent 描述一次「全量替换」字段（channel_model_pricing /
// channel_account_stats_pricing_rules）提交应如何处理。
type replaceIntent int

const (
	// replaceIntentSkip：保持原样，不下发该字段。仅当提交为空数组、未声明清空意图，
	// 且渠道原本就没有任何数据时成立（此时清空是无操作）。
	replaceIntentSkip replaceIntent = iota
	// replaceIntentApply：下发该字段做全量替换。有内容，或调用方已显式声明清空意图。
	replaceIntentApply
	// replaceIntentReject：拒绝请求。提交为空数组、未声明清空意图，但渠道已有数据，
	// 直接下发会把已有配置删光——这正是「保存后定价凭空消失」事故的成因。
	replaceIntentReject
)

// classifyReplaceIntent 判定「全量替换」字段的提交意图。
//
// existingLen 是渠道当前已有的条数；调用方只需在 incomingLen == 0 且未声明清空意图时
// 查库填这个值，其余情况传 0 即可。
func classifyReplaceIntent(incomingLen int, clearConfirmed bool, existingLen int) replaceIntent {
	switch {
	case incomingLen > 0:
		return replaceIntentApply
	case clearConfirmed:
		return replaceIntentApply
	case existingLen > 0:
		return replaceIntentReject
	default:
		return replaceIntentSkip
	}
}

type channelModelPricingRequest struct {
	Platform                   string                     `json:"platform" binding:"omitempty,max=50"`
	Models                     []string                   `json:"models" binding:"required,min=1,max=100"`
	BillingMode                string                     `json:"billing_mode" binding:"omitempty,oneof=token per_request image"`
	InputPrice                 *float64                   `json:"input_price" binding:"omitempty,min=0"`
	OutputPrice                *float64                   `json:"output_price" binding:"omitempty,min=0"`
	CacheWritePrice            *float64                   `json:"cache_write_price" binding:"omitempty,min=0"`
	CacheWrite1hPrice          *float64                   `json:"cache_write_1h_price" binding:"omitempty,min=0"`
	CacheWrite12hPrice         *float64                   `json:"cache_write_12h_price" binding:"omitempty,min=0"`
	CacheReadPrice             *float64                   `json:"cache_read_price" binding:"omitempty,min=0"`
	FastMultiplier             *float64                   `json:"fast_multiplier" binding:"omitempty,gt=0"`
	FlexMultiplier             *float64                   `json:"flex_multiplier" binding:"omitempty,gt=0"`
	UltrafastMultiplier        *float64                   `json:"ultrafast_multiplier" binding:"omitempty,gt=0"`
	ReasoningEffortMultipliers map[string]float64         `json:"reasoning_effort_multipliers"`
	ImageInputPrice            *float64                   `json:"image_input_price" binding:"omitempty,min=0"`
	ImageOutputPrice           *float64                   `json:"image_output_price" binding:"omitempty,min=0"`
	PerRequestPrice            *float64                   `json:"per_request_price" binding:"omitempty,min=0"`
	Intervals                  []pricingIntervalRequest   `json:"intervals"`
	TimePricing                *channelTimePricingRequest `json:"time_pricing"`
}

type channelTimePricingRequest struct {
	Timezone     string                            `json:"timezone"`
	WeekdaysOnly bool                              `json:"weekdays_only"`
	Periods      []channelTimePricingPeriodRequest `json:"periods"`
}

type channelTimePricingPeriodRequest struct {
	StartTime  string  `json:"start_time"`
	EndTime    string  `json:"end_time"`
	Multiplier float64 `json:"multiplier"`
}

type pricingIntervalRequest struct {
	MinTokens            int      `json:"min_tokens"`
	MaxTokens            *int     `json:"max_tokens"`
	TierLabel            string   `json:"tier_label"`
	InputPrice           *float64 `json:"input_price"`
	OutputPrice          *float64 `json:"output_price"`
	CacheWritePrice      *float64 `json:"cache_write_price"`
	CacheWrite1hPrice    *float64 `json:"cache_write_1h_price"`
	CacheWrite12hPrice   *float64 `json:"cache_write_12h_price"`
	CacheReadPrice       *float64 `json:"cache_read_price"`
	InputMultiplier      *float64 `json:"input_multiplier" binding:"omitempty,gt=0"`
	OutputMultiplier     *float64 `json:"output_multiplier" binding:"omitempty,gt=0"`
	CacheWriteMultiplier *float64 `json:"cache_write_multiplier" binding:"omitempty,gt=0"`
	CacheReadMultiplier  *float64 `json:"cache_read_multiplier" binding:"omitempty,gt=0"`
	PerRequestPrice      *float64 `json:"per_request_price"`
	SortOrder            int      `json:"sort_order"`
}

type accountStatsPricingRuleRequest struct {
	Name       string                       `json:"name"`
	GroupIDs   []int64                      `json:"group_ids"`
	AccountIDs []int64                      `json:"account_ids"`
	Pricing    []channelModelPricingRequest `json:"pricing"`
}

type channelResponse struct {
	ID                         int64                             `json:"id"`
	Name                       string                            `json:"name"`
	Description                string                            `json:"description"`
	Status                     string                            `json:"status"`
	BillingModelSource         string                            `json:"billing_model_source"`
	RestrictModels             bool                              `json:"restrict_models"`
	Features                   string                            `json:"features"`
	FeaturesConfig             map[string]any                    `json:"features_config"`
	GroupIDs                   []int64                           `json:"group_ids"`
	ModelPricing               []channelModelPricingResponse     `json:"model_pricing"`
	ModelMapping               map[string]map[string]string      `json:"model_mapping"`
	ApplyPricingToAccountStats bool                              `json:"apply_pricing_to_account_stats"`
	AccountStatsPricingRules   []accountStatsPricingRuleResponse `json:"account_stats_pricing_rules"`
	CreatedAt                  string                            `json:"created_at"`
	UpdatedAt                  string                            `json:"updated_at"`
	Version                    time.Time                         `json:"version"`
}

type channelModelPricingResponse struct {
	ID                         int64                       `json:"id"`
	Platform                   string                      `json:"platform"`
	Models                     []string                    `json:"models"`
	BillingMode                string                      `json:"billing_mode"`
	InputPrice                 *float64                    `json:"input_price"`
	OutputPrice                *float64                    `json:"output_price"`
	CacheWritePrice            *float64                    `json:"cache_write_price"`
	CacheWrite1hPrice          *float64                    `json:"cache_write_1h_price"`
	CacheWrite12hPrice         *float64                    `json:"cache_write_12h_price"`
	CacheReadPrice             *float64                    `json:"cache_read_price"`
	FastMultiplier             *float64                    `json:"fast_multiplier"`
	FlexMultiplier             *float64                    `json:"flex_multiplier"`
	UltrafastMultiplier        *float64                    `json:"ultrafast_multiplier"`
	ReasoningEffortMultipliers map[string]float64          `json:"reasoning_effort_multipliers"`
	ImageInputPrice            *float64                    `json:"image_input_price"`
	ImageOutputPrice           *float64                    `json:"image_output_price"`
	PerRequestPrice            *float64                    `json:"per_request_price"`
	Intervals                  []pricingIntervalResponse   `json:"intervals"`
	TimePricing                *channelTimePricingResponse `json:"time_pricing"`
}

type channelTimePricingResponse struct {
	Timezone     string                             `json:"timezone"`
	WeekdaysOnly bool                               `json:"weekdays_only"`
	Periods      []channelTimePricingPeriodResponse `json:"periods"`
}

type channelTimePricingPeriodResponse struct {
	StartTime  string  `json:"start_time"`
	EndTime    string  `json:"end_time"`
	Multiplier float64 `json:"multiplier"`
}

type pricingIntervalResponse struct {
	ID                   int64    `json:"id"`
	MinTokens            int      `json:"min_tokens"`
	MaxTokens            *int     `json:"max_tokens"`
	TierLabel            string   `json:"tier_label,omitempty"`
	InputPrice           *float64 `json:"input_price"`
	OutputPrice          *float64 `json:"output_price"`
	CacheWritePrice      *float64 `json:"cache_write_price"`
	CacheWrite1hPrice    *float64 `json:"cache_write_1h_price"`
	CacheWrite12hPrice   *float64 `json:"cache_write_12h_price"`
	CacheReadPrice       *float64 `json:"cache_read_price"`
	InputMultiplier      *float64 `json:"input_multiplier"`
	OutputMultiplier     *float64 `json:"output_multiplier"`
	CacheWriteMultiplier *float64 `json:"cache_write_multiplier"`
	CacheReadMultiplier  *float64 `json:"cache_read_multiplier"`
	PerRequestPrice      *float64 `json:"per_request_price"`
	SortOrder            int      `json:"sort_order"`
}

type accountStatsPricingRuleResponse struct {
	ID         int64                         `json:"id"`
	Name       string                        `json:"name"`
	GroupIDs   []int64                       `json:"group_ids"`
	AccountIDs []int64                       `json:"account_ids"`
	Pricing    []channelModelPricingResponse `json:"pricing"`
}

func channelToResponse(ch *service.Channel) *channelResponse {
	if ch == nil {
		return nil
	}
	resp := &channelResponse{
		ID:             ch.ID,
		Name:           ch.Name,
		Description:    ch.Description,
		Status:         ch.Status,
		RestrictModels: ch.RestrictModels,
		Features:       ch.Features,
		FeaturesConfig: ch.FeaturesConfig,
		GroupIDs:       ch.GroupIDs,
		ModelMapping:   ch.ModelMapping,
		CreatedAt:      ch.CreatedAt.Format("2006-01-02T15:04:05Z"),
		UpdatedAt:      ch.UpdatedAt.Format("2006-01-02T15:04:05Z"),
		Version:        ch.UpdatedAt,
	}
	resp.BillingModelSource = ch.BillingModelSource
	if resp.GroupIDs == nil {
		resp.GroupIDs = []int64{}
	}
	if resp.ModelMapping == nil {
		resp.ModelMapping = map[string]map[string]string{}
	}

	resp.ModelPricing = make([]channelModelPricingResponse, 0, len(ch.ModelPricing))
	for _, p := range ch.ModelPricing {
		resp.ModelPricing = append(resp.ModelPricing, pricingToResponse(&p))
	}

	resp.ApplyPricingToAccountStats = ch.ApplyPricingToAccountStats
	resp.AccountStatsPricingRules = make([]accountStatsPricingRuleResponse, 0, len(ch.AccountStatsPricingRules))
	for _, rule := range ch.AccountStatsPricingRules {
		ruleResp := accountStatsPricingRuleResponse{
			ID:         rule.ID,
			Name:       rule.Name,
			GroupIDs:   rule.GroupIDs,
			AccountIDs: rule.AccountIDs,
			Pricing:    make([]channelModelPricingResponse, 0, len(rule.Pricing)),
		}
		if ruleResp.GroupIDs == nil {
			ruleResp.GroupIDs = []int64{}
		}
		if ruleResp.AccountIDs == nil {
			ruleResp.AccountIDs = []int64{}
		}
		for i := range rule.Pricing {
			ruleResp.Pricing = append(ruleResp.Pricing, pricingToResponse(&rule.Pricing[i]))
		}
		resp.AccountStatsPricingRules = append(resp.AccountStatsPricingRules, ruleResp)
	}

	return resp
}

func pricingToResponse(p *service.ChannelModelPricing) channelModelPricingResponse {
	models := p.Models
	if models == nil {
		models = []string{}
	}
	billingMode := string(p.BillingMode)
	if billingMode == "" {
		billingMode = string(service.BillingModeToken)
	}
	platform := p.Platform
	if platform == "" {
		platform = service.PlatformAnthropic
	}
	intervals := make([]pricingIntervalResponse, 0, len(p.Intervals))
	for _, iv := range p.Intervals {
		intervals = append(intervals, intervalToResponse(iv))
	}
	return channelModelPricingResponse{
		ID:                         p.ID,
		Platform:                   platform,
		Models:                     models,
		BillingMode:                billingMode,
		InputPrice:                 p.InputPrice,
		OutputPrice:                p.OutputPrice,
		CacheWritePrice:            p.CacheWritePrice,
		CacheWrite1hPrice:          p.CacheWrite1hPrice,
		CacheWrite12hPrice:         p.CacheWrite12hPrice,
		CacheReadPrice:             p.CacheReadPrice,
		FastMultiplier:             p.FastMultiplier,
		FlexMultiplier:             p.FlexMultiplier,
		UltrafastMultiplier:        p.UltrafastMultiplier,
		ReasoningEffortMultipliers: p.ReasoningEffortMultipliers,
		ImageInputPrice:            p.ImageInputPrice,
		ImageOutputPrice:           p.ImageOutputPrice,
		PerRequestPrice:            p.PerRequestPrice,
		Intervals:                  intervals,
		TimePricing:                timePricingToResponse(p.TimePricing),
	}
}

func timePricingToResponse(value *service.ChannelTimePricing) *channelTimePricingResponse {
	if value == nil {
		return nil
	}
	periods := make([]channelTimePricingPeriodResponse, 0, len(value.Periods))
	for _, period := range value.Periods {
		periods = append(periods, channelTimePricingPeriodResponse{
			StartTime:  period.StartTime,
			EndTime:    period.EndTime,
			Multiplier: period.Multiplier,
		})
	}
	return &channelTimePricingResponse{
		Timezone:     value.Timezone,
		WeekdaysOnly: value.WeekdaysOnly,
		Periods:      periods,
	}
}

func intervalToResponse(iv service.PricingInterval) pricingIntervalResponse {
	return pricingIntervalResponse{
		ID:                   iv.ID,
		MinTokens:            iv.MinTokens,
		MaxTokens:            iv.MaxTokens,
		TierLabel:            iv.TierLabel,
		InputPrice:           iv.InputPrice,
		OutputPrice:          iv.OutputPrice,
		CacheWritePrice:      iv.CacheWritePrice,
		CacheWrite1hPrice:    iv.CacheWrite1hPrice,
		CacheWrite12hPrice:   iv.CacheWrite12hPrice,
		CacheReadPrice:       iv.CacheReadPrice,
		InputMultiplier:      iv.InputMultiplier,
		OutputMultiplier:     iv.OutputMultiplier,
		CacheWriteMultiplier: iv.CacheWriteMultiplier,
		CacheReadMultiplier:  iv.CacheReadMultiplier,
		PerRequestPrice:      iv.PerRequestPrice,
		SortOrder:            iv.SortOrder,
	}
}

func pricingRequestToService(reqs []channelModelPricingRequest, allowChannelMultipliers bool) []service.ChannelModelPricing {
	result := make([]service.ChannelModelPricing, 0, len(reqs))
	for _, r := range reqs {
		billingMode := service.BillingMode(r.BillingMode)
		if billingMode == "" {
			billingMode = service.BillingModeToken
		}
		platform := r.Platform
		intervals := make([]service.PricingInterval, 0, len(r.Intervals))
		for _, iv := range r.Intervals {
			var inputMultiplier, outputMultiplier, cacheWriteMultiplier, cacheReadMultiplier *float64
			if allowChannelMultipliers {
				inputMultiplier = iv.InputMultiplier
				outputMultiplier = iv.OutputMultiplier
				cacheWriteMultiplier = iv.CacheWriteMultiplier
				cacheReadMultiplier = iv.CacheReadMultiplier
			}
			intervals = append(intervals, service.PricingInterval{
				MinTokens:            iv.MinTokens,
				MaxTokens:            iv.MaxTokens,
				TierLabel:            iv.TierLabel,
				InputPrice:           iv.InputPrice,
				OutputPrice:          iv.OutputPrice,
				CacheWritePrice:      iv.CacheWritePrice,
				CacheWrite1hPrice:    iv.CacheWrite1hPrice,
				CacheWrite12hPrice:   iv.CacheWrite12hPrice,
				CacheReadPrice:       iv.CacheReadPrice,
				InputMultiplier:      inputMultiplier,
				OutputMultiplier:     outputMultiplier,
				CacheWriteMultiplier: cacheWriteMultiplier,
				CacheReadMultiplier:  cacheReadMultiplier,
				PerRequestPrice:      iv.PerRequestPrice,
				SortOrder:            iv.SortOrder,
			})
		}
		var fastMultiplier, flexMultiplier, ultrafastMultiplier *float64
		if allowChannelMultipliers {
			fastMultiplier = r.FastMultiplier
			flexMultiplier = r.FlexMultiplier
			ultrafastMultiplier = r.UltrafastMultiplier
		}
		result = append(result, service.ChannelModelPricing{
			Platform:                   platform,
			Models:                     r.Models,
			BillingMode:                billingMode,
			InputPrice:                 r.InputPrice,
			OutputPrice:                r.OutputPrice,
			CacheWritePrice:            r.CacheWritePrice,
			CacheWrite1hPrice:          r.CacheWrite1hPrice,
			CacheWrite12hPrice:         r.CacheWrite12hPrice,
			CacheReadPrice:             r.CacheReadPrice,
			FastMultiplier:             fastMultiplier,
			FlexMultiplier:             flexMultiplier,
			UltrafastMultiplier:        ultrafastMultiplier,
			ReasoningEffortMultipliers: r.ReasoningEffortMultipliers,
			ImageInputPrice:            r.ImageInputPrice,
			ImageOutputPrice:           r.ImageOutputPrice,
			PerRequestPrice:            r.PerRequestPrice,
			Intervals:                  intervals,
			TimePricing:                timePricingRequestToService(r.TimePricing),
		})
	}
	return result
}

func timePricingRequestToService(value *channelTimePricingRequest) *service.ChannelTimePricing {
	if value == nil {
		return nil
	}
	periods := make([]service.ChannelTimePricingPeriod, 0, len(value.Periods))
	for _, period := range value.Periods {
		periods = append(periods, service.ChannelTimePricingPeriod{
			StartTime:  period.StartTime,
			EndTime:    period.EndTime,
			Multiplier: period.Multiplier,
		})
	}
	return &service.ChannelTimePricing{
		Timezone:     value.Timezone,
		WeekdaysOnly: value.WeekdaysOnly,
		Periods:      periods,
	}
}

func accountStatsPricingRuleRequestToService(r accountStatsPricingRuleRequest) service.AccountStatsPricingRule {
	return service.AccountStatsPricingRule{
		Name:       r.Name,
		GroupIDs:   r.GroupIDs,
		AccountIDs: r.AccountIDs,
		Pricing:    pricingRequestToService(r.Pricing, false),
	}
}

// --- Handlers ---

// List handles listing channels with pagination
// GET /api/v1/admin/channels
func (h *ChannelHandler) List(c *gin.Context) {
	page, pageSize := response.ParsePagination(c)
	status := c.Query("status")
	search := strings.TrimSpace(c.Query("search"))
	if len(search) > 100 {
		search = search[:100]
	}

	channels, pag, err := h.channelService.List(c.Request.Context(), pagination.PaginationParams{
		Page:      page,
		PageSize:  pageSize,
		SortBy:    c.DefaultQuery("sort_by", "created_at"),
		SortOrder: c.DefaultQuery("sort_order", "desc"),
	}, status, search)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	out := make([]*channelResponse, 0, len(channels))
	for i := range channels {
		out = append(out, channelToResponse(&channels[i]))
	}
	response.Paginated(c, out, pag.Total, page, pageSize)
}

// GetByID handles getting a channel by ID
// GET /api/v1/admin/channels/:id
func (h *ChannelHandler) GetByID(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorFrom(c, infraerrors.BadRequest("INVALID_CHANNEL_ID", "Invalid channel ID"))
		return
	}

	channel, err := h.channelService.GetByID(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, channelToResponse(channel))
}

// Create handles creating a new channel
// POST /api/v1/admin/channels
func (h *ChannelHandler) Create(c *gin.Context) {
	var req createChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorFrom(c, infraerrors.BadRequest("VALIDATION_ERROR", err.Error()))
		return
	}

	pricing := pricingRequestToService(req.ModelPricing, true)
	// Main model_pricing requires a platform; default to anthropic for backward compatibility.
	for i := range pricing {
		if pricing[i].Platform == "" {
			pricing[i].Platform = service.PlatformAnthropic
		}
	}

	var statsRules []service.AccountStatsPricingRule
	for i, r := range req.AccountStatsPricingRules {
		if len(r.GroupIDs) == 0 && len(r.AccountIDs) == 0 {
			response.ErrorFrom(c, infraerrors.BadRequest("PRICING_RULE_EMPTY_SCOPE",
				fmt.Sprintf("pricing rule #%d must have at least one group or account", i+1)))
			return
		}
		if len(r.Pricing) == 0 {
			response.ErrorFrom(c, infraerrors.BadRequest("PRICING_RULE_EMPTY_PRICING",
				fmt.Sprintf("pricing rule #%d must have at least one pricing entry", i+1)))
			return
		}
		rule := accountStatsPricingRuleRequestToService(r)
		rule.SortOrder = i
		statsRules = append(statsRules, rule)
	}

	channel, err := h.channelService.Create(c.Request.Context(), &service.CreateChannelInput{
		Name:                       req.Name,
		Description:                req.Description,
		GroupIDs:                   req.GroupIDs,
		ModelPricing:               pricing,
		ModelMapping:               req.ModelMapping,
		BillingModelSource:         req.BillingModelSource,
		RestrictModels:             req.RestrictModels,
		Features:                   req.Features,
		FeaturesConfig:             req.FeaturesConfig,
		ApplyPricingToAccountStats: req.ApplyPricingToAccountStats,
		AccountStatsPricingRules:   statsRules,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, channelToResponse(channel))
}

// Update handles updating a channel
// PUT /api/v1/admin/channels/:id
func (h *ChannelHandler) Update(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorFrom(c, infraerrors.BadRequest("INVALID_CHANNEL_ID", "Invalid channel ID"))
		return
	}

	var req updateChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorFrom(c, infraerrors.BadRequest("VALIDATION_ERROR", err.Error()))
		return
	}

	input := &service.UpdateChannelInput{
		Version:                    req.Version,
		Name:                       req.Name,
		Description:                req.Description,
		Status:                     req.Status,
		GroupIDs:                   req.GroupIDs,
		ModelMapping:               req.ModelMapping,
		BillingModelSource:         req.BillingModelSource,
		RestrictModels:             req.RestrictModels,
		Features:                   req.Features,
		FeaturesConfig:             req.FeaturesConfig,
		ApplyPricingToAccountStats: req.ApplyPricingToAccountStats,
	}
	if req.ModelPricing != nil {
		pricing := pricingRequestToService(*req.ModelPricing, true)
		for i := range pricing {
			if pricing[i].Platform == "" {
				pricing[i].Platform = service.PlatformAnthropic
			}
		}
		clearConfirmed := req.ClearModelPricing != nil && *req.ClearModelPricing
		// 只有「空数组 + 未声明清空意图」才需要知道渠道当前有多少条定价，
		// 避免在有内容的常规提交上多打一次查询。
		existingLen := 0
		if len(pricing) == 0 && !clearConfirmed {
			existing, err := h.channelService.GetByID(c.Request.Context(), id)
			if err != nil {
				response.ErrorFrom(c, err)
				return
			}
			existingLen = len(existing.ModelPricing)
		}
		switch classifyReplaceIntent(len(pricing), clearConfirmed, existingLen) {
		case replaceIntentApply:
			input.ModelPricing = &pricing
		case replaceIntentReject:
			// 历史事故：前端在平台分区被取消勾选时会静默产出空数组，
			// 配合 replaceModelPricingTx 的「先删后插」直接把整渠道定价删空。
			response.ErrorFrom(c, infraerrors.BadRequest("MODEL_PRICING_CLEAR_UNCONFIRMED",
				fmt.Sprintf("model_pricing 为空数组会删除该渠道全部 %d 条定价；确认清空请同时传 clear_model_pricing=true", existingLen)))
			return
		default:
			// replaceIntentSkip：渠道本来就没有定价，空数组是无操作，
			// 保持原样以免触发无意义的 DELETE。
		}
	}
	if req.AccountStatsPricingRules != nil {
		statsRules := make([]service.AccountStatsPricingRule, 0, len(*req.AccountStatsPricingRules))
		for i, r := range *req.AccountStatsPricingRules {
			if len(r.GroupIDs) == 0 && len(r.AccountIDs) == 0 {
				response.ErrorFrom(c, infraerrors.BadRequest("PRICING_RULE_EMPTY_SCOPE",
					fmt.Sprintf("pricing rule #%d must have at least one group or account", i+1)))
				return
			}
			if len(r.Pricing) == 0 {
				response.ErrorFrom(c, infraerrors.BadRequest("PRICING_RULE_EMPTY_PRICING",
					fmt.Sprintf("pricing rule #%d must have at least one pricing entry", i+1)))
				return
			}
			rule := accountStatsPricingRuleRequestToService(r)
			rule.SortOrder = i
			statsRules = append(statsRules, rule)
		}
		clearConfirmed := req.ClearAccountStatsPricingRules != nil && *req.ClearAccountStatsPricingRules
		existingLen := 0
		if len(statsRules) == 0 && !clearConfirmed {
			existing, err := h.channelService.GetByID(c.Request.Context(), id)
			if err != nil {
				response.ErrorFrom(c, err)
				return
			}
			existingLen = len(existing.AccountStatsPricingRules)
		}
		switch classifyReplaceIntent(len(statsRules), clearConfirmed, existingLen) {
		case replaceIntentApply:
			input.AccountStatsPricingRules = &statsRules
		case replaceIntentReject:
			// 同上：账号统计定价规则也是全量替换，空数组同样可能误删。
			response.ErrorFrom(c, infraerrors.BadRequest("PRICING_RULES_CLEAR_UNCONFIRMED",
				fmt.Sprintf("account_stats_pricing_rules 为空数组会删除该渠道全部 %d 条规则；确认清空请同时传 clear_account_stats_pricing_rules=true", existingLen)))
			return
		default:
			// replaceIntentSkip：渠道本来就没有规则，保持原样。
		}
	}

	channel, err := h.channelService.Update(c.Request.Context(), id, input)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, channelToResponse(channel))
}

// Delete handles deleting a channel
// DELETE /api/v1/admin/channels/:id
func (h *ChannelHandler) Delete(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorFrom(c, infraerrors.BadRequest("INVALID_CHANNEL_ID", "Invalid channel ID"))
		return
	}

	if err := h.channelService.Delete(c.Request.Context(), id); err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, gin.H{"message": "Channel deleted successfully"})
}

// GetModelDefaultPricing 获取模型的默认定价（用于前端自动填充）
// GET /api/v1/admin/channels/model-pricing?model=claude-sonnet-4
func (h *ChannelHandler) GetModelDefaultPricing(c *gin.Context) {
	model := strings.TrimSpace(c.Query("model"))
	if model == "" {
		response.ErrorFrom(c, infraerrors.BadRequest("MISSING_PARAMETER", "model parameter is required").
			WithMetadata(map[string]string{"param": "model"}))
		return
	}

	pricing, err := h.billingService.GetModelPricing(model)
	if err != nil {
		// 模型不在定价列表中
		response.Success(c, gin.H{"found": false})
		return
	}
	cacheWritePrice := pricing.CacheCreationPricePerToken
	var cacheWrite1hPrice *float64
	if pricing.SupportsCacheBreakdown {
		if pricing.CacheCreation5mPrice > 0 {
			cacheWritePrice = pricing.CacheCreation5mPrice
		}
		cacheWrite1hPrice = &pricing.CacheCreation1hPrice
	}

	response.Success(c, gin.H{
		"found":                        true,
		"input_price":                  pricing.InputPricePerToken,
		"output_price":                 pricing.OutputPricePerToken,
		"cache_write_price":            cacheWritePrice,
		"cache_write_1h_price":         cacheWrite1hPrice,
		"cache_write_12h_price":        pricing.CacheCreation12hPricePerToken,
		"cache_read_price":             pricing.CacheReadPricePerToken,
		"reasoning_effort_multipliers": pricing.ReasoningEffortMultipliers,
		"image_input_price":            pricing.ImageInputPricePerToken,
		"image_output_price":           pricing.ImageOutputPricePerToken,
	})
}

// SyncPricingModels 返回 LiteLLM 定价目录中指定平台的最新模型列表
// GET /api/v1/admin/channels/pricing/sync-models?platform=anthropic
func (h *ChannelHandler) SyncPricingModels(c *gin.Context) {
	platform := strings.ToLower(strings.TrimSpace(c.Query("platform")))
	if platform == "" {
		response.ErrorFrom(c, infraerrors.BadRequest("MISSING_PARAMETER", "platform parameter is required").
			WithMetadata(map[string]string{"param": "platform"}))
		return
	}

	spec, ok := domain.LookupPlatform(platform)
	if !ok || spec.LiteLLMProvider == "" {
		response.ErrorFrom(c, infraerrors.BadRequest("UNSUPPORTED_PLATFORM",
			fmt.Sprintf("unsupported platform: %s", platform)).
			WithMetadata(map[string]string{"param": "platform"}))
		return
	}

	models := h.pricingService.ListModelNamesForPlatform(spec)
	response.Success(c, gin.H{"models": models})
}
