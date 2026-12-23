package main

//go:generate go run github.com/google/wire/cmd/wire

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/livehandoff"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/release"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/setup"
	"github.com/Wei-Shaw/sub2api/internal/web"

	"github.com/gin-gonic/gin"
)

//go:embed VERSION
var embeddedVersion string

// Build-time variables (can be set by ldflags)
var (
	Version   = ""
	Commit    = "unknown"
	Date      = "unknown"
	BuildType = "source" // "source" for manual builds, "release" for CI builds (set by ldflags)
)

func init() {
	// 如果 Version 已通过 ldflags 注入（例如 -X main.Version=...），则不要覆盖。
	if strings.TrimSpace(Version) != "" {
		return
	}

	// 默认从 embedded VERSION 文件读取版本号（编译期打包进二进制）。
	Version = strings.TrimSpace(embeddedVersion)
	if Version == "" {
		Version = "0.0.0-dev"
	}
}

// initLogger configures the default slog handler based on gin.Mode().
// In non-release mode, Debug level logs are enabled.
func main() {
	// Parse command line flags
	setupMode := flag.Bool("setup", false, "Run setup wizard in CLI mode")
	showVersion := flag.Bool("version", false, "Show version information")
	releaseAction := flag.String("release", "", "Local release command: status, quiesce, pause, drain, release-pilot, acquire-pilot, resume, activate or reload")
	manifest := flag.Bool("release-manifest", false, "Print immutable release compatibility metadata")
	flag.Parse()
	if *manifest {
		if err := livehandoff.WriteManifest(os.Stdout, Version, Commit); err != nil {
			log.Fatal(err)
		}
		return
	}

	if *releaseAction != "" {
		if err := release.Command(os.Getenv(release.SocketEnv), *releaseAction, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	logger.InitBootstrap()
	defer logger.Sync()

	if *showVersion {
		log.Printf("Sub2API %s (commit: %s, built: %s)\n", Version, Commit, Date)
		return
	}

	// CLI setup mode
	if *setupMode {
		if err := setup.RunCLI(); err != nil {
			log.Fatalf("Setup failed: %v", err)
		}
		return
	}

	// Check if setup is needed
	if setup.NeedsSetup() {
		if livehandoff.Managed() && os.Getenv("GAVIN_RELEASE_STANDBY") == "1" {
			log.Fatal("A standby cannot initialize a missing installation")
		}
		// Check if auto-setup is enabled (for Docker deployment)
		if setup.AutoSetupEnabled() {
			log.Println("Auto setup mode enabled...")
			if err := setup.AutoSetupFromEnv(); err != nil {
				log.Fatalf("Auto setup failed: %v", err)
			}
			// Continue to main server after auto-setup
		} else {
			log.Println("First run detected, starting setup wizard...")
			runSetupServer()
			return
		}
	}

	// Normal server mode
	runMainServer()
}

func runSetupServer() {
	r := gin.New()
	r.Use(middleware.Recovery())
	r.Use(middleware.CORS(config.CORSConfig{}))
	r.Use(middleware.SecurityHeaders(config.CSPConfig{Enabled: true, Policy: config.DefaultCSPPolicy}, nil))

	// Register setup routes
	setup.RegisterRoutes(r)

	// Serve embedded frontend if available
	if web.HasEmbeddedFrontend() {
		r.Use(web.ServeEmbeddedFrontend())
	}

	// Get server address from config.yaml or environment variables (SERVER_HOST, SERVER_PORT)
	// This allows users to run setup on a different address if needed
	addr := config.GetServerAddress()
	log.Printf("Setup wizard available at http://%s", addr)
	log.Println("Complete the setup wizard to configure Sub2API")

	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)

	server := &http.Server{
		Addr:              addr,
		Handler:           r,
		ReadHeaderTimeout: 30 * time.Second,
		IdleTimeout:       120 * time.Second,
		Protocols:         protocols,
	}

	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("Failed to start setup server: %v", err)
	}
}

func runMainServer() {
	cfg, err := config.LoadForBootstrap()
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}
	if err := logger.Init(logger.OptionsFromConfig(cfg.Log)); err != nil {
		log.Fatalf("Failed to initialize logger: %v", err)
	}
	if cfg.RunMode == config.RunModeSimple {
		log.Println("⚠️  WARNING: Running in SIMPLE mode - billing and quota checks are DISABLED")
	}

	buildInfo := handler.BuildInfo{
		Version:   Version,
		BuildType: BuildType,
	}

	socket := os.Getenv(release.SocketEnv)
	managed := livehandoff.Managed()
	if managed && socket == "" {
		log.Fatal("Managed server requires a local release socket")
	}
	standby := managed && os.Getenv("GAVIN_RELEASE_STANDBY") == "1"
	if standby {
		release.ProcessTasks.Quiesce()
	}
	app, err := initializeApplication(buildInfo)
	if err != nil {
		log.Fatalf("Failed to initialize application: %v", err)
	}
	defer app.Cleanup()
	if app.PluginManager != nil {
		if err := app.PluginManager.Start(context.Background()); err != nil {
			log.Printf("Plugin manager started in degraded state: %v", err)
		}
	}
	if app.PromptAudit != nil {
		if err := app.PromptAudit.Start(context.Background()); err != nil {
			// Startup continues so unrelated APIs stay up. Fail-closed (unavailable)
			// applies only when a persisted blocking policy was observed; without
			// blocking intent, Prompt Audit stays ModeOff so the gateway remains
			// usable and administrators can still disable the feature (#4560).
			log.Printf("Prompt Audit started in degraded state: %v", err)
		}
	}

	if socket != "" {
		app.Server.Handler = app.ChannelService.ProtectPriceSnapshot(app.Server.Handler)
	}
	// Preserve the inner router for authenticated local probes. Track public
	// traffic only, and start a standby without competing for Pilot ownership.
	opts := release.Options{
		Version: Version, Commit: Commit,
		Standby:     standby,
		Background:  &release.ProcessTasks,
		StartPilot:  admin.NewPilotStarter(cfg, app.Server.Handler),
		PilotStatus: admin.PilotOwnershipStatus,
		BillingPending: func() int64 {
			return app.UsageRecords.Pending() + app.BillingCache.PendingWrites() + service.PendingSubPilotReports()
		},
	}
	if managed {
		opts.PilotMode = admin.PilotReleaseMode()
		opts.State, opts.Pause, opts.Activate = livehandoff.State, livehandoff.Pause, livehandoff.Activate
	}
	control := release.New(opts)
	defer control.ClosePilot()
	control.Track(app.Server)
	var commands *http.Server
	if socket != "" {
		commands, err = control.Serve(socket, admin.NewConfigReloader(app.ChannelService).Reload)
		if err != nil {
			log.Fatalf("Cannot start local release control: %v", err)
		}
	}
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(quit)
	go func() {
		var err error
		if managed {
			err = livehandoff.Serve(app.Server, control.Wrap)
		} else {
			var ln net.Listener
			ln, err = net.Listen("tcp", app.Server.Addr)
			if err == nil {
				err = app.Server.Serve(control.Wrap(ln))
			}
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	log.Printf("Server started on %s", app.Server.Addr)

	// 等待中断信号
	<-quit

	log.Println("Draining HTTP streams, WebSockets and accounting work...")
	control.BeginShutdown()
	if commands != nil {
		_ = commands.Shutdown(context.Background())
	}
	if err := app.Server.Shutdown(context.Background()); err != nil {
		log.Printf("HTTP listener shutdown: %v", err)
	}
	control.Wait()
	// Stop the producer before the normal cleanup starts stopping the cache,
	// usage combiner and repositories in parallel. Stop is idempotent.
	app.UsageRecords.Stop()

	log.Println("Server exited")
}
