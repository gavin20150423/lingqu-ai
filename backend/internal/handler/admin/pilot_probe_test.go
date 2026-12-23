//go:build unit

package admin

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	legacycfg "github.com/Wei-Shaw/sub2api/internal/pilot/config"
	"github.com/Wei-Shaw/sub2api/internal/pilot/probe"
	"github.com/stretchr/testify/require"
)

func TestPilotLocalProbeTransportIsolation(t *testing.T) {
	host := &config.Config{Database: config.DatabaseConfig{Host: "db", Port: 5432, User: "pilot", Password: "example", DBName: "main", SSLMode: "require"}}
	host.Gateway.SubPilot.SharedSecret = "shared"
	host.Gateway.SubPilot.ProbeSecret = "probe-only"
	cfg := pilotSettings{Mode: "policy", Embedded: true, ManualChecks: true}
	legacy := legacycfg.Config{DatabaseURL: host.Database.DSN(), Sub2APIProbeSecret: "probe-only"}
	calls := 0
	router := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		require.Equal(t, "/api/v1/internal/subpilot/probe/42", r.URL.Path)
		require.Equal(t, "probe-only", r.Header.Get("X-SubPilot-Secret"))
		require.Empty(t, r.Header.Get("Authorization"))
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.NotContains(t, string(body), "provider-key")
		_, _ = io.WriteString(w, `{"success":true,"account_id":42}`)
	})
	rt := localProbeTransport(host, cfg, legacy, router)
	require.NotNil(t, rt)
	require.Zero(t, calls, "setup must never start a probe")
	client := probe.NewWorker(probe.Config{LocalProbe: rt, Sub2APIProbeSecret: legacy.Sub2APIProbeSecret})
	result := client.RunAccount(context.Background(), probe.Account{ID: "42", Platform: probe.PlatformOpenAI, RawPlatform: "gemini", APIKey: "provider-key"})
	require.True(t, result.Success, result.ErrorMessage)
	require.Equal(t, 1, calls)

	for _, path := range []string{"/api/v1/internal/subpilot/probe/42", "/api/v1/admin/users", "/api/v1/internal/subpilot/probe/../42"} {
		req, err := http.NewRequest(http.MethodPost, "http://probe.invalid"+path, nil)
		require.NoError(t, err)
		if path != "/api/v1/internal/subpilot/probe/42" {
			req.Header.Set("X-SubPilot-Secret", "probe-only")
		}
		resp, err := rt.RoundTrip(req)
		require.NoError(t, err)
		require.Equal(t, http.StatusNotFound, resp.StatusCode)
		_ = resp.Body.Close()
	}
	require.Equal(t, 1, calls)
	for _, edit := range []func(*pilotSettings, *legacycfg.Config){
		func(p *pilotSettings, _ *legacycfg.Config) { p.Mode = "preview" },
		func(p *pilotSettings, _ *legacycfg.Config) { p.ManualChecks = false },
		func(p *pilotSettings, _ *legacycfg.Config) { p.Embedded = false },
		func(_ *pilotSettings, l *legacycfg.Config) { l.DatabaseURL = "postgres://pilot:example@db:5432/other" },
		func(_ *pilotSettings, l *legacycfg.Config) { l.Sub2APIProbeSecret = "shared" },
		func(_ *pilotSettings, l *legacycfg.Config) { l.Sub2APIBaseURL = "https://explicit.invalid" },
	} {
		p, l := cfg, legacy
		edit(&p, &l)
		require.Nil(t, localProbeTransport(host, p, l, router))
	}
	host.Gateway.SubPilot.ProbeSecret = ""
	legacy.Sub2APIProbeSecret = "shared"
	legacy.DatabaseURL = "postgres://pilot:example@db:5432/main?sslmode=require"
	cfg.ManualChecks, cfg.Background = false, true
	require.NotNil(t, localProbeTransport(host, cfg, legacy, router))
	for _, query := range []string{"&host=other", "&dbname=other", "&search_path=other"} {
		require.False(t, sameProbeDatabase(host.Database, legacy.DatabaseURL+query))
	}
}
