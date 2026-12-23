ALTER TABLE subpilot_events
    ADD COLUMN IF NOT EXISTS request_type TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS stream BOOLEAN;

CREATE INDEX IF NOT EXISTS subpilot_events_request_type_idx
    ON subpilot_events (group_id, account_id, request_type, created_at DESC)
    WHERE request_type <> '';
