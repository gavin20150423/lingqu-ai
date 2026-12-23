-- Persist dispatch decisions so retry outcomes remain visible across restarts
-- and can be correlated with the account that finally served the request.
CREATE TABLE IF NOT EXISTS subpilot_dispatch_decisions (
    id BIGSERIAL PRIMARY KEY,
    request_id TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    group_id TEXT,
    account_id TEXT,
    decision TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    outcome TEXT,
    outcome_latency_ms INTEGER,
    outcome_reported_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS subpilot_dispatch_decisions_created_idx
    ON subpilot_dispatch_decisions (created_at DESC);

CREATE INDEX IF NOT EXISTS subpilot_dispatch_decisions_request_account_idx
    ON subpilot_dispatch_decisions (request_id, account_id, created_at DESC);
