package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ChannelReload is a validated, unpublished candidate. No mutable rows are
// shared with the active snapshot. An admin edit invalidates outstanding work.
type ChannelReload struct {
	owner      *ChannelService
	generation uint64
	candidate  *channelCache
}

func (s *ChannelService) channelGeneration() uint64 {
	s.cacheWrite.Lock()
	defer s.cacheWrite.Unlock()
	return s.cacheGeneration
}

// Production SQL repositories return all related tables in one read-only
// repeatable-read transaction. Do not fall back to unrelated queries.
type channelSnapshotReader interface {
	ReadChannelSnapshot(context.Context) ([]Channel, map[int64]string, error)
}

func (s *ChannelService) PrepareChannelReload(ctx context.Context) (*ChannelReload, error) {
	reader, ok := s.repo.(channelSnapshotReader)
	if !ok {
		return nil, errors.New("channel snapshot reader unavailable")
	}
	generation := s.channelGeneration()
	read, cancel := context.WithTimeout(ctx, channelCacheDBTimeout)
	defer cancel()
	channels, platforms, err := reader.ReadChannelSnapshot(read)
	if err != nil {
		return nil, errors.New("cannot load channel snapshot")
	}
	seen := make(map[int64]bool, len(channels))
	groups := make(map[int64]bool, len(platforms))
	for i := range channels {
		ch := &channels[i]
		if ch.ID <= 0 || seen[ch.ID] {
			return nil, errors.New("invalid channel in snapshot")
		}
		seen[ch.ID] = true
		for _, id := range ch.GroupIDs {
			if id <= 0 || groups[id] || strings.TrimSpace(platforms[id]) == "" {
				return nil, errors.New("invalid channel group in snapshot")
			}
			groups[id] = true
		}
		if !validReloadModels(ch.ModelPricing) || validateChannelConfig(ch.ModelPricing, ch.ModelMapping) != nil ||
			validateAccountStatsPricingRules(ch.AccountStatsPricingRules) != nil {
			return nil, errors.New("invalid channel pricing or mapping")
		}
		for _, rule := range ch.AccountStatsPricingRules {
			if !validReloadModels(rule.Pricing) {
				return nil, errors.New("invalid account cost pricing")
			}
		}
	}
	if err := read.Err(); err != nil {
		return nil, err
	}
	return &ChannelReload{owner: s, generation: generation, candidate: populateChannelCache(channels, platforms)}, nil
}

// Legacy scans decode malformed model arrays as empty. Reject those rows
// instead of silently dropping a rate card on an explicit reload.
func validReloadModels(rows []ChannelModelPricing) bool {
	for _, row := range rows {
		if !row.BillingMode.IsValid() || len(row.Models) == 0 {
			return false
		}
		for _, model := range row.Models {
			if strings.TrimSpace(model) == "" {
				return false
			}
		}
	}
	return true
}

func (r *ChannelReload) Count() int { return len(r.candidate.byID) }

// Publish verifies that neither a local CRUD nor a remote invalidation raced
// the load. The callback performs only the Pilot snapshot CAS, never I/O.
// After it succeeds there are no further failure points.
func (r *ChannelReload) Publish(ctx context.Context, commitPilot func() error) error {
	s := r.owner
	s.cacheWrite.Lock()
	defer s.cacheWrite.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.cacheGeneration != r.generation {
		return errors.New("channel snapshot changed during reload")
	}
	if commitPilot != nil {
		if err := commitPilot(); err != nil {
			return err
		}
	}
	s.cacheGeneration++
	s.cache.Store(r.candidate)
	return nil
}

type channelPriceKey struct{}

type channelPriceSnapshot struct {
	owner *ChannelService
	cache atomic.Pointer[channelCache]
}

func (s *ChannelService) priceSnapshot(ctx context.Context) *channelPriceSnapshot {
	if ctx != nil {
		if p, _ := ctx.Value(channelPriceKey{}).(*channelPriceSnapshot); p != nil && p.owner == s {
			return p
		}
	}
	return nil
}

func (s *ChannelService) freshPriceSnapshot() *channelPriceSnapshot {
	p := &channelPriceSnapshot{owner: s}
	if cache := s.currentPriceSnapshot(); cache != nil {
		p.cache.Store(cache)
	}
	return p
}

func (s *ChannelService) currentPriceSnapshot() *channelCache {
	cache, _ := s.cache.Load().(*channelCache)
	if cache == nil || cache.failed || time.Since(cache.loadedAt) >= channelCacheTTL {
		return nil
	}
	return cache
}

// cachedPriceSnapshot is also used on the scheduler's no-I/O path. A first
// read after a cold admission pins the same prices for later settlement.
func (s *ChannelService) cachedPriceSnapshot(ctx context.Context) *channelCache {
	pin := s.priceSnapshot(ctx)
	if pin == nil {
		return s.currentPriceSnapshot()
	}
	if cached := pin.cache.Load(); cached != nil {
		return cached
	}
	if cache := s.currentPriceSnapshot(); cache != nil {
		pin.cache.CompareAndSwap(nil, cache)
	}
	return pin.cache.Load()
}

// ProtectPriceSnapshot is installed only by release-managed instances.
// A cold cache is pinned lazily on its first successful read. Never perform a
// DB lookup at HTTP admission or freeze a failed load.
func (s *ChannelService) ProtectPriceSnapshot(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/") && !strings.HasPrefix(r.URL.Path, "/setup/") {
			r = r.WithContext(context.WithValue(r.Context(), channelPriceKey{}, s.freshPriceSnapshot()))
		}
		next.ServeHTTP(w, r)
	})
}

// ChannelPriceTurns gives each WebSocket turn its own snapshot. Both hook
// orders (map before admission, and admission before map) are supported.
// Pop the snapshot at settlement so long-lived connections remain bounded.
func ChannelPriceTurns(connection context.Context) func(context.Context, int, bool) context.Context {
	p, _ := connection.Value(channelPriceKey{}).(*channelPriceSnapshot)
	var mu sync.Mutex
	var turns map[int]*channelPriceSnapshot
	return func(ctx context.Context, turn int, finish bool) context.Context {
		if p == nil || turn <= 1 {
			return ctx
		}
		mu.Lock()
		defer mu.Unlock()
		pin := turns[turn]
		if pin == nil {
			pin = p.owner.freshPriceSnapshot()
			if turns == nil {
				turns = make(map[int]*channelPriceSnapshot)
			}
			turns[turn] = pin
		}
		if finish {
			delete(turns, turn)
		}
		return context.WithValue(ctx, channelPriceKey{}, pin)
	}
}

// CopyChannelSnapshot passes only the immutable pricing snapshot to detached
// settlement, without retaining the request, body, deadline or cancel chain.
func CopyChannelSnapshot(parent, base context.Context) context.Context {
	if parent == nil {
		return base
	}
	if p, _ := parent.Value(channelPriceKey{}).(*channelPriceSnapshot); p != nil {
		return context.WithValue(base, channelPriceKey{}, p)
	}
	return base
}
