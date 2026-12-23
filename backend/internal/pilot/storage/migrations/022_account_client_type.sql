-- 账号级"客户端类型"标签：让调度器把「仅限 Claude Code 客户端接入」的上游账号
-- 与普通账号分流。
--
-- 背景：部分上游（例如 yswuxian-cc 对应的那个网关）只接受 Claude Code 客户端的请求，
-- 非 CC 请求会被上游直接 403（"当前分组仅限 Claude Code 客户端接入"）。这类账号
-- 如果被普通请求调度到，必然是失败；反过来，普通账号用于 CC 请求则没有问题。
--
-- 取值（空串 = 不限，任何客户端都能用；这是默认值，保证既有账号行为完全不变）：
--   ''             不限：两种请求都可调度
--   'claude_code'  仅 Claude Code 请求可调度
--   'normal'       仅非 Claude Code 请求可调度
--
-- 调度器只在调用方**明确提供了**客户端类型时才按此过滤；调用方未提供
-- （旧网关 / 未接入的调用路径）时不做任何过滤，避免滚动升级期间误伤。
ALTER TABLE subpilot_channel_configs
	ADD COLUMN IF NOT EXISTS client_type TEXT NOT NULL DEFAULT '';
