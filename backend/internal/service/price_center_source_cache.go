package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	priceCatalogTTL         = 10 * time.Minute
	priceCatalogCooldown    = 30 * time.Second
	priceCatalogPageSize    = 30
	priceCatalogCustomLimit = 6
)

type PriceCatalogRequest struct {
	Source   PriceSource `json:"source"`
	Provider string      `json:"provider"`
	Search   string      `json:"search"`
	Page     int         `json:"page"`
	Refresh  bool        `json:"refresh"`
}

type PriceCatalogPage struct {
	Providers []string      `json:"providers"`
	Provider  string        `json:"provider"`
	Items     []SourceQuote `json:"items"`
	Total     int           `json:"total"`
	FetchedAt time.Time     `json:"fetched_at"`
}

// PriceCatalogCache stores immutable per-origin snapshots. The zero value is
// ready for use. Built-in catalogs never compete with custom URLs for slots.
type PriceCatalogCache struct {
	mu      sync.Mutex
	entries map[string]*priceCatalogEntry
	fetch   func(context.Context, PriceSource) ([]SourceQuote, error)
}

type priceCatalogEntry struct {
	custom      bool
	quotes      []SourceQuote
	fetchedAt   time.Time
	lastAttempt time.Time
	lastUsed    time.Time
	err         error
	loading     chan struct{}
}

// makeRoom runs with the cache locked. Never evict an active load or let
// rotating URLs bypass the cooldown by immediately dropping the oldest entry.
func (cache *PriceCatalogCache) makeRoom(now time.Time) bool {
	var count int
	var oldest string
	for key, entry := range cache.entries {
		if !entry.custom {
			continue
		}
		count++
		if entry.loading != nil || now.Sub(entry.lastAttempt) < priceCatalogCooldown {
			continue
		}
		if oldest == "" || entry.lastUsed.Before(cache.entries[oldest].lastUsed) {
			oldest = key
		}
	}
	if count < priceCatalogCustomLimit {
		return true
	}
	if oldest == "" {
		return false
	}
	delete(cache.entries, oldest)
	return true
}

func priceCatalogError(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return infraerrors.BadRequest("PRICE_SOURCE_TIMEOUT", "获取价格目录超时，请检查服务端到价格来源的网络连接后重试")
	case errors.Is(err, context.Canceled):
		return infraerrors.BadRequest("PRICE_SOURCE_CANCELED", "获取价格目录已取消")
	case errors.Is(err, errPriceCatalog):
		return infraerrors.BadRequest("PRICE_SOURCE_FORMAT", "价格目录为空、格式不匹配或模型数量超限，请确认所选来源类型")
	default:
		return infraerrors.BadRequest("PRICE_SOURCE_UNAVAILABLE", "无法获取价格目录，请检查网络和来源地址，确认该接口允许公网 HTTPS 匿名访问且无需跳转")
	}
}

func (cache *PriceCatalogCache) load(src PriceSource, entry *priceCatalogEntry) {
	// Requests share this fetch. A single disconnected browser should stop
	// waiting without canceling another reader's refresh.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	fetch := cache.fetch
	if fetch == nil {
		fetch = FetchPriceCatalog
	}
	quotes, err := fetch(ctx, src)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err == nil && len(quotes) == 0 {
		err = errPriceCatalog
	}

	cache.mu.Lock()
	defer cache.mu.Unlock()
	entry.lastAttempt = time.Now()
	entry.err = nil
	if err != nil {
		entry.err = priceCatalogError(err)
	} else {
		entry.quotes, entry.fetchedAt = quotes, entry.lastAttempt
	}
	close(entry.loading)
	entry.loading = nil
}

// Read returns a shared read-only snapshot, including all nested price fields.
// A forced refresh shares the previous result for 30 seconds. Failed refreshes
// do not advance fetchedAt or erase a still-valid last successful snapshot.
func (cache *PriceCatalogCache) Read(ctx context.Context, src PriceSource, refresh bool) ([]SourceQuote, time.Time, error) {
	endpoint, err := priceSourceEndpoint(src)
	if err != nil {
		return nil, time.Time{}, infraerrors.BadRequest("PRICE_SOURCE_INVALID", "价格来源无效，请选择内置来源或填写公网 HTTPS 域名及对应的报价接口，不可包含账号、参数或自定义端口")
	}
	if ctx.Err() != nil {
		return nil, time.Time{}, priceCatalogError(ctx.Err())
	}
	key := src.Kind + "|" + endpoint.String()
	cache.mu.Lock()
	now := time.Now()
	if cache.entries == nil {
		cache.entries = make(map[string]*priceCatalogEntry)
	}
	entry := cache.entries[key]
	if entry == nil {
		_, builtin := fixedPriceSources[src.Kind]
		if !builtin && !cache.makeRoom(now) {
			cache.mu.Unlock()
			return nil, time.Time{}, infraerrors.BadRequest("PRICE_SOURCE_BUSY", "短时间内请求的自定义价格来源过多，请稍后重试")
		}
		entry = &priceCatalogEntry{custom: !builtin}
		cache.entries[key] = entry
	}
	entry.lastUsed = now
	if !refresh && now.Sub(entry.fetchedAt) < priceCatalogTTL {
		quotes, fetched := entry.quotes, entry.fetchedAt
		cache.mu.Unlock()
		return quotes, fetched, nil
	}
	if entry.loading == nil && now.Sub(entry.lastAttempt) >= priceCatalogCooldown {
		entry.loading = make(chan struct{})
		go cache.load(src, entry)
	}
	if ready := entry.loading; ready != nil {
		cache.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, time.Time{}, priceCatalogError(ctx.Err())
		case <-ready:
		}
		cache.mu.Lock()
	}
	defer cache.mu.Unlock()
	if entry.err != nil {
		return nil, time.Time{}, entry.err
	}
	return entry.quotes, entry.fetchedAt, nil
}

// Page returns one provider's quotes, preserving the source's model IDs and
// distinct currencies. An unavailable provider falls back to DeepSeek first.
func (cache *PriceCatalogCache) Page(ctx context.Context, req PriceCatalogRequest) (*PriceCatalogPage, error) {
	quotes, fetched, err := cache.Read(ctx, req.Source, req.Refresh)
	if err != nil {
		return nil, err
	}
	page := &PriceCatalogPage{FetchedAt: fetched, Items: make([]SourceQuote, 0, priceCatalogPageSize)}
	providers := make(map[string]struct{})
	for _, quote := range quotes {
		providers[quote.Provider] = struct{}{}
	}
	for provider := range providers {
		page.Providers = append(page.Providers, provider)
	}
	slices.Sort(page.Providers)
	requested := strings.TrimSpace(req.Provider)
	page.Provider = page.Providers[0]
	for _, candidate := range []string{requested, "deepseek"} {
		if _, ok := providers[candidate]; ok {
			page.Provider = candidate
			break
		}
		if index := slices.IndexFunc(page.Providers, func(p string) bool { return strings.EqualFold(p, candidate) }); index >= 0 {
			page.Provider = page.Providers[index]
			break
		}
	}

	search := strings.ToLower(strings.TrimSpace(req.Search))
	wanted := max(1, req.Page)
	for _, quote := range quotes {
		if quote.Provider != page.Provider || (search != "" && !strings.Contains(strings.ToLower(quote.Model), search)) {
			continue
		}
		if page.Total/priceCatalogPageSize+1 == wanted {
			page.Items = append(page.Items, quote)
		}
		page.Total++
	}
	return page, nil
}
