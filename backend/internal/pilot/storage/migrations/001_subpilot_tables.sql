CREATE TABLE IF NOT EXISTS subpilot_channel_configs (
	id BIGSERIAL PRIMARY KEY,
	account_id TEXT NOT NULL UNIQUE,
	cost_cny_per_official_usd NUMERIC(18, 8) NOT NULL DEFAULT 0,
	enabled BOOLEAN NOT NULL DEFAULT TRUE,
	manual_priority INTEGER NOT NULL DEFAULT 0,
	max_concurrency INTEGER NOT NULL DEFAULT 0,
	probe_interval_seconds INTEGER NOT NULL DEFAULT 0,
	probe_model TEXT,
	metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS subpilot_group_configs (
	id BIGSERIAL PRIMARY KEY,
	group_id TEXT NOT NULL UNIQUE,
	enabled BOOLEAN NOT NULL DEFAULT TRUE,
	sticky_ttl_ms BIGINT NOT NULL DEFAULT 0,
	max_acceptable_ttft_ms INTEGER NOT NULL DEFAULT 0,
	forced_account_id TEXT,
	forced_fallback TEXT NOT NULL DEFAULT 'smart',
	probe_interval_seconds INTEGER NOT NULL DEFAULT 0,
	policy JSONB NOT NULL DEFAULT '{}'::jsonb,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS subpilot_events (
	id BIGSERIAL PRIMARY KEY,
	request_id TEXT NOT NULL,
	group_id TEXT NOT NULL,
	api_key_id TEXT,
	account_id TEXT,
	event_type TEXT NOT NULL,
	status_code INTEGER,
	error_type TEXT,
	official_usd_used NUMERIC(18, 8),
	duration_ms INTEGER,
	first_token_ms INTEGER,
	payload JSONB NOT NULL DEFAULT '{}'::jsonb,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS subpilot_probe_runs (
	id BIGSERIAL PRIMARY KEY,
	account_id TEXT NOT NULL,
	group_id TEXT,
	probe_type TEXT NOT NULL,
	status TEXT NOT NULL,
	status_code INTEGER,
	error_type TEXT,
	latency_ms INTEGER,
	first_token_ms INTEGER,
	payload JSONB NOT NULL DEFAULT '{}'::jsonb,
	started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	finished_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS subpilot_runtime_snapshots (
	id BIGSERIAL PRIMARY KEY,
	group_id TEXT NOT NULL,
	payload JSONB NOT NULL,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS subpilot_events_group_created_idx
	ON subpilot_events (group_id, created_at DESC);

CREATE INDEX IF NOT EXISTS subpilot_events_account_created_idx
	ON subpilot_events (account_id, created_at DESC);

CREATE INDEX IF NOT EXISTS subpilot_probe_runs_account_started_idx
	ON subpilot_probe_runs (account_id, started_at DESC);

CREATE INDEX IF NOT EXISTS subpilot_runtime_snapshots_group_created_idx
	ON subpilot_runtime_snapshots (group_id, created_at DESC);
