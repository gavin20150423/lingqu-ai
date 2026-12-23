# Gavin2API 正式发布手册

本手册适用于 `gavin20150423/lingqu-ai` 的后续发布。每次发布前先确认本次授权、目标主机、应用和改动范围。当前标准取代旧的双容器切流、临时改 Caddy、远端增量构建和 DNS 别名轮转操作。历史事故见 [发布事故记录](RELEASE_INCIDENT_20260901_CN.md)。上层工作区的代理硬性规则仍须全部遵守。

## 1. 选择发布入口

| 本批唯一改动 | 必须使用的入口 | 回退方式 |
| --- | --- | --- |
| 已批准并已入库的渠道、计价和内置调度配置 | 容器内 `/app/gavin-release reload`，见[配置热更新](CONFIG_RELOAD_CN.md) | 校验失败拒绝提交快照。若已将业务配置写错，先在后台恢复已批准的旧值，再重载 |
| 仅网页，兼容当前和上个后端 | [前端版本包与激活](FRONTEND_RELEASE_CN.md)，使用 `deploy/frontend_release.py` | 验证失败恢复原指针，保留历史哈希资源 |
| 兼容现有环境、数据和网页的 Go 后端 | 宿主机运行 `deploy/release.py upgrade` | 试运行失败或超时自动撤回。确认完成后使用同一脚本的 `rollback` |
| 首次安装管理器、迁移变化、运行时或主进程变化、密钥、网络、反向代理、数据库连接、挂载或 Pilot 模式变化 | 单独变更单和独立演练。普通升级到此停止 | 按经评审的备份、兼容性和恢复方案执行 |

同一时间只允许一个发布者。前后端脚本共用前端宿主目录的 `.publish.lock`。禁止同批修改配置文件、审批价格、部署前端与后端，禁止手动修改指针、工作进程套接字或直接发送 `begin`、`confirm` 等底层命令跳过验收。需要联动时先发兼容旧网页的后端，验收后再发前端。回退顺序相反。

## 2. 生产实例稳定别名（强制）

- 确认实际 Compose 文件、服务名、容器 ID、启动时间、挂载、入口进程、生产网络和对外路由。唯一活动应用容器持有 `gavin2api`。Caddy upstream 和 SubPilot 的 `SUB2API_BASE_URL` 都应指向 `gavin2api:8080`。核对代理实际运行配置，不能只看宿主机文本。禁止双别名轮转、先停后起、修改旧容器、临时换端口和使用旧蓝绿脚本。
- 备份 Compose、运行配置、前后端指针、镜像标识、挂载关系和数据库恢复点。备份使用限权目录和时间戳，日志中不得出现凭据。记录 PostgreSQL、Redis、Caddy、SubPilot 和应用容器的 ID、启动时间、重启次数与健康基线。发布期间不得重建或清空依赖、网络、卷或用户数据。
- 普通升级全程保持现有容器和代理不动。若代理必须变更，退出普通发布流程。先确认生效 Compose、代理服务名和容器、挂载关系和容器实际读取的文件，时间戳备份并验证候选。单文件 bind mount 严禁用原子替换后只 reload。inode 可能变化时只用实际 Compose 对所属代理执行 `--no-deps --force-recreate <proxy-service>`。应用后和回滚后都要在运行容器内核验配置、运行态 upstream、主机上游和所有公网域名及路由的状态与内容。出现 502、503、连接失败、旧配置残留或意外重启，停止实验并恢复已知正常备份，必要时按上述方式重建代理后复查。不得执行宽泛的 Compose up。

## 3. 首次接入前置条件

旧进程没有继承监听套接字和排空协议。**首次接入必须单独安排**。不允许把正在服务的旧容器直接重启为受管模式。先在隔离环境用与线上匹配的数据库结构、脱敏配置、调度和计费路径演练。空库须先核实历史订阅数据前提，例如迁移 239 依赖八个来源分组及已关联的账号，禁止在生产灌演示数据、跳过迁移或改历史校验和。

对老实例须先有经过验证的独立入口承接新请求，能确认旧连接、后台任务和结算自然结束，并能证明 Pilot 独占权可交接。旧实例不具备观测或交接能力时停止迁移，另行评审首次接入方案。禁止为达到升级目的中断请求。一次性安装完成后，普通兼容升级无需再准备两套长期运行的应用容器。

下列仅为应用服务需要的增量配置示意，应合并进实测的启动配置并保留原有数据目录和所有必要挂载。提前创建持久目录。宿主发布账号独占写权限，容器服务 UID 1000 对两个只读目录具有读和遍历权限，后端目录必须可执行。确保持久的 `/app/data` 可写，不要把它和版本目录嵌套。运行时使用 Dockerfile 默认入口和默认 CMD。显式校对 SERVER_HOST、SERVER_PORT 和服务配置，防止意外扩大监听范围。

```yaml
environment:
  GAVIN_MANAGED_RELEASE: "1"
  GAVIN_FRONTEND_ROOT: /opt/gavin2api/frontend
  SERVER_HOST: 0.0.0.0
  SERVER_PORT: "8080"
volumes:
  - /opt/gavin2api/releases:/app/releases:ro
  - /opt/gavin2api/frontend:/opt/gavin2api/frontend:ro
```

管理器保留公共 TCP 监听描述符，应用进程直接处理流量。管理接口仅在容器内通过私有 Unix 套接字提供，禁止映射到公网。首次接入后运行 `docker exec "$APP" /app/gavin-release status`，核实版本和调度就绪。按[前端手册](FRONTEND_RELEASE_CN.md)先把当前嵌入页面的相同产物激活为独立基线。没有受管进程、独立基线、上个可恢复版本或匹配的只读挂载时不得继续升级。首次升级的回滚点为当前镜像内的 `embedded`。

## 4. 构建与候选审查

只从本地干净的 main 提交构建。检查远端可访问的 main 进度，禁止覆盖未知新提交。远端认证失败单独报告，不能据此改用 GHCR、GitHub Actions 或不确定的旧代码。同步和生产发布须分别验证。核对提交、版本清单和本次所有改动，排除本地密钥、日志、数据库和私有部署数据。确认两代并存的内存、连接池、文件描述符与磁盘余量足够。数据库、Redis 键、消息格式、去重和结算逻辑须前后兼容。不得放宽已有计费和调度回归门禁。

在项目根目录执行。提前设置真实版本 VERSION，限制本地构建与测试最多两核。Linux 交接测试需在 Linux 中执行。

```bash
set -euo pipefail
test "$(git branch --show-current)" = main
test -z "$(git status --porcelain)"
git diff --check
export GOMAXPROCS=2
COMMIT=$(git rev-parse --short=9 HEAD)
IMAGE="local/gavin2api:${VERSION:?}-$COMMIT"
(cd backend && go test -p 2 ./cmd/gavin-release ./internal/livehandoff ./internal/release && go test -p 2 -tags embed ./internal/web)
python3 -B deploy/tests/test_release.py
make test-backend
pnpm --dir frontend run lint:check
pnpm --dir frontend run typecheck
pnpm --dir frontend run build
docker build --platform linux/amd64 --build-arg VERSION="$VERSION" --build-arg COMMIT="$COMMIT" -t "$IMAGE" .
docker image inspect --format '{{.Id}}' "$IMAGE"
docker save "$IMAGE" | gzip > "gavin2api-$VERSION-$COMMIT.tar.gz"
sha256sum "gavin2api-$VERSION-$COMMIT.tar.gz"
```

从本地上传镜像包和同一提交的发布工具，服务器端先核对可信通道传来的 SHA-256 后再 `docker load`。使用构建端记录的完整镜像 ID。禁止上传裸程序、远端构建、用旧容器 create/cp/commit 拼装镜像。脚本从核准镜像以只读、禁网方式提取应用，并按内容摘要安装在独立目录。入口、管理器、资源、系统包和数据库客户端需匹配。启动前比较内嵌 SQL 全集指纹和协议版本，普通候选不重复迁移。指纹相同仍须审查程序层的数据兼容性。

## 5. 一键升级和回退

宿主机需 Linux、Docker CLI、Python 3.8 及以上，两个脚本放在同一目录。按实际环境设置 APP、IMAGE、IMAGE_ID、LOCAL、PUBLIC。LOCAL 必须是直连应用的回环地址，PUBLIC 使用真实 HTTPS 域名。为每个受影响的公网入口追加一次 `--url`，只填写站点根地址。检查公网和内网路由确实提供前端及 API，确认鉴权失败限流余量。示例为 Bash。

```bash
set -euo pipefail
args=(--container "${APP:?}" --root /opt/gavin2api/releases --frontend-root /opt/gavin2api/frontend
      --url "${LOCAL:?}" --url "${PUBLIC:?}")
docker exec "$APP" /app/gavin-release status
python3 deploy/release.py upgrade "${args[@]}" --image "${IMAGE:?}" --image-id "${IMAGE_ID:?}"
docker exec "$APP" /app/gavin-release status
```

需要撤销已确认版本时，在同一受控环境重新核对 previous 指向的版本与前端兼容，再执行 `python3 deploy/release.py rollback "${args[@]}"`。回退同样必须通过验收。保留当前和上一个可用程序、管理器镜像、前端历史引用和备份，不得手工清理仍在使用的版本。

1. 候选先在本机探活，保持不接公网请求、不抢占 Pilot、不领受保护的收费任务。旧版先停领新任务。独占调度必须等旧版自然空闲，再暂停接入并复核，释放旧所有权后才允许新版接管。45 秒内没有安全窗口，或暂停后仍有未结束的连接，就撤回本次升级。普通连接交接期间内核可短暂排队，不能代替容量规划。
2. 非独占模式允许旧请求继续在旧进程完成。不得靠强停、固定休眠或重放请求实现切换。检查 `active`、`established`、`busy`、`hijacked`、`billing_pending`、`background_active`。旧进程仍在排空时 `retiring=true`，禁止新发布，直到旧连接、异步计费和任务完成。长连接可令排空持续较久。脚本确认版本后最多再轮询 15 秒，仍在排空时输出 `committed_draining` 并返回退出码 2。此时版本已提交，只需继续查看 `status`，禁止重试升级或强制清理。
3. 试运行保留旧进程。自动验收本机和所有列出的公网入口，核实前端版本与静态资源，连续三轮核实健康内容和版本标识、无密钥模型请求的 401 及错误码。对接外部独立网络监测，补验关键业务路由、已授权的流式请求、WebSocket、调度命中、用量与账单。不得为了测试擅自创建收费请求。鉴权探测会计入失败限流，429 同样按失败处理。
4. 试运行期间发现异常、候选退出或三分钟内未收到确认，自动要求恢复旧版本。发布命令异常后必须核查实际状态及公网响应。若独占权仍被活跃请求占用，恢复可能延迟，`recovering=true` 时持续观察，禁止强停。确认后才写入持久指针 `/app/data/.release/current.json`。已确认后出现业务回归须立即执行上面的显式回退。主机损坏、外部强杀、进程自身崩溃、资源耗尽或跨版本数据不兼容无法靠交接协议保住已丢失的连接。
5. 直到 `active=serving` 且 `pending/recovering/retiring` 均为 false、调度就绪、内外部检查通过、原有容器身份未变才能报告完成。记录提交、镜像 ID、前后端版本、上个版本、检查结果、备份位置、升级或恢复时间、流量和扣费核验，以及任何未验证事项。若失败需记录实际回退结果，恢复未证实时不得宣称成功。
