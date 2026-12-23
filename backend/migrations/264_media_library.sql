-- Private media. Billing and quotas are separate from model usage and API key limits.
CREATE TABLE IF NOT EXISTS media_plans (
    tier TEXT PRIMARY KEY CHECK (tier IN ('normal','vip','svip')),
    storage_limit_bytes BIGINT NOT NULL CHECK (storage_limit_bytes >= 0),
    traffic_limit_bytes BIGINT NOT NULL CHECK (traffic_limit_bytes >= 0),
    price_per_gb NUMERIC(10,4) NOT NULL DEFAULT 0 CHECK (price_per_gb >= 0),
    allow_overage BOOLEAN NOT NULL DEFAULT FALSE,
    revision BIGINT NOT NULL DEFAULT 1,
    CHECK (NOT allow_overage OR price_per_gb > 0)
);
INSERT INTO media_plans(tier,storage_limit_bytes,traffic_limit_bytes) VALUES
('normal',2000000000,5000000000),('vip',20000000000,50000000000),('svip',100000000000,200000000000)
ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS media_members (
    user_id BIGINT PRIMARY KEY REFERENCES users(id),
    tier TEXT NOT NULL DEFAULT 'normal' REFERENCES media_plans(tier),
    consent_revision BIGINT,
    monthly_cap NUMERIC(10,2) NOT NULL DEFAULT 0 CHECK (monthly_cap >= 0),
    changed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS media_assets (
    id TEXT PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES media_members(user_id),
    backend TEXT NOT NULL CHECK (backend IN ('local','tos')),
    name TEXT NOT NULL,
    folder TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL CHECK (kind IN ('image','video','audio')),
    mime TEXT NOT NULL,
    size_bytes BIGINT NOT NULL CHECK (size_bytes > 0),
    thumbnail BYTEA CHECK (octet_length(thumbnail) <= 131072),
    favorite BOOLEAN NOT NULL DEFAULT FALSE,
    prompt TEXT NOT NULL DEFAULT '',
    job_id TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id,job_id)
);
CREATE INDEX IF NOT EXISTS media_assets_user_time ON media_assets(user_id,created_at DESC);

-- Reservations hold quota during I/O. Completed rows record only bytes written.
-- Keep job identities across asset deletion and month boundaries for free grants.
CREATE TABLE IF NOT EXISTS media_transfers (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES media_members(user_id),
    period TEXT NOT NULL,
    identity_key TEXT NOT NULL,
    purpose TEXT NOT NULL CHECK (purpose IN ('play','download','reference')),
    free_bytes BIGINT NOT NULL CHECK (free_bytes >= 0),
    traffic_bytes BIGINT NOT NULL CHECK (traffic_bytes >= 0),
    paid_bytes BIGINT NOT NULL CHECK (paid_bytes >= 0),
    rate NUMERIC(10,4) NOT NULL,
    cost NUMERIC(20,8) NOT NULL CHECK (cost >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    finalized_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS media_transfers_user_period ON media_transfers(user_id,period);
CREATE INDEX IF NOT EXISTS media_transfers_grant ON media_transfers(user_id,identity_key,purpose) WHERE free_bytes > 0;
