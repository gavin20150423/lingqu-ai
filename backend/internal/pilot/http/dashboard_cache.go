package httpapi

import (
	"context"
	"log"
	"slices"
	"sync"
	"time"
)

const dashboardCacheTTL = 2 * time.Minute

type dashboardCache struct {
	ctx        context.Context
	revision   uint64
	workers    sync.WaitGroup
	mu         sync.Mutex
	data       DashboardDataDTO
	expiresAt  time.Time
	hasData    bool
	refreshing bool
	loading    chan struct{}
	lastErr    error
	ttl        time.Duration
}

func newDashboardCache(ttl time.Duration) *dashboardCache {
	if ttl <= 0 {
		ttl = dashboardCacheTTL
	}
	return &dashboardCache{ttl: ttl, ctx: context.Background()}
}

// A handler marks the currently selected channels for its own response. Do
// not let that write alter another reader or race with a stale-health update.
func (c *dashboardCache) viewLocked() DashboardDataDTO {
	data := c.data
	data.Channels = slices.Clone(data.Channels)
	return data
}

func (c *dashboardCache) get(ctx context.Context, store AdminStore) (DashboardDataDTO, error) {
	now := time.Now()
	c.mu.Lock()
	if c.hasData {
		data := c.viewLocked()
		expired := !now.Before(c.expiresAt)
		if expired && !c.refreshing {
			c.refreshing = true
			c.workers.Go(func() { c.refresh(store) })
		}
		c.mu.Unlock()
		return data, nil
	}
	if c.loading != nil {
		loading := c.loading
		c.mu.Unlock()
		select {
		case <-loading:
			c.mu.Lock()
			data, err, ok := c.viewLocked(), c.lastErr, c.hasData
			c.mu.Unlock()
			if !ok && err == nil {
				// An edit during the initial query invalidated the old result.
				return c.get(ctx, store)
			}
			if !ok {
				return DashboardDataDTO{}, err
			}
			return data, nil
		case <-ctx.Done():
			return DashboardDataDTO{}, ctx.Err()
		}
	}
	c.loading = make(chan struct{})
	loading := c.loading
	revision := c.revision
	c.mu.Unlock()

	data, err := store.DashboardData(ctx)
	if err == nil {
		c.store(data, revision)
	}
	c.mu.Lock()
	c.lastErr = err
	close(loading)
	c.loading = nil
	c.mu.Unlock()
	if err != nil {
		return DashboardDataDTO{}, err
	}
	return data, nil
}

func (c *dashboardCache) refresh(store AdminStore) {
	c.mu.Lock()
	revision := c.revision
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.refreshing = false
		c.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(c.ctx, 45*time.Second)
	defer cancel()
	data, err := store.DashboardData(ctx)
	if err != nil {
		log.Printf("dashboard cache refresh failed: %v", err)
		c.markHealthStale(revision)
		return
	}
	c.store(data, revision)
}

// markHealthStale keeps the cached dashboard usable while making it explicit
// that the health values are no longer backed by a successful refresh.
func (c *dashboardCache) markHealthStale(revision uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.hasData || c.revision != revision {
		return
	}
	c.data.HealthDataStale = true
	for i := range c.data.Channels {
		channel := &c.data.Channels[i]
		if !channel.Enabled {
			continue
		}
		channel.DispatchHealthGrade = "unknown"
		channel.DispatchHealthText = "健康未知"
		channel.DispatchHealthReasons = []string{"健康数据刷新失败，正在重试"}
		if channel.Schedulable {
			channel.Status = "degraded"
			channel.StatusText = "降级"
		}
	}
}

func (c *dashboardCache) store(data DashboardDataDTO, revision uint64) {
	data.RecentDecisions = nil
	data.HealthDataStale = false
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.revision != revision {
		return
	}
	data.Channels = slices.Clone(data.Channels)
	c.data = data
	c.expiresAt = time.Now().Add(c.ttl)
	c.hasData = true
	c.lastErr = nil
}

func (c *dashboardCache) invalidate() {
	c.mu.Lock()
	c.revision++
	c.hasData = false
	c.expiresAt = time.Time{}
	c.mu.Unlock()
}
