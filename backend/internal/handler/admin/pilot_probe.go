package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	legacycfg "github.com/Wei-Shaw/sub2api/internal/pilot/config"
	"github.com/Wei-Shaw/sub2api/internal/pilot/transport"
)

// Account IDs are scoped to a database. Only route through the host when its
// credentials and database match, never for a separate preview or report DB.
func localProbeTransport(host *config.Config, cfg pilotSettings, legacy legacycfg.Config, router http.Handler) http.RoundTripper {
	if router == nil || host == nil || !cfg.Embedded || cfg.Mode != "policy" || (!cfg.ManualChecks && !cfg.Background) ||
		strings.TrimSpace(legacy.Sub2APIBaseURL) != "" || !sameProbeDatabase(host.Database, legacy.DatabaseURL) {
		return nil
	}
	secret := strings.TrimSpace(host.Gateway.SubPilot.ProbeSecret)
	if secret == "" {
		secret = strings.TrimSpace(host.Gateway.SubPilot.SharedSecret)
	}
	if secret == "" || secret != legacy.Sub2APIProbeSecret || strings.ContainsAny(secret, "\r\n") {
		return nil
	}
	// The regular internal route still authenticates X-SubPilot-Secret. Never
	// expose any other host handler to this in-process transport.
	return transport.Local{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/v1/internal/subpilot/probe/")
		n, err := strconv.ParseInt(id, 10, 64)
		if r.Method != http.MethodPost || r.URL.Path == id || r.URL.RawQuery != "" || r.URL.RawPath != "" ||
			err != nil || n <= 0 || strconv.FormatInt(n, 10) != id || r.Header.Get("X-SubPilot-Secret") != secret {
			http.NotFound(w, r)
			return
		}
		router.ServeHTTP(w, r)
	})}
}

func sameProbeDatabase(host config.DatabaseConfig, dsn string) bool {
	if dsn == host.DSN() {
		return true
	}
	// Older installations use postgres:// DSNs. Do not accept query parameters
	// that can override host, user, database or search_path.
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.User == nil || u.Fragment != "" ||
		u.Hostname() != host.Host || u.Port() != strconv.Itoa(host.Port) || u.Path != "/"+host.DBName || u.User.Username() != host.User {
		return false
	}
	password, _ := u.User.Password()
	return password == host.Password && (u.RawQuery == "" || u.RawQuery == "sslmode="+url.QueryEscape(host.SSLMode))
}
