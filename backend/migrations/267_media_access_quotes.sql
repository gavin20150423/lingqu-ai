-- Quotes hold no quota or funds. At most one quote per asset and purpose.
-- Deleting a file revokes its short-lived access but preserves the transfer ledger.
CREATE TABLE IF NOT EXISTS media_access_quotes (
    asset_id TEXT NOT NULL REFERENCES media_assets(id) ON DELETE CASCADE,
    purpose TEXT NOT NULL CHECK (purpose IN ('play','download','reference')),
    access_id TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    confirmed BOOLEAN NOT NULL DEFAULT FALSE,
    period TEXT NOT NULL,
    tier TEXT NOT NULL,
    revision BIGINT NOT NULL,
    free_bytes BIGINT NOT NULL,
    remaining_bytes BIGINT NOT NULL,
    paid_bytes BIGINT NOT NULL,
    cost NUMERIC(20,8) NOT NULL,
    PRIMARY KEY (asset_id, purpose)
);

-- NULL denotes a transfer metered under the old per-byte rules.
ALTER TABLE media_transfers ADD COLUMN IF NOT EXISTS access_id TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS media_transfers_access_id
    ON media_transfers(access_id) WHERE access_id IS NOT NULL;
