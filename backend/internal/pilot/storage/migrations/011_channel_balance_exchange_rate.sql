-- 011_channel_balance_exchange_rate.sql
-- 上游余额账户增加余额换算汇率。折算余额 = 上游余额 / balance_exchange_rate。

ALTER TABLE subpilot_channel_balance_accounts
    ADD COLUMN IF NOT EXISTS balance_exchange_rate NUMERIC(18, 8) NOT NULL DEFAULT 1;
