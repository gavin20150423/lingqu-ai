-- 013_futureapi_channel_balance.sql
-- 渠道余额账户支持 FutureAPI 邮箱密码登录。

ALTER TABLE subpilot_channel_balance_accounts
    DROP CONSTRAINT IF EXISTS subpilot_channel_balance_type_check;

ALTER TABLE subpilot_channel_balance_accounts
    ADD CONSTRAINT subpilot_channel_balance_type_check
    CHECK (type IN ('newapi', 'sub2api', 'futureapi'));
