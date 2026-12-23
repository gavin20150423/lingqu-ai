package service

import (
	"cmp"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxSourceQuotes = 20000

var errPriceCatalog = errors.New("invalid, empty or oversized price catalog")

func parsePriceCatalog(kind, host string, body []byte) ([]SourceQuote, error) {
	var quotes []SourceQuote
	switch kind {
	case "basellm", "models":
		quotes = parseMetadataCatalog(body)
	case "openrouter":
		quotes = parseOpenRouterCatalog(body)
	case "newapi", "ratio":
		quotes = parseNewAPICatalog(kind, host, body)
	}
	if len(quotes) == 0 || len(quotes) > maxSourceQuotes {
		return nil, errPriceCatalog
	}

	// Channel IDs match case-insensitively. Never pick an arbitrary winner or
	// pool the cheapest price across providers or currencies.
	seen := make(map[[3]string]int, len(quotes))
	for i, q := range quotes {
		key := [3]string{q.Provider, q.Currency, strings.ToLower(q.Model)}
		if j, ok := seen[key]; ok {
			quotes[i].Issue, quotes[j].Issue = "duplicate", "duplicate"
		}
		seen[key] = i
	}
	for i := range quotes {
		q := &quotes[i]
		if q.Issue != "" {
			q.Price = ChannelModelPricing{}
		}
		q.Price.BillingMode = BillingModeToken
		q.Price.Models = []string{q.Model}
	}
	slices.SortFunc(quotes, func(a, b SourceQuote) int {
		return cmp.Or(strings.Compare(a.Provider, b.Provider), strings.Compare(a.Model, b.Model), strings.Compare(b.Currency, a.Currency))
	})
	return quotes, nil
}

func validPriceSourceID(id string) bool {
	if id == "" || len(id) > 180 || strings.ContainsAny(id, "*,，") {
		return false
	}
	for _, r := range id {
		if unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError {
			return false
		}
	}
	return true
}

// catalogRates holds numbers in the unit used by the respective source.
// json.Number accepts OpenRouter's decimal strings as well as JSON numbers.
type catalogRates struct {
	Input        json.Number `json:"input"`
	Output       json.Number `json:"output"`
	CacheRead    json.Number `json:"cache_read"`
	CacheWrite   json.Number `json:"cache_write"`
	CacheWrite1h json.Number `json:"cache_write_1h"`
	Reasoning    json.Number `json:"reasoning"`
}

func (r catalogRates) price(unit float64) (ChannelModelPricing, string) {
	p := ChannelModelPricing{}
	for _, field := range []struct {
		src json.Number
		dst **float64
	}{
		{r.Input, &p.InputPrice}, {r.Output, &p.OutputPrice},
		{r.CacheRead, &p.CacheReadPrice}, {r.CacheWrite, &p.CacheWritePrice}, {r.CacheWrite1h, &p.CacheWrite1hPrice},
	} {
		if field.src == "" {
			continue
		}
		raw, err := field.src.Float64()
		// NUMERIC(20,12) per token. Tolerate floating-point multiplication
		// noise only, never silently turn a tiny positive quote into zero.
		scaled := raw * unit * 1e12
		rounded := math.Round(scaled)
		if err != nil || raw < 0 || math.IsNaN(scaled) || scaled >= 1e14 ||
			(raw > 0 && rounded == 0) || math.Abs(scaled-rounded) > math.Max(1e-8, scaled*1e-15) {
			return ChannelModelPricing{}, "amount"
		}
		value := rounded / 1e12
		*field.dst = &value
	}
	if p.InputPrice == nil || p.OutputPrice == nil || *p.InputPrice <= 0 || *p.OutputPrice <= 0 {
		return ChannelModelPricing{}, "amount"
	}
	if r.Reasoning != "" {
		reasoning, err := r.Reasoning.Float64()
		output, _ := r.Output.Float64()
		if err != nil || reasoning != output {
			return ChannelModelPricing{}, "reasoning"
		}
	}
	return p, ""
}

type metadataCost struct {
	catalogRates
	Currency string            `json:"currency"`
	Schedule *metadataSchedule `json:"schedule"`
	Legacy   *json.RawMessage  `json:"context_over_200k"`
	Tiers    []struct {
		catalogRates
		Currency string `json:"currency"`
		Tier     struct {
			Type string `json:"type"`
			Size int    `json:"size"`
		} `json:"tier"`
	} `json:"tiers"`
}

type metadataSchedule struct {
	Timezone string `json:"timezone"`
	Fallback string `json:"fallback"`
	Windows  []struct {
		catalogRates
		Name     string   `json:"name"`
		Weekdays []int    `json:"weekdays"`
		Hours    []string `json:"hours"`
	} `json:"windows"`
}

func parseMetadataCatalog(body []byte) []SourceQuote {
	var catalog map[string]struct {
		Models map[string]struct {
			Modalities struct {
				Output []string `json:"output"`
			} `json:"modalities"`
			Cost json.RawMessage `json:"cost"`
		} `json:"models"`
	}
	if json.Unmarshal(body, &catalog) != nil {
		return nil
	}
	var quotes []SourceQuote
	for provider, node := range catalog {
		if !validPriceSourceID(provider) {
			continue
		}
		for model, item := range node.Models {
			if !validPriceSourceID(model) || len(item.Cost) == 0 ||
				(item.Modalities.Output != nil && !slices.Contains(item.Modalities.Output, "text")) {
				continue
			}
			var cost struct {
				metadataCost
				Options map[string]metadataCost `json:"currency_options"`
			}
			if err := json.Unmarshal(item.Cost, &cost); err != nil {
				quotes = append(quotes, SourceQuote{Provider: provider, Model: model, Currency: "USD", Issue: "amount"})
				continue
			}
			if cost.Input == "" && cost.Output == "" {
				continue
			}
			// The price's unit belongs to the offer, not the provider region.
			// USD and CNY are independent choices. Do not apply an FX rate.
			base := cmp.Or(cost.Currency, "USD")
			for _, currency := range []string{"USD", "CNY"} {
				offer := cost.metadataCost
				if currency != base {
					extra, found := cost.Options[currency]
					if !found || (extra.Currency != "" && extra.Currency != currency) {
						continue
					}
					offer = extra
				}
				price, issue := offer.priceForCurrency(currency)
				quotes = append(quotes, SourceQuote{Provider: provider, Model: model, Currency: currency, Price: price, Issue: issue})
			}
		}
	}
	return quotes
}

func (cost metadataCost) priceForCurrency(currency string) (ChannelModelPricing, string) {
	p, issue := cost.price(1e-6)
	if issue != "" {
		return p, issue
	}
	if cost.Tiers != nil || cost.Legacy != nil {
		// context_over_200k also appears on models with much larger
		// breakpoints. Only explicit, increasing context sizes are safe.
		if cost.Schedule != nil || len(cost.Tiers) == 0 || len(cost.Tiers) > 20 {
			return p, "tiers"
		}
		previous := 0
		for i, t := range cost.Tiers {
			size := t.Tier.Size
			tier, issue := t.price(1e-6)
			if t.Tier.Type != "context" || size <= previous || size > math.MaxInt32 ||
				(t.Currency != "" && t.Currency != currency) || issue != "" {
				return p, "tiers"
			}
			if i > 0 {
				p.Intervals[i-1].MaxTokens = &size
			}
			p.Intervals = append(p.Intervals, PricingInterval{
				MinTokens: size, SortOrder: i, InputPrice: tier.InputPrice, OutputPrice: tier.OutputPrice,
				CacheReadPrice: tier.CacheReadPrice, CacheWritePrice: tier.CacheWritePrice, CacheWrite1hPrice: tier.CacheWrite1hPrice,
			})
			previous = size
		}
	}
	if cost.Schedule != nil {
		p.TimePricing = cost.Schedule.peakPricing(p)
		if p.TimePricing == nil {
			return p, "schedule"
		}
	}
	return p, ""
}

func (s metadataSchedule) peakPricing(base ChannelModelPricing) *ChannelTimePricing {
	const zone = "Asia/Shanghai"
	if s.Fallback != "off_peak" || len(s.Windows) != 1 || (s.Timezone != zone && s.Timezone != "UTC") {
		return nil
	}
	window := s.Windows[0]
	if window.Name != "peak" || !slices.Equal(window.Weekdays, []int{1, 2, 3, 4, 5}) || len(window.Hours) == 0 || len(window.Hours) > 12 {
		return nil
	}
	high, issue := window.price(1e-6)
	if issue != "" {
		return nil
	}
	multiple := math.Round(*high.InputPrice / *base.InputPrice * 100) / 100
	if multiple <= 1 {
		return nil
	}
	for _, pair := range [][2]*float64{
		{base.InputPrice, high.InputPrice}, {base.OutputPrice, high.OutputPrice},
		{base.CacheReadPrice, high.CacheReadPrice}, {base.CacheWritePrice, high.CacheWritePrice},
		{base.CacheWrite1hPrice, high.CacheWrite1hPrice},
	} {
		low, peak := pair[0], pair[1]
		if (low == nil) != (peak == nil) || (low != nil && math.Abs(*low*multiple-*peak) > 1e-16) {
			return nil
		}
	}
	config := &ChannelTimePricing{Timezone: zone, WeekdaysOnly: true}
	for _, hours := range window.Hours {
		from, to, ok := strings.Cut(hours, "-")
		start, e1 := time.Parse("15:04", from)
		end, e2 := time.Parse("15:04", to)
		if !ok || e1 != nil || e2 != nil || len(from) != 5 || len(to) != 5 || !start.Before(end) {
			return nil
		}
		if s.Timezone == "UTC" {
			if end.Hour() >= 16 { // shifting dates would change the weekday rule
				return nil
			}
			start, end = start.Add(8*time.Hour), end.Add(8*time.Hour)
		}
		config.Periods = append(config.Periods, ChannelTimePricingPeriod{
			StartTime: start.Format("15:04:05"), EndTime: end.Format("15:04:05"), Multiplier: multiple,
		})
	}
	slices.SortFunc(config.Periods, func(a, b ChannelTimePricingPeriod) int { return strings.Compare(a.StartTime, b.StartTime) })
	if validateChannelTimePricing(config) != nil {
		return nil
	}
	return config
}
