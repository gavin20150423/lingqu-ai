-- 002_cost_price_history.sql
-- 成本价格历史表：记录每个账号（渠道）的 cost_cny_per_official_usd 随时间变化，
-- 使 24h 成本统计能按事件发生时间匹配当时生效的价格，而非用当前价格覆盖。
--
-- 设计说明：
--   cost_cny_per_official_usd 是 account（渠道）级属性（见 subpilot_channel_configs，
--   唯一键是 account_id，无 group_id 列）。一个账号可归属多个 group（account_groups），
--   但价格只挂在账号上。因此历史表也以 account_id 为核心，group_id 仅作可选冗余列保留，
--   不参与价格匹配键（匹配按 account_id + 时间区间）。
--   这与任务的字段建议一致，仅在匹配语义上以 account_id 为主。

CREATE TABLE IF NOT EXISTS subpilot_channel_cost_history (
    id BIGSERIAL PRIMARY KEY,
    group_id TEXT,
    account_id TEXT NOT NULL,
    cost_cny_per_official_usd NUMERIC(18, 8) NOT NULL,
    effective_from TIMESTAMPTZ NOT NULL,
    effective_to TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 按 (account_id, effective_from DESC) 查询某账号在指定时间生效的价格（主查询路径）。
CREATE INDEX IF NOT EXISTS subpilot_cost_history_account_from_idx
    ON subpilot_channel_cost_history (account_id, effective_from DESC);

-- 按 (account_id, effective_to) 关闭 open-ended 历史记录时辅助定位。
CREATE INDEX IF NOT EXISTS subpilot_cost_history_account_to_idx
    ON subpilot_channel_cost_history (account_id, effective_to);

-- 同一账号同一时间只允许一条 open-ended 价格历史。并发改价时可避免重叠生效区间。
CREATE UNIQUE INDEX IF NOT EXISTS subpilot_cost_history_one_open_idx
    ON subpilot_channel_cost_history (account_id)
    WHERE effective_to IS NULL;

-- Dashboard 24h 成本查询只扫描最近 success 且有正向官方美元用量的事件。
CREATE INDEX IF NOT EXISTS subpilot_events_success_cost_created_idx
    ON subpilot_events (created_at DESC, group_id, account_id)
    WHERE event_type = 'success'
      AND official_usd_used > 0
      AND account_id IS NOT NULL;

-- 回填：为已有成本价的渠道配置补一条 open-ended 历史记录。
-- 历史价格无法还原，这里用一个足够早的时间（effective_from = '1970-01-01'）作为起点，
-- 使所有存量历史事件都能匹配到该价格。对于价格确实变更过但未被本系统记录的历史数据，
-- 这条记录按"最早已知价格"近似——属兼容旧数据的兜底，已在 dev-log 说明。
-- 只为当前没有历史记录的账号插入（NOT EXISTS 子查询避免重复）。
INSERT INTO subpilot_channel_cost_history (account_id, cost_cny_per_official_usd, effective_from, effective_to)
SELECT cfg.account_id, cfg.cost_cny_per_official_usd, '1970-01-01'::timestamptz, NULL
FROM subpilot_channel_configs cfg
WHERE cfg.cost_cny_per_official_usd > 0
  AND NOT EXISTS (
      SELECT 1 FROM subpilot_channel_cost_history h WHERE h.account_id = cfg.account_id
  );
