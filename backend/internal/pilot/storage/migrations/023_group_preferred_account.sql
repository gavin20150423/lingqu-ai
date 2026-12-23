-- 组级"优先账号"（软锁）：让调度器在账号健康时优先直选它，报错/冷却/被本次
-- 请求排除时自动让位给正常调度（区别于 forced_account_id 的强制直选）。
--
-- 与 forced 的语义差异：
--   forced_account_id  无条件直选，只有 forced_fallback 控制不可用时的行为
--   preferred_account_id 通过全部硬性门槛且无未恢复的调度失败时才直选；
--                        否则静默让位，按正常打分调度（天然 failover 到别的号）
--
-- 每组最多一个（单值列）。'' 表示未设置。
ALTER TABLE subpilot_group_configs
	ADD COLUMN IF NOT EXISTS preferred_account_id TEXT NOT NULL DEFAULT '';
