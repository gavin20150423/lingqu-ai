package config

import "testing"

func TestLoadFromEnvUsesDefaultsAndOverrides(t *testing.T) {
	t.Setenv("SUBPILOT_ADDR", ":9090")
	t.Setenv("SUBPILOT_ADMIN_TOKEN", "admin-secret")
	t.Setenv("SUBPILOT_DATABASE_URL", "postgres://subpilot@example/subpilot")
	t.Setenv("SUBPILOT_DATABASE_MAX_OPEN_CONNS", "24")
	t.Setenv("SUBPILOT_DATABASE_MAX_IDLE_CONNS", "12")
	t.Setenv("SUBPILOT_DATABASE_CONN_MAX_LIFETIME_SECONDS", "1200")
	t.Setenv("SUBPILOT_DATABASE_CONN_MAX_IDLE_TIME_SECONDS", "240")
	t.Setenv("SUBPILOT_LEASE_TTL_MS", "1234")
	t.Setenv("SUBPILOT_STICKY_TTL_MS", "5678")
	t.Setenv("SUBPILOT_STATIC_DIR", "/srv/subpilot/web")
	t.Setenv("SUBPILOT_PROBE_ENABLED", "true")
	t.Setenv("SUBPILOT_PROBE_TICK_SECONDS", "30")
	t.Setenv("SUBPILOT_PROBE_DEFAULT_INTERVAL_SECONDS", "1200")
	t.Setenv("SUBPILOT_PROBE_TIMEOUT_SECONDS", "45")
	t.Setenv("SUBPILOT_PROBE_MAX_CONCURRENT_GROUPS", "4")
	t.Setenv("SUBPILOT_PROBE_MAX_CONCURRENT_ACCOUNTS", "6")

	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv: %v", err)
	}
	if cfg.Addr != ":9090" || cfg.AdminToken != "admin-secret" {
		t.Fatalf("config = %+v", cfg)
	}
	if cfg.DatabaseURL != "postgres://subpilot@example/subpilot" {
		t.Fatalf("database url = %q", cfg.DatabaseURL)
	}
	if cfg.DatabaseMaxOpenConns != 24 || cfg.DatabaseMaxIdleConns != 12 || cfg.DatabaseConnMaxLifetimeSeconds != 1200 || cfg.DatabaseConnMaxIdleTimeSeconds != 240 {
		t.Fatalf("database pool config = %+v", cfg)
	}
	if cfg.LeaseTTLMS != 1234 || cfg.StickyTTLMS != 5678 {
		t.Fatalf("ttl config = %+v", cfg)
	}
	if cfg.StaticDir != "/srv/subpilot/web" {
		t.Fatalf("static dir = %q", cfg.StaticDir)
	}
	if !cfg.ProbeEnabled || cfg.ProbeTickSeconds != 30 || cfg.ProbeDefaultIntervalSeconds != 1200 || cfg.ProbeTimeoutSeconds != 45 || cfg.ProbeMaxConcurrentGroups != 4 || cfg.ProbeMaxConcurrentAccounts != 6 {
		t.Fatalf("probe config = %+v", cfg)
	}
}

func TestLoadFromEnvDefaultsProbeDisabledAndConservativeIntervals(t *testing.T) {
	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv: %v", err)
	}
	if cfg.ProbeEnabled {
		t.Fatal("probe should default disabled")
	}
	if cfg.DatabaseMaxOpenConns != 16 || cfg.DatabaseMaxIdleConns != 8 || cfg.DatabaseConnMaxLifetimeSeconds != 1800 || cfg.DatabaseConnMaxIdleTimeSeconds != 300 {
		t.Fatalf("database pool defaults = %+v", cfg)
	}
	if cfg.ProbeTickSeconds != 60 || cfg.ProbeDefaultIntervalSeconds != 900 || cfg.ProbeTimeoutSeconds != 30 || cfg.ProbeMaxConcurrentGroups != 8 || cfg.ProbeMaxConcurrentAccounts != 8 {
		t.Fatalf("probe defaults = tick %d default interval %d timeout %d group concurrency %d account concurrency %d, want 60, 900, 30, 8, 8", cfg.ProbeTickSeconds, cfg.ProbeDefaultIntervalSeconds, cfg.ProbeTimeoutSeconds, cfg.ProbeMaxConcurrentGroups, cfg.ProbeMaxConcurrentAccounts)
	}
}

func TestLoadFromEnvRejectsInvalidDatabasePool(t *testing.T) {
	t.Setenv("SUBPILOT_DATABASE_MAX_OPEN_CONNS", "4")
	t.Setenv("SUBPILOT_DATABASE_MAX_IDLE_CONNS", "5")
	if _, err := LoadFromEnv(); err == nil {
		t.Fatal("LoadFromEnv should reject idle connections above max open connections")
	}
}
