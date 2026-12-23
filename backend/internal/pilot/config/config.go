package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	Addr                           string
	AdminToken                     string
	DatabaseURL                    string
	NewAPIDatabaseURL              string
	NewAPIQuotaPerUnit             float64
	DatabaseMaxOpenConns           int64
	DatabaseMaxIdleConns           int64
	DatabaseConnMaxLifetimeSeconds int64
	DatabaseConnMaxIdleTimeSeconds int64
	LeaseTTLMS                     int64
	StickyTTLMS                    int64
	StaticDir                      string

	// SnapshotRefreshSeconds 控制内存调度快照的后台刷新间隔。
	// select 热路径只读内存快照，不查 DB；后台 goroutine 按此间隔重建快照。
	// 默认 8 秒，范围建议 5-30 秒。
	SnapshotRefreshSeconds int64

	ProbeEnabled                bool
	ProbeTickSeconds            int64
	ProbeDefaultIntervalSeconds int64
	ProbeTimeoutSeconds         int64
	ProbeMaxConcurrentGroups    int64
	ProbeMaxConcurrentAccounts  int64

	// Sub2APIBaseURL 是 Sub2API 服务地址，用于 OAuth/ChatGPT 账号探测委托。
	// 为空则不委托（OAuth 账号探测会被跳过）。
	Sub2APIBaseURL string

	// Sub2APIProbeSecret 是 SubPilot 调用 Sub2API 内部 probe endpoint 时携带的共享密钥。
	// 必须与 Sub2API 端 GATEWAY_SUBPILOT_PROBE_SECRET 一致。
	// 为空则 Sub2API 会拒绝探测委托（默认拒绝，问题6 安全要求）。
	Sub2APIProbeSecret string
	// DispatchSharedSecret 可选地保护 /v1/dispatch/* 请求。为空时保持现有内网兼容模式。
	DispatchSharedSecret string

	// SnapshotRefreshTimeoutSeconds 控制单次快照刷新的最大耗时。
	// 超时则放弃本次刷新并保留旧快照，避免慢查询拖垮刷新循环（问题8）。
	// 默认 5 秒，范围建议 3-15 秒。
	SnapshotRefreshTimeoutSeconds int64
}

func LoadFromEnv() (Config, error) {
	cfg := Config{
		Addr:                           envOrDefault("SUBPILOT_ADDR", ":8080"),
		AdminToken:                     os.Getenv("SUBPILOT_ADMIN_TOKEN"),
		DatabaseURL:                    os.Getenv("SUBPILOT_DATABASE_URL"),
		NewAPIDatabaseURL:              os.Getenv("SUBPILOT_NEWAPI_DATABASE_URL"),
		NewAPIQuotaPerUnit:             500000,
		DatabaseMaxOpenConns:           16,
		DatabaseMaxIdleConns:           8,
		DatabaseConnMaxLifetimeSeconds: 1800,
		DatabaseConnMaxIdleTimeSeconds: 300,
		LeaseTTLMS:                     60_000,
		StickyTTLMS:                    86_400_000,
		StaticDir:                      os.Getenv("SUBPILOT_STATIC_DIR"),

		SnapshotRefreshSeconds:        8,
		ProbeEnabled:                  false,
		ProbeTickSeconds:              60,
		ProbeDefaultIntervalSeconds:   900,
		ProbeTimeoutSeconds:           30,
		ProbeMaxConcurrentGroups:      8,
		ProbeMaxConcurrentAccounts:    8,
		Sub2APIBaseURL:                os.Getenv("SUB2API_BASE_URL"),
		Sub2APIProbeSecret:            os.Getenv("SUB2API_PROBE_SECRET"),
		DispatchSharedSecret:          os.Getenv("SUBPILOT_DISPATCH_SHARED_SECRET"),
		SnapshotRefreshTimeoutSeconds: 5,
	}
	var err error
	cfg.LeaseTTLMS, err = int64Env("SUBPILOT_LEASE_TTL_MS", cfg.LeaseTTLMS)
	if err != nil {
		return Config{}, err
	}
	cfg.StickyTTLMS, err = int64Env("SUBPILOT_STICKY_TTL_MS", cfg.StickyTTLMS)
	if err != nil {
		return Config{}, err
	}
	cfg.NewAPIQuotaPerUnit, err = float64Env("SUBPILOT_NEWAPI_QUOTA_PER_UNIT", cfg.NewAPIQuotaPerUnit)
	if err != nil {
		return Config{}, err
	}
	cfg.DatabaseMaxOpenConns, err = int64Env("SUBPILOT_DATABASE_MAX_OPEN_CONNS", cfg.DatabaseMaxOpenConns)
	if err != nil {
		return Config{}, err
	}
	cfg.DatabaseMaxIdleConns, err = int64Env("SUBPILOT_DATABASE_MAX_IDLE_CONNS", cfg.DatabaseMaxIdleConns)
	if err != nil {
		return Config{}, err
	}
	cfg.DatabaseConnMaxLifetimeSeconds, err = int64Env("SUBPILOT_DATABASE_CONN_MAX_LIFETIME_SECONDS", cfg.DatabaseConnMaxLifetimeSeconds)
	if err != nil {
		return Config{}, err
	}
	cfg.DatabaseConnMaxIdleTimeSeconds, err = int64Env("SUBPILOT_DATABASE_CONN_MAX_IDLE_TIME_SECONDS", cfg.DatabaseConnMaxIdleTimeSeconds)
	if err != nil {
		return Config{}, err
	}
	if cfg.DatabaseMaxOpenConns <= 0 {
		return Config{}, fmt.Errorf("SUBPILOT_DATABASE_MAX_OPEN_CONNS must be positive")
	}
	if cfg.DatabaseMaxIdleConns < 0 || cfg.DatabaseMaxIdleConns > cfg.DatabaseMaxOpenConns {
		return Config{}, fmt.Errorf("SUBPILOT_DATABASE_MAX_IDLE_CONNS must be between 0 and max open connections")
	}
	if cfg.DatabaseConnMaxLifetimeSeconds <= 0 || cfg.DatabaseConnMaxIdleTimeSeconds <= 0 {
		return Config{}, fmt.Errorf("database connection lifetime settings must be positive")
	}
	cfg.SnapshotRefreshSeconds, err = int64Env("SUBPILOT_SNAPSHOT_REFRESH_SECONDS", cfg.SnapshotRefreshSeconds)
	if err != nil {
		return Config{}, err
	}
	cfg.ProbeEnabled, err = boolEnv("SUBPILOT_PROBE_ENABLED", cfg.ProbeEnabled)
	if err != nil {
		return Config{}, err
	}
	cfg.ProbeTickSeconds, err = int64Env("SUBPILOT_PROBE_TICK_SECONDS", cfg.ProbeTickSeconds)
	if err != nil {
		return Config{}, err
	}
	cfg.ProbeDefaultIntervalSeconds, err = int64Env("SUBPILOT_PROBE_DEFAULT_INTERVAL_SECONDS", cfg.ProbeDefaultIntervalSeconds)
	if err != nil {
		return Config{}, err
	}
	cfg.ProbeTimeoutSeconds, err = int64Env("SUBPILOT_PROBE_TIMEOUT_SECONDS", cfg.ProbeTimeoutSeconds)
	if err != nil {
		return Config{}, err
	}
	cfg.ProbeMaxConcurrentGroups, err = int64Env("SUBPILOT_PROBE_MAX_CONCURRENT_GROUPS", cfg.ProbeMaxConcurrentGroups)
	if err != nil {
		return Config{}, err
	}
	cfg.ProbeMaxConcurrentAccounts, err = int64Env("SUBPILOT_PROBE_MAX_CONCURRENT_ACCOUNTS", cfg.ProbeMaxConcurrentAccounts)
	if err != nil {
		return Config{}, err
	}
	cfg.SnapshotRefreshTimeoutSeconds, err = int64Env("SUBPILOT_SNAPSHOT_REFRESH_TIMEOUT_SECONDS", cfg.SnapshotRefreshTimeoutSeconds)
	if err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func envOrDefault(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func int64Env(key string, fallback int64) (int64, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, err
	}
	return parsed, nil
}

func boolEnv(key string, fallback bool) (bool, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	return strconv.ParseBool(value)
}

func float64Env(key string, fallback float64) (float64, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, err
	}
	return parsed, nil
}
