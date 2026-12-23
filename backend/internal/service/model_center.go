package service

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

type catalogAccountReader interface {
	ListCatalogAccountsByGroupIDs(context.Context, []int64) (map[int64][]Account, error)
}

func (s *GatewayService) centerAccounts(ctx context.Context, groups []Group) (map[int64][]Account, error) {
	ids := make([]int64, 0, len(groups))
	for i := range groups {
		if groups[i].IsActive() && groups[i].ID > 0 {
			ids = append(ids, groups[i].ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if repo, ok := s.accountRepo.(catalogAccountReader); ok {
		return repo.ListCatalogAccountsByGroupIDs(ctx, ids)
	}
	// Repository decorators may expose only AccountRepository.
	out := make(map[int64][]Account, len(ids))
	for _, id := range ids {
		accounts, err := s.listModelCatalogAccounts(ctx, &id)
		if err != nil {
			return nil, err
		}
		out[id] = accounts
	}
	return out, nil
}

// centerModel keeps internal billing identifiers separate from every response.
// A missing billing name means the actual price depends on the upstream chosen.
type centerModel struct {
	name, platform, billingName string
	concreteName                string
	window                      int64
	videoTariffs                []PlazaVideoTariff
}

func (s *ModelPlazaService) CenterGroups(ctx context.Context, groups []Group, gateway *GatewayService, defaults func(string) []string, video *XiaoVideoService) ([]PlazaGroup, error) {
	accounts, err := gateway.centerAccounts(ctx, groups)
	if err != nil {
		return nil, err
	}
	tariffs, err := centerVideoPrices(ctx, video, accounts)
	if err != nil {
		return nil, err
	}
	official := make(map[string]*PlazaOfficialPricing)
	out := make([]PlazaGroup, 0, len(groups))
	for i := range groups {
		g := &groups[i]
		models, err := gateway.centerModels(ctx, g, accounts[g.ID], defaults, tariffs)
		if err != nil {
			return nil, err
		}
		if len(models) == 0 {
			continue
		}
		group := newPlazaGroup(g)
		for _, m := range models {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			group.Models = append(group.Models, s.centerDisplayModel(ctx, g, m, official))
		}
		out = append(out, *group)
	}
	return out, nil
}

// CenterModelIDs uses exactly the same visibility rules for group metrics, but
// avoids resolving every model's pricing schedule on a stats-only request.
func (s *GatewayService) CenterModelIDs(ctx context.Context, group *Group, defaults func(string) []string, video *XiaoVideoService) ([]string, error) {
	accounts, err := s.centerAccounts(ctx, []Group{*group})
	if err != nil {
		return nil, err
	}
	tariffs, err := centerVideoPrices(ctx, video, accounts)
	if err != nil {
		return nil, err
	}
	models, err := s.centerModels(ctx, group, accounts[group.ID], defaults, tariffs)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(models))
	for _, m := range models {
		ids = append(ids, m.name)
	}
	return ids, nil
}

func (s *GatewayService) centerModels(ctx context.Context, g *Group, accounts []Account, defaults func(string) []string, tariffs videoTariffTable) ([]centerModel, error) {
	if !g.IsActive() || len(accounts) == 0 {
		return nil, nil
	}
	platforms := []string{g.Platform}
	var routes []CompositeModelRoute
	if g.Platform == PlatformComposite {
		platforms = domain.CompositePrecedencePlatformIDs()
		if s.compositeResolver != nil && s.compositeResolver.repo != nil {
			var err error
			routes, err = s.compositeResolver.repo.ListByGroup(ctx, g.ID, false)
			if err != nil {
				return nil, err
			}
		}
	}
	var out []centerModel
	for _, platform := range platforms {
		if platform == PlatformXiaoAPI {
			continue // Dedicated video routing and retail tariffs, below.
		}
		var candidates []Account
		for i := range accounts {
			a := &accounts[i]
			if a.Platform != platform && !mixedListingAccountAllowed(platform, a) {
				continue
			}
			if g.RequirePrivacySet && !a.IsPrivacySet() {
				continue
			}
			// Never fall through to unpinned accounts or fetch a remote manifest.
			cfg := g.CodexModelsManifestConfig
			if platform == PlatformOpenAI && cfg.Enabled && !slices.Contains(cfg.AccountIDs, a.ID) {
				continue
			}
			// Each account can be checked against hundreds of model IDs. Resolve
			// its mapping once on this request-local copy.
			candidates = append(candidates, *a)
			candidates[len(candidates)-1].PrepareSharedSnapshot()
		}
		if len(candidates) == 0 {
			continue
		}
		var lk *channelLookup
		if s.channelService != nil {
			var err error
			lk, err = s.channelService.lookupGroupChannel(WithResolvedTargetPlatform(ctx, platform), g.ID)
			if err != nil {
				return nil, err
			}
		}
		out = append(out, centerPlatformModels(g, platform, candidates, lk, routes, defaults)...)
	}
	out = append(out, centerVideoModels(g, accounts, tariffs)...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].name != out[j].name {
			return out[i].name < out[j].name
		}
		return out[i].platform < out[j].platform
	})
	return out, nil
}

func centerPlatformModels(g *Group, platform string, accounts []Account, lk *channelLookup, routes []CompositeModelRoute, defaults func(string) []string) []centerModel {
	ids, _ := catalogModelsForAccounts(accounts, platform)
	// A missing group, a deny-all catalog and a provider with no known
	// defaults must never turn into the generic handler's Claude fallback.
	if ids == nil && defaults != nil && !g.CodexModelsManifestConfig.Enabled {
		switch platform {
		case PlatformOpenAI, PlatformAnthropic, PlatformGemini, PlatformAntigravity, PlatformGrok, PlatformOpenCodeGo, PlatformTypeSafe:
			ids = defaults(platform)
		}
	}
	if platform == PlatformAnthropic {
		ids = expandAnthropicLongContextModels(g, ids, accounts)
	}
	hidden := make(map[string]bool)
	targets := make(map[string]string)
	if lk != nil {
		for name, target := range lk.channel.ModelMapping[platform] {
			ids = append(ids, name)
			if !strings.EqualFold(name, target) {
				hidden[strings.ToLower(target)] = true
			}
		}
		// Public pricing cards can name otherwise unenumerable wildcard or
		// pass-through models. Never reverse a private upstream price list.
		if lk.channel.BillingModelSource != BillingModelSourceUpstream && lk.channel.BillingModelSource != BillingModelSourceResponse {
			for _, price := range lk.channel.ModelPricing {
				if price.Platform == platform {
					ids = append(ids, price.Models...)
				}
			}
		}
	}
	for _, route := range routes {
		if !route.Enabled || route.MatchType != CompositeRouteMatchExact {
			continue
		}
		if route.TargetPlatform != platform {
			hidden[strings.ToLower(route.PublicModel)] = true
			continue
		}
		ids = append(ids, route.PublicModel)
		if route.UpstreamModel != "" && !strings.EqualFold(route.PublicModel, route.UpstreamModel) {
			hidden[strings.ToLower(route.UpstreamModel)] = true
			targets[strings.ToLower(route.PublicModel)] = route.UpstreamModel
		}
	}
	metadata := make([]*UpstreamModelMetadataSnapshot, len(accounts))
	for i := range accounts {
		metadata[i] = accounts[i].GetUpstreamModelMetadataSnapshot()
	}
	var out []centerModel
	seen := make(map[string]bool)
	for _, id := range g.ModelAllowlist.FilterForListing(ids) {
		key := strings.ToLower(id)
		if !validPriceSourceID(id) || hidden[key] || seen[key] ||
			strings.HasPrefix(key[strings.LastIndex(key, "/")+1:], "codex-auto-") || strings.HasSuffix(key, "-openai-compact") {
			continue
		}
		seen[key] = true
		mapping := ChannelMappingResult{MappedModel: id}
		if lk != nil {
			mapping = resolveMapping(lk, g.ID, id)
		}
		lookup := mapping.MappedModel
		if target := targets[key]; target != "" {
			lookup = target
		}
		if !g.AllowImageGeneration && (centerImageModel(id) || centerImageModel(lookup)) {
			continue
		}
		billing := billingModelForRestriction(mapping.BillingModelSource, id, mapping.MappedModel)
		if lk != nil && billing != "" && checkRestricted(lk, g.ID, billing) {
			continue
		}
		model := centerModel{name: id, platform: platform, billingName: billing}
		if mapping.BillingModelSource == BillingModelSourceResponse {
			// A price chosen from the response cannot be known during discovery.
			model.billingName = ""
		}
		supported := false
		for i := range accounts {
			a := &accounts[i]
			request := lookup
			if platform == PlatformAnthropic {
				request = strings.TrimSuffix(request, claudeCodeLongContextModelSuffix)
			}
			if !a.IsModelSupported(request) || (platform != a.Platform && !mixedListingModelAllowed(platform, request)) {
				continue
			}
			upstream := resolveAccountUpstreamModel(a, request)
			if (!g.AllowImageGeneration && centerImageModel(upstream)) ||
				(platform == PlatformOpenAI && isAPIKeyOnlyImageModel(upstream) && a.Type != AccountTypeAPIKey) {
				continue
			}
			if mapping.BillingModelSource == BillingModelSourceUpstream {
				if checkRestricted(lk, g.ID, upstream) {
					continue
				}
				if !supported {
					model.billingName = upstream
				} else if upstream != model.billingName {
					model.billingName = ""
				}
			}
			if g.Platform == PlatformComposite || accountServesHostedModels(a) {
				if !supported {
					model.concreteName = upstream
				} else if model.concreteName != upstream {
					model.concreteName = ""
				}
			}
			var window int64
			if snapshot := metadata[i]; snapshot != nil {
				window = snapshot.Models[upstream].ContextWindow
			}
			if !supported || window < model.window {
				model.window = window
			}
			supported = true
		}
		if supported {
			out = append(out, model)
		}
	}
	return out
}

func centerImageModel(name string) bool {
	return isOpenAIImageGenerationModel(name) || isAPIKeyOnlyImageModel(name)
}

// PlazaVideoTariff is the final retail tariff. A channel's cost, provider
// identity and historical account-level sale price are never returned.
type PlazaVideoTariff struct {
	Resolution               string  `json:"resolution"`
	BillingUnit              string  `json:"billing_unit"`
	UnitPrice                float64 `json:"unit_price"`
	ReferenceVideoMultiplier float64 `json:"reference_video_multiplier"`
}

func centerVideoPrices(ctx context.Context, video *XiaoVideoService, accounts map[int64][]Account) (videoTariffTable, error) {
	if !video.Enabled() {
		return nil, nil
	}
	for _, list := range accounts {
		for i := range list {
			if list[i].Platform == PlatformXiaoAPI && list[i].acceptsNewVideoJobs() {
				return video.salePrices(ctx)
			}
		}
	}
	return nil, nil
}

// Use synchronized capability snapshots only. Opening the catalog must never
// contact an upstream provider or incur a billable generation request.
func centerVideoModels(g *Group, accounts []Account, tariffs videoTariffTable) []centerModel {
	if len(tariffs) == 0 {
		return nil
	}
	byID := make(map[string][]PlazaVideoTariff)
	seen := make(map[videoSpec]bool)
	for i := range accounts {
		a := &accounts[i]
		if a.Platform != PlatformXiaoAPI || a.Type != AccountTypeAPIKey || !a.acceptsNewVideoJobs() {
			continue
		}
		rules, err := a.XiaoVideoPricingRules()
		if err != nil {
			continue
		}
		capabilities := videoCapabilitiesForAccount(a)
		for _, rule := range tariffs.offered(rules) {
			spec := videoSpec{rule.Model, rule.Resolution}
			if seen[spec] || !validPriceSourceID(rule.Model) || !g.ModelAllowlist.Allows(rule.Model) || !a.IsModelSupported(rule.Model) {
				continue
			}
			if len(capabilities) > 0 {
				capability := upstreamVideoCapabilityByID(capabilities, resolveVideoUpstreamModel(a, rule.Model))
				if capability == nil {
					continue
				}
				resolutions := videoStringSet(capability["resolutions"])
				if _, ok := resolutions[rule.Resolution]; len(resolutions) > 0 && !ok {
					continue
				}
			}
			p := tariffs[spec]
			seen[spec] = true
			byID[rule.Model] = append(byID[rule.Model], PlazaVideoTariff{
				Resolution: p.Resolution, BillingUnit: p.BillingUnit, UnitPrice: p.UnitPrice,
				ReferenceVideoMultiplier: p.ReferenceVideoMultiplier,
			})
		}
	}
	var out []centerModel
	for name, prices := range byID {
		sort.Slice(prices, func(i, j int) bool { return prices[i].Resolution < prices[j].Resolution })
		out = append(out, centerModel{name: name, platform: PlatformXiaoAPI, videoTariffs: prices})
	}
	return out
}

func (s *ModelPlazaService) centerDisplayModel(ctx context.Context, g *Group, m centerModel, official map[string]*PlazaOfficialPricing) PlazaModel {
	out := PlazaModel{Name: m.name, Platform: m.platform, ContextWindow: m.window, VideoTariffs: m.videoTariffs}
	if m.platform == PlatformXiaoAPI {
		return out
	}
	if s.billingService.HasIdentifiedPositiveTokenPricing(m.name) {
		out.OfficialPricing = s.lookupOfficialPricing(ctx, m.name, official)
	}
	if m.billingName == "" {
		return out
	}
	if (g.ForceOpenAIUltrafast || (g.ForceOpenAIFast && !g.FreeOpenAIFast)) && !centerImageModel(m.name) {
		return out // An unadjusted standard tariff would misquote the forced tier.
	}
	ctx = WithResolvedTargetPlatform(ctx, m.platform)
	if s.resolver != nil {
		out.Pricing = s.resolver.lookupChannelPricingNormalized(ctx, g.ID, m.billingName)
	}
	groupPrice := matchGroupModelPricing(g, m.billingName)
	if m.concreteName != "" && m.concreteName != m.billingName && !channelModelPricingHasExplicitRate(groupPrice) && !channelModelPricingHasExplicitRate(out.Pricing) &&
		(g.Platform != PlatformComposite || !s.billingService.HasIdentifiedPositiveTokenPricing(m.billingName)) {
		m.billingName = m.concreteName
		groupPrice = matchGroupModelPricing(g, m.billingName)
		if s.resolver != nil {
			out.Pricing = s.resolver.lookupChannelPricingNormalized(ctx, g.ID, m.billingName)
		}
	}
	if centerImageModel(m.name) || centerImageModel(m.billingName) {
		// Dedicated image endpoints use the group's per-image switch and
		// explicit channel mode. A LiteLLM text rate alone is never evidence
		// that these requests are charged by token.
		active := groupPrice
		if active == nil {
			active = out.Pricing
		}
		if active == nil || g.ImageCountBilling || active.BillingMode == BillingModeImage || active.BillingMode == BillingModePerRequest {
			out.Pricing = s.centerImagePricing(g, m.billingName, groupPrice, out.Pricing)
			out.OfficialPricing = nil
			return out
		}
	}
	if !channelModelPricingHasExplicitRate(out.Pricing) && !channelModelPricingHasExplicitRate(groupPrice) && !s.billingService.HasIdentifiedPositiveTokenPricing(m.billingName) {
		out.Pricing = nil
		return out
	}
	// Resolve by the actual billing name, but only serialize the public alias.
	out.Name = m.billingName
	s.fillDisplayPricing(ctx, &out, g)
	out.Name = m.name
	return out
}

func (s *ModelPlazaService) centerImagePricing(g *Group, model string, group, channel *ChannelModelPricing) *ChannelModelPricing {
	perImage := func(p *ChannelModelPricing) bool {
		return p != nil && (p.BillingMode == BillingModeImage || p.BillingMode == BillingModePerRequest)
	}
	if perImage(group) {
		return group
	}
	if group == nil && perImage(channel) {
		if g.ImagePrice1K == nil && g.ImagePrice2K == nil && g.ImagePrice4K == nil {
			return channel
		}
		copy := *channel
		copy.BillingMode = BillingModeImage
		return plazaImageDisplayPricing(&copy, g)
	}
	tiers := &ChannelModelPricing{BillingMode: BillingModeImage}
	_, known := getDefaultGrokImagineImagePrice(model, ImageBillingSize1K)
	if !known && s.pricingService != nil {
		pricing := s.pricingService.GetIdentifiedModelPricing(model)
		known = pricing != nil && pricing.OutputCostPerImage > 0
	}
	for _, size := range []string{ImageBillingSize1K, ImageBillingSize2K, ImageBillingSize4K} {
		price := g.GetImagePrice(size)
		if price == nil && known && s.billingService != nil {
			unit := s.billingService.getDefaultImagePrice(model, size)
			price = &unit
		}
		if price != nil {
			tiers.Intervals = append(tiers.Intervals, PricingInterval{
				TierLabel: size, PerRequestPrice: price, SortOrder: len(tiers.Intervals),
			})
		}
	}
	if len(tiers.Intervals) == 0 {
		return nil
	}
	return tiers
}
