# Gavin2API 发布日志

每次正式发布都必须新增版本条目，并分别写清楚“修复了什么”、“增加了什么”和“当前已有功能”。没有新增功能时也必须明确记录。

## v0.2.29-lingqu.1 - 2026-12-15

合并上游 Sub2API v0.2.24 至 v0.2.29（b0d971761），包含本地尚未发布的首页与认证改动。
新增迁移 `243_ollama_cloud_channel_monitor_provider.sql`，扩展两个渠道监控表的提供商约束。
按完整文件名跟踪迁移，保留本地已有迁移及校验和。

### 修复了什么

- 模型切换时，左右图标从各自的环绕轨道飞出，地球保持平稳旋转。
- 登录与注册统一按当前协议版本校验同意状态。协议配置加载失败时暂停提交并支持重试。
- 首页弹窗内认证失败时保留当前操作界面，避免跳出首页。
- 合入上游请求重试、网关错误处理与内容审核队列修复，保留本地错误脱敏和账号共享审核范围。

### 增加了什么

- 首页支持在地球、作品展映、创作对比和模型接入四屏之间切换，提供触控、滚轮及键盘交互。
- 登录、注册和邮箱验证可在首页弹窗完成，保留原有链接和中英文入口。
- 新增 Ollama Cloud、GPT-6.3 Astra 和复合分组账号池支持，保留本地 XiaoAPI 视频平台。

### 当前已有功能

- 保留协议阅读与确认、验证码、两步验证、第三方登录及登录后的跳转流程。
- 保留工作台、API 密钥、模型调用、SubPilot 账号池、动态分组、共享账号与本地计费扩展。

## v0.2.23-lingqu.4 - 2026-12-01

本地定制版本，无上游合并。**含数据库迁移 255**（`255_unify_dynamic_rate_group_cost_basis.sql`）。

### 修复了什么

- **动态分组账号反复进出组（"一会有一会没有"）**。生产库并存两套动态分组成员同步逻辑，
  用两个不同量纲的价格字段判断同一账号：
  - A 链（迁移 213/251/252）：用 `accounts.rate_multiplier`（计费倍率，正常 1.0）
  - B 链（生产手工加入、未入库）：用 `subpilot_channel_configs.cost_cny_per_official_usd`（成本价）
  两者都与 `auto_assign_max_rate`（成本价门槛 0.06/0.09）比较。1.0 恒大于门槛，
  于是 A 触发即删、B 触发即插，绑定反复删插。实测 19 条 `auto_managed` 绑定两套判定
  100% 相反，6 个「成本低但 rate=1.0」好号（833/865/1034/1035/1036/1062）反复进出组。
  - 迁移 255 以**成本价**为唯一口径：新增 `dynamic_rate_group_effective_rate` /
    `dynamic_rate_group_account_allowed`，把 A 链两个函数的价格比较改为经它们，
    保留 251 的 active+schedulable 过滤与 image 组排除。A ≡ B，任一侧触发都收敛到同一结果。
  - 带存量重算，上线即收敛。生产 PG 事务内干跑已验证：1036 稳定在 3/7/10/13/17/22/140，
    自动绑定总数 16 → 36（含按成本口径本该加入的号，及清掉 8 条禁用账号的残留绑定）。

### 增加了什么

- 无新用户功能。仅修动态分组成员同步的一致性问题。

### 当前已有功能

- OAuth 与 API Key 多账号管理、账号级并发与健康状态；SubPilot 智能调度（成本优先/稳定优先/综合）。
- API Key 分发、精确计费、速率限制、用户与账号并发控制。
- OpenAI、Anthropic、Gemini、Grok、Kimi、智谱、DeepSeek、Antigravity 等平台接入与 Composite 多供应商分组。
- 订阅套餐（日/周/月独立额度）+ 订阅重置卡、充值支付、兑换、返利。
- 管理后台、渠道监控、用量统计、异步图片任务与视频工作台。
- 动态速率分组：按成本价门槛自动增删成员（本次修复口径一致性）。

### 验证重点

- 账号 1036 在 3/7/10/13/17/22/140 各分组稳定可见，不再忽隐忽现。
- 各动态分组 auto_managed 成员数经重算后稳定，不随任意账号更新抖动。
- 手动绑定（auto_managed=false）不受影响。

## v0.2.23-lingqu.3 - 2026-11-23

本地定制版本，无上游合并。**不含数据库迁移**（254 已在 lingqu.2 执行）。

### 增加了什么

- **上游错误文本不再透传给客户**（安全项）。部分上游会在错误体里写加群/导流文案撬客户，
  现在客户侧错误响应统一重建：
  - 丢弃上游自由文本（message / detail / 任何未知字段）；
  - 仅保留白名单内的 `error.type` / `error.code` / Google `error.status`（上游可往 code 塞广告，故必须白名单）；
  - 文案由网关按状态码生成。
  - 覆盖 `/v1`、`/v1beta`、`/backend-api/codex`；2xx、SSE、WebSocket 完全直通；
    网关自身错误文案（余额不足、模型不在白名单等）原样保留；错误体超 64KB 直接丢弃只发文案。
  - 上游原文**仍完整记录在 ops 日志**，排障不受影响。
- 另外堵住三处硬泄漏：`writeRawUpstreamError`（原样写上游 body）、Gemini 绑定缓存耗尽的原样回写、非 JSON 纯文本错误体。

### 修复了什么

- **池模式 `pool_mode_retry_count` 被静默钳到 1 次**：`minRetryLimit` 用兜底常量当硬上限，
  管理员配 2~10 实际只重试 1 次。现按显式配置执行（上限 10）。**注意：错误路径重试次数会增加。**
- **绑定显式缓存的 429/5xx 同账号重试从未生效**：错误对象同时置 `RetryableOnSameAccount` 与
  `RequestScopedTransient`，后者在 `sameAccountRetryAllowed` 里一票否决（其本意只是「重试用尽不封禁账号」）。
  现补 `PoolModeSameAccountRetry` 标记并让其豁免该否决。
- **ops 归因**：Recovered 凭据类故障漏改 `ErrorSource`（仍记 upstream_http），对齐为 `gateway`；
  图片链路的客户端超时/取消不再被误记成上游 `request_error`。
- **单测可运行**：`internal/service` 与 `internal/handler` 两个包此前**编译不过**，已修复；现两包全绿。

### 当前已有功能

- OAuth 与 API Key 多账号管理、账号级并发与健康状态；SubPilot 智能调度（成本优先/稳定优先/综合）。
- API Key 分发、精确计费、速率限制、用户与账号并发控制。
- OpenAI、Anthropic、Gemini、Grok、Kimi、智谱、DeepSeek、Antigravity 等平台接入与 Composite 多供应商分组。
- 订阅套餐（日/周/月独立额度）+ 订阅重置卡（日+周自助清零，月度不动）、充值支付、兑换、返利。
- 管理后台、渠道监控、用量统计、异步图片任务与视频工作台。

### 验证重点

- 上游返回带导流文案的错误时，客户侧只能看到网关文案；`type`/`code` 等结构化标识保留。
- 余额不足、模型不在白名单等**网关自身**错误文案不受影响。
- 流式（SSE）与 WebSocket 响应不得出现任何变化。
- 池模式账号 429/5xx 的重试次数应等于 `pool_mode_retry_count`（默认 3），不再是 1。

## v0.2.23-lingqu.2 - 2026-11-23

本地定制功能版本，**不含上游合并**。

### 增加了什么

- **订阅重置卡**：用户可自助把订阅的「今日 + 本周」用量清零，**月度额度与月度窗口完全不动**。
  - 默认 1 张**只赠给有订阅的用户**（无订阅用户默认 0 张）；管理员可在后台用户「更多」菜单里按
    「发放（累加）」或「设为（覆盖）」调整任意用户的张数。
  - 1 张卡 = 1 次重置；日窗口锚点回到当天 0 点（保持每天 0 点刷新节奏），周窗口锚点重置为当前时刻；
    与后台「重置额度（日 + 周）」语义一致。
  - 保护逻辑：日、周用量都为 0 时拒绝消耗（防误点白扣）；订阅不属于本人、已过期、非 active 状态均拒绝；
    **扣卡后重置失败会自动退回**，不留半截状态。
  - 新增接口：用户 `GET /api/v1/subscriptions/reset-cards`、`POST /api/v1/subscriptions/:id/reset-card`；
    后台 `GET|POST /api/v1/admin/users/:id/reset-cards`。
  - 新增表：`user_subscription_reset_cards`（余额）、`user_subscription_reset_card_logs`（发放/设置/消耗/退回审计）。
- 订阅用量页卡片新增「重置卡 ×N」按钮（0 张禁用）与二次确认弹窗，明确告知本月额度不受影响。

### 修复了什么

- 修复 `internal/service` 单元测试包编译失败：`anthropic_messages_url_test.go` 调用
  `testClaudeAccountConnection` 少传 `prompt` / `maxTokens`（补空值与 0，保持原默认行为）。
- 修复 `internal/handler` 单元测试包编译失败：12 处 `service.NewGatewayService` 调用少传
  `accountShareModeService`（补齐 nil），恢复 `-tags unit` 门禁可跑。

### 当前已有功能

- OAuth 与 API Key 多账号管理，账号级并发与健康状态管理；SubPilot 智能调度（成本优先 / 稳定优先 / 综合）。
- API Key 分发、精确计费、速率限制、用户与账号并发控制。
- OpenAI、Anthropic、Gemini、Grok、Kimi、智谱、DeepSeek、Antigravity 等平台接入与 Composite 多供应商分组。
- 订阅套餐（日/周/月独立额度）、充值支付、兑换、返利、管理后台、渠道监控、异步图片任务与视频工作台。

### 验证重点

- 有订阅用户的 `/api/v1/subscriptions/reset-cards` 首次读取应返回 1；无订阅用户返回 0。
- 消耗一张卡后：`daily_usage_usd`、`weekly_usage_usd` 归零，`monthly_usage_usd` 不变，剩余张数 -1。
- 卡数不足 / 日周均为 0 / 越权 / 订阅过期时，接口应明确报错且不扣卡。
- 迁移 254 应创建两张新表，并只给「有未删除订阅」的存量用户回填 1 张。

## v0.2.23-lingqu.1 - 2026-11-18

合并上游 `Wei-Shaw/sub2api` v0.2.21 ~ v0.2.23 到本地定制分支，**已发布生产**。
合并提交 `5351413c5`，版本提交 `b3849c438`。

上游跨度：**301 提交 / 524 文件 / +32586 −2574**（189 fix、27 test、18 perf、17 feat）。
tag SHA 已与 GitHub 官方 API 逐位核对（v0.2.23 = `ce19a640eab5c4b5ef1827c7c1fcfce49569411a`），无篡改。

### 增加了什么

- **GPT-6.2 Sol / Astra 支持**（OpenAI 侧）。
- **分组强制 OpenAI Ultra Fast 档位**，且**按模型门控**——可与「强制 Fast」并存而非互斥；
  不可用时若强制 Fast 开启则回落 Fast，否则跟随客户端。
- **Gemini 4 Hydrogen 计费补齐**。
- **Gemini Vertex 多区域端点**：账号支持 us/eu 多区域并按模型降级 global；按实际请求区域**加价 10%**。
- 透传模型过滤器（passthrough model filter）。

### 性能改进（上游）

- 调度快照加载与数据库回源**按 bucket 合并**，减少大分组选号的整组复制。
- 计费仓储改为**按用户合并结算通道**（usage-billing lane zero-copy）：
  底层 `UsageBillingBatchRepository` + `UsageBillingLaneCombiner`，由 `ProvideUsageBillingRepository` 注入。
- Anthropic 请求 JSON 与流式**快速路径**；DeepSeek reasoning 占位与 Ollama Cloud 回填改为**单遍改写**请求体。
- 原生 Chat Completions 流式透传**在等待上游后才 flush**。

### 修复了什么

- **账号策略执行时机**：原先 `shouldDisable` 为真但状态码不在默认 failover 列表时，
  `HandleUpstreamError` 永远不会被调用；上游把账号策略提到 failover 判断之前修掉了这个 bug。
  本地合并时保留 `contentPolicyDenied` 保护，且**内容策略拒绝时连账号策略都不执行**，
  避免审核拒绝被误判成账号故障而禁用账号。
- **ETag / 304 与 CSP nonce 的一致性**：有 per-request nonce 时必须禁用 ETag，
  否则浏览器会复用带旧 nonce 的 HTML、与本次响应的 CSP 不匹配。上游改为按 nonce 精确控制，
  本地原先是「永远禁用 ETag」的保守写法，本次采用上游版本。
- 上游另有 189 个 fix 随版本带入。

### 本地定制在本版的处置

- **图生视频首帧语义修复**（`eabc98f2c`，此前未上线，本次一并发布）：
  只传 `start_frame_url` 时上游要求显式 `workflow_id="fl2v"`，否则会静默降级成「参考图」而非「首帧」；
  同时补齐 `image_url`/`start_frame_url` 互斥、首尾帧与 `guidances.image_reference` 互斥两条校验。
- **gofmt 归一化**（`675dfe1af`）：合并解析冲突后若干结构体字段对齐被破坏，统一按 gofmt 归一。
- **Ultra Fast 提示补 `service_tier=ultrafast`**（`b3849c438`）：上游自带的测试断言该参数必须出现在
  中英文案里，但上游中英文案都漏了（上游 CI 未跑到该用例）。该参数是开关实际下发的请求参数，
  管理员排查时会用到，因此补齐文案而不是放宽上游测试。

### 冲突处置（16 个）

原则是**双方都要**：上游新增的计费通道 provider、Ultra Fast 门控，与本地的 Shop / 内容审核 /
异步生图 / UserWorkspaceLayout 等定制全部保留。生成代码（`wire_gen.go` + ent 4 个文件）由生成器重写，
不手改——过程中踩到 ent 生成器的鸡生蛋问题两次（详见合并提交说明）。

### 静默覆盖审计

- 删除行审计：合并相对 HEAD 的删除中，涉及本地定制符号的仅 1 行（wire 生成器的长参数列表）。
- 函数级审计：本地分支新增的 **2565 个函数，合并后丢失 0 个**。
- 历史 4 处静默覆盖点复核全部健在：SubPilot 租约字段（handler/ 8 个文件）、图片测试成本口径、
  vue-i18n 依赖对齐、`UpstreamModelCatalog` 单一实现。
- 视频链路相关文件（`xiao_video.go` / `video_provider_adapter.go` / `upstream_model_catalog.go` /
  `adapters.go`）上游**零改动**。

### 迁移（新增 5 个，与本地 249-253 同号但不同 filename，按 filename+checksum 去重）

- `249_add_usage_logs_api_key_cost_index_notx.sql` —— `usage_logs` **685 万行 / 14 GB** 上建索引。
  使用 `CREATE INDEX CONCURRENTLY`（不阻塞业务写入），runner 已支持 `_notx.sql` 非事务执行。
- `250_openai_cache_write_ttl.sql`
- `251_group_force_openai_ultrafast.sql`
- `251_group_usage_rollup_nonblocking_build.sql` —— `SET LOCAL lock_timeout='5s'`
- `252_channel_pricing_ultrafast_multiplier.sql`

### 门禁

| 项 | 结果 |
|---|---|
| `go build ./...` | OK（go 1.27.2 → **1.27.4**，与上游及 Dockerfile 的 `golang:1.27.4-alpine` 对齐） |
| `go vet ./...` | OK |
| `go test ./...` | 2 failed / **与合并前基线完全相同**（worktree 实测），零新增回归 |
| `vue-tsc --noEmit` | OK |
| `eslint` | 0 error / 3 warning |
| `vitest` | **55 failed**，与基线一致；合并后唯一新增失败（上游 Ultra Fast 测试）已修复并回到基线 |

## v0.2.20-lingqu.1 - 2026-11-10

合并上游 `Wei-Shaw/sub2api` v0.2.20（`dab829a4e`）到本地定制分支，**已发布生产**。
合并提交 `a3989c69b`，镜像 `local/gavin2api:0.2.20-lingqu.1-a3989c69b`（`46e84d4b14eb`）。

### 合并范围

- 上游 `v0.2.17..v0.2.20`：**227 提交 / 687 文件 / +59390 −2502**（跨 3 个上游版本）。
- 本地自基点 243 个定制提交；**两边都改过 160 个文件**（历史 4 次「静默吃掉本地改动」事故的根因区）。
- 37 处文本冲突全部解决，零残留标记。生成代码（wire_gen + ent 5 个）全部由生成器重写，无手改。

### 修复了什么（本次重点：4 处被静默覆盖的本地能力）

1. **SubPilot 租约回写丢失**（`gateway_handler_chat_completions.go` / `gateway_handler_responses.go`）：
   上游把 `RecordUsage` 抽成 `submitForwardUsage` 闭包，闭包里**丢了 `SubPilotLeaseID` / `SubPilotSessionKey`**。
   不补回则 subpilot 无法感知请求结束、租约不释放。已按本地原样补回。
2. **同一问题在 `handler/grok_media.go`**：同样补回两字段，并把 `RequestPayloadHash` 改用上游已算好的变量
   （本地那行属于重复计算）。
3. **OpenAI 图片测试成本口径**（`account_test_service.go`）：上游改为可配置 size，但本地「低质量 + 1024x1024
   控成本」是既有定制。改为保留本地默认值，账号配了尺寸档位再由 `OpenAIImageTestSize` 覆盖。
4. **前端 i18n 全面失效**：上游升 `vue-i18n` 至 `^11.4.16`，本地 `node_modules` 仍为 9.14.5，而合并后的
   `vite.config.ts` 按「v10 起 JIT 恒开启」删掉了 `__INTLIFY_JIT_COMPILATION__`。表现为 **2457 次**
   message-format 告警、`t()` 全部返回 key。修法不是加回 define，而是按 `pnpm-lock.yaml` 对齐依赖。

另修复合并暴露的 2 个真实测试问题：`testOpenAIAccountConnection` 调用参数不足（本地新增
`maxTokens`/`reasoningEffort`）、流式路径异步 usage task 捕获 `gin.Context`（改用快照变量）。

### 保留了哪些本地语义（未随上游）

- **`account_repo.BindGroups`**：上游改「全删重建」，本地是「增量 diff（只删 `GroupIDNotIn`）」，用于避免
  delete/insert 间隙让别的实例插入冲突。保留本地实现，仅补上游新增的 scoped 事务与 `scopedAdminBindGroups`。
- **`UpstreamModelCatalog`**：本地早已迁至 `upstream_model_catalog.go` 并扩展 xiaoapi 定价字段；上游没迁且
  在老位置加了 grok 字段。合并为一个类型，两方字段并集，删除老文件重复定义。
- **`customGeminiModelsList`**（白名单即发布清单）：加「全为精确条目时按声明顺序输出」快路径，既保本地定制
  又与上游顺序口径一致。

### 增加了什么（来自上游 v0.2.18–v0.2.20）

- 作用域管理密钥（`scoped_admin_api_keys`，仅存摘要 + 撤销审计）
- MCP OAuth（`mcp_oauth_grants` / `mcp_oauth_codes`，PKCE S256，不落明文）
- 分组级按张计费开关（`groups.image_count_billing`）
- Gemini/antigravity 分组生图开关统一开启
- `/v1/responses/input_tokens` 原生端点、请求体读取失败细分、OpenAI 请求级重试退避、
  单账号重试探测缓存、gemini declared model_mapping 列表口径等

### 迁移

新增 246/247/248/249 四个上游迁移，**编号与本地已有 246-249 重复但 filename 不同**，按铁律未改号。
生产执行后：`schema_migrations` 370 → **374**，表 153 → **157**。
**唯一数据变更来自 246**：3 个 gemini 分组（`37 jp-gemini`、`72 Gemini`、`141 Gemini 订阅`）的
`allow_image_generation` 被置 true（生产由 3 开 3 关 → 6 全开）。需回退可执行
`UPDATE groups SET allow_image_generation=false WHERE id IN (37,72,141);`。

### 验证结果

- 后端：build / vet / test 全通过，仅 2 个**基线既有**失败（prompt-audit manifest `/x_search`、
  `TestMigration213` 触发器断言），与基线一致。
- 前端：vue-tsc / eslint(0 error) / vite build 通过。vitest 合并后 **55 failed / 3398 passed**，
  基线（worktree 实测）**56 failed / 3177 passed**；**名单比对新增失败 0 个**，另修复 1 个基线失败。
- 切流：别名金丝雀 + 压池 + 45s 观察窗 9/9 全 200；候选 `unique_rq=26` 证明真实流量已切换；
  旧容器优雅 `docker stop -t 90` → `exit=0`、`[Cleanup] All cleanup steps completed`。
  **未使用 `docker network disconnect` 断流**（黑洞式）。
- **零中断**：操作者工作站外部双探针覆盖全程，高频探针 **96 次采样 0 次非 200**，跨退役瞬间连续 200。
- 公网 3 轮 × 5 项（api/cdn health、401、setup/status、root）**15/15 全 OK**。
- 基础设施 postgres/redis/caddy/subpilot 未变（`started` 与 `restarts` 与发布前一致）。

### 部署范围与回滚

只替换 gavin2api 应用容器。回滚位 `local/gavin2api:0.2.17-lingqu.1-d9c69af0c`
（容器 `gavin2api-release-0.2.17-lingqu.1-d9c69af0c`，Exited 0，别名已摘）。
回滚顺序：先 `network connect --alias gavin2api` 再 `docker start`（顺序反了会裸启动连不上 DB）。
**迁移不可回滚**（374 记录与 3 张新表保留，新代码不写它们，无害）。

运维路径偏差：未使用 `deploy/safe-blue-green-cutover.sh`（其门禁要求 Caddy 运行时出现容器名，
而本拓扑上游写稳定别名 `gavin2api:8080`，必然失败），改走别名金丝雀并等价复刻全部门禁。

## v0.2.17-lingqu.1 - 2026-10-19

合并上游 `Wei-Shaw/sub2api` v0.2.17（`b0a02a330`）到本地定制分支。**未发布生产**，本条目记录合并口径与冲突解法。

### 合并范围

- 上游 `v0.2.15..v0.2.17`：**127 提交 / 332 文件 / +20917 −1531**。
- 本地 `v0.2.15..HEAD`（合并前）：**1258 文件 / +382246 −6392** —— 重度定制分支，
  上游改动只占本地体量的很小一部分，因此风险集中在「两边都改过」的文件。
- **高危交集 94 个文件**（历史 4 次「上游合并静默吃掉本地改动」事故的全部根因区）。
- 本次合并提交：**332 文件 / +21030 −1516**，17 处文本冲突全部解决，零残留冲突标记；
  随后**追加一个语义修复提交**（倍率解析收敛 + 报价口径对齐，2 文件）。

### 修复了什么

合并本身暴露了**两处上游把本地能力吃掉**的语义冲突（不是文本冲突，编译器不会报错）：

- **`gateway_usage_billing.go`：倍率解析被上游 helper 抹掉 share-mode**。上游 v0.2.17 把倍率与计费模型
  抽成 `recordUsageMultipliers` / `recordUsageBillingModel` 等 helper，但该 helper **不含本地
  share-mode 倍率**（`resolveAccountShareModeBillingBinding` → `accountShareModeBillingMultiplier`）。
  若直接采用上游 helper，共享模式账号的所有调用会**按原价计费**，且无任何报错 —— 属于静默少收。

  修法不是「展开 helper 再补一句」，而是**把倍率解析收敛到单一入口**，从结构上杜绝再次漏接：
  ```go
  baseRateMultiplier(...)          // 用户专属 > 分组默认 > 系统默认
  resolveBaseRateMultiplier(...)   // 再叠加 share-mode（替换语义），并回传绑定供结算复用
  recordUsageMultipliers(...)      // 叠加高峰/图片倍率（失败时降级为基础倍率，仅报价路径用）
  ```
  `RecordUsage` 与 `QuoteUsageCost` 现在走同一解析。
  ⚠️ share-mode 是**替换语义**（owner 自用固定倍率 / 挂牌价），不是乘性因子 ——
  不能事后相乘，必须在 `computePeakAwareMultipliers` 之前拿到；
  而 `computePeakAwareMultipliers` 会基于入参倍率派生图片倍率，顺序颠倒则图片计费不带共享因子。

- **Gemini 显式缓存「报价」与「实收」不同口径**。上游新增的 `QuoteUsageCost`（用于确定金额预留）
  调用 `recordUsageMultipliers` 时**没有传 `Account`**，两处 handler 构造 `RecordUsageInput` 时也没填
  `Account`；而记账侧 `RecordUsage` 是带 `Account: account` 的。结果：共享模式账号创建/延长缓存时，
  **预留按无共享因子计、实收按共享倍率计** —— 挂牌加价则预留不足，挂牌折扣则多冻结。

  修法：`recordUsageMultipliers` 增加 `account` 参数，`QuoteUsageCost` 传 `input.Account`，
  `gemini_cached_contents_handler.go` 两处（创建、PATCH 延长）补 `Account: account`。
  PATCH 路径的 `account` 取自 `svc.BoundAccount(ctx, record)`（缓存创建时绑定的账号），
  与记账侧同源，不会出现「报价用选中账号、实收用绑定账号」的偏差。

其余 15 处为常规文本冲突，解法见下。

### 增加了什么（来自上游 v0.2.17）

- **分组 i18n**：`groups.i18n` JSONB（迁移 `242_group_i18n.sql`），分组名/描述按 `Accept-Language`
  本地化，缺失语言回退到 `groups.name` / `groups.description`。订阅列表的分组名已接入
  `Group.I18n.LocalizeName(...)`，**额度上限仍以订阅计划覆盖值为准**（保持本地口径）。
- **Gemini 显式缓存（cachedContents）**：网关侧资源绑定表（迁移 `243/244/245`），
  `public_id` 对外、`upstream_name` 对上游，引用缓存的请求只能路由到创建它的账号；
  修改串行化、失败回滚、按 Key / 订阅预留确定金额费用。
- **Gemini 账号体系扩展**：Vertex 支持 API Key 认证与服务账号同步模型列表；
  AI Studio `AQ.` 格式 Key；第三方上游 Key 与 Vertex 不再套用 AI Studio 等级与模拟配额；
  Gemini 4 Argon 计费；兼容入口转发思考档位并流式返回思考摘要。
- **`min_output_tokens` 输出下限**（`apicompat` 配置项，`config.MinOutputTokens`）。
- **OpenAI 侧**：GPT-5.5 retirement 生效（含 ChatGPT 上游）；`/v1/messages` 对 API Key 账号
  模拟 `web_search`；Codex 导入按 workspace 隔离；Responses 对象一律带 `created_at`。
- **支付**：Alipay 退款状态查询（查询失败按 pending 处理）、EasyPay 订单校验与确认后入账、
  Stripe client secret 从本地订单快照读取、订单类型校验与不支持类型关闭、
  失败退款原子化收尾；新增**确定金额费用（fixed charge）的 Key / 订阅预留**链路。
- **账户错误处理**：重试耗尽入口把上游模型名一并交给错误处理（`...requestedModel ...string`
  变参沿 `handleErrorResponse` / `handleFailoverSideEffects` / `handleRetryExhaustedError` 全链路打通）。
- 上游 `chore: update sponsors` 下架 `aimzoon` / `proxy4free` 两个赞助商 logo；
  上游 revert `inline account filters` 删除 `AccountTableFilters.spec.ts`。
  三者本地均未改动，按上游行为跟随。

### 当前已有功能（本地定制全部保留）

逐项验证存活，均为本地独有能力：

- **工具映射 400 立即换号**（`v0.2.15-lingqu.3`）：`sameAccountRetryEligible`
  定义于 `gateway_forward.go`，调用点 `gateway_forward.go` + `gateway_bedrock.go`，测试引用齐全。
- **账号共享模式（share-mode）**：会员/挂牌、共享倍率、计费绑定全链路。
- **商城订单履约**：`payment.OrderTypeShop` 分支 + `shopFulfillment.ConfirmPaidAndDeliver`，
  且不参与余额/订阅履约。
- **SubPilot 租约释放**：`openai_gateway_handler.go` 三处字段透传（约 841 / 1437 / 3184 行）。
- **内池耗尽 → 503** 分支。
- **`grok_media.go` 视频 pending 计费快照**。
- **平台清单 14 平台**（含 `xiaoapi`，gateway=`xiao`），前后端一致；
  迁移 `242` 的两个 DB CHECK 未被上游重新引入。
- 本地扩展配置项 `IgnoreAccountCooldowns` / `PassthroughUpstreamErrors` 与上游 `MinOutputTokens` 并存。

### 冲突解法要点

- **生成代码一律重新生成，不手改**：`backend/ent/**`（含 `migrate/schema.go` / `mutation.go` /
  `runtime/runtime.go`）用 `go generate ./ent` 产出；`backend/cmd/server/wire_gen.go` 用 `wire` 产出。
  ⚠️ ent 存在**自举死锁**：生成器要先编译 `ent` 包自身，若 `mutation.go` 取上游版本（无 `Shop*Mutation`），
  会先撞 `undefined: ShopBalanceLedgerMutation`。正确顺序是：先 `git checkout HEAD -- backend/ent`
  （保留本地 shop/support schema），再用合并后的 `schema/` 覆盖，最后生成。
- `internal/config/config.go` / `repository/wire.go` / `service/group.go` / `service/gateway_service.go`：
  两侧新增互不重叠，取并集。
- `handler/gemini_v1beta_handler.go`：保留本地 `customGeminiModelsList`；
  账号选取改用上游新名 `SelectAccountForModelsEndpoints`（旧 `SelectAccountForAIStudioEndpoints` 已删）。
- `service/billing_cache_service.go`：两侧各插入不同函数，全部保留；本地
  `checkSubscriptionEntitlementEligibility` 补回被截断的函数闭合。
- `service/payment_fulfillment.go`：`switch` 增加 shop 分支、`isSupportedPaymentOrderType` 加入 shop；
  上游已把 `rejectUnsupportedOrderType` 改成无返回值签名，本地代码不得再塞回去。
- 前端交错冲突 `CreateAccountModal.spec.ts` 用脚本重建（前 898 行逐字节一致，再拼两侧尾部），
  `EditAccountModal.spec.ts` 本地侧为空，直接取上游。

### 迁移

- 上游新增 4 个：`242_group_i18n.sql`、`243_gemini_cached_contents.sql`、
  `244_gemini_cached_contents_channel_usage.sql`、`245_gemini_cached_contents_mutation_lease.sql`。
- 本地已占用 240–252。**与上游无同名文件**，runner 按文件名排序执行，同号不同名不会互相阻塞。
- 新迁移均幂等（`ADD COLUMN IF NOT EXISTS` / `CREATE TABLE IF NOT EXISTS`）。
- ⚠️ 迁移只在**部署新镜像**时执行，未发布前生产库不受影响。

### 验证重点

- 门禁全绿：`go build ./...`、`go vet ./...`、`go test ./...`（11m32s 零失败）、
  前端 `vue-tsc --noEmit`、16 个合并涉及前端文件的 `eslint`。
- **双向丢失审计**：对 94 个交集文件逐行比对，本地 `v0.2.15..HEAD` 中新增的实质行
  （≥40 字符）在合并结果中的存活情况 —— 仅 4 个生成代码文件报缺失，均为**未重生成时的中间态**，
  重新生成后全部复位（`mutation.go` 含 Shop* 314 处、`migrate/schema.go` 同时含 `i18n` 与
  `auto_assign_accounts_by_rate`、`runtime/runtime.go` 含 shopbalanceledger 28 处）。
- 上线后需重点复核：分组名多语言回退、Gemini 缓存路由与计费、订阅列表额度上限未被 i18n 改动影响、
  共享模式账号计费倍率仍带共享因子（含 Gemini 显式缓存的**预留金额与实收金额同口径**）。

## v0.2.15-lingqu.3 - 2026-10-16

修复 `v0.2.15-lingqu.2` 的残留缺陷：「上游工具映射不支持」的 400 会在同一账号上白撞满重试次数才换号。

### 修复了什么

- **工具映射 400 的同账号重试纯属白撞**。`v0.2.15-lingqu.2` 在放行该 400 进入换号路径时，
  顺手把**重试循环的闸门**也一起放开了（`gateway_forward.go` / `gateway_bedrock.go` 中的
  `resp.StatusCode >= 400 && (resp.StatusCode != 400 || isUpstreamToolMappingUnsupported(resp))`），
  于是这类 400 会先在同一账号上重试满 `maxRetryAttempts`（5 次）才落到换号分支。
  但该错误是**账号维度确定性的** —— 同一账号（池模式下即同一上游池，成员共享同一上游工具缺口）
  重试必然复现一模一样的 400。

  实测（2026-10-16 09:03 起的新一波突发，客户侧 Claude Code 新版开始发送 `Read.pages`）：
  **46 次请求进入该循环，45 次耗尽 5 次重试**，每次白烧约 7–10s（`maxRetryElapsed = 10s`）
  与 5 次无效上游调用。日志原文：
  `Account 1055: upstream error 400, retry 2/5 after 600ms (elapsed=6.97085374s/10s)`
  → `Account 1055: upstream error 400 after 5 retries (not marking account)`。

  修法：抽出 `sameAccountRetryEligible(statusCode int) bool`（`gateway_forward.go`），
  语义为 `statusCode >= 400 && statusCode != 400` —— **400 一律不进入同账号重试循环**，
  循环立即 `break`，由既有的换号分支
  （`shouldRetryUpstreamResponse` + `shouldFailoverUpstreamResponse`）承接。
  `gateway_forward.go` 与 `gateway_bedrock.go` 两处闸门统一改用它。

  **换号出口一行未改**；普通参数 400、内容策略 400、上下文超长 400、401/403/429/5xx 的
  判定与行为**完全不变**。

### 增加了什么

- 新增 `TestSameAccountRetryEligible`：8 个子用例，覆盖 400（工具映射 / 参数错误）必须为 false、
  401/403/429/500/503 必须为 true、2xx 不适用。
- 新增 `TestToolMapping400_SkipsSameAccountRetryButFailsOver`：组合不变量回归 ——
  工具映射 400 必须「不同账号重试」但「触发换号」，防止闸门被再次误放开。
- `sameAccountRetryEligible` 的注释中写明了本次事故与「不要把 400 放回本判据」的警告。

### 当前已有功能

- 与 `0.2.15-lingqu.2` 一致（含「上游工具映射不支持 → 自动换号重试」、Cline / Command Code 平台、
  平台清单单一数据源、渠道定价保存三重防护等）。
- 本次为纯行为收敛：工具映射 400 的换号路径不再附加同账号白撞。

### 验证重点

- 携带 Kiro 不支持的新工具（如 `Read.pages`）调用，应在**首次**上游 400 后立即换号，
  日志中不再出现 `Account <id>: upstream error 400, retry n/5`。
- `docker logs` 中仍应出现 `Upstream lacks tool mapping capability, will failover`（换号语义未被移除）。
- 不携带该工具的请求行为不变；普通参数错误 400 仍原样返回，不触发换号。

## v0.2.15-lingqu.2 - 2026-10-12

修复「上游缺少工具映射能力（Kiro 无 Claude Code 新工具等价实现）导致成片 400 且不换号」。

### 修复了什么

- **上游工具映射不支持的 400 被判为不可重试，客户侧收到成片报错**。
  实测：Claude Code 新增 `Read.pages` 工具，Kiro 上游（`pool.chaozhiyuanai.com`）尚无等价实现，
  对携带该工具的请求主动返回 `400 工具映射不支持: Claude Code Read.pages has no Kiro read_file equivalent`。
  24 小时内 **1137 次全部只打同一个账号**，而同分组另三个账号同窗口 0 次 400 —— **有号可换，只是没换**。
  三层原因叠加：
  1. 上游能力滞后（外因，不在我方）；
  2. 该账号 `credentials.error_codes` 为空；
  3. **apikey 账号的重试判定恒判「不重试」**：`shouldRetryUpstreamError`（`gateway_forward.go`）对 apikey 账号
     = `!account.ShouldHandleErrorCode(statusCode)`，而 `ShouldHandleErrorCode`（`account.go`）在
     `custom_error_codes_enabled` 未启用或错误码为空时**恒返回 true**，取反得 false。

  修法：新增 `backend/internal/service/upstream_tool_mapping.go`，按**错误语义**识别这类 400 并放行重试/换号：
  - `isUpstreamToolMappingUnsupportedBody(status, body)`：**只认 400 + 明确工具映射语义**
    （匹配「工具映射不支持」/ `has no ... equivalent` / `tool mapping ... not supported` / `unsupported tool`）；
  - `isUpstreamToolMappingUnsupported(resp)`：读取并判定后用 `replayReadCloser` **还原 Body**，下游仍能读到原始报文；
  - `upstreamToolMappingToolName(resp)`：尽力提取缺失的工具名，仅用于日志可读性。

  接入四处判定：`shouldRetryUpstreamResponse`、`shouldFailoverUpstreamResponse`，
  以及 `gateway_forward.go` / `gateway_bedrock.go` 中 `resp.StatusCode != 400` 的重试闸门。
  新增可观测日志：`[Forward] Upstream lacks tool mapping capability, will failover: Account=... tool="Read.pages"`。
  **普通 400（参数错误、上下文超长等）判定完全不变**，不会被拖进换号重试而白撞 `max_switches`。

### 增加了什么

- 后端新增 `upstream_tool_mapping_test.go`：9 个用例，含**反向验证**（普通参数 400 / 内容策略 400 /
  上下文超长 400 / 非 400 / 空 body 全部**不命中**），以及 Body 还原与重复判定不互相消费的用例。

### 当前已有功能

- 与 `0.2.15-lingqu.1` 一致（Cline / Command Code 平台、平台清单单一数据源、渠道定价保存三重防护等）。
- 新增「上游工具映射不支持 → 自动换号重试」；其余 400 语义保持不变。

### 验证重点

- 携带 Kiro 不支持的新工具（如 `Read.pages`）调用，应自动切到其他账号并成功，不再返回 400。
- 不携带该工具的请求仍走原账号（不额外换号）。
- 普通参数错误 400（如 `messages: field required`）仍原样返回 400，不触发换号。
- `docker logs` 中若出现 `Upstream lacks tool mapping capability, will failover` 即表示新逻辑生效。

## v0.2.15-lingqu.1 - 2026-10-12

合并上游 sub2api `v0.2.15`（新增 Cline / Command Code 平台、平台清单驱动重构），并修复「渠道编辑页保存会清空该渠道全部定价」的严重数据丢失 bug。

### 修复了什么

- **渠道编辑页保存后渠道定价被整段删除**（用户报「页面上保存，会把数据删除，根本没有保存数据」）。三层叠加：
  1. `replaceModelPricingTx`（`backend/internal/repository/channel_repo_pricing.go`）是**全量替换**语义（先 `DELETE FROM channel_model_pricing WHERE channel_id=$1` 再逐条 INSERT）；
  2. `UpdateChannelRequest.ModelPricing` 是**指针**（`*[]T`，`[] != nil` 即命中替换），而 `CreateChannelRequest.ModelPricing` 是值切片（`len>0` 判据）——两者语义不一致；
  3. 前端 `ChannelsView.formToAPI()` 在平台 section 未启用时 `continue` **丢弃**该平台全部定价条目，于是提交 `model_pricing: []`，后端据此删光该渠道所有定价。

  修法：后端在 handler 层加**三态判定** `classifyReplaceIntent(incomingLen, clearConfirmed, existingLen)` → Apply / Reject / Skip；新增显式清空开关 `clear_model_pricing` / `clear_account_stats_pricing_rules`；空数组且未确认、渠道已有数据时返回 400 `MODEL_PRICING_CLEAR_UNCONFIRMED` / `PRICING_RULES_CLEAR_UNCONFIRMED`；渠道本无数据则 Skip（不误伤首次配置）。前端提交前与编辑前状态对比，会清空或丢弃条目时弹危险确认框；无定价内容时省略该键，不下发空数组。

- **渠道编辑器 composite 分组无条件预勾全部平台**：只卖国模的渠道（如 channel 3 / 分组 142「国模订阅」）会刷出 anthropic / openai / gemini 等空 Tab。改为仅当渠道**无任何平台数据**（新建渠道）时才回落预勾，已有数据时只展示实际用到的平台（用户仍可手动勾选启用）。

- **合并上游 v0.2.15 的适配修复**：上游把平台白名单收敛为单一数据源（`domain.ConcretePlatformIDs()`，迁移 242 显式 DROP `user_platform_quotas` / `composite_model_routes` 的 DB CHECK 约束），本地 `xiaoapi` 视频平台（`gateway=xiao`）保持登记，6 处硬编码平台清单的测试基准改为清单驱动。

- 修复既有破损：`gateway_handler_claude_code_fallback_test.go` 缺参导致 `internal/handler` 包无法编译（基线同样失败）。

### 增加了什么

- 上游 v0.2.15 新增 **Cline** 与 **Command Code** 两个平台（ClinePass 订阅与积分计费；Command Code 按模型自动分流到 Anthropic / Responses / Chat Completions）。
- 新增后端测试：`TestClassifyReplaceIntent`（5 子用例）、`TestUpdateChannelRequest_ClearFlagsWireContract`（4 子用例）。
- 新增前端测试：`ChannelsView.pricingClear.spec.ts`（7 用例，覆盖取消勾选弹确认框、无定价省略字段、确认后提交清空开关等）。

### 当前已有功能

- 在 `0.2.14-lingqu.3` 基础上新增 Cline / Command Code 平台接入；平台清单统一由 `domain/platforms.go` 单一数据源驱动。
- 其余与 `0.2.14-lingqu.3` 一致（动态速率分组跳过禁用账号、单账号强制路径尊重显式禁用、EasyPay 伪造回调安全修复、setup 加固、SubPilot 租约释放等）。

### 验证重点

- 渠道编辑页：取消勾选某平台后保存，必须弹出确认框；未确认时后端返回 400 而非清空定价；确认后按预期清空。
- 渠道本无定价时保存：应省略 `model_pricing` 字段（不下发空数组），且不报错。
- 只卖国模的渠道（channel 3）打开编辑器：不应刷出 anthropic/openai 等空 Tab。
- 迁移 242 在部署新镜像时执行，DROP 两个平台 CHECK 约束后白名单只在应用层生效。

## v0.2.14-lingqu.3 - 2026-10-09

补齐「操作员禁用账号仍被调用」的**第二个绕过口**（动态速率分组自动绑定）。不含新功能。

### 修复了什么

- **动态速率分组会把「操作员显式禁用」的账号自动绑进分组**（`backend/migrations/251_dynamic_rate_group_skip_disabled_accounts.sql`）。
  `sync_dynamic_rate_group()`（分组维度）与 `sync_dynamic_rate_groups_for_account()`（accounts UPDATE 触发器）
  的 INSERT 只按「平台一致 + 费率不超过上限 + 未删除」筛选，**从不看账号状态**，
  于是 `status <> 'active'`（禁用/错误）或 `schedulable = false`（手动关了调度开关）的账号照样被绑定。
  正常调度路径会过滤它们所以平时不显形，但任何"只看分组归属"的旁路都会把禁用账号捞回来调度——
  与本系列前一个修复（`v0.2.14-lingqu.2` 的单账号强制路径）是同一类问题的两个入口。

  修法：INSERT 追加 `status = 'active' AND schedulable = TRUE`，与 Go 侧 `IsSchedulable()` 同口径；
  DELETE 分支同步追加这两条，让**存量错误绑定在下一次同步时被清掉**（否则状态会一直撒谎）；
  迁移末尾按新规则重算一遍全部动态分组，不必等下次账号/分组变更才自愈。
  账号侧触发器保证操作员重新启用账号后绑定会被自动补回 —— 规则是自愈的，不需要补偿任务。

- 顺带移除生产库里最后一条 `group_id IS NULL` 的 API 密钥（`id=206 name=modjing user=78`）。
  它是2026-09-27 至今调度快照持续失败的扳机（`loadGroupsAndAPIKeys` 扫 NULL 进 string 报错），
  本系列前两个版本已让代码容忍 NULL，这条 key 本身确认近 30 天零使用后删除。

### 影响面核对（发布前）

- 生产共 4 个动态速率分组：`3 openai-plus`(≤0.21)、`10 下游专属`(≤0.06)、`13 gpt-福利号池`(≤0.09)、
  `22 下游-gpt-plus`(≤0.08)，全部 openai 平台。
- 会被清理的 auto_managed 绑定指向的账号**近 3 小时请求量均为 0**（逐账号核对 794/834/836/865/878/880/881/882/1017/1031/1033），
  且这些账号的 `schedulable` 本就是 false，正常调度早已过滤——清理只让状态变诚实，不改变实际流量。

### 验证结果

- `go build ./...`、`go vet ./...` 全绿。
- 新增 `251_dynamic_rate_group_skip_disabled_accounts_test.go`（2 例：INSERT/DELETE 两侧过滤都存在、
  存量重算存在、且不会误删手工绑定），通过。
- 发布后核对：迁移被 runner 自动应用、`pg_get_functiondef` 含新条件、被清理的绑定数符合预期、
  重新启用账号后绑定能自动补回。

### 当前已有功能

与 `0.2.14-lingqu.2` 完全一致（单账号强制路径尊重显式禁用、EasyPay 伪造回调安全修复、setup 加固等），
本版只补齐动态速率分组这条同类绕过口。

## v0.2.14-lingqu.2 - 2026-10-08

单点修复版：堵上「操作员禁用账号仍被调用」的单账号分组绕过口。不含新功能。

### 修复了什么

- **🔴 单账号分组的强制路由会无视操作员的显式禁用**（2026-10-06 由 804/kiro-95 事故定案，
  至此才真正修掉）。
  `tryForceSingleAccountGroup`（`backend/internal/service/gateway_scheduling.go`）在"分组恰好绑定 1 个账号"时
  直接把该账号推去调度，取到账号后**从不检查 `status` / `schedulable`**
  （`GetSingleAccountIDByGroupID` 的 SQL 也没 join accounts）。于是 `status=disabled`、
  `schedulable=false` 的账号仍会被选中并真实发出流量。

  修法：取到账号后校验两项**操作员显式控制**——`!account.IsActive() || !account.Schedulable` 时
  **不走强制路径**（返回 `forced=false`），交回正常调度，由它给出"无可用账号"或改选其它账号；
  日志记 `single_account_group_skip_disabled_account`。
  刻意**不**套 `isAccountSchedulableForSelection`：那个口径还包含限流/过载/冷却等瞬态窗口，
  而这条路径本来就要靠等待计划兜住瞬态不可用，一并拦掉会改变既有行为。

  保留原意：该路径仍会绕过**运行时**状态（限流窗口、冷却、SubPilot 不参与）——
  这是 2026-07-26 `cec350f3a` 引入时的明确设计（"fix: force routing for single-account groups"），
  当时只是**误把"运行时状态"与"操作员禁用"混为一谈**：既有测试 `bypasses runtime status and exclusions`
  直接拿一个 `disabled + schedulable=false` 的账号当例子。本版把测试改成"active 但在限流窗口内"
  来保住原意，并新增两条用例锁住"禁用必须生效"。

- **顺带修掉 `unit` 构建标签测试套件编译不过**：`account_test_service_openai_test.go` 有 17 处
  `testOpenAIAccountConnection` 调用少传 `maxTokens` / `reasoningEffort` 两个参数（函数签名早已变更），
  导致 `go test -tags unit ./internal/service/` **整包编译失败**——这套测试等于一直是死代码。
  已按生产调用点（`testOpts.MaxTokens, testOpts.ReasoningEffort`）补上 `0, ""`（走默认值）。

### 影响面核对（发布前）

- 生产 `accounts.status` 分布：active 700 / error 321 / disabled 1，**没有空状态**账号 →
  严格判定不会误伤（测试 fixture 里的零值账号已单独补齐 `Status`/`Schedulable`）。
- 全库共 6 个"只绑 1 个账号"的分组：36 `jp-gemini-image`、73 `gemini-image`、142 `国模订阅`、
  145 `nano banana订阅`、146 `openai-官key`、148 `正价kiro`。
  其中 36/73/145 绑定的账号 884（`nicolessss-gemini`）当前是 `active + schedulable=false`
  （今天 20:17 被关掉），修复后这 3 个分组将不再派发到它。
  **实测近 3 小时这 3 个分组与账号 884 的请求量均为 0**，故当前无客户影响；若有流量需先确认 884 的去留。
- 未修的同类绕过口：DB 函数 `sync_dynamic_rate_group` 的 INSERT 不校验 `status/schedulable`
  （动态速率分组自动绑定账号），属另一条路径，仍待处理。

### 验证结果

- `go build ./...`、`go vet ./...` 全绿。
- `TestGatewaySingleAccountGroupForce` 5 个子用例全过（含新增 2 条禁用用例，
  与改写后的"绕过运行时状态"用例）。
- ⚠️ `go test -tags unit ./internal/service/` **有 4 个既有失败**（与本次改动无关，
  因上面那个编译问题此前从未真正跑起来）：`TestAdminService_CNProviderModelsListCandidatesUseProviderDefaults`、
  `TestBatchImagePublicService_Submit`（2 个子用例）、`TestOllamaProbeCallback_StaleLongDoesNotOverrideNewShort`。
  单独排期修复，未在本版处理。
- 前端未改动（沿用 v0.2.14-lingqu.1 的产物）。

### 当前已有功能

与 `0.2.14-lingqu.1` 完全一致（EasyPay 伪造回调安全修复、setup 加固、远程 Codex 目录发现、
前端依赖审计修复等全部保留），本版只收窄了单账号分组的强制路由条件。

## v0.2.14-lingqu.1 - 2026-10-07

本版为**合并上游 Sub2API v0.2.14 后的首个发版**，核心是修复 EasyPay 伪造回调安全漏洞（#7881）。
发布提交 `47d46777d` 之后的合并提交 `fc03998fd`（双父 `47d46777d` + `0363b8cdb`），合并基线即 v0.2.13（`b8dece900`），**零冲突**。

### 修复了什么

- **🔴 EasyPay 下单签名可被重放为支付成功回调（#7881，安全漏洞）**。
  攻击者下单后可在 submit.php 弹窗 URL 里看到下单签名，把它原样重放成支付成功通知即可到账，**全程不需要商户密钥**。
  两个叠加缺陷：① `CanonicalizeReturnURL` 保留客户端查询参数，攻击者让 `return_url` 以 `&trade_status=TRADE_SUCCESS`
  结尾并进入签名串；② EasyPay 签名基串不做转义直接拼接，回调把 return_url 解码到一半、被夹带的键值对升级为顶层参数后，
  重排序的签名基串与下单时逐字节一致，验签通过。修复（上游 `d1aac6b98`）：
  - `CanonicalizeReturnURL` 丢弃客户端查询参数（`parsed.RawQuery = ""`）——服务端自己构造签名集，客户端查询无合法用途；
  - `VerifyNotification` 只接受真正的异步通知参数集
    （pid/trade_no/out_trade_no/type/name/money/trade_status/param/sign/sign_type），其余参数一律拒绝（fail closed）。
  - 上游附带回归测试（`easypay_notify_security_test.go`，覆盖 PoC 载荷/整单 URL 重放/真实回调/未知参数拒绝/return_url 夹带剥离）。
  被上游判定误拒的真实支付仍可走既有 QueryOrder 对账路径恢复。
  **发布前审计结论：该洞在我方代码中存在但未被利用** —— 生产 93 笔 COMPLETED 订单 100% 携带 28 位真支付宝流水号，
  0 笔有伪造特征；webhook 仅被低强度扫描（7 次 400，无一过验签）。
- **前端依赖审计修复**（`0f9d460dc`）：vue、source-map-js、xlsx 豁免调整（`.github/audit-exceptions.yml`），`pnpm-lock.yaml` 同步。
- **测试对齐（本地提交 `f6293250f`）**：上游 `bbba01dae` 改了 `UseKeyModal.vue`（codex 目录发现）但没同步更新测试，
  导致 v0.2.14 自带测试与组件不一致（上游带病发布）。本版对齐测试断言（`[features]` 新增 `api_key_model_discovery`）。

### 增加了什么

- **setup 加固（#7850 / PR #7893，上游 `d97ccc952`）**：全新安装不再出厂可猜测的管理员凭据
  （`backend/internal/setup/` cli/handler/setup 重构，+236 行测试）。**对已安装实例无行为变化**。
- **远程 Codex 目录 API-key 发现（#7851 相关，上游 `bbba01dae`）**：codex CLI 配置在 `[features]` 中新增
  `api_key_model_discovery = true`、`[model_providers.OpenAI]` 中新增 `model_catalog_url`（远程目录发现）。
- 无数据库迁移（本版 0 条新迁移，回滚无 DB 顾虑）。

### 当前已有功能

- 与 `0.2.13-lingqu.2` 一致并全部保留：EasyPay 渠道（zpayz.cn）、充值赠送、线下提现幂等、TypeSafe 平台、
  xiaoapi 平台配额白名单（12 平台）、内容审核 risk-control 仅记录、简易模式限流、在途余额预留、备份归档、
  Composite 路由、Claude Code 版本同步、opencode-go 用量、Grok CLI 门槛、Antigravity 脱敏、Cyber policy allowlist、
  小视频工作台、SubPilot 租约释放/内池耗尽 503/池模式同账号重试、`gavin2api` 稳定别名部署等。

### 验证重点

- **EasyPay 安全修复生效**：向 `/api/v1/payment/webhook/easypay` 发送带非标准参数（如 `return_url`、`notify_url`、`device`）
  的通知必须被拒（日志出现 `unexpected notify param`）；标准参数 + 正确签名的真实回调仍通过。
- **回归**：EasyPay 真实订单（zpayz.cn 恢复后）下单→支付→回调→到账全链路不受影响。
- **setup**：已安装实例无变化（不触发 bootstrap）。
- **回滚提示**：本版无迁移，回滚到 `0.2.13-lingqu.2`（容器 `gavin2api-release-0.2.13-lingqu.2-47d46777d`，只 stop 不删）零 DB 顾虑。
- ⚠️ **门禁基线说明**：前端 vitest 存在 **16 个合并前既有红**（PaymentView 19、RedeemView 11 等，已在合并前提交
  `47d46777d` 上实测复现为基线，与本合并无关，单独排期修复）；本合并引入的唯一测试回归（UseKeyModal，上游测试未同步）
  已在本版修平（30/30 通过）。Go 门禁全绿（52 包，含新增安全回归测试）。

## v0.2.13-lingqu.2 - 2026-10-06

发布提交 `f61dd5d65`（上一个发版提交 `9876782d5`）。本版为**单点修复版**，只包含 xiaoapi 平台白名单漂移的修复，不含新功能。

### 修复了什么

- **平台配额白名单三处副本漂移，导致 xiaoapi 平台配额「能选不能存」**。
  平台白名单存在三处副本：① `service.AllowedQuotaPlatforms`（单一权威源）② `ent/schema/user_platform_quota.go`
  的构建期 `Validate` ③ 数据库 `CHECK` 约束（由迁移维护）。本地视频平台 `xiaoapi` **只在 ① 里**：
  237/238/241 三次平台迁移各自照抄了当时的列表，从未包含 xiaoapi。后果是管理后台的用户平台配额弹窗会
  正常渲染出 xiaoapi 一行并允许填写，但保存时先被 ent 构建期校验拒绝；即使绕过，也会被
  `user_platform_quotas_platform_check` 拒绝。
  - 修法一：`ent/schema/user_platform_quota.go` 的 `Validate` switch 补上 `"xiaoapi"`。
    （该处的校验闭包在运行时由 schema 描述符提供，生成代码只引用 `validators[N]`，因此**不需要重新生成 ent 代码**。）
  - 修法二：新增迁移 **`250_add_xiaoapi_quota_platform.sql`** —— `DROP CONSTRAINT IF EXISTS` 后重建
    `user_platform_quotas.platform` 与 `composite_model_routes.target_platform` 两个 CHECK 约束，
    列表 = 241 的 11 平台 + `xiaoapi` = `service.AllowedQuotaPlatforms` 的 **12 平台**。
    与 241 同型，是**严格超集**，存量行瞬时校验通过；`user_platform_quotas` 本库 0 行、
    `composite_model_routes` 7 行且全为 `openai`，不存在因存量行失败的路径。
- **防回归（关键）**：此漂移此前**不会让任何既有测试变红**，这正是它能潜伏的原因。本版补两条测试：
  - `internal/service/platform_quota_sync_test.go` —— **同步守卫**：断言 `AllowedQuotaPlatforms` 中每个平台
    都出现在 ent schema 的 `Validate` 里。已**反向验证非空转**（临时移除 `"xiaoapi"` 该测试立即失败）。
  - `migrations/xiaoapi_platform_migration_test.go` —— 锁定 250 号迁移的 SQL 文本与 12 平台列表。

### 增加了什么

- 无新增业务功能。
- 新增 1 条数据库迁移 `250_add_xiaoapi_quota_platform.sql`（只放宽 CHECK 约束，不改表结构、不动计费数据）。

### 当前已有功能

- 与 `0.2.13-lingqu.1` 完全一致（本版未改任何业务逻辑）：充值赠送（recharge bonus）、线下提现幂等、
  TypeSafe 平台接入、内容审核 risk-control 仅记录模式、简易模式 API Key 限流计费、在途余额预留、
  备份归档与保留策略、Composite 路由解析器接入 OpenAI 网关、Claude Code 版本同步、Claude reset credits、
  opencode-go 用量服务、Grok CLI 版本门槛对齐、Antigravity 上游错误脱敏、Cyber policy allowlist。
- 本地扩展全部保留：`xiaoapi` 视频平台与只读探针、线下结算（`offline_settlement`）、账号共享模式结算、
  OpenAI 网关在途余额预留接入、SubPilot 内部探针路由、grok 视频 pending 计费快照、SubPilot 租约释放、
  内池耗尽 503 `upstream_pool_exhausted`、池模式 401/403 同账号重试、`gavin2api` 稳定网络别名部署。

### 验证重点

- **迁移核实（本版核心）**：候选启动后 `schema_migrations` 应出现 `250_add_xiaoapi_quota_platform.sql`；
  `pg_get_constraintdef` 查 `user_platform_quotas_platform_check` 与 `composite_model_routes_target_platform_check`
  都必须包含 `xiaoapi`，且两个约束列表长度一致（12）。
- **回归验证**：管理后台为某用户保存一条 `xiaoapi` 平台配额应成功（此前必然失败）。
- ⚠️ **回滚提示**：本版只新增 1 条**放宽约束**的迁移，回滚到 `0.2.13-lingqu.1`（容器
  `gavin2api-release-0.2.13-lingqu.1-9876782d5`，只 stop 不删）**不会**因该迁移失败 ——
  回滚后唯一影响是 `xiaoapi` 平台配额又变回不可保存。
- 切流手法：稳定别名金丝雀；退役旧容器用优雅 `docker stop`。

### 发布批次内的运维动作（非代码变更，随本版一并记录）

- 账号 **804（kiro-95）** 已于本次发布前停止被调用：`status=disabled`/`schedulable=false` 无法阻止它被选中
  （gavin2api 的「单账号分组强制路径」与「动态费率分组自动绑定」都不检查账号状态，且它是 `pool_mode`
  账号导致错误不标记本地状态、永不冷却）。已通过 `subpilot_channel_configs.dynamic_group_enabled=false`
  把它从动态费率分组自动分配中排除，验证后调用量归零。
  ⚠️ 该账号原所属分组 `claude-kiro-vip`(id=8) 已由管理员软删除。
- 陈旧回滚容器 `0.2.7-lingqu.1-150be00d2`、`0.2.5-lingqu.4` 已清理，只保留 1 个有效回滚点。

## v0.2.13-lingqu.1 - 2026-10-06

本版为**合并上游 Sub2API v0.2.13（`b8dece900`）后的首个发版**，合并提交 `a63f3cde4`（本地上一版 `08cc24322`，合并基线 `20a94fbb5`）。
规模：上游新增 246 提交，双边改动文件交集 159，冲突文件 36 / 冲突块 60。**本次合并本身没有引入新功能**，功能增量全部来自上游。

### 修复了什么

本版修掉的都是「git 自动合并静默吃掉本地改动 / 并集语义未对齐」，其中数条会导致**线上功能静默失效或漏计费**：

- **`payment_orders.bonus_amount` 列在本地生成代码里不存在**。上游新增该列，本地新增 `provider_instance_id`/`provider_key`/`provider_snapshot`，两侧列索引不同（本地 42 / 上游 41 / 并集 43）。手工改索引必错，本版用 ent v0.14.5 重新生成 `ent/` 代码后拿到一致结果（`PaymentOrderMutation.Fields()` 容量 41 → 42，`PaymentOrdersColumns[42]`）。**不重新生成则上游充值赠送金额会静默不落库。**
- **`affiliate_repo.go`**：本地线下结算 `ClearAvailableQuotaOfflineSettlement` 与上游线下提现 `WithdrawQuota` 被 diff3 **交错进同一段函数体**，两个能力都残缺；提取记录 SQL 的 action 白名单只剩上游的 `('transfer','withdraw')` → **本地 `offline_settlement` 流水会从后台列表整体消失**。已整块重写为两个完整函数，白名单补成三值并集。
- **`affiliate_service.go`**：`AffiliateTransferRecord.Action` 字段被上游字段块**整段复制写入两遍** → 后端编译失败。
- **`content_moderation_repo.go`**：与 `affiliate_repo.go` 出现**同名不同签名的 `nullableInt64Ptr`** → 重复声明；本地版改名 `nullableInt64Any`。
- **`wire_gen.go` 注入链三处**（`ProvideAdminHandlers` / `ProvideOpenAIGatewayHandler` / `provideCleanup`）两侧都加参数 → 按并集补齐（`openCodeGoUsage` / `claudeResetCredit` / `claudeCodeVersionSync` / `compositeRouteResolver` / `imageAsyncTaskStore` / `xiaoVideoRuntime` / `communityBilling`），并去掉重复的 `idempotencyCoordinator`。
- **`payment_order.go`**：上游把订单金额计算后移到 `methodCurrency` 解析之后并引入 `quoteRechargeBonus`，本地有 `planCurrency` + 优惠码折扣 → plan 分支保留本地促销折扣，balance 分支采用上游赠金报价。
- **`content_moderation.go`**：保留本地账号共享/会员归属字段（`ScopeType`/`AccountShareListingID`/`AccountID`/`OwnerUserID`/`ConsumerUserID`/`MembershipID`），同时接纳上游 `riskControlLogOnly` 的 mode 覆盖。
- **`gemini_v1beta_handler.go`**：保留本地 SubPilot 失败回报，同时接纳上游 `failoverClientGone` 的 499 标记。
- **前端 `PaymentView.vue`**：`marked` / `DOMPurify` / `announcement-markdown.css` 的 import 被合并吃掉（组件仍在用），同时存在与本地重复的 `subscriptionEnabled` 和未引用的 `AppLayout`。已保留本地 `UserWorkspaceLayout` 布局，补回上述 import 与 `renderedHelpText` / `renderedBonusNotice`。
- **前端 `AdminAffiliateRecordsTable.vue`**：合并后**出现两个 `<template #cell-action>`**（Vue 会静默取一个）→ 合并为一处，三类流水文案统一。
- **前端 `DateRangePicker.vue`**：保留本地 Teleport + fixed 定位版式；`today` 统一为函数式（模板与预设调用的是 `today()`）。
- **前端 `affiliates.ts`**：`AffiliateTransferRecord.action` 重复声明去重，并集为 `transfer | offline_settlement | withdraw`。
- **前端平台清单**统一为 **12 平台并集**（本地 `xiaoapi` + 上游 `typesafe`，与后端 `service.AllowedQuotaPlatforms` 一致）。

### 增加了什么

以下均为**上游 v0.2.5 → v0.2.13 引入**，本版随合并带入：

- **充值赠送（recharge bonus）**：赠送阶梯配置与文案，`payment_orders.bonus_amount` 落列，前端 `utils/rechargeBonus` 与金额卡展示。新增迁移 `241_add_payment_order_bonus_amount.sql`。
- **线下提现登记（affiliate withdraw）幂等**：管理员登记站外打款，同 `Idempotency-Key` 只扣减一次。新增迁移 `240_affiliate_ledger_operation_id.sql`（加列 + 部分唯一索引）。
- **TypeSafe（Jev System One）平台接入**：平台常量、账号测试服务（`account_test_service_typesafe.go`）、前端平台清单。新增迁移 `241_add_typesafe_platform.sql`。
- **内容审核 risk-control 仅记录模式**（`riskControlLogOnly`）：命中后只记日志不改判定。
- **简易模式 API Key 限流计费路径**（`SimpleModeKeyRateLimitOnly`）：只累计 5h/1d/7d 窗口用量，不触发余额/订阅/账号/平台/终身额度效果。
- **在途余额预留**（inflight balance reservation）：`billing_inflight_reservation.go` / `gateway_inflight_reservation.go`，余额模式下按估算预占、计费后释放。
- **备份归档与保留策略**：`backup_restore_state.go` / `backup_retention.go` 与前端 `BackupArchiveSettings.vue`。
- **Composite 路由解析器接入 OpenAI 网关**（`compositeRouteResolver`）；**Claude Code 版本同步服务**与 Claude reset credits；**opencode-go 用量服务**。
- **Grok CLI 版本门槛与官方无界面请求头对齐**；**Antigravity 上游错误脱敏**；**Cyber policy allowlist**（`cyber_policy_allowlist.go` / `openai_cyber_allowlist.go`）。
- 前端 **Axios 升级至 1.20.0**（修复前端安全审计）、平台配额/看板/支付页若干改进。

### 当前已有功能

- 与 `0.2.7-lingqu.2` 一致并全部保留：内容审核 `engine_meta` 审计溯源、渠道 reasoning effort 分档计费倍率、订阅目录与配额、插件、channel monitor v2、opencode-go / minimax 平台接入、Grok 视频 pending 计费快照、SubPilot 租约释放与内池耗尽 503 `upstream_pool_exhausted` 分支、池模式 401/403 同账号重试、`gavin2api` 稳定网络别名部署、账号共享/商城/积分/社区、小视频工作台与异步图片任务等。
- 本版额外保留的本地扩展：`xiaoapi` 视频平台与只读探针、线下结算（`offline_settlement`）、账号共享模式结算、OpenAI 网关在途余额预留接入、SubPilot 内部探针路由。

### 验证重点

- **充值赠送**：余额充值命中赠送阶梯时，`payment_orders.amount` 为到账总额、`bonus_amount` 为赠送额，返利基数剔除正确。
- **线下提现幂等**：同 `Idempotency-Key` 重复登记不重复扣减；提取记录列表同时列出 `transfer` / `offline_settlement` / `withdraw` 三类流水。
- **TypeSafe 平台**：`user_platform_quotas` / `composite_model_routes` 的 CHECK 约束重建后包含 `typesafe`；存量行瞬时校验通过。
- **原有本地能力不回退**：grok 视频 pending 计费快照、SubPilot 租约释放（3 处 `RecordUsage`）、内池耗尽 503、池模式同账号重试仍在位（已用符号计数审计前后对照）。
- ⚠️ **迁移风险已实测**：本库 `user_platform_quotas` 0 行、`composite_model_routes` 7 行且全部为 `openai`、`payment_orders` 107 行、`user_affiliate_ledger` 12 行 → 三条新迁移均为安全操作（近乎空操作），`ADD CONSTRAINT` 不会因存量行失败。
- ⚠️ **回滚提示**：本版**新增 3 条迁移**（240_affiliate_ledger_operation_id、241_add_payment_order_bonus_amount、241_add_typesafe_platform）。回滚到 `0.2.7-lingqu.2`（容器 `gavin2api-release-0.2.7-lingqu.2-dc3d8e3f4`，只 stop 不删）**不会**因这三条迁移失败——它们只加列/加索引/放宽 CHECK，属向后兼容；旧版本忽略新列即可，唯一影响是旧版本不再校验 `typesafe` 平台。
- 切流手法：稳定别名金丝雀；**退役旧容器用优雅 `docker stop`（SIGTERM → FIN），不使用 `docker network disconnect`**。别名交接后必须显式验证候选的 redis/postgres 名称解析与一次业务请求。
- ⚠️ 遗留（**合并前既有，非本版引入**）：`service.AllowedQuotaPlatforms` 含 `xiaoapi`，但 ent 构建期校验（`ent/schema/user_platform_quota.go`）与数据库 CHECK 约束都**不含** `xiaoapi` → 目前为用户配置 xiaoapi 平台配额会失败。已用三方对照确认 `08cc24322` 同样如此。本版按最小改动未处理，待单独修。

## v0.2.7-lingqu.2 - 2026-09-24

### 修复了什么

- **池模式（`pool_mode`）显式配置的 401/403 同账号重试被 handler 层拦截压掉的回归**。`sameAccountRetryAllowed` 对 401/403 无条件拒绝，而池模式默认重试状态码列表 `defaultPoolModeRetryableStatusCodes` 本就含 401/403，两者语义冲突：池模式账号持的是共享上游凭证，其中的 401/403 属于池内凭证轮换/临时拒绝，**不是针对本次请求的确定性拒绝**。现新增 `UpstreamFailoverError.PoolModeSameAccountRetry` 标记及该状态下的拦截例外（账号侧判定入口 `Account.PoolModeSameAccountRetryFor`）。标记在 `newOpenAIAccountFailoverErrorWithClassificationHeaders` 统一补写，覆盖 passthrough / forward / images / embeddings / alpha_search / cc_pipeline 等全部漏斗调用点，并在不走该漏斗的字面量构造点（`gateway_forward`、`gemini_*`、`anthropic_passthrough`、`bedrock`、`grok` 家族、`forward_as_*`）显式补写，避免不同端点行为不一致。**非池模式账号的 401/403 确定性拒绝拦截行为保持不变。**
- **OAuth 非流式出图把「写下游」耗时算进了上游耗时**。`handleOpenAIImagesOAuthNonStreamingResponse` 与 `handleCodexDirectImagesNonStreamingResponse` 原先在 `c.Data` 之后才取 `time.Since(startTime)`，慢客户端会放大上游耗时与计费口径；现改为读完上游 body、写下游之前取样并作为返回值传出，与 api_key 路径 `handleOpenAIImagesNonStreamingResponse` 同口径。流式路径沿用墙上时间，不变。

### 增加了什么

- 无新增业务功能；本版只修实现侧回归与耗时口径。
- 测试同步：`TestOpenAIImagesNonStreamingDurationExcludesDownstreamWrite/oauth` 的桩由旧 Responses SSE 更新为 Codex 直连 Images 端点的 `application/json`（`gpt-image-2` 已由 `c0d511937` 改走该端点）；三个测试文件按新签名补 duration 返回值入参。
- **本版无新增数据库迁移**，不触碰任何表结构或计费数据。

### 当前已有功能

- 与 `0.2.7-lingqu.1` 一致：内容审核 `engine_meta` 审计溯源、渠道 reasoning effort 分档计费倍率、订阅目录与配额、插件、channel monitor v2、opencode-go / minimax 平台接入、Grok 视频 pending 计费快照、SubPilot 租约释放与内池耗尽 503 `upstream_pool_exhausted` 分支、`gavin2api` 稳定网络别名部署、账号共享/商城/积分/社区、Composite 多供应商分组、异步图片任务与视频工作台等全部保留。

### 验证重点

- 池模式账号遇到 401/403 时应**在同账号内重试** `pool_mode_retry_count` 次，而不是立刻换号；非池模式账号的 401/403 行为必须与发布前一致（未被放宽）。
- OAuth 非流式出图的 usage 耗时口径应只反映上游耗时，慢客户端不再放大该值。
- ⚠️ 回滚提示：本版无新增迁移，回滚到 `0.2.7-lingqu.1`（容器 `gavin2api-release-0.2.7-lingqu.1-150be00d2`，已退役保留的上一版生产容器，只 stop 不删）无 DB 侧遗留；按 `docker network connect --alias gavin2api …` → `docker start` 顺序恢复别名后即可。回滚后将**重新丢失池模式 401/403 同账号重试**。
- 切流手法：稳定别名金丝雀；**退役旧容器用优雅 `docker stop`（SIGTERM → FIN），不再用 `docker network disconnect`**（黑洞式断链会挂死 Caddy 按主机名建的上游连接池）。详见 `docs/release-reports/20260924-v0.2.7-lingqu.2.md` §6。

## v0.2.7-lingqu.1 - 2026-09-23

### 修复了什么

- 修复合并上游 Sub2API v0.2.7（`20a94fbb5`）过程中被 git 自动合并**静默吃掉**的三处本地改动：
  - `grok_media.go` 视频 create 路径丢失 `StoreGrokVideoPendingBilling` 落快照块，导致 status 侧 `prepareGrokVideoCompletionBilling` 因缺快照 fail-closed —— **视频用量会彻底漏计费**。已补回落快照双写重试块。
  - `openai_gateway_handler.go` 的 SubPilot 租约释放字段：3 处 `RecordUsage` 缺 `SubPilotLeaseID` / `SubPilotSessionKey`（由上一次 v0.2.5 合并丢失）。缺失会导致成功请求不归还 sidecar 租约，账号在 SubPilot 侧被持续误判为并发已满。
  - `openai_gateway_handler.go` 的内池耗尽 503 / `upstream_pool_exhausted` 分支（同样由上一次 v0.2.5 合并丢失）。缺失会把内池最后一个账号的 429 原样抛给下游，使 newapi 等下游把本服务整条链路当作**单个被限流账号整体冷却**。
- 修复 `content_moderation.go` 合并产生的字段重复声明（导致后端编译失败）。
- 修复合并引入的若干断言过时：内容审核日志列数、账号快照 denylist 分类、gemini 白名单断言、前端平台数与分页签名等。

### 增加了什么

- 合并上游 0.2.5 → 0.2.7 的全部上游功能（内容审核 `engine_meta` 审计溯源、渠道 reasoning effort 分档计费倍率、订阅目录与配额、插件、channel monitor v2、opencode-go / minimax 平台接入等，明细见上游版本记录）。
- 新增数据库迁移（均为增量、向后兼容）：
  - `238b_content_moderation_engine_meta.sql`：`content_moderation_logs` 增加**可空** `engine_meta JSONB`（老行与老版本写入保持 NULL）。
  - `239_channel_reasoning_effort_multipliers.sql`：`channel_model_pricing` 与 `channel_account_stats_model_pricing` 增加 `reasoning_effort_multipliers JSONB`，并把旧的 `max_reasoning_effort_multiplier` 回填/迁移；`groups.model_pricing` 中的旧键一并迁移并移除。
- 本仓专有业务功能**无新增**。

### 当前已有功能

- 与 `0.2.5-lingqu.4` 一致：自定义提示词输出回传、`client_type` 调度上报、`gavin2api` 稳定网络别名部署、账号共享/商城/积分/社区、Composite 多供应商分组、异步图片任务与视频工作台等全部保留。

### 验证重点

- 视频生成（Grok 媒体）完成后 usage 应正常入账，不再漏计费。
- SubPilot 侧观察：OpenAI 系（`/v1/responses`、messages、WebSocket）请求结束后租约应立即释放，账号并发同步下降。
- 内池整体被限流时，客户端应收到 503 `upstream_pool_exhausted`，而不是最后一个账号的 429。
- 迁移校验：`content_moderation_logs.engine_meta`、`channel_model_pricing.reasoning_effort_multipliers`、`channel_account_stats_model_pricing.reasoning_effort_multipliers` 三列存在；`groups.model_pricing` 中原先带 `max_reasoning_effort_multiplier` 的条目已迁移为 `reasoning_effort_multipliers`。
- ⚠️ 回滚提示：`239` 会从 `groups.model_pricing` 移除旧键 `max_reasoning_effort_multiplier`。若需回滚到 `0.2.5-lingqu.4`，这些分组的分档倍率将不再被旧代码读取，需手工按 `reasoning_effort_multipliers` 回填为旧键。


## v0.2.5-lingqu.4 - 2026-09-21

### 修复了什么

- **内部测试端点（IQ 测试）在 OpenAI 系账号上提示词丢失**：`Responses` 主路径与 CN 自适应路径（Responses/Anthropic）调用测试 payload 构造函数时未透传调用方提示词，始终发送默认 "hi" —— 表现为糖果题/鹈鹕题发出后模型只回一句招呼语。现全部路径透传 prompt。

### 增加了什么

- 测试端点支持思考强度：请求新增 `reasoning_effort`（low/medium/high），在 OpenAI Responses 路径写入 `reasoning.effort`；请求新增 `max_output_tokens` 支持（跟随既有 `max_tokens` 语义）。
- 供 SubPilot v4.36 智商测试弹窗的"模型 / 思考强度"选择使用。

### 当前已有功能

- 与 `0.2.5-lingqu.3` 一致（自定义提示词输出回传、client_type 调度上报等全部保留）。

### 验证重点

- 对 OpenAI apikey 账号（如 1034 aigateway-pro）发糖果题：应返回题目相关回答而非 "Hi"。
- `reasoning_effort=high` 时 gpt-5 系响应应体现更长思考（延迟/内容变化）。
- 常规探测（空 prompt）行为不变（默认 "hi"、1024 上限）。

## v0.2.5-lingqu.3 - 2026-09-21

### 修复了什么

- 内部测试端点（`/api/v1/internal/subpilot/probe/:id`）的 prompt 参数此前对 Anthropic 账号被忽略（固定发送 "hi"），且响应不携带模型输出文本，无法用于"智商测试"类内容检测。

### 增加了什么

- 内部测试端点支持自定义提示词的完整输出回传：请求新增 `max_tokens`（0=默认 1024），响应新增 `response_text`；Anthropic 路径透传调用方提示词并支持放宽输出上限（SubPilot 智商测试使用 8192，可供糖果题/鹈鹕骑车动画等长输出场景）。
- 供 SubPilot v4.35"智商测试"功能使用：渠道卡片一键运行糖果测试（21/29/其他自动判定）与鹈鹕骑车（生成 2D 动画 HTML 并渲染）。

### 当前已有功能

- 与 `0.2.5-lingqu.2` 一致（含 client_type 调度上报、稳定别名部署等全部保留）。

### 验证重点

- 内部 probe 端点带 prompt + max_tokens 的返回文本完整（糖果题回答可读）。
- 常规探测（无自定义 prompt）行为与之前完全一致（默认 "hi"、1024 上限）。

## v0.2.5-lingqu.2 - 2026-09-18

> 说明：上一版 `0.2.5-lingqu-4904ba07a`（2026-09-17 前后上线，未写入本日志）等效于
> `0.2.5-lingqu.1`；本版按 Runbook 命名规范顺延为 `0.2.5-lingqu.2`。

### 修复了什么

- 无（本版无修复项）。

### 增加了什么

- 调度请求（SubPilot select）新增 `client_type` 字段：网关按既有 User-Agent 机制识别
  Claude Code 客户端后在调度请求中声明 `claude_code`，供 SubPilot 按"账号客户端类型
  标签"分流（仅 CC / 仅普通 / 不限）。调用方为旧版本 SubPilot 时字段被忽略，行为不变。
- 发布工具 `deploy/safe-blue-green-cutover.sh` 新增 `--upstream` 参数，支持按稳定网络
  别名（`gavin2api:8080`）切流并校验别名解析到新容器；此后 Caddyfile 与 SubPilot 的
  upstream 固定为别名，发布不再需要改任何引用（Runbook"生产实例稳定别名"落地）。

### 当前已有功能

- 与 `v0.2.4-lingqu.7` 一致（订阅系列、OAuth/API Key 多账号、SubPilot 调度、精确计费、
  充值订阅、视频工作台、无限画布、管理后台等全部保留）。

### 验证重点

- 候选容器 `/health` 200、日志无 panic/数据库/Redis 连接错误。
- 切流后公网 `api/cdn /health` 连续 200，`/v1/models` 未授权 401。
- SubPilot 委托探测（`SUB2API_BASE_URL=http://gavin2api:8080`）对带
  `probe_as_claude_code=true` 的账号成功。
- SubPilot 调度决策中 CC 请求不再选中"仅普通"标签账号、普通请求不再选中"仅 CC"标签账号。

## v0.2.4-lingqu.7 - 2026-09-14

### 修复了什么

- 修复管理员订阅分配只能选择订阅分组、无法选择具体套餐的问题。
- 修复管理员分配时套餐有效期、日 / 周 / 月额度和权益没有按所选档位保存的问题。
- 修复已有同分组订阅在管理员改选具体档位后仍保留旧套餐快照的问题；改选会在原订阅记录上安全迁移，不改变用户和历史用量归属。
- 修复套餐列表加载失败时仍允许提交模糊分组分配的问题，避免误配。

### 增加了什么

- 管理员分配订阅增加具体套餐选择器、档位价格 / 有效期 / 日周月额度预览，以及套餐名称回显。
- 支持批量分配订阅时传递并校验具体套餐；套餐始终以所属分组为边界，防止跨分组误配。

### 当前已有功能

- 保留 CCMax Claude、Kiro Claude、GPT、Gemini、国模、Grok、GPT Image 和 nano banana 8 个订阅系列及每系列 5 个按月档位。
- 保留人民币月卡售价、美元模型额度、日 / 周 / 月独立限额、订阅与充值分离、图片异步任务和对应模型资源包。
- 保留 OAuth/API Key 多账号管理、SubPilot 调度、精确计费、充值、订阅、视频工作台、无限画布及管理员账号 / 分组 / 套餐管理。

### 验证重点

- 已完成后端套餐快照与跨分组校验、管理员处理器、前端类型检查、前端生产构建和浏览器分配弹窗回归。
- 正式上线继续使用本地 Docker 镜像和安全蓝绿脚本，数据库、Redis、Caddy、SubPilot 不重启。
- 发布后复核并补发嵌入式前端资源，公网管理员订阅分包已确认包含具体套餐选择逻辑；生产应用容器已设置为 `unless-stopped`。

## v0.2.4-lingqu.6 - 2026-09-14

### 修复了什么

- 修复历史订阅套餐币种为空时回退显示美元、并可能按美元计算的问题；订阅售价默认使用人民币，套餐日 / 周 / 月额度仍按 USD 展示和扣减。
- 修复套餐编辑、用户订阅卡片和管理员套餐列表的币种默认不一致问题，避免刷新或重新保存后再次显示 `$`。

### 增加了什么

- 为 GPT Image 和 nano banana 两个生图订阅系列补充每张图片的额度消耗说明，并按档位展示 `$0.08 / $0.06 / $0.05` 与 `$0.15 / $0.13 / $0.12 / $0.10` 的单张额度。
- 将两个生图系列统一为 `GPT Image订阅` 和 `nano banana订阅`，改名后仍能显示正确的生图单张额度。
- 修复用户结算接口遗漏 `for_sale` 状态的问题，避免已上架套餐被错误显示为“暂不可用”。

### 当前已有功能

- 保留 CCMax Claude、Kiro Claude、GPT、Gemini、国模、Grok、GPT Image 和 nano banana 8 个订阅系列及每系列 5 个按月档位。
- 保留人民币月卡售价、美元模型额度、日 / 周 / 月独立限额、订阅与充值分离、图片异步任务和对应模型资源包。
- 保留 OAuth/API Key 多账号管理、SubPilot 调度、精确计费、充值、订阅、视频工作台、无限画布及管理员账号 / 分组管理。

### 验证重点

- 前端订阅卡片、管理员套餐列表和币种工具测试通过；覆盖两个生图系列十个档位及重命名后的系列名称。
- 后端订阅支付金额、空币种 CNY 默认和计划币种校验测试通过。
- 正式上线继续使用本地 Docker 镜像和安全蓝绿脚本，数据库、Redis、Caddy、SubPilot 不重启。

## v0.2.4-lingqu.5 - 2026-09-13

### 修复了什么

- 修复订阅卡片下方重复展示“套餐权益”的问题；通用额度信息不再与上方权益摘要重复出现。
- 修复套餐售价币种与额度币种混用的展示/支付兼容问题；售价按套餐币种显示，额度继续按 USD 展示，人民币套餐在人民币支付通道按原价扣款。

### 增加了什么

- 增加按产品系列和档位区分的套餐权益摘要文案，让 Basic、Plus、Standard、Pro、Ultra 的适用场景和使用价值清晰可辨。
- 补齐订阅目录商业化文案迁移，移除价格/市场价式描述，并从正式国模订阅权益中移除 Qwen。

### 当前已有功能

- 保留 CCMax Claude、Kiro Claude、GPT、Gemini、国模、Grok、GPT Image 2.5 和香蕉生图 8 个订阅系列及每系列 5 个按月档位。
- 保留日限额、周限额、月限额独立控制，订阅与充值分离，售价使用人民币、模型额度使用美元的展示约定。
- 保留 OAuth/API Key 多账号管理、SubPilot 调度、精确计费、充值、订阅、异步图片任务、视频工作台、无限画布及管理员账号/分组管理。

### 验证重点

- 前端订阅卡片、用户支付页、管理员套餐编辑测试通过（38 tests）；国际化完整性测试通过（3 tests）。
- 后端订阅支付金额测试通过；TypeScript 类型检查、生产前端构建和 ESLint 检查通过（0 errors，3 个既有 warning）。
- 正式上线继续使用本地 Docker 镜像和安全蓝绿脚本，数据库、Redis、Caddy、SubPilot 不重启。

## v0.2.4-lingqu.4 - 2026-09-13

### 修复了什么

- 修复订阅套餐把资源分组与用户商品混用的问题；用户侧现在只展示正式套餐，不再把每个档位当成普通分组。
- 修复套餐日、周、月额度展示与扣减链路，套餐额度按购买时快照独立限制，避免共享分组额度互相影响。
- 下架此前没有用户、Key 或用量记录的临时测试订阅配置；保留已有普通分组和账号数据。

### 增加了什么

- 增加 8 个订阅系列、40 个按月档位：CCMax Claude、Kiro Claude、GPT、Gemini、国模、Grok、GPT Image 2.5 和香蕉生图。
- 增加 GPT Image 2.5 与香蕉生图的按张数阶梯价格，以及所有系列的日限额、周限额、月限额。
- 增加订阅目录幂等迁移和误配测试分组的安全软删除迁移。

### 当前已有功能

- 保留 OAuth/API Key 多账号管理、SubPilot 调度、精确计费、充值、订阅、异步图片任务、视频工作台、无限画布及管理员账号/分组管理。
- 保留 GPT Image 2.5、Claude、GPT、Gemini、Grok、国产模型及 Composite 等现有接入能力。

### 验证重点

- 订阅目录迁移在生产数据库结构上以事务演练通过：8 个资源组、40 个套餐，失败自动回滚。
- 后端服务、处理器、仓储、路由定向测试通过；订阅卡片和支付页面测试通过。
- 正式上线使用本地 Docker 镜像和安全蓝绿脚本，数据库、Redis、Caddy、SubPilot 不重启。

## v0.2.4-lingqu.2 - 2026-09-12

### 修复了什么

- 修复超级管理员侧边栏遗漏“账号管理”入口的问题；恢复后可直接进入 `/admin/accounts` 管理上游 AI 账号。
- 补齐同样已注册路由但未展示在侧边栏的“视频账号配置”入口。

### 增加了什么

- 无新增功能，本次为管理员导航修复版本。

### 当前已有功能

- 保留 v0.2.4-lingqu.1 的模型接入、账号管理、分组管理、订阅/充值、图片与视频能力。
- 管理员菜单现在与已注册的管理员页面路由保持对应，账号管理和视频账号配置均可从左侧进入。

## v0.2.4-lingqu.1 - 2026-09-12

### 修复了什么

- 修复登录/注册链路的本地回归问题，补强邀请码并发注册的一次性占用，避免同一邀请码创建多个账号。
- 修复管理员分组创建请求无响应、账号配置弹窗国产协议字段异常和国产供应商模型候选列表错误回落到 Claude 列表的问题。
- 修复插件安装在 Windows 下重复关闭 ZIP 句柄导致安装失败的问题，以及 OpenAI Responses 压缩回退重复重试和模型不存在错误分类问题。
- 修复 OpenAI 运行时模型映射缓存不会随运行时设置版本失效的问题，并统一计费倍率应用路径。

### 增加了什么

- 增加 GPT、Claude、Gemini、Kimi、智谱、DeepSeek、Qwen 等模型品牌素材与新的首页/登录注册视觉布局。
- 增加 GPT CCMax/Kiro 订阅目录、订阅权益与优惠码相关数据结构、迁移和用户侧订阅/充值页面能力。
- 增加 GPT Image 2.5、视频工作台下游接口说明和无限画布图像接口兼容调整。

### 当前已有功能

- OAuth 与 API Key 多账号管理，支持账号级并发限制、健康状态管理和 SubPilot 智能调度。
- OpenAI（含 GPT Image 2.5）、Anthropic、Gemini、Grok、Kimi、智谱、DeepSeek、MiniMax、Antigravity 等平台接入，以及 Composite 多供应商分组。
- API Key 分发、精确计费、速率限制、用户/账号并发控制、管理后台、渠道监控、用量统计和支付充值。
- 用户订阅与充值分离页面、订阅权益、优惠码、异步图片任务、视频工作台、无限画布和 CDN/API 双域名访问。

### 验证重点

- `go test -tags=unit ./internal/service -count=1` 通过。
- 前端 ESLint、TypeScript 类型检查和生产构建通过；lint 仅保留 3 个 warning，无 error。
- 远端 `lingqu` SSH 认证未通过，本版本按本地镜像蓝绿发布流程处理，远端同步需在认证恢复后补做。
- 正式上线仍以本地 Docker 镜像构建、服务器候选容器健康、公网检查、Caddy 平滑切换和依赖容器未变化全部通过为准。

## v0.2.1-lingqu.1 - 2026-09-06

### 修复了什么

- 综合合并官方 Sub2API v0.2.1/main 的网关、计费、账号调度、图片回填和 OpenAI Responses 兼容性修复，同时保留 Lingqu 的 SubPilot 重试预算、利润控制、渠道池和 XiaoAPI 定制。
- 修复前端账号编辑时上游请求 ID 写回与本地提交锁、CN API 默认地址兼容逻辑的合并回归，保留 Grok 等非 CN 平台的原有默认配置。
- 补齐上游数据库迁移、Ent 运行时索引和前端渠道/分组配置序列化，避免新字段与现有本地字段冲突。

### 增加了什么

- 支持 GPT-6 Astra（`gpt-6`、`gpt-6-astra`）和 GPT-5.6 Sol/Terra/Luna 模型别名及能力识别。
- 增加 Codex 模型清单与账号投影、reasoning effort 乘数、渠道最大 reasoning effort、上游请求 ID、加密内容 lineage、OpenCode 会话和图片 base64 回填能力。
- 增加官方 v0.2.1 对应的数据库迁移、后台配置界面、请求追踪字段及相关回归测试。

### 当前已有功能

- OAuth 与 API Key 多账号管理，支持账号级并发限制、健康状态管理和 SubPilot 智能调度。
- OpenAI（含 GPT-6 Astra/GPT-5.6）、Anthropic（含 Fable 5.1）、Gemini、Grok、Kimi、智谱、DeepSeek、Antigravity 等平台接入，以及 Composite 多供应商分组。
- API Key 分发、精确计费、速率限制、用户/账号并发控制、管理后台、渠道监控、用量统计和支付充值。
- 异步图片任务、视频工作台、视频上游价格同步与阿里云 OSS 持久化、无限画布和 CDN/API 双域名访问。

### 验证重点

- 后端 `go test ./...` 通过；主前端 TypeScript 类型检查通过；受影响的账号、渠道、分组和上游请求 ID 测试通过。
- 主前端生产构建通过。全量前端套件仍有 14 个文件、24 个既有环境/断言失败，集中在未改动的首页、支付、注册和本地化测试，未作为本版本通过项隐瞒。
- 本条目仅记录本地合并和发布准备；正式上线仍必须按 Runbook 完成本地 Docker 镜像摘要、服务器上传、候选容器健康、公网检查和回滚点核对。

## v0.2.0-lingqu.2 - 2026-09-03

### 修复了什么

- 修复 SubPilot 切号重试会让每个新账号重新获得完整超时的问题；现在一次请求的总重试预算在切号、并发槽等待和 OpenAI 首 token 阶段共享且只能收紧。
- 修复 WebSocket 首轮凭证成功后仍携带旧连接级预算的问题；首轮接入完成后清除连接级预算，避免影响后续独立的 `response.create` 请求。
- 兼容旧版 SubPilot 未返回剩余预算的响应，未提供预算时保持原有超时行为。

### 增加了什么

- SubPilot 选择响应增加剩余重试预算元数据，并在 Gavin2API 内统一传播到请求上下文。
- 增加预算上限、预算耗尽停止切号、槽位等待上限、首 token 上限和 WebSocket 预算生命周期的回归测试。
- 无其他独立业务功能新增；本版本专注于慢请求故障转移和超时一致性。

### 当前已有功能

- OAuth 与 API Key 多账号管理，支持账号级并发限制、健康状态管理和 SubPilot 智能调度。
- OpenAI、Anthropic（含 Fable 5.1）、Gemini、Grok、Kimi、智谱、DeepSeek、Antigravity 等平台接入，以及 Composite 多供应商分组。
- API Key 分发、精确计费、速率限制、用户/账号并发控制、管理后台、渠道监控、用量统计和支付充值。
- 异步图片任务、视频工作台、视频上游价格同步与阿里云 OSS 持久化、无限画布和 CDN/API 双域名访问。

### 验证重点

- Gavin2API `go test ./internal/service`、`go test ./internal/handler` 及 SubPilot `go test ./...` 通过。
- 正式发布必须由本标签触发 GitHub Actions，使用成功 Actions 生成的 GHCR 镜像；部署后再执行容器、内部 `/health`、公网健康和关键 API 冒烟检查。
- 发布范围仅替换 Gavin2API 应用容器；PostgreSQL、Redis、Caddy、SubPilot、Docker 卷、网络和凭据保持不变。

## v0.2.0-lingqu.1 - 2026-09-02

### 修复了什么

- 合并官方 Sub2API v0.2.0 的上游修复和稳定性改进，并保留现有 Lingqu AI、SubPilot、视频与无限画布定制能力。
- 修复 Claude Fable 5.1 账号协议适配，确保 Fable 5.1 模型可以沿用现有账号调度、计费和健康检查链路。

### 增加了什么

- 支持 Claude Fable 5.1 的模型映射、请求转发和能力识别。
- 同步官方 v0.2.0 的模型目录、账号限制、用量字段及 OpenAI Responses/Compact/WebSocket 兼容性更新。
- 无其他独立业务功能新增；本版本重点是官方版本合并和 Fable 5.1 兼容。

### 当前已有功能

- OAuth 与 API Key 多账号管理，支持账号级并发限制、健康状态管理和 SubPilot 智能调度。
- OpenAI、Anthropic（含 Fable 5.1）、Gemini、Grok、Kimi、智谱、DeepSeek、Antigravity 等平台接入，以及 Composite 多供应商分组。
- API Key 分发、精确计费、速率限制、用户/账号并发控制、管理后台、渠道监控、用量统计和支付充值。
- 异步图片任务、视频工作台、视频上游价格同步与阿里云 OSS 持久化、无限画布和 CDN/API 双域名访问。

### 验证重点

- 后端 `go test ./...`、主前端 TypeScript 类型检查和 Docker 生产镜像构建通过。
- 正式部署使用本地构建镜像进行蓝绿预热；确认候选健康、内部接口和公网 API/CDN 检查通过后再切换 Caddy，数据库、Redis、Caddy 和 SubPilot 保持原容器不变。

## v0.1.186-lingqu.3 - 2026-09-01

### 修复了什么

- 修复管理员批量删除账号时并发执行多个删除事务，导致出现“仅 1 个成功、其余失败”的问题；现在逐项执行，单个账号失败不会阻断后续账号。
- 修复阿里云 OSS 视频持久化配置误用数据库备份 S3 配置的风险，视频存储改为独立的阿里云 OSS 配置和原生 SDK。
- 批量删除失败现在记录账号 ID、根账号 ID 和具体错误，管理界面保留失败账号并显示首个失败原因。

### 增加了什么

- 系统设置支持独立配置阿里云 OSS 的 Endpoint、Region、Bucket、AccessKey ID、AccessKey Secret、对象前缀及启用用户。
- 视频任务在创建时记录 OSS 使用策略；已选择 OSS 的视频不参与本地定期清理，并继续通过鉴权接口访问。
- 无新增其他独立业务功能。

### 当前已有功能

- OAuth 与 API Key 多账号管理，支持账号级并发限制、健康状态管理和安全的批量操作。
- SubPilot 智能调度集成，支持成本优先、稳定优先和综合调度，并支持粘性会话与故障转移。
- API Key 分发、精确计费、速率限制和用户/账号并发控制。
- OpenAI、Anthropic、Gemini、Grok、Kimi、智谱、DeepSeek、Antigravity 等平台接入，以及 Composite 多供应商分组。
- 管理后台、渠道监控、用量统计、支付充值、异步图片任务、视频工作台、阿里云 OSS 视频持久化和无限画布。

### 验证重点

- 后端账号批量删除定向测试通过，覆盖串行执行、单项失败后继续、影子账号联动和请求取消场景。
- 后端测试、主前端类型检查、Lint 和生产构建通过。
- 正式部署依照 Runbook 使用本地构建镜像进行蓝绿预热，确认健康后平滑切换 Caddy；不重启数据库、Redis、Caddy 或 SubPilot。
- 生产实录：镜像 `local/gavin2api:0.1.186-lingqu.3-3953d796`（`sha256:ed6c5ae6...668b710`）已切换，API/CDN `/health` 连续验证为 `200`，未授权 `/v1/models` 为 `401`。
- 事故注记：首次 Caddy reload 读到既有单文件 bind mount 的旧 inode，短暂产生 `502`；已立即回滚并确认公网恢复后，改用 Caddy 管理 API 加载已校验配置完成切换。详见 `docs/RELEASE_INCIDENT_20260901_CN.md`。

## v0.1.186-lingqu.2 - 2026-09-01

### 修复了什么

- 修复生成视频只能依赖上游临时文件保存，历史任务可能因定期清理或上游回收而失效的问题。
- 优化无限画布文本生成配置，渠道和模型选择器改为同排显示，较长模型名自动截断。
- 合并官方 Sub2API `v0.1.184` 的上游修复，并与现有 SubPilot 租约、会话和计费用量字段兼容。
- 修复原生 OpenAI Responses v2 请求的账号能力选择，以及 WebSocket 内容安全命中后会话屏蔽标记不能及时写入的问题。

### 增加了什么

- 系统设置新增独立的阿里云 OSS 视频持久化配置，使用阿里云 OSS 原生 SDK，不复用数据库备份的 S3 配置。
- 支持按用户勾选视频 OSS 使用范围；新任务会记录当时的存储策略，启用 OSS 的视频不再进入本地定期删除流程。
- 视频历史和下载接口继续通过平台鉴权访问已持久化的成品文件，并提供 OSS 连通性测试。
- 接入官方新增的用量字段、账户限制、上游模型目录同步、OpenAI Responses/Compact 与 WebSocket 兼容性改进。
- 无新增独立业务功能；本版本主要是官方合并与稳定性更新。

### 当前已有功能

- OAuth 与 API Key 多账号管理，支持账号级并发限制和健康状态管理。
- SubPilot 智能调度集成，支持成本优先、稳定优先和综合调度，并支持粘性会话与故障转移。
- API Key 分发、精确计费、速率限制和用户/账号并发控制。
- OpenAI、Anthropic、Gemini、Grok、Kimi、智谱、DeepSeek、Antigravity 等平台接入，以及 Composite 多供应商分组。
- 管理后台、渠道监控、用量统计、支付充值、异步图片任务、视频工作台、视频 OSS 持久化和无限画布。

### 验证重点

- 视频 OSS 配置、用户选择、任务持久化和下载链路测试通过；嵌入式前端类型检查和生产构建通过。
- 后端 `go test ./...`、主前端类型检查、Lint 和管理后台定向测试通过。
- 正式部署依照 Runbook 使用本地构建镜像进行蓝绿预热，确认健康后平滑切换 Caddy；不重启数据库、Redis、Caddy 或 SubPilot。

## v0.1.186-lingqu.1 - 2026-09-01

### 修复了什么

- 修复无限画布文本节点在共享模型字段残留生图模型时可能选错渠道的问题。
- 修复同一 OpenAI 分组存在多个 Key 时重复显示分组的问题。
- 修复系统托管模式下无有效文本模型时静默回退到默认模型的问题。

### 增加了什么

- 文本创作桥接现在按 OpenAI 分组读取并展示各分组实际返回的 `/v1/models` 模型列表。
- 视频账号支持独立售价加价倍率，可按账号保存并用于视频模型售价同步。
- 发布 Runbook 增加本地构建、镜像上传、蓝绿预热、Caddy 平滑切换和数据库/依赖保护规则。

### 当前已有功能

- OAuth 与 API Key 多账号管理，支持账号级并发限制和健康状态管理。
- SubPilot 智能调度集成，支持成本优先、稳定优先和综合调度，并支持粘性会话与故障转移。
- API Key 分发、精确计费、速率限制和用户/账号并发控制。
- OpenAI、Anthropic、Gemini、Grok、Kimi、智谱、DeepSeek、Antigravity 等平台接入，以及 Composite 多供应商分组。
- 管理后台、渠道监控、用量统计、支付充值、异步图片任务、视频工作台和无限画布。

### 验证重点

- 文本 Key 访问控制测试、主前端类型检查、画布类型检查和嵌入式前端生产构建通过。
- 发布流程明确禁止数据库、Redis、Caddy 和 SubPilot 的无必要重启，失败时优先回切旧应用容器。

## v0.1.186 - 2026-08-31

### 修复了什么

- 修复无限画布反推提示词可能沿用共享生图模型字段，导致文本请求错误使用生图渠道或 Key 的问题。
- 修复系统托管模式下缺少文本能力模型时静默回退到默认模型的问题，避免请求被路由到错误渠道。

### 增加了什么

- 增加当前用户可用 OpenAI 文本 Key 的独立桥接与渠道展示，普通文本分组优先于生图分组。
- 更新无限画布生产资源，文本生成会明确使用系统注入的文本渠道，用户仍不能填写接口地址或 API Key。

### 当前已有功能

- OAuth 与 API Key 多账号管理，支持账号级并发限制和健康状态管理。
- SubPilot 智能调度集成，支持成本优先、稳定优先和综合调度，并支持粘性会话与故障转移。
- API Key 分发、精确计费、速率限制和用户/账号并发控制。
- OpenAI、Anthropic、Gemini、Grok、Kimi、智谱、DeepSeek、Antigravity 等平台接入，以及 Composite 多供应商分组。
- 管理后台、渠道监控、用量统计、支付充值、异步图片任务、视频工作台和无限画布。

### 验证重点

- 文本 Key 访问控制测试、宿主前端类型检查、画布类型检查全部通过。
- 画布和主站生产构建通过；生产部署只替换网关应用容器，不触碰数据库、Redis 或持久化数据卷。

## v0.1.185 - 2026-08-31

### 修复了什么

- 修复 pnpm 9 执行独立 `embedded/infinite-canvas` 项目时因 workspace 配置缺少 `packages` 字段而导致正式发布前端构建失败的问题。
- 延续并包含 v0.1.184 中已完成的 SubPilot 租约释放修复，确保 OpenAI 成功请求和内容策略拒绝都不会长期占用调度租约。

### 增加了什么

- 无新增业务功能。
- 为独立前端子项目补充明确的 workspace 根包声明，并以 pnpm 9 完成安装和生产构建回归验证。

### 当前已有功能

- OAuth 与 API Key 多账号管理，支持账号级并发限制和健康状态管理。
- SubPilot 智能调度集成，支持成本优先、稳定优先和综合调度，并支持粘性会话与故障转移。
- API Key 分发、精确计费、速率限制和用户/账号并发控制。
- OpenAI、Anthropic、Gemini、Grok、Kimi、智谱、DeepSeek、Antigravity 等平台接入，以及 Composite 多供应商分组。
- 管理后台、渠道监控、用量统计、支付充值、异步图片任务和视频工作台。

### 验证重点

- GitHub Actions 的后端测试、前端测试、类型检查、Lint 和前端生产构建全部通过后才部署。
- 生产部署仅替换网关应用容器，保留数据库、Redis、Caddy、SubPilot 网络和数据卷不变。

> v0.1.184 发布尝试因前端 CI 构建配置错误失败，未生成可发布镜像，也未部署生产；本条目记录该问题在 v0.1.185 中的修复。

## v0.1.184 - 2026-08-30

### 修复了什么

- 修复 OpenAI 请求成功后只释放 Sub2API Redis 并发槽、未及时释放 SubPilot 调度租约的问题。此前租约会继续占用最长 60 秒，导致 OAuth 账号在 SubPilot 中被误判为并发已满，成本优先模式因而绕过更便宜且健康的 OAuth 账号。
- 修复内容策略拒绝不计入账号健康时遗漏释放 SubPilot 租约的问题。现在该类请求仍不会污染账号健康分，但会立即归还并发租约。
- 修复正式发布工作流的 Go 版本门禁与 `backend/go.mod` 不一致的问题，后端测试和发布构建统一校验 Go 1.27.0。
- 修复账号创建弹窗在分组长上下文阶梯定价全部开启时仍显示冗余账号开关、且 WebSocket 模式测试标识丢失的问题。
- 修复主前端 ESLint 误扫描独立的 `embedded/infinite-canvas` 子项目导致发布 CI 被无关规则错误阻断的问题。

### 增加了什么

- 无新增业务功能。本版本专注于并发租约一致性和成本优先调度恢复。
- 增加 OpenAI 成功回报释放租约、内容策略失败释放租约的集成回归测试。
- 增加发布日志强制规范，后续每次发布都必须记录修复、新增和当前已有功能。

### 当前已有功能

- OAuth 与 API Key 多账号管理，支持账号级并发限制和健康状态管理。
- SubPilot 智能调度集成，支持成本优先、稳定优先和综合调度，并支持粘性会话与故障转移。
- API Key 分发、精确计费、速率限制和用户/账号并发控制。
- OpenAI、Anthropic、Gemini、Grok、Kimi、智谱、DeepSeek、Antigravity 等平台接入，以及 Composite 多供应商分组。
- 管理后台、渠道监控、用量统计、支付充值、异步图片任务和视频工作台。

### 验证重点

- OpenAI 请求结束后，Sub2API 显示的账号并发与 SubPilot 内部租约应同步下降。
- 成本优先模式在健康门槛内应优先选择成本更低的可用账号，不应因过期租约持续调度高成本账号。
- 内容策略拒绝不降低账号健康度，但必须即时释放对应租约。
