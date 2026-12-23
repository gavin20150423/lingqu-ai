package httpapi

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

const maxJSONBodyBytes = 1 << 20

const gzipCompressionLevel = gzip.BestSpeed

type Server struct {
	stopRefresh      context.CancelFunc
	mux              *http.ServeMux
	adminToken       string
	runtime          RuntimeStore
	snapshotProvider SnapshotProvider
	eventSink        EventSink
	adminStore       AdminStore
	notifier         Notifier
	sub2APISecret    string
	dispatchSecret   string
	leaseTTLMS       int64
	stickyTTLMS      int64
	staticDir        string
	decisions        *decisionLog
	dashboardCache   *dashboardCache
	healthOverlay    *dispatchHealthOverlay
	dispatchAttempts *dispatchAttemptGuard
	selectionLedger  *dispatchSelectionLedger
	manualProbe      ManualProbeFunc
	manualCheck      ManualCheckFunc
	dailyProfitCache *dailyProfitCache
}

func NewServer(config ServerConfig) *Server {
	server := &Server{
		adminToken:       config.AdminToken,
		runtime:          config.Runtime,
		snapshotProvider: config.SnapshotProvider,
		eventSink:        config.EventSink,
		adminStore:       config.AdminStore,
		notifier:         config.Notifier,
		sub2APISecret:    config.Sub2APIProbeSecret,
		dispatchSecret:   config.DispatchSharedSecret,
		leaseTTLMS:       config.LeaseTTLMS,
		stickyTTLMS:      config.StickyTTLMS,
		staticDir:        config.StaticDir,
		decisions:        newDecisionLog(defaultDecisionLogLimit, config.DecisionStore),
		dashboardCache:   newDashboardCache(dashboardCacheTTL),
		healthOverlay:    newDispatchHealthOverlay(),
		dispatchAttempts: newDispatchAttemptGuard(),
		selectionLedger:  newDispatchSelectionLedger(),
		manualProbe:      config.ManualProbe,
		manualCheck:      config.ManualCheck,
		dailyProfitCache: newDailyProfitCache(),
	}
	refreshCtx, stopRefresh := context.WithCancel(context.Background())
	server.stopRefresh = stopRefresh
	server.dashboardCache.ctx = refreshCtx
	server.dailyProfitCache.ctx = refreshCtx
	if server.eventSink == nil {
		server.eventSink = noopEventSink{}
	}
	// 配额耗尽挂起要落库：进程内状态只负责即时生效，DB 负责跨重启与面板可见。
	// AdminStore 是可选依赖（测试可能不注入），nil 时只保留进程内行为。
	if server.adminStore != nil {
		server.healthOverlay.SetQuotaSuspensionHook(func(accountID string, untilMS int64) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if err := server.adminStore.SetChannelQuotaSuspension(ctx, accountID, untilMS); err != nil {
				slog.Warn("persist quota suspension failed", "account_id", accountID, "until_ms", untilMS, "error", err)
			}
		})
	}
	// 选择账本是进程内状态，重启后会整体丢失，所有账号都会退化成"从未被选中"。
	// 决策日志刚刚已经从数据库恢复了最近 24 小时的真实选中记录，用它把账本预热
	// 回重启前的状态，探索与金丝雀的等待轮转才能跨重启保持连续。
	server.selectionLedger.seed(server.decisions.recentSelections())
	if server.notifier == nil {
		server.notifier = NewHTTPNotifier(nil)
	}
	if server.leaseTTLMS <= 0 {
		server.leaseTTLMS = defaultLeaseTTLMS
	}
	if server.stickyTTLMS <= 0 {
		server.stickyTTLMS = defaultStickyTTLMS
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", server.handleHealthz)
	mux.HandleFunc("GET /readyz", server.handleReadyz)
	mux.HandleFunc("GET /build-info", server.handleBuildInfo)
	mux.HandleFunc("POST /v1/dispatch/select", server.handleSelect)
	mux.HandleFunc("POST /v1/dispatch/release-lease", server.handleReleaseLease)
	mux.HandleFunc("POST /v1/dispatch/report-success", server.handleReportSuccess)
	mux.HandleFunc("POST /v1/dispatch/report-failure", server.handleReportFailure)
	mux.HandleFunc("GET /v1/dispatch/runtime-config", server.handleDispatchRuntimeConfig)
	mux.Handle("GET /api/admin/dashboard", server.adminOnly(http.HandlerFunc(server.handleDashboardData)))
	mux.Handle("GET /v1/admin/dashboard", server.adminOnly(http.HandlerFunc(server.handleDashboardData)))
	mux.Handle("GET /v1/admin/dashboard/groups/{group_id}/timelines", server.adminOnly(http.HandlerFunc(server.handleDashboardGroupTimelines)))
	mux.Handle("GET /v1/admin/dashboard/channels/{account_id}/cache-metrics", server.adminOnly(http.HandlerFunc(server.handleDashboardCacheMetrics)))
	mux.Handle("GET /v1/admin/dashboard/summary", server.adminOnly(http.HandlerFunc(server.handleDashboardSummary)))
	mux.Handle("GET /v1/admin/dispatch-records", server.adminOnly(http.HandlerFunc(server.handleDispatchRecords)))
	mux.Handle("GET /v1/admin/runtime/config", server.adminOnly(http.HandlerFunc(server.handleGetRuntimeConfig)))
	mux.Handle("PUT /v1/admin/runtime/config", server.adminOnly(http.HandlerFunc(server.handlePutRuntimeConfig)))
	mux.Handle("GET /v1/admin/system/diagnostics", server.adminOnly(http.HandlerFunc(server.handleSystemDiagnostics)))
	mux.Handle("GET /v1/admin/snapshot/status", server.adminOnly(http.HandlerFunc(server.handleSnapshotStatus)))
	mux.Handle("GET /v1/admin/groups/{group_id}/config", server.adminOnly(http.HandlerFunc(server.handleGetGroupConfig)))
	mux.Handle("GET /v1/admin/groups/{group_id}/candidates", server.adminOnly(http.HandlerFunc(server.handleCandidatePreview)))
	mux.Handle("PUT /v1/admin/groups/{group_id}/config", server.adminOnly(http.HandlerFunc(server.handlePutGroupConfig)))
	mux.Handle("POST /v1/admin/groups", server.adminOnly(http.HandlerFunc(server.handleCreateDynamicGroup)))
	mux.Handle("PUT /v1/admin/groups/{group_id}/dynamic", server.adminOnly(http.HandlerFunc(server.handleUpdateDynamicGroup)))
	mux.Handle("GET /v1/admin/channels/{account_id}/config", server.adminOnly(http.HandlerFunc(server.handleGetChannelConfig)))
	mux.Handle("PUT /v1/admin/channels/{account_id}/config", server.adminOnly(http.HandlerFunc(server.handlePutChannelConfig)))
	mux.Handle("PUT /v1/admin/channels/{account_id}/scheduling", server.adminOnly(http.HandlerFunc(server.handlePutChannelScheduling)))
	mux.Handle("PUT /v1/admin/channels/{account_id}/dynamic-group", server.adminOnly(http.HandlerFunc(server.handlePutChannelDynamicGroup)))
	mux.Handle("POST /v1/admin/channels/{account_id}/probe", server.adminOnly(http.HandlerFunc(server.handleManualChannelProbe)))
	mux.Handle("GET /v1/admin/channel-balances/overview", server.adminOnly(http.HandlerFunc(server.handleChannelBalanceOverview)))
	mux.Handle("PUT /v1/admin/channel-balances/settings", server.adminOnly(http.HandlerFunc(server.handlePutChannelBalanceSettings)))
	mux.Handle("POST /v1/admin/channel-balances/accounts", server.adminOnly(http.HandlerFunc(server.handleCreateChannelBalanceAccount)))
	mux.Handle("PUT /v1/admin/channel-balances/accounts/{id}", server.adminOnly(http.HandlerFunc(server.handleUpdateChannelBalanceAccount)))
	mux.Handle("DELETE /v1/admin/channel-balances/accounts/{id}", server.adminOnly(http.HandlerFunc(server.handleDeleteChannelBalanceAccount)))
	mux.Handle("POST /v1/admin/channel-balances/accounts/{id}/refresh", server.adminOnly(http.HandlerFunc(server.handleRefreshChannelBalanceAccount)))
	mux.Handle("POST /v1/admin/channel-balances/accounts/refresh", server.adminOnly(http.HandlerFunc(server.handleRefreshAllChannelBalanceAccounts)))
	mux.Handle("PUT /v1/admin/upstream-cost-sync/settings", server.adminOnly(http.HandlerFunc(server.handlePutUpstreamCostSyncSettings)))
	mux.Handle("GET /v1/admin/cost-management/overview", server.adminOnly(http.HandlerFunc(server.handleCostManagementOverview)))
	mux.Handle("PUT /v1/admin/cost-management/settings", server.adminOnly(http.HandlerFunc(server.handlePutCostManagementSettings)))
	mux.Handle("GET /v1/admin/cost-management/history", server.adminOnly(http.HandlerFunc(server.handleCostManagementHistory)))
	mux.Handle("GET /v1/admin/video-price-monitor/overview", server.adminOnly(http.HandlerFunc(server.handleVideoPriceMonitorOverview)))
	mux.Handle("PUT /v1/admin/video-price-monitor/settings", server.adminOnly(http.HandlerFunc(server.handlePutVideoPriceMonitorSettings)))
	mux.Handle("GET /v1/admin/daily-profit/overview", server.adminOnly(http.HandlerFunc(server.handleDailyProfitOverview)))
	mux.Handle("GET /v1/admin/daily-profit/trend", server.adminOnly(http.HandlerFunc(server.handleDailyProfitTrend)))
	mux.Handle("GET /v1/admin/notification/config", server.adminOnly(http.HandlerFunc(server.handleGetNotificationConfig)))
	mux.Handle("PUT /v1/admin/notification/config", server.adminOnly(http.HandlerFunc(server.handlePutNotificationConfig)))
	mux.Handle("POST /v1/admin/notification/test", server.adminOnly(http.HandlerFunc(server.handleTestNotification)))
	mux.Handle("GET /v1/admin/price-review", server.adminOnly(http.HandlerFunc(server.handlePriceReview)))
	mux.Handle("POST /v1/admin/price-review", server.adminOnly(http.HandlerFunc(server.handlePriceReview)))
	if server.staticDir != "" {
		mux.Handle("GET /", staticHandler(server.staticDir))
	}
	server.mux = mux
	return server
}

// ObserveProbeResult applies background probe evidence to the in-memory
// dispatch overlay immediately. ProbeStore persists the same result, but the
// snapshot refresh is asynchronous; without this bridge a recently recovered
// account can remain hidden behind an older dispatch-failure overlay until the
// next refresh (and a failed probe can likewise remain temporarily eligible).
// The method intentionally accepts primitive fields so the HTTP package does
// not depend on the probe worker package.
func (s *Server) ObserveProbeResult(accountID string, success bool, statusCode int, errorType, errorMessage string) {
	if s == nil || s.healthOverlay == nil {
		return
	}
	if success {
		s.healthOverlay.markProbeSuccess(accountID)
		return
	}
	s.healthOverlay.markProbeFailure(accountID, statusCode, core.ErrorType(errorType), "", errorMessage)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// InvalidateDashboard is used after an administration transaction performed
// directly by the host, outside the private HTTP handlers.
func (s *Server) InvalidateDashboard() { s.dashboardCache.invalidate() }

// Wait is called after request admission stops and all probe workers exit.
// The embedded host may then safely close its DB pool or release ownership.
func (s *Server) Wait() {
	s.stopRefresh()
	s.decisions.writes.Wait()
	s.healthOverlay.writes.Wait()
	s.dashboardCache.workers.Wait()
	s.dailyProfitCache.workers.Wait()
}

func (s *Server) authorizeDispatchRequest(w http.ResponseWriter, r *http.Request) bool {
	if strings.TrimSpace(s.dispatchSecret) == "" {
		return true
	}
	timestamp := strings.TrimSpace(r.Header.Get("X-SubPilot-Timestamp"))
	unixSeconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || absInt64(time.Now().Unix()-unixSeconds) > 300 {
		writeError(w, http.StatusUnauthorized, "invalid dispatch signature timestamp")
		return false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBodyBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "request body too large")
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	mac := hmac.New(sha256.New, []byte(s.dispatchSecret))
	_, _ = mac.Write([]byte(timestamp))
	_, _ = mac.Write([]byte("\n"))
	_, _ = mac.Write(body)
	want := mac.Sum(nil)
	got, err := hex.DecodeString(strings.TrimSpace(r.Header.Get("X-SubPilot-Signature")))
	if err != nil || !hmac.Equal(got, want) {
		writeError(w, http.StatusUnauthorized, "invalid dispatch signature")
		return false
	}
	return true
}

func absInt64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

func (s *Server) WarmDashboardCache(ctx context.Context) error {
	if s.adminStore == nil {
		return nil
	}
	_, err := s.dashboardCache.get(ctx, s.adminStore)
	return err
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReadyz(w http.ResponseWriter, _ *http.Request) {
	if provider, ok := s.snapshotProvider.(SnapshotStatusProvider); ok {
		status := provider.SnapshotStatus()
		if !status.Ready {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "not_ready", "snapshot": status})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// handleBuildInfo is intentionally public so a deploy can be checked without
// an admin token. It makes an old image or stale static bundle immediately
// identifiable instead of relying on browser screenshots or cache guesses.
func (s *Server) handleBuildInfo(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store, max-age=0, must-revalidate")
	writeJSON(w, http.StatusOK, map[string]string{
		"service":   "subpilot",
		"build_id":  envOrDefault("SUBPILOT_BUILD_ID", "dev"),
		"source_id": envOrDefault("SUBPILOT_SOURCE_ID", "unknown"),
	})
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func staticHandler(staticDir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setStaticCacheHeaders(w, r.URL.Path)
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		if strings.Contains(name, `\`) || (strings.Contains(name, "/") && !strings.HasPrefix(name, "assets/")) {
			http.NotFound(w, r)
			return
		}
		local, err := filepath.Localize(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		// Constrain symlinks too. Serve the checked file descriptor without
		// opening the request path a second time.
		file, err := os.OpenInRoot(staticDir, local)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer func() { _ = file.Close() }()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, name, info.ModTime(), file)
	})
}

func setStaticCacheHeaders(w http.ResponseWriter, path string) {
	if buildID := envOrDefault("SUBPILOT_BUILD_ID", ""); buildID != "" {
		w.Header().Set("X-SubPilot-Build", buildID)
	}
	if strings.HasPrefix(path, "/assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		return
	}
	// The entry document contains the current Vite asset manifest. It must be
	// revalidated after a deploy, otherwise a browser can keep pointing at an
	// older UI bundle even though the container has the new files.
	w.Header().Set("Cache-Control", "no-store, max-age=0, must-revalidate")
}

func (s *Server) adminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.adminToken == "" || !constantTimeTokenEqual(bearerToken(r.Header.Get("Authorization")), s.adminToken) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		serveCompressedGET(next, w, r)
	})
}

func (s *Server) publishEvent(ctx context.Context, event DispatchEvent) error {
	return s.eventSink.Publish(ctx, event)
}

type gzipResponseWriter struct {
	http.ResponseWriter
	writer      *gzip.Writer
	wroteHeader bool
}

func (w *gzipResponseWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	w.Header().Del("Content-Length")
	w.Header().Set("Content-Encoding", "gzip")
	w.ResponseWriter.WriteHeader(status)
}

func (w *gzipResponseWriter) Write(payload []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.writer.Write(payload)
}

func serveCompressedGET(next http.Handler, w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Vary", "Accept-Encoding")
	if r.Method != http.MethodGet || !acceptsGzip(r.Header.Get("Accept-Encoding")) {
		next.ServeHTTP(w, r)
		return
	}
	writer, err := gzip.NewWriterLevel(w, gzipCompressionLevel)
	if err != nil {
		next.ServeHTTP(w, r)
		return
	}
	compressed := &gzipResponseWriter{ResponseWriter: w, writer: writer}
	next.ServeHTTP(compressed, r)
	_ = writer.Close()
}

func acceptsGzip(value string) bool {
	for _, item := range strings.Split(value, ",") {
		parts := strings.Split(item, ";")
		if !strings.EqualFold(strings.TrimSpace(parts[0]), "gzip") {
			continue
		}
		disabled := false
		for _, parameter := range parts[1:] {
			parameter = strings.ReplaceAll(strings.TrimSpace(parameter), " ", "")
			if strings.EqualFold(parameter, "q=0") || strings.EqualFold(parameter, "q=0.0") || strings.EqualFold(parameter, "q=0.00") || strings.EqualFold(parameter, "q=0.000") {
				disabled = true
			}
		}
		return !disabled
	}
	return false
}

func bearerToken(header string) string {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, prefix))
}

func constantTimeTokenEqual(got, want string) bool {
	gotHash := sha256.Sum256([]byte(got))
	wantHash := sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(gotHash[:], wantHash[:]) == 1
}

func decodeJSON(r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, maxJSONBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return errors.New("request body must contain one JSON object")
		}
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func required(value, name string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New(name + " is required")
	}
	return nil
}
