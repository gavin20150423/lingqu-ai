# SVG 巡检渲染服务

该服务用于生成视觉评委需要的首帧和带时间标记的六帧拼图。服务不持有网关凭据，也不调用模型。只在 API 容器所在的专用内部网络中提供服务，不映射宿主机端口。

## 上游及改动

- [auto-pelican 固定提交 8f152aa](https://github.com/haowang02/auto-pelican/tree/8f152aaeff6913a018d3edd5a696b438c47853ee) 使用 MIT 许可。许可及原始版权声明见 [LICENSE.auto-pelican](LICENSE.auto-pelican)。
- `pelican_eval/animation.py` 保留该版本原始实现，计算常见 SMIL 和 CSS 关键帧的时间状态。
- `pelican_eval/svg.py` 从该版本裁剪，仅保留栅格化和时间拼图。渲染的宽高均设置上限，省去 GIF 和静态结构评分。对未加标签的像素做差异检测。
- `worker.py` 默认拒绝 DTD、外部引用、脚本、嵌入文档等输入。每次渲染使用一个临时进程，CPU 时间上限 8 秒，地址空间上限 384 MiB，外层等待上限 12 秒。
- 渲染使用 resvg，不执行浏览器脚本。复杂 CSS、字体、滤镜和动画组合的显示可能与浏览器不同。采样时间由动画时长的中位数决定，最长窗口 8 秒。六帧没有像素变化可能是采样遗漏或动画不受支持。像素变化也可能来自背景，应结合视觉评委对骑行动作的判断。

## 本地构建与离线验证

在此目录运行下列命令。构建需要获取依赖，离线验证容器不联网。

```powershell
docker build -t local/lingqu-quality-renderer:v1 .
Get-Content -Raw -Encoding utf8 smoke.py | docker run --rm -i --network=none --cpus=1 --memory=512m --pids-limit=32 --read-only --cap-drop=ALL --security-opt=no-new-privileges local/lingqu-quality-renderer:v1 python -
```

部署时保留上述资源和权限参数，将 `--network=none` 换为 API 与渲染器专用的 Docker 内部网络，使用镜像默认启动命令。不要挂载本地文件、Docker 套接字、密钥或业务数据。HTTP 接口无对外鉴权。

## 与本地巡检服务连接

API 通过固定地址 `http://quality-renderer:8081/render` 访问本服务。Docker Desktop 本地开发环境首次建立连接时可使用以下命令。已有同名网络或容器时先确认归属，不要重复创建。

```powershell
docker network create --internal lingqu-quality-private
docker network connect lingqu-quality-private lingqu-studio-api
docker run -d --name lingqu-studio-quality --network lingqu-quality-private --network-alias quality-renderer --restart unless-stopped --cpus=1 --memory=512m --pids-limit=32 --read-only --cap-drop=ALL --security-opt=no-new-privileges local/lingqu-quality-renderer:v1
docker exec lingqu-studio-api wget -q -O - http://quality-renderer:8081/health
```

重建 API 容器后需要把新容器重新连接至该专用网络。API 的原业务网络仍需保留。若使用 Compose，给 API 增加一个 internal 网络，渲染服务只接入该网络并提供 `quality-renderer` 别名。

在「渠道监控 → 模型巡检」中编辑计划。启用视觉评审后，评审使用计划创建人的分组密钥和支持多图的模型，按网关实际用量计费。一次生成后评审一次，初评比参考中位数低至少 15 分时，复用同一组画面再评两次。任一次复评失败均不计入趋势。更换评审密钥或模型后保留旧作品，重新积累参考分。只生成作品的计划不依赖此服务。

动画仅支持 SVG 内嵌 SMIL 和 CSS。采样窗口最多 8 秒，复杂滤镜、部分 CSS、同步周期与采样时点可能导致渲染结果和浏览器存在差异。画面像素发生变化只能说明存在运动，实际骑行动作还需结合评审依据及原始动画核对。

## 内部接口

- `GET /health` 返回 `{"ok":true}`。
- `POST /render` 使用 `Content-Type: image/svg+xml`、固定 `Content-Length` 和 UTF-8 编码的单个 SVG 文档，最大 2 MiB。
- 成功时返回 JSON，`first` 和 `frames` 分别为裸 Base64 PNG，`motion` 为采样帧是否出现可见变化。响应上限 8 MiB。
- 状态码 400、413、415 表示请求格式或长度错误。422 表示输入不受支持、画面为空或渲染不成功。503 表示正在处理另一份任务。504 表示渲染超时或触达进程资源上限。失败不应直接折算为作品质量分。
