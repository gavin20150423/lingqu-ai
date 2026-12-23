-- 账号级"配额耗尽挂起"：把「上游企业池配额耗尽 → 该账号停用到次日零点」这条策略
-- 持久化，让它既跨进程重启、又在面板上可见。
--
-- 背景（2026-10-08，账号 ccmax-tg/921）：
-- 上游返回 402 billing_error（pool_quota_exhausted / "Enterprise pool quota is exhausted"），
-- 调度器此前会持续派发并反复重试。v4.41 已在**进程内**实现挂起（HealthDisabled），
-- 但进程内状态有两个短板：不跨重启、面板看不到（面板字段来自 DB 快照）。
--
-- 语义：
--   NULL / NULL            未挂起
--   > now()（毫秒时间戳）  挂起中，调度器硬禁用该账号
--   <= now()               到期，等价于未挂起（惰性恢复，不需要定时任务）
--
-- 写入方：调度失败上报里识别为配额耗尽（core.ErrQuotaExhausted 或 402/429 + 配额特征）。
-- 读出方：loadChannelConfigs → channelCandidateAt（硬禁用）+ 面板 DashboardChannelDTO。
ALTER TABLE subpilot_channel_configs
	ADD COLUMN IF NOT EXISTS suspended_until_ms BIGINT;

COMMENT ON COLUMN subpilot_channel_configs.suspended_until_ms IS
	'配额耗尽挂起截止时间（Unix 毫秒）。非空且大于当前时间时该账号不参与调度；到期自动恢复。';
