// Package engine embeds the existing SubPilot server in the host process.
// The host owns its DB pools, database migrations and dispatch-mode choice.
package engine

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/config"
	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/Wei-Shaw/sub2api/internal/pilot/runtime"
	pilotsync "github.com/Wei-Shaw/sub2api/internal/pilot/sync"
)

type Config struct {
	DB              *sql.DB
	NewAPIDB        *sql.DB
	Legacy          config.Config
	LocalProbe      http.RoundTripper
	Isolated        bool
	Dispatch        bool
	Background      bool
	ManualChecks    bool
	ManualBalance   *httpapi.ManualBalancePolicy
	UpstreamReports bool
	AllowMembership bool
	Retention       bool
}

type Engine struct {
	ctx           context.Context
	cancel        context.CancelFunc
	snapshot      *pilotsync.SnapshotCache
	server        *httpapi.Server
	handler       http.Handler
	workers       sync.WaitGroup
	active        sync.RWMutex
	once          sync.Once
	sink          *pilotsync.BatchedEventSink
	cancelSink    context.CancelFunc
	tasks         *taskCenter
	manualBalance *httpapi.ManualBalancePolicy
}

// Start requires an initialized database and an explicit admin credential.
// No environment discovery, listeners, schema changes or gateway registration.
func Start(ctx context.Context, cfg Config) (*Engine, error) {
	if cfg.DB == nil || strings.TrimSpace(cfg.Legacy.AdminToken) == "" {
		return nil, errors.New("embedded pilot requires a database and admin credential")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	legacy := cfg.Legacy
	cache := pilotsync.NewSnapshotCache(pilotsync.CacheConfig{
		DataLoader:     pilotsync.NewDBLoader(cfg.DB, nil),
		RefreshTimeout: seconds(legacy.SnapshotRefreshTimeoutSeconds, 5*time.Second),
	})
	if err := cache.Refresh(ctx); err != nil {
		return nil, errors.New("embedded pilot initial snapshot unavailable")
	}
	store := pilotsync.NewAdminStoreWithNewAPIDB(cfg.DB, cfg.NewAPIDB, legacy.NewAPIQuotaPerUnit)
	if cfg.AllowMembership {
		store.AllowMembershipChanges()
	}
	mirrorAccounts := cfg.Dispatch || cfg.AllowMembership
	if !mirrorAccounts {
		store.ObservationsOnly()
	}
	ctx, cancel := context.WithCancel(ctx)
	e := &Engine{ctx: ctx, cancel: cancel, snapshot: cache, manualBalance: cfg.ManualBalance}
	serverConfig := httpapi.ServerConfig{
		Runtime:              runtime.NewMemoryStore(runtime.WithEmbeddedLeases()),
		AdminToken:           legacy.AdminToken,
		AdminStore:           store,
		DecisionStore:        store,
		SnapshotProvider:     cache,
		LeaseTTLMS:           legacy.LeaseTTLMS,
		StickyTTLMS:          legacy.StickyTTLMS,
		DispatchSharedSecret: legacy.DispatchSharedSecret,
		Sub2APIProbeSecret:   legacy.Sub2APIProbeSecret,
	}
	if cfg.Isolated {
		serverConfig.SnapshotProvider = trialSnapshot{cache}
		serverConfig.Notifier = offlineNotifier{}
	}
	if cfg.Dispatch {
		// Flush only after all calls have returned, even when the parent is cancelled.
		var sinkCtx context.Context
		sinkCtx, e.cancelSink = context.WithCancel(context.WithoutCancel(ctx))
		e.sink = pilotsync.NewBatchedEventSink(sinkCtx, cfg.DB)
		serverConfig.EventSink = e.sink
	}
	var checks *probeTasks
	if !cfg.Isolated && (cfg.ManualChecks || cfg.Background) {
		checks = newProbeTasks(cfg.DB, legacy, store)
		checks.base.LocalProbe = cfg.LocalProbe
		if !mirrorAccounts {
			checks.accounts.ObservationsOnly()
		}
		if cfg.ManualChecks {
			serverConfig.ManualProbe = checks.manual
			serverConfig.ManualCheck = e.manualCheck
		}
	}
	e.server = httpapi.NewServer(serverConfig)
	e.handler = guard(handlerAccess(cfg), e.server)
	if err := ctx.Err(); err != nil {
		e.Close()
		return nil, err
	}
	if checks != nil {
		checks.server = e.server
	}
	e.startTasks(cfg, store, checks)
	context.AfterFunc(ctx, e.Close)
	return e, nil
}

func seconds(v int64, fallback time.Duration) time.Duration {
	if v <= 0 || v > int64((1<<63-1)/time.Second) {
		return fallback
	}
	return time.Duration(v) * time.Second
}

// Handler is a private in-process transport target, never a public router.
func (e *Engine) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !e.enter() {
			http.Error(w, "pilot stopped", http.StatusServiceUnavailable)
			return
		}
		defer e.active.RUnlock()
		ctx, cancel := context.WithCancel(r.Context())
		stop := context.AfterFunc(e.ctx, cancel)
		defer func() { stop(); cancel() }()
		e.handler.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (e *Engine) enter() bool {
	e.active.RLock()
	if e.ctx.Err() != nil {
		e.active.RUnlock()
		return false
	}
	return true
}

// SnapshotClientAccess reads the immutable snapshot without acquiring a lease.
func (e *Engine) SnapshotClientAccess(groupID, accountID, clientType string) bool {
	return e == nil || e.snapshot == nil || e.snapshot.AllowsClient(groupID, accountID, clientType)
}

func (e *Engine) Refresh(ctx context.Context) error {
	if !e.enter() {
		return context.Canceled
	}
	defer e.active.RUnlock()
	e.server.InvalidateDashboard()
	return e.snapshot.Refresh(ctx)
}

func (e *Engine) Close() {
	if e == nil {
		return
	}
	e.once.Do(func() {
		e.cancel()
		// Cancellation rejects new calls. Wait for active readers to drain
		// before releasing the handler and joining the background workers.
		e.active.Lock()
		e.handler = nil
		e.active.Unlock()
		e.workers.Wait()
		if e.cancelSink != nil {
			e.cancelSink()
			e.sink.Wait()
		}
		e.server.Wait()
	})
}

func (e *Engine) spawn(fn func(context.Context) error) {
	e.workers.Go(func() {
		if e.ctx.Err() == nil {
			if err := fn(e.ctx); err != nil && e.ctx.Err() == nil {
				log.Print("embedded pilot worker stopped unexpectedly")
			}
		}
	})
}
