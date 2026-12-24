package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	legacycfg "github.com/Wei-Shaw/sub2api/internal/pilot/config"
	"github.com/Wei-Shaw/sub2api/internal/pilot/engine"
	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/Wei-Shaw/sub2api/internal/pilot/storage"
	"github.com/Wei-Shaw/sub2api/internal/pilot/transport"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

var activePilot atomic.Pointer[PilotAdmin]

type pilotLocal struct {
	db, other            *sql.DB
	owner                *sql.Conn
	instance             *engine.Engine
	dispatch, background bool
	detach               context.CancelFunc
	cancel               context.CancelFunc
	closed               sync.Once
}

func (l *pilotLocal) refresh(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if l.instance.Refresh(ctx) != nil {
		log.Print("pilot snapshot refresh deferred to next cycle")
	}
}

func (l *pilotLocal) close() {
	l.closed.Do(func() {
		if l.detach != nil {
			l.detach()
		}
		l.cancel()
		if l.instance != nil {
			l.instance.Close()
		}
		if l.owner != nil {
			_ = l.owner.Close()
		}
		if l.other != nil {
			_ = l.other.Close()
		}
		if l.db != nil {
			_ = l.db.Close()
		}
	})
}

// No migration at gateway startup. Existing installations use their current
// subpilot_* tables in place. A local copy must be explicitly marked offline.
func (l *pilotLocal) checkDatabase(ctx context.Context, isolated, exclusive bool) error {
	var preview bool
	if err := l.db.QueryRowContext(ctx, "SELECT to_regclass('subpilot_local_preview') IS NOT NULL").Scan(&preview); err != nil || preview != isolated {
		return errors.New("unexpected database mode")
	}
	if isolated {
		var valid bool
		if err := l.db.QueryRowContext(ctx, "SELECT current_database()='pilot_integrated' AND EXISTS(SELECT FROM subpilot_local_preview WHERE id=1)").Scan(&valid); err != nil || !valid {
			return errors.New("preview database not marked")
		}
	}
	if _, err := l.db.ExecContext(ctx, "SELECT suspended_until_ms,client_type,dynamic_group_enabled FROM subpilot_channel_configs LIMIT 0"); err != nil {
		return errors.New("incompatible database schema")
	}
	if !exclusive {
		return nil
	}
	var err error
	l.owner, err = l.db.Conn(ctx)
	if err != nil {
		return err
	}
	var acquired bool
	if err := l.owner.QueryRowContext(ctx, "SELECT pg_try_advisory_lock(hashtext(current_database()),hashtext('gavin-pilot-owner-v1'))").Scan(&acquired); err != nil || !acquired {
		return errors.New("engine owner unavailable")
	}
	return nil
}

// Check the exact session holding the advisory lock. The connection is
// reserved for the lifetime of this engine and is never returned for reuse.
func (l *pilotLocal) watchOwner(ctx context.Context) {
	if l.owner == nil {
		<-ctx.Done()
		return
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ping, cancel := context.WithTimeout(ctx, 3*time.Second)
			err := l.owner.PingContext(ping)
			cancel()
			if err != nil {
				log.Print("pilot owner disconnected, restoring previous gateway client")
				return
			}
		}
	}
}

func pilotFile(path, fallback string) (string, error) {
	if path == "" {
		return fallback, nil
	}
	b, err := os.ReadFile(path)
	return strings.TrimSpace(string(b)), err
}

// The router is ready but the listener is not yet serving requests. Bootstrap
// failures leave the existing HTTP client and its native fallback rules intact.
func StartLocalPilot(host *config.Config, router http.Handler) func() {
	return NewPilotStarter(host, router)()
}

func startLocalPilot(host *config.Config, router http.Handler, cfg pilotSettings, token string, ok bool) func() {
	if !cfg.Embedded {
		return func() {}
	}
	if !ok || token == "" || host == nil {
		log.Print("pilot embedded configuration unavailable")
		return func() {}
	}
	return supervisePilot(&activePilot, 5*time.Second, func(ctx context.Context) (*PilotAdmin, error) {
		return openEmbeddedPilot(ctx, host, cfg, token, router)
	}, (*pilotLocal).watchOwner)
}

// A blue/green candidate can start before the other process drains. Retry
// ownership without starting duplicate workers or pinning a stale admin client.
func supervisePilot(slot *atomic.Pointer[PilotAdmin], interval time.Duration, open func(context.Context) (*PilotAdmin, error), watch func(*pilotLocal, context.Context)) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	ready := make(chan struct{})
	var initial sync.Once
	firstAttempt := func() { initial.Do(func() { close(ready) }) }
	go func() {
		defer close(done)
		var previousError string
		for {
			p, err := open(ctx)
			if err == nil {
				if ctx.Err() != nil || !slot.CompareAndSwap(nil, p) {
					p.local.close()
					firstAttempt()
					return
				}
				previousError = ""
				log.Printf("pilot embedded engine ready (isolated=%t gateway=%t background=%t)", p.isolated, p.local.dispatch, p.local.background)
			} else if ctx.Err() == nil && previousError != err.Error() {
				previousError = err.Error()
				log.Print("pilot embedded engine unavailable, preserving gateway settings and retrying: ", err)
			}
			firstAttempt()
			if err == nil {
				watch(p.local, ctx)
				slot.CompareAndSwap(p, nil)
				p.local.close()
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
				if ctx.Err() != nil {
					return
				}
			}
		}
	}()
	<-ready
	return func() { cancel(); <-done }
}

// Keep optional operator grants separate from the engine's required settings.
// An unreadable or invalid migration file cannot alter gateway ownership.
func readManualBalancePins() map[string]string {
	b, err := os.ReadFile(pilotConfigPath() + ".balance-pins")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var pins map[string]string
	if err != nil || json.Unmarshal(b, &pins) != nil {
		log.Print("pilot: manual balance pins unavailable")
		return nil
	}
	return pins
}

func openEmbeddedPilot(parent context.Context, host *config.Config, cfg pilotSettings, token string, router http.Handler) (p *PilotAdmin, err error) {
	preview := cfg.Mode == "preview"
	policy := cfg.Mode == "policy"
	if preview && (cfg.GatewayDispatch || cfg.ManualChecks || cfg.UpstreamReports || cfg.Background || cfg.Retention) {
		return nil, errors.New("invalid preview privileges")
	}
	if !preview && !policy && (cfg.GatewayDispatch || cfg.Background || cfg.Management || cfg.ManualChecks || cfg.AllowMembership || cfg.Retention) {
		return nil, errors.New("read only configuration")
	}
	legacy, err := legacycfg.LoadFromEnv()
	if err != nil {
		return nil, errors.New("legacy settings invalid")
	}
	legacy.AdminToken = token
	if strings.ContainsAny(token, "\r\n") {
		return nil, errors.New("invalid admin credential")
	}
	legacy.DatabaseURL, err = pilotFile(cfg.DatabaseFile, legacy.DatabaseURL)
	if err != nil {
		return nil, errors.New("missing database file")
	}
	if preview {
		u, err := url.Parse(legacy.DatabaseURL)
		if err != nil || cfg.DatabaseFile == "" || u.Host != "lingqu-pilot-db:5432" || u.Path != "/pilot_integrated" || u.RawQuery != "sslmode=disable" || u.Scheme != "postgres" {
			return nil, errors.New("wrong preview database")
		}
		legacy.NewAPIDatabaseURL = ""
		legacy.Sub2APIBaseURL = ""
		legacy.DispatchSharedSecret = ""
	} else {
		if legacy.DatabaseURL == "" {
			legacy.DatabaseURL = host.Database.DSN()
		}
		legacy.NewAPIDatabaseURL, err = pilotFile(cfg.NewAPIDatabaseFile, legacy.NewAPIDatabaseURL)
		if err != nil {
			return nil, errors.New("missing optional reporting database file")
		}
	}
	if legacy.Sub2APIProbeSecret == "" {
		legacy.Sub2APIProbeSecret = host.Gateway.SubPilot.ProbeSecret
	}
	if legacy.Sub2APIProbeSecret == "" {
		legacy.Sub2APIProbeSecret = host.Gateway.SubPilot.SharedSecret
	}
	if cfg.GatewayDispatch && (!host.Gateway.SubPilot.Enabled || legacy.Sub2APIProbeSecret == "") {
		return nil, errors.New("gateway dispatch not configured")
	}
	ctx, cancel := context.WithCancel(parent)
	l := &pilotLocal{cancel: cancel, dispatch: cfg.GatewayDispatch, background: cfg.Background}
	defer func() {
		if err != nil {
			l.close()
		}
	}()
	pool := storage.PostgresPoolConfig{MaxOpenConns: int(legacy.DatabaseMaxOpenConns), MaxIdleConns: int(legacy.DatabaseMaxIdleConns), ConnMaxLifetime: time.Duration(legacy.DatabaseConnMaxLifetimeSeconds) * time.Second, ConnMaxIdleTime: time.Duration(legacy.DatabaseConnMaxIdleTimeSeconds) * time.Second}
	if preview {
		pool.MaxOpenConns = 6
		pool.MaxIdleConns = 2
	}
	exclusive := cfg.GatewayDispatch || cfg.Background
	if exclusive && pool.MaxOpenConns < 2 {
		return nil, errors.New("pool too small for database ownership")
	}
	l.db, err = storage.OpenPostgres(ctx, legacy.DatabaseURL, pool)
	if err != nil {
		return nil, errors.New("cannot open pilot database")
	}
	check, stopCheck := context.WithTimeout(ctx, 6*time.Second)
	defer stopCheck()
	if err = l.checkDatabase(check, preview, exclusive); err != nil {
		return nil, errors.New("pilot database isolation, schema or ownership check failed")
	}
	if cfg.UpstreamReports && legacy.NewAPIDatabaseURL != "" {
		l.other, err = storage.OpenPostgres(ctx, legacy.NewAPIDatabaseURL, pool)
		if err != nil {
			return nil, errors.New("cannot open optional reporting database")
		}
	}
	p = pilotClient(pilotSettings{URL: "http://pilot.internal", Mode: cfg.Mode}, token)
	if p.client == nil {
		return nil, errors.New("local transport not configured")
	}
	p.local = l
	p.isolated = preview
	p.manage = preview || (policy && cfg.Management)
	p.writable = preview || policy
	p.membership = preview || (p.manage && cfg.AllowMembership)
	p.checks = policy && cfg.ManualChecks
	p.reports = cfg.UpstreamReports
	var manual *httpapi.ManualBalancePolicy
	if p.checks {
		p.balancePins = readManualBalancePins()
		// A direct IP account needs the same pre-dial checks even without pins.
		manual = p.manualBalancePolicy()
	}
	l.instance, err = engine.Start(ctx, engine.Config{DB: l.db, NewAPIDB: l.other, Legacy: legacy, Isolated: preview,
		ManualBalance: manual,
		LocalProbe:    localProbeTransport(host, cfg, legacy, router),
		Dispatch:      preview || cfg.GatewayDispatch, Background: cfg.Background, ManualChecks: p.checks, UpstreamReports: p.reports, AllowMembership: p.membership, Retention: cfg.Retention})
	if err != nil {
		return nil, errors.New("initial snapshot or engine unavailable")
	}
	local := transport.Local{Handler: l.instance.Handler(), DispatchSecret: legacy.DispatchSharedSecret}
	p.client.Transport = local
	if l.dispatch {
		l.detach, err = service.InstallPilotDispatch(ctx, host.Gateway.SubPilot, local, legacy.Sub2APIProbeSecret, l.instance.SnapshotClientAccess)
		if err != nil {
			return nil, errors.New("dispatch verification failed")
		}
	}
	return p, nil
}

var _ http.RoundTripper = transport.Local{}
