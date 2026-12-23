-- Persistent login restrictions are separate from expiring evidence.
CREATE TABLE IF NOT EXISTS login_ip_rules (
    ip inet PRIMARY KEY,
    status text NOT NULL CHECK (status IN ('blocked', 'allowed', 'released')),
    source text NOT NULL CHECK (source IN ('manual', 'automatic')),
    reason text NOT NULL DEFAULT '',
    failures integer NOT NULL DEFAULT 0,
    blocked_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now(),
    operator_id bigint,
    note text NOT NULL DEFAULT '',
    CHECK (masklen(ip) = CASE family(ip) WHEN 4 THEN 32 ELSE 128 END)
);
CREATE INDEX IF NOT EXISTS login_ip_rules_by_status ON login_ip_rules(status, updated_at DESC, ip);

CREATE TABLE IF NOT EXISTS login_ip_failures (
    id bigserial PRIMARY KEY,
    ip inet NOT NULL,
    failed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS login_ip_failure_time ON login_ip_failures(failed_at);
CREATE INDEX IF NOT EXISTS login_ip_failure_lookup ON login_ip_failures(ip, failed_at);
