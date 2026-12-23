package service

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

// ModelPricePlan.Base 始终是每 token 的标准价。售价和采购价分别从它折算一次。
type ModelPricePlan struct {
	Platform       string              `json:"platform"`
	Model          string              `json:"model"`
	Upstream       string              `json:"upstream"`
	Source         PriceSource         `json:"source"`
	Provider       string              `json:"provider"`
	SourceModel    string              `json:"source_model"`
	Currency       string              `json:"currency"`
	Base           ChannelModelPricing `json:"base"`
	Sale           float64             `json:"sale"`
	Purchase       float64             `json:"purchase"`
	CostOnly       bool                `json:"cost_only"`
	SaleOnly       bool                `json:"sale_only"`
	AccountIDs     []int64             `json:"account_ids"`
	GroupIDs       []int64             `json:"group_ids"`
	Watch          bool                `json:"watch"`
	ClearSchedule  bool                `json:"clear_schedule,omitempty"`
	SourceSchedule bool                `json:"source_schedule,omitempty"`
}

func pricePlanIDs(ids []int64) []int64 {
	out := slices.Clone(ids)
	slices.Sort(out)
	return slices.Compact(out)
}

// PricePlanKey 用于追踪配置。一个渠道内每个平台和销售模型只有一份主配置，
// 另设的独立采购配置才按绑定范围拆分。价格、来源和 ID 的排列顺序不影响标识。
func PricePlanKey(plan ModelPricePlan) string {
	key := strings.ToLower(strings.TrimSpace(plan.Platform)) + "\n" + normalizeChannelPricingModelName(plan.Model)
	if plan.CostOnly {
		key += fmt.Sprintf("\ncost\n%v\n%v", pricePlanIDs(plan.AccountIDs), pricePlanIDs(plan.GroupIDs))
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}

const (
	planAccounts = iota
	planGroups
	planAll
	planManual
)

var priceRulePrefixes = [...]string{"价格中心·账号·", "价格中心·分组·", "价格中心·全部·"}

func pricePlanScope(plan ModelPricePlan) int {
	if len(plan.AccountIDs) > 0 {
		return planAccounts
	}
	if len(plan.GroupIDs) > 0 {
		return planGroups
	}
	return planAll
}

// 专属规则每条只含一个上游模型。固定长度标识用于重复确认，可读部分可随上游改名。
func priceRuleIdentity(name string) (int, string) {
	for scope, prefix := range priceRulePrefixes {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			if _, key, found := strings.Cut(rest, " #"); found && len(key) == 32 {
				if _, err := hex.DecodeString(key); err == nil {
					return scope, key
				}
			}
		}
	}
	return planManual, ""
}

func planUpstream(plan ModelPricePlan) string {
	if upstream := strings.TrimSpace(plan.Upstream); upstream != "" {
		return upstream
	}
	return strings.TrimSpace(plan.Model)
}

func findPlanSale(channel *Channel, plan ModelPricePlan) (int, int) {
	model := normalizeChannelPricingModelName(plan.Model)
	for i, p := range channel.ModelPricing {
		if p.Platform == plan.Platform {
			for j, name := range p.Models {
				if normalizeChannelPricingModelName(name) == model {
					return i, j
				}
			}
		}
	}
	return -1, -1
}

func findPlanCostRule(channel *Channel, plan ModelPricePlan) int {
	key := PricePlanKey(plan)[:32]
	for i, rule := range channel.AccountStatsPricingRules {
		if _, id := priceRuleIdentity(rule.Name); id == key {
			return i
		}
	}
	return -1
}

// PlanPricePair 只读精确匹配的售价和本配置的专属采购价，不将手工规则或回退价视作已同步。
func PlanPricePair(channel *Channel, plan ModelPricePlan) (sale, cost *ChannelModelPricing) {
	if channel == nil {
		return nil, nil
	}
	plan.Platform = strings.ToLower(strings.TrimSpace(plan.Platform))
	if i, _ := findPlanSale(channel, plan); i >= 0 {
		p := channel.ModelPricing[i].Clone()
		sale = &p
	}
	if i := findPlanCostRule(channel, plan); i >= 0 {
		rule := channel.AccountStatsPricingRules[i]
		if len(rule.Pricing) == 1 && rule.Pricing[0].Platform == plan.Platform && len(rule.Pricing[0].Models) == 1 &&
			normalizeChannelPricingModelName(rule.Pricing[0].Models[0]) == normalizeChannelPricingModelName(planUpstream(plan)) {
			p := rule.Pricing[0].Clone()
			cost = &p
		}
	}
	return sale, cost
}

// ApplyModelPricePlans 仅生成候选快照。整批校验通过后才由调用方提交，原渠道和标准价保持不变。
func ApplyModelPricePlans(channel *Channel, plans []ModelPricePlan) (*Channel, error) {
	if channel == nil || len(plans) == 0 {
		return nil, errors.New("请选择渠道和模型")
	}
	next := channel.Clone()
	seen := make(map[string]bool, len(plans))
	updateCosts := false
	for _, plan := range plans {
		plan.Platform = strings.ToLower(strings.TrimSpace(plan.Platform))
		plan.Model = strings.TrimSpace(plan.Model)
		key := PricePlanKey(plan)
		if seen[key] {
			return nil, fmt.Errorf("同一平台模型或采购范围重复 %s/%s", plan.Platform, plan.Model)
		}
		seen[key] = true
		if err := applyModelPricePlan(next, plan); err != nil {
			return nil, fmt.Errorf("%s/%s %w", plan.Platform, plan.Model, err)
		}
		updateCosts = updateCosts || !plan.SaleOnly
	}
	if err := validatePricingEntries(next.ModelPricing); err != nil {
		return nil, err
	}
	if updateCosts {
		if err := orderPricePlanRules(next.AccountStatsPricingRules); err != nil {
			return nil, err
		}
		if err := validateAccountStatsPricingRules(next.AccountStatsPricingRules); err != nil {
			return nil, err
		}
	}
	return next, nil
}

func applyModelPricePlan(ch *Channel, plan ModelPricePlan) error {
	if !isConcreteRequestPlatform(plan.Platform) || !validPriceSourceID(plan.Model) || !validPriceSourceID(planUpstream(plan)) {
		return errors.New("请指定具体平台和精确模型名，不支持通配符")
	}
	if plan.SaleOnly && plan.CostOnly {
		return errors.New("不能同时选择仅售价和仅采购价")
	}
	if len(plan.GroupIDs) > 0 && len(plan.AccountIDs) > 0 {
		return errors.New("账号和分组按任一命中，必须分开设置采购规则")
	}
	for _, id := range plan.GroupIDs {
		if id <= 0 || !slices.Contains(ch.GroupIDs, id) {
			return fmt.Errorf("分组 %d 未关联该渠道", id)
		}
	}
	for _, id := range plan.AccountIDs {
		if id <= 0 {
			return errors.New("采购账号 ID 必须为正数")
		}
	}
	if !plan.CostOnly {
		i, j := findPlanSale(ch, plan)
		var previous ChannelModelPricing
		if i >= 0 {
			previous = ch.ModelPricing[i]
		}
		sale, err := planTokenPricing(plan, previous, plan.Model, plan.Sale)
		if err != nil {
			return fmt.Errorf("售价 %w", err)
		}
		if i >= 0 && len(previous.Models) == 1 {
			ch.ModelPricing[i] = sale
		} else {
			if i >= 0 {
				// 同一价格行可包含多个别名，调价时只分离当前模型。
				ch.ModelPricing[i].Models = slices.Delete(previous.Models, j, j+1)
				sale.ID = 0
			}
			ch.ModelPricing = append(ch.ModelPricing, sale)
		}
	}
	if plan.SaleOnly {
		return nil
	}
	scope := pricePlanScope(plan)
	groupIDs := pricePlanIDs(plan.GroupIDs)
	if scope == planAll {
		groupIDs = pricePlanIDs(ch.GroupIDs)
		if len(groupIDs) == 0 {
			return errors.New("渠道未关联分组，无法设置默认采购价")
		}
	}
	i := findPlanCostRule(ch, plan)
	var rule AccountStatsPricingRule
	var previous ChannelModelPricing
	if i >= 0 {
		rule = ch.AccountStatsPricingRules[i]
		if len(rule.Pricing) != 1 || len(rule.Pricing[0].Models) != 1 || rule.Pricing[0].Platform != plan.Platform {
			return errors.New("专属采购规则已被手工修改，请先在价格中心的高级规则中核对")
		}
		previous = rule.Pricing[0]
	}
	upstream := planUpstream(plan)
	cost, err := planTokenPricing(plan, previous, upstream, plan.Purchase)
	if err != nil {
		return fmt.Errorf("采购价 %w", err)
	}
	label := []rune(plan.Platform + "/" + upstream)
	rule.Name = priceRulePrefixes[scope] + string(label[:min(54, len(label))]) + " #" + PricePlanKey(plan)[:32]
	rule.ChannelID, rule.AccountIDs, rule.GroupIDs = ch.ID, pricePlanIDs(plan.AccountIDs), groupIDs
	rule.Pricing = []ChannelModelPricing{cost}
	if i < 0 {
		ch.AccountStatsPricingRules = append(ch.AccountStatsPricingRules, rule)
	} else {
		ch.AccountStatsPricingRules[i] = rule
	}
	return nil
}

// 账号、指定组、所有组、手工规则按顺序匹配。同层级重叠会令结果依赖批量提交顺序，拒绝保存。
func orderPricePlanRules(rules []AccountStatsPricingRule) error {
	type binding struct {
		scope           int
		platform, model string
		id              int64
	}
	used := make(map[binding]bool)
	for _, rule := range rules {
		scope, _ := priceRuleIdentity(rule.Name)
		if scope == planManual {
			continue
		}
		if len(rule.Pricing) != 1 || len(rule.Pricing[0].Models) != 1 {
			return errors.New("专属采购规则应只包含一个模型，请在价格中心的高级规则中核对")
		}
		p := rule.Pricing[0]
		ids := rule.GroupIDs
		if scope == planAccounts {
			ids = rule.AccountIDs
		}
		for _, id := range ids {
			key := binding{scope, p.Platform, normalizeChannelPricingModelName(p.Models[0]), id}
			if used[key] {
				return fmt.Errorf("%s/%s 采购范围重叠，请修改已有规则", p.Platform, p.Models[0])
			}
			used[key] = true
		}
	}
	slices.SortStableFunc(rules, func(a, b AccountStatsPricingRule) int {
		left, _ := priceRuleIdentity(a.Name)
		right, _ := priceRuleIdentity(b.Name)
		return left - right
	})
	for i := range rules {
		rules[i].SortOrder = i
	}
	return nil
}

func planTokenPricing(plan ModelPricePlan, previous ChannelModelPricing, model string, factor float64) (ChannelModelPricing, error) {
	p := previous.Clone()
	base := plan.Base.Clone()
	if (base.BillingMode != "" && base.BillingMode != BillingModeToken) || (p.BillingMode != "" && p.BillingMode != BillingModeToken) {
		return p, errors.New("仅支持 Token 定价")
	}
	if factor <= 0 || math.IsNaN(factor) || math.IsInf(factor, 0) {
		return p, errors.New("倍率必须为有限正数")
	}
	if len(p.Intervals) > 0 && len(base.Intervals) == 0 {
		return p, errors.New("已有阶梯价，标准价缺少阶梯，请手工配置")
	}
	multiplier := decimal.NewFromFloat(factor)
	if err := scalePlanRates(multiplier, &base.InputPrice, &base.OutputPrice, &base.CacheWritePrice,
		&base.CacheWrite1hPrice, &base.CacheWrite12hPrice, &base.CacheReadPrice); err != nil {
		return p, err
	}
	p.Platform, p.Models, p.BillingMode = plan.Platform, []string{model}, BillingModeToken
	p.InputPrice, p.OutputPrice = base.InputPrice, base.OutputPrice
	// 报价缺项时保留这一侧原有实价，不再乘倍率。明确传入的 0 仍表示免费。
	p.CacheReadPrice = cmp.Or(base.CacheReadPrice, previous.CacheReadPrice)
	p.CacheWritePrice = cmp.Or(base.CacheWritePrice, previous.CacheWritePrice)
	p.CacheWrite1hPrice = cmp.Or(base.CacheWrite1hPrice, previous.CacheWrite1hPrice)
	p.CacheWrite12hPrice = cmp.Or(base.CacheWrite12hPrice, previous.CacheWrite12hPrice)
	if plan.ClearSchedule {
		p.TimePricing = nil
	} else if base.TimePricing != nil && len(base.TimePricing.Periods) > 0 {
		p.TimePricing = base.TimePricing
	}
	// 阶梯顺序可变，只有上下限相同的档位才能沿用原有缓存价。
	bounds := func(iv PricingInterval) [2]int {
		if iv.MaxTokens == nil {
			return [2]int{iv.MinTokens, 0}
		}
		return [2]int{iv.MinTokens, *iv.MaxTokens}
	}
	oldTiers := make(map[[2]int]PricingInterval, len(previous.Intervals))
	for _, iv := range previous.Intervals {
		oldTiers[bounds(iv)] = iv
	}
	p.Intervals = base.Intervals
	for i := range p.Intervals {
		iv := &p.Intervals[i]
		if iv.MinTokens > math.MaxInt32 || (iv.MaxTokens != nil && *iv.MaxTokens > math.MaxInt32) || utf8.RuneCountInString(iv.TierLabel) > 50 ||
			iv.InputMultiplier != nil || iv.OutputMultiplier != nil || iv.CacheWriteMultiplier != nil || iv.CacheReadMultiplier != nil || iv.PerRequestPrice != nil {
			return p, fmt.Errorf("第 %d 档请使用有效的上下文范围和明确的 Token 单价", i+1)
		}
		if err := scalePlanRates(multiplier, &iv.InputPrice, &iv.OutputPrice, &iv.CacheWritePrice,
			&iv.CacheWrite1hPrice, &iv.CacheWrite12hPrice, &iv.CacheReadPrice); err != nil {
			return p, fmt.Errorf("第 %d 档 %w", i+1, err)
		}
		iv.ID, iv.PricingID, iv.SortOrder = 0, 0, i
		old := oldTiers[bounds(*iv)]
		iv.CacheReadPrice = planTierCacheRate(iv.CacheReadPrice, old.CacheReadPrice, previous.CacheReadPrice, p.CacheReadPrice)
		if iv.CacheWritePrice == nil {
			iv.CacheWritePrice = planTierCacheRate(nil, old.CacheWritePrice, previous.CacheWritePrice, p.CacheWritePrice)
			iv.CacheWrite1hPrice = planTierCacheRate(iv.CacheWrite1hPrice, old.CacheWrite1hPrice, previous.CacheWrite1hPrice, p.CacheWrite1hPrice)
			iv.CacheWrite12hPrice = planTierCacheRate(iv.CacheWrite12hPrice, old.CacheWrite12hPrice, previous.CacheWrite12hPrice, p.CacheWrite12hPrice)
		} else {
			iv.CacheWrite1hPrice = cmp.Or(iv.CacheWrite1hPrice, old.CacheWrite1hPrice)
			iv.CacheWrite12hPrice = cmp.Or(iv.CacheWrite12hPrice, old.CacheWrite12hPrice)
		}
	}
	return p, nil
}

func planTierCacheRate(scaled, oldTier, oldBase, newBase *float64) *float64 {
	if scaled != nil {
		return scaled
	}
	// 阶梯会显式保存继承的基础价。只保留独立档价，继承的价格跟随本次基础价。
	if oldTier != nil && (oldBase == nil || *oldTier != *oldBase) {
		return oldTier
	}
	return newBase
}

func scalePlanRates(factor decimal.Decimal, input, output **float64, caches ...**float64) error {
	if *input == nil || *output == nil || **input <= 0 || **output <= 0 {
		return errors.New("请输入正数的输入价和输出价")
	}
	for _, field := range append([]**float64{input, output}, caches...) {
		if *field == nil {
			continue
		}
		raw := **field
		if raw < 0 || raw >= 1e8 || math.IsNaN(raw) || math.IsInf(raw, 0) {
			return errors.New("每 Token 单价必须是非负有限数且小于一亿")
		}
		units := raw * 1e12
		if math.Abs(units-math.Round(units)) > math.Max(1e-8, units*1e-15) {
			return errors.New("每 Token 标准单价最多保留 12 位小数")
		}
		price := decimal.NewFromFloat(raw).Round(12).Mul(factor).Round(12).InexactFloat64()
		if price >= 1e8 || (raw > 0 && price == 0) {
			return errors.New("折算后单价超出数据库范围或不足 12 位小数精度")
		}
		*field = &price
	}
	return nil
}
