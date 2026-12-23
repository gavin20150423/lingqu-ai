-- A single private media destination. Environment credentials are never copied
-- into the database. The bucket binding is pinned before the first cloud PUT.
CREATE TABLE IF NOT EXISTS media_storage_settings (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    revision BIGINT NOT NULL DEFAULT 0 CHECK (revision >= 0),
    policy JSONB NOT NULL DEFAULT '{}'::jsonb,
    credentials_ciphertext TEXT NOT NULL DEFAULT '',
    locked BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO media_storage_settings (singleton, locked)
VALUES (TRUE, EXISTS (SELECT 1 FROM media_assets WHERE backend='tos'))
ON CONFLICT (singleton) DO NOTHING;
