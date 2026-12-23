package service

import (
	"encoding/json"
	"slices"
	"strings"
)

func parseOpenRouterCatalog(body []byte) []SourceQuote {
	var result struct {
		Data []struct {
			ID           string `json:"id"`
			Architecture struct {
				Output []string `json:"output_modalities"`
			} `json:"architecture"`
			Pricing struct {
				Prompt       json.Number `json:"prompt"`
				Completion   json.Number `json:"completion"`
				CacheRead    json.Number `json:"input_cache_read"`
				CacheWrite   json.Number `json:"input_cache_write"`
				CacheWrite1h json.Number `json:"input_cache_write_1h"`
				Reasoning    json.Number `json:"internal_reasoning"`
				Request      json.Number `json:"request"`
				Overrides    []struct {
					MinPromptTokens *int `json:"min_prompt_tokens"`
				} `json:"overrides"`
			} `json:"pricing"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &result) != nil || len(result.Data) > maxSourceQuotes {
		return nil
	}
	var quotes []SourceQuote
	for _, item := range result.Data {
		if !validPriceSourceID(item.ID) || (item.Architecture.Output != nil && !slices.Contains(item.Architecture.Output, "text")) {
			continue
		}
		provider, _, found := strings.Cut(item.ID, "/")
		if !found || provider == "" {
			provider = "openrouter"
		}
		p := item.Pricing
		rates := catalogRates{
			Input: p.Prompt, Output: p.Completion, Reasoning: p.Reasoning,
			CacheRead: p.CacheRead, CacheWrite: p.CacheWrite, CacheWrite1h: p.CacheWrite1h,
		}
		price, issue := rates.price(1) // OpenRouter already quotes USD per token.
		if fee, err := p.Request.Float64(); p.Request != "" && (err != nil || fee != 0) {
			issue = "unsupported"
		}
		// Prompt-only and calendar overrides are not interchangeable with
		// the channel's context tiers or a single weekday multiplier.
		if len(p.Overrides) > 0 {
			issue = "schedule"
			if p.Overrides[0].MinPromptTokens != nil {
				issue = "tiers"
			}
		}
		quotes = append(quotes, SourceQuote{Provider: provider, Model: item.ID, Currency: "USD", Price: price, Issue: issue})
	}
	return quotes
}

type newAPIPriceRow struct {
	Model      string            `json:"model_name"`
	QuotaType  *int              `json:"quota_type"`
	ModelPrice json.Number       `json:"model_price"`
	Ratio      json.Number       `json:"model_ratio"`
	Completion json.Number       `json:"completion_ratio"`
	Read       json.Number       `json:"cache_ratio"`
	Write      json.Number       `json:"create_cache_ratio"`
	Mode       string            `json:"billing_mode"`
	Expression string            `json:"billing_expr"`
	Variants   []json.RawMessage `json:"billing_plugin_variants"`
}

func (row newAPIPriceRow) quote(host string) SourceQuote {
	q := SourceQuote{Provider: host, Model: row.Model, Currency: "USD"}
	fee, err := row.ModelPrice.Float64()
	if row.QuotaType == nil || *row.QuotaType != 0 || (row.ModelPrice != "" && (err != nil || fee != 0)) ||
		(row.Mode != "" && row.Mode != "ratio") || row.Expression != "" || len(row.Variants) > 0 {
		q.Issue = "unsupported"
		return q
	}
	ratio, err := row.Ratio.Float64()
	if err != nil || ratio <= 0 {
		q.Issue = "amount"
		return q
	}
	// One New API ratio unit is USD 2 per million input tokens. Completion
	// and cache ratios are relative to that input price. Group discounts
	// and missing completion ratios cannot be inferred from a public catalog.
	rates := catalogRates{Input: "1", Output: row.Completion, CacheRead: row.Read, CacheWrite: row.Write}
	q.Price, q.Issue = rates.price(2e-6 * ratio)
	return q
}

func parseNewAPICatalog(kind, host string, body []byte) []SourceQuote {
	var envelope struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	if json.Unmarshal(body, &envelope) != nil || !envelope.Success {
		return nil
	}
	var quotes []SourceQuote
	if kind == "newapi" {
		var rows []json.RawMessage
		if json.Unmarshal(envelope.Data, &rows) != nil || len(rows) > maxSourceQuotes {
			return nil
		}
		for _, raw := range rows {
			var row newAPIPriceRow
			if json.Unmarshal(raw, &row) == nil && validPriceSourceID(row.Model) {
				quotes = append(quotes, row.quote(host))
			}
		}
		return quotes
	}

	var data struct {
		ModelPrice map[string]json.RawMessage `json:"model_price"`
		Ratio      map[string]json.Number     `json:"model_ratio"`
		Completion map[string]json.Number     `json:"completion_ratio"`
		Read       map[string]json.Number     `json:"cache_ratio"`
		Write      map[string]json.Number     `json:"create_cache_ratio"`
		Mode       map[string]string          `json:"billing_mode"`
		Expression map[string]string          `json:"billing_expr"`
	}
	if json.Unmarshal(envelope.Data, &data) != nil || len(data.Ratio) > maxSourceQuotes {
		return nil
	}
	for id, ratio := range data.Ratio {
		if !validPriceSourceID(id) {
			continue
		}
		quotaType := 0
		if _, perRequest := data.ModelPrice[id]; perRequest {
			quotaType = 1
		}
		row := newAPIPriceRow{
			Model: id, QuotaType: &quotaType, Ratio: ratio, Completion: data.Completion[id],
			Read: data.Read[id], Write: data.Write[id], Mode: data.Mode[id], Expression: data.Expression[id],
		}
		quotes = append(quotes, row.quote(host))
	}
	return quotes
}
