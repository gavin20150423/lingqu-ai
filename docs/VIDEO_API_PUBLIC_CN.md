# Gavin2API 统一视频 API 对接文档

使用视频分组的 API Key 查询可用模型和规格，再通过统一视频接口提交任务、查询进度和下载成片。同一公开模型和分辨率在所有分组使用统一售价。

## 1. 地址与认证

```text
Base URL: https://api.gavinteam.online
```

请求统一使用 Bearer Token：

```http
Authorization: Bearer YOUR_API_KEY
Content-Type: application/json
Idempotency-Key: your-stable-request-id
```

API Key 只放在服务端，不要写入浏览器源码、URL、日志或错误截图。

## 2. 模型发现与能力

可下载 [OpenAPI 3.1 定义](../frontend/public/video-api.openapi.json)，部署后路径为 `/video-api.openapi.json`。站内「做同款」使用同一份接口。案例 ID 只用于本机选片，调用 API 时只发送公开模型 ID、已确认的文本、参数与自己的素材。

`supports_uploads` 为 `false` 时，请将可公开访问的 HTTPS 链接直接填入首尾帧或参考素材字段。使用视频或音频参考需同时提供至少一张图片。指定尾帧时请提供首帧，且图片总数必须为两张。

先调用模型列表，按照返回的能力字段构造表单或请求：

```bash
curl -sS "$BASE_URL/v1/models" \
  -H "Authorization: Bearer $API_KEY"
```

重点字段：

| 字段 | 含义 |
| --- | --- |
| `id` | 对外模型名，创建任务时传入 |
| `resolutions` | 可用分辨率，例如 `768p`、`2K`、`4K` |
| `durations` | 模型支持的秒数；没有该字段时使用 `default_duration` |
| `aspect_ratios` | 模型支持的比例 |
| `supports_guidances` | 是否支持全能参考 |
| `supports_start_frame` / `supports_end_frame` | 是否支持首帧/尾帧 |
| `requires_start_frame` | 是否必须提供首帧 |
| `max_references` | 图片、视频、音频参考数量上限 |
| `generation_modes` | 支持的生成方式，如 `text_to_video`、`omni_reference` |
| `price_offers` | 按分辨率、时长、画幅、首尾帧和素材要求筛选的可用组合及价格 |
| `pricing_variants` | 按分辨率汇总的美元单价、计费方式和参考视频倍率 |

客户端应以这些字段动态显示选项。某个模型不支持全能参考时，不要发送 `guidances`，并将“全能参考”按钮置灰或隐藏。

模型能力以当前 Key 调用 `GET /v1/models` 的返回为准。不同模型可用的时长和参考素材类型可能不同。某一类素材的上限为 0 时，请省略该类素材。

### 2.1 订单总价

每个公开模型与分辨率只有一套售价。多条 `price_offers` 同时匹配时只计费一次。未定价的规格无法生成视频，显式单价为 0 的规格可以免费生成。

| `billing_unit` | 无参考视频 | 使用参考视频 |
| --- | --- | --- |
| `per_second` | `unit_price × duration` | `unit_price × duration × reference_video_multiplier` |
| `per_request` | `unit_price` | `unit_price × reference_video_multiplier` |

按十进制处理 `unit_price` 字符串。倍率取自所选分辨率，只乘一次。所有乘法完成后，将总价四舍五入到小数点后 8 位。例如单价为每秒 0.15 美元，5 秒视频的总价为 0.75 美元。使用参考视频且倍率为 1.5 时，总价为 1.125 美元。

## 3. 创建视频任务

推荐使用 OpenAI 风格入口：

```http
POST /v1/videos
```

现有工作台入口仍然兼容：

```http
POST /v1/videos/generations
```

两条入口创建的是同一种异步任务。请将示例中的 `your-video-model`、分辨率、时长和画幅替换成当前 Key 可以使用的值。

```json
{
  "model": "your-video-model",
  "prompt": "A slow cinematic shot of waves at sunset",
  "resolution": "720p",
  "duration": 5,
  "max_amount": 0.75,
  "aspect_ratio": "16:9"
}
```

`duration` 表示视频时长，单位为秒。兼容字段 `seconds` 与它同时出现时，两者的数值必须一致。

可选字段 `max_amount` 表示本次新任务已确认的美元总价上限，允许为 0。请按实际报价调整示例值。总价超出上限时返回 `409 VIDEO_PRICE_CHANGED`，不冻结资金。请重新查询报价并确认后再提交。仅调整上限不改变幂等请求的身份，已创建的任务沿用原预留金额。请通过任务的 `amount`、`currency` 和 `settlement_status` 核对结算结果。

参考图任务可使用统一媒体字段：

```json
{
  "model": "your-video-model",
  "prompt": "Animate the subject naturally",
  "duration": 6,
  "aspect_ratio": "16:9",
  "start_frame_url": "https://your-domain.example/reference.jpg"
}
```

全能参考模型可按其能力使用 `guidances.image_reference`、`guidances.video_reference_base` 和 `guidances.audio_reference`。要求首帧的模型还需提供 `start_frame_url`。

### 在提示词中引用素材

工作台把素材按类型分别编号。图片、视频和音频的第一项分别对应 `@图片1`、`@视频1`、`@音频1`。界面编号从 1 开始，图片数组中的 `order` 从 0 开始。使用首尾帧时，`@首帧` 和 `@尾帧` 分别对应 `start_frame_url` 和 `end_frame_url`，此时请省略图片参考数组。

以下示例要求所选模型同时支持三类素材。请将示例地址替换为实际可用的素材地址。引用标签随 `prompt` 传递，调用方仍需提交对应的素材字段。不同模型对标签语义的支持程度可能不同。

```json
{
  "model": "your-video-model",
  "prompt": "保持 @图片1 中的主体外观，参考 @视频1 的运镜，按 @音频1 的节奏切换镜头。",
  "duration": 6,
  "aspect_ratio": "16:9",
  "resolution": "720p",
  "guidances": {
    "image_reference": [
      { "order": 0, "strength": "MID", "image": { "type": "UPLOADED", "url": "https://your-domain.example/subject.png" } }
    ],
    "video_reference_base": [
      { "video": { "type": "UPLOADED", "url": "https://your-domain.example/camera.mp4" } }
    ],
    "audio_reference": [
      { "audio": { "type": "UPLOADED", "url": "https://your-domain.example/rhythm.mp3" } }
    ]
  }
}
```


成功返回 `202 Accepted`：

```json
{
  "job_id": "vidjob_xxx",
  "status": "pending",
  "status_url": "/v1/videos/vidjob_xxx"
}
```

建议每 5 秒轮询一次，长任务逐步放宽到 30 秒。必须保存 `Idempotency-Key`，网络重试时复用同一个值，避免重复扣费。

## 4. 查询、下载和取消

### 查询任务

```http
GET /v1/videos/{job_id}
```

工作台和旧版客户端也可以使用：

```http
GET /v1/videos/jobs/{job_id}
```

状态包括 `pending`、`running`、`completed`、`failed`、`canceled`。查询接口遇到 408、425、429、500、502、503、504 时应继续重试，不要直接把任务标为失败。

### 下载成品

```http
GET /v1/videos/{job_id}/content
Range: bytes=0-
```

也兼容 `/v1/videos/jobs/{job_id}/content`。接口返回 `video/mp4` 或成片实际媒体类型，并支持 Range 断点读取。

### 取消任务

```http
DELETE /v1/videos/jobs/{job_id}
```

不支持主动取消时，接口会返回 `VIDEO_JOB_NOT_CANCELABLE`。请继续通过任务查询接口确认最终状态。

## 5. 错误处理

错误统一返回：

```json
{
  "error": {
    "code": "VIDEO_OPTION_UNSUPPORTED",
    "message": "the selected video upstream does not support this video option"
  }
}
```

常见处理：

| code | 处理 |
| --- | --- |
| `VIDEO_REQUEST_INVALID` | 修正字段类型或必填字段 |
| `VIDEO_OPTION_UNSUPPORTED` | 根据 `/v1/models` 能力字段隐藏不支持的选项 |
| `VIDEO_PRICE_CHANGED` | 新任务超过美元总价上限，请刷新模型并重新确认价格 |
| `VIDEO_PRICING_UNAVAILABLE` | 该规格暂无报价，请刷新模型或更换规格 |
| `VIDEO_CAPACITY_EXHAUSTED` | 延迟后重试或切换模型 |
| `VIDEO_UPSTREAM_UNAVAILABLE` | 按退避策略重试，不要立即判定任务失败 |
| `INSUFFICIENT_BALANCE` | 提示充值，不要重试 |
| `VIDEO_GENERATION_FAILED` | 读取安全的 `upstream_code`，修正参数后重新创建 |

## 6. 模型更新

新增模型后，应用仍通过 `GET /v1/models` 发现模型、`POST /v1/videos` 创建任务，并通过统一任务接口查询、下载和取消。创建新任务前应核对模型的可用规格和报价。
