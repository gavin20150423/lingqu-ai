-- 009_channel_balance_billing_identity.sql
-- 上游余额账户增加手动计费身份，用于每日收益统计去重。

ALTER TABLE subpilot_channel_balance_accounts
    ADD COLUMN IF NOT EXISTS billing_identity TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS subpilot_channel_balance_billing_identity_idx
    ON subpilot_channel_balance_accounts (type, billing_identity)
    WHERE billing_identity <> '';
