# 前端独立发布与回滚

适用于启用 `-tags embed` 的 Gavin2API。前端升级只切换只读挂载目录中的版本指针。正在返回的 HTML 和静态文件继续使用请求开始时选中的版本。网关 API、SSE 和 WebSocket 绕过前端版本选择。脚本不会改动调度、计费、数据库和反向代理。

## 首次接入

1. 先在宿主机建立专用持久目录，如 `/opt/gavin2api/frontend`，仅允许发布账号写入，应用账号可读、可进入。目录和子目录必须支持硬链接与原子重命名。不可放密钥或用户文件。
2. 用后端平滑升级流程让每个新实例只读挂载整个目录，设置 `GAVIN_FRONTEND_ROOT` 为容器内的绝对路径。严禁只挂载 `current.json`。后端确认支持本协议后才可独立发布前端。
3. 未配置时继续使用内嵌页面。新挂载目录尚无版本指针时，首页响应头应同时含 `X-Gavin-Frontend-ABI: 1`、`X-Gavin-Frontend: embedded` 和 `X-Gavin-Frontend-Root: mounted`。看到 `unavailable` 或缺少挂载标识须先排查目录、权限、配置或清单。
4. 首次独立发布先将与当前内嵌页面相同的原始构建产物作为基线包激活。这样将来升级后端内嵌资源时，旧页面仍可读取懒加载的旧资源。回滚到 `embedded` 使用该实例编译时的内嵌页面。
5. 只使用可信的发布账号、构建环境和传输渠道。下列 Compose 片段仅表示应用服务的增量配置，保留既有挂载和环境变量。首次接入涉及实际生产配置时仍必须执行工作区及后端发布标准。

```yaml
environment:
  GAVIN_FRONTEND_ROOT: /opt/gavin2api/frontend
volumes:
  - /opt/gavin2api/frontend:/opt/gavin2api/frontend:ro
```

## 打包

在项目根目录使用干净的构建目录、锁文件及 Python 3.8+ 标准库。每个不同版本使用新 ID，首字符须为字母或数字，允许字母、数字、点、下划线及短横线，最多 96 个字符。不要将生产凭据放入 Vite 环境变量、公开的 JSON 或 ZIP 文件。打包限制只检查路径、格式、大小、入口和完整性，无法识别任意文件内的秘密。

```sh
pnpm --dir frontend install --frozen-lockfile
pnpm --dir frontend run build
python3 deploy/frontend_release.py pack --dist backend/internal/web/dist \
  --version ui-20261223-01 --out /tmp/ui-20261223-01.zip
```

保留打包命令输出的 SHA-256，在可信通道单独传入宿主机。校验值取自构建端。将 ZIP 传至宿主机发布暂存区，保持版本目录独立。包中只应有 `manifest.json` 和 `public/` 下的公开静态文件。入口引用须符合当前 Vite 哈希文件命名。拒绝路径穿越、链接、重复条目、同路径不同内容的哈希资源和不支持的协议版本。

## 验证、激活与回滚

从宿主机项目根目录执行。将示例源站地址替换为当前应用实际的本地端口，将公网地址换成真实业务域名。每个涉及的应用实例和公网入口各传一次 `--url`，不加路径、账号或查询参数。多台宿主机需先确保所有实例共享同一版本目录和发布锁。本工具只负责同一文件系统内的原子切换。

```sh
ROOT=/opt/gavin2api/frontend
LOCAL=http://127.0.0.1:8080
PUBLIC=https://app.example.com
python3 deploy/frontend_release.py verify --root "$ROOT" --url "$LOCAL" --url "$PUBLIC"
python3 deploy/frontend_release.py activate --root "$ROOT" --url "$LOCAL" --url "$PUBLIC" \
  --bundle /tmp/ui-20261223-01.zip --sha256 "${BUILD_SHA256:?provide build hash}"
```

`activate` 先验证当前实例和版本，再检查 ZIP、清单及全部文件的哈希，落入 `releases/<版本>/public/`。已安装的相同版本会校验复用。随后原子替换 `current.json`，逐个验证实际 HTTP 首页版本、动态站点配置、缓存策略及 HTML 引用的脚本和样式内容。外部版本入口文件逐一校验哈希。仅状态码 200 不足以通过。CDN 必须透传版本头、动态 HTML 和入口资源原文。重定向或入口内容被边缘改写都会使验证失败。

切换后验证失败将恢复原指针并复查，命令以非零状态退出。若复查也失败，立即停止后续发布并按发布标准处置。若发布进程在确认前被强杀，应立即重跑发布命令以恢复指针。即使无人操作，后端也会在临时指针到期后回到上一版，临时窗口最多 300 秒。下次变更命令会恢复并复验被中断的指针，报告失败后需重新执行目标操作。

手动回滚也会校验目标版本和切换后的 HTTP 内容。出现运行期交互异常时执行下列命令。

```sh
python3 deploy/frontend_release.py rollback --root "$ROOT" --url "$LOCAL" --url "$PUBLIC"
```

## 兼容与验收

- 同一发布窗口内串行执行后端和前端变更。前端协议 ABI 1 只标记静态资源与动态配置协议。独立发布时必须确认页面兼容当前及回滚后端的接口、鉴权和字段语义。接口变更先发布兼容新旧客户端的后端，确认后再发前端。
- HTML 使用每次请求的 CSP nonce 和运行时站点设置。已有的 `data/public` 独立工作台覆盖规则保持有效，避免与发布包资源重名。
- 旧版 Vite 哈希资源通过 `immutable/` 的硬链接按需继续提供。发布脚本不会自动清理版本或历史资源。保留回滚点，并在清理前确认没有存量客户端依赖对应文件。未带哈希的同名文件必须向后兼容。
- HTTP 入口验证不能覆盖浏览器脚本执行、全部懒加载页面及业务接口。发布前后都需验证登录、控制台、代表性业务页面刷新和旧页面切换，检查控制台的 CSP、404 和动态导入错误。独立前端发布无需修改代理或重启应用。
- 在含真实构建产物的本地环境，可从 `backend` 目录运行集成测试。测试只监听本机临时端口，覆盖真实包激活、历史资源、错误内容自动回滚和手动回滚。

```sh
TEST_FULL_FRONTEND_RELEASE=1 go test -count=1 -tags embed ./internal/web
```
