-- 智商巡检（IQ Patrol）：每 2 小时对 GPT 系账号用 gpt-5.6-sol 高推理跑糖果题，
-- 记录判定结果（正常 21 / 降智 29 / 非 GPT 其他 / 失败），看板卡片角标展示最新一条。
--
-- verdict 取值：
--   ok       答 21（抽屉原理正解，聪明）
--   dumb     答 29（按完全盲摸计算的降智答案）
--   non_gpt  其他答案（疑似非 GPT 系）
--   failed   请求失败/打不通（含模型不可用等）
CREATE TABLE IF NOT EXISTS subpilot_iq_checks (
	id               BIGSERIAL PRIMARY KEY,
	account_id       TEXT NOT NULL,
	group_id         TEXT NOT NULL DEFAULT '',
	model            TEXT NOT NULL DEFAULT '',
	verdict          TEXT NOT NULL DEFAULT '',
	answer           TEXT NOT NULL DEFAULT '',
	response_excerpt TEXT NOT NULL DEFAULT '',
	error_message    TEXT NOT NULL DEFAULT '',
	latency_ms       BIGINT NOT NULL DEFAULT 0,
	checked_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_subpilot_iq_checks_account_time
	ON subpilot_iq_checks (account_id, checked_at DESC);
