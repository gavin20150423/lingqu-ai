-- Private media delivery protection. Keep attempts independent of chargeable
-- transfers: a retried or free signature still enables a complete download.
CREATE TABLE IF NOT EXISTS media_direct_windows (
    bucket TEXT PRIMARY KEY,
    attempts TIMESTAMPTZ[] NOT NULL CHECK (cardinality(attempts) BETWEEN 1 AND 1000),
    touched_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS media_direct_windows_age ON media_direct_windows(touched_at);

-- Each member has at most one row. Reset it on the first event of a new
-- Beijing day. No URLs, object identifiers, IP addresses or secrets are stored.
CREATE TABLE IF NOT EXISTS media_direct_daily (
    user_id BIGINT PRIMARY KEY REFERENCES media_members(user_id) ON DELETE CASCADE,
    day DATE NOT NULL,
    issued BIGINT NOT NULL DEFAULT 0 CHECK (issued >= 0),
    issued_bytes BIGINT NOT NULL DEFAULT 0 CHECK (issued_bytes >= 0),
    blocked BIGINT NOT NULL DEFAULT 0 CHECK (blocked >= 0)
);
CREATE INDEX IF NOT EXISTS media_direct_daily_day ON media_direct_daily(day);
