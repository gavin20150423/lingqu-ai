import type { VideoOption } from './generator/catalog'
import type { CreateVideoRequest, VideoGuidances } from '@/api/video'

type Field = [name: string, type: string, hint: string]
type Operation = {
  title: string
  method: 'GET' | 'POST' | 'DELETE'
  path: string
  status: number
  summary: string
  fields: Field[]
  note: string
}

const jobPath = '/v1/videos/jobs/{job_id}'
const jobId: Field = ['job_id', 'path', '使用创建任务时返回的任务编号。']
const range: Field = ['Range', 'header', '可选。分段读取时可传 bytes=0-1048575。完整响应为 200，分段响应为 206。']
export const operations = {
  models: {
    title: '查询可用模型', method: 'GET', path: '/v1/models', status: 200,
    summary: '用视频分组的密钥查询可用模型。每个模型的参数范围和价格都在 data 数组中。',
    fields: [
      ['id', 'string', '创建任务时填入 model，展示名称不用于请求。'],
      ['resolutions', 'string[]', '可用分辨率。优先使用 default_resolution。'],
      ['durations', 'integer[]', '允许的秒数。默认时长见 default_duration。'],
      ['aspect_ratios', 'string[]', '画面宽高比。默认值见 default_aspect_ratio。'],
      ['generation_modes', 'string[]', '支持的生成方式。创建任务时用原始值填写 generation_mode。'],
      ['qualities', 'string[]', '可选的画质档位。默认值见 default_quality。'],
      ['supports_watermark', 'boolean', '是否允许通过 watermark 配置水印。'],
      ['supports_start_frame', 'boolean', '支持首帧。requires_start_frame 为 true 时必须提供。'],
      ['supports_end_frame', 'boolean', '支持尾帧，需同时提交首帧。'],
      ['supports_guidances', 'boolean', '是否接受参考素材。max_references 中的 image、video、audio 是各自的数量上限。'],
      ['supports_uploads', 'boolean', '仅为 true 时可以上传文件。否则请使用可访问的 HTTPS 地址。'],
      ['supports_audio', 'boolean', '能否生成音轨。音频参考的数量由 max_references.audio 决定。'],
      ['price_offers', 'object[]', '按分辨率、时长、画幅和素材筛选可用组合。同一公开模型与分辨率统一定价，多条匹配记录只计一次。'],
      ['price_offers[].unit_price', 'string', '美元单价，0 表示免费。按十进制数处理。'],
      ['price_offers[].billing_unit', 'string', 'per_second 按秒计费，per_request 按次计费。'],
      ['price_offers[].reference_video_multiplier', 'number', '提交参考视频时，订单总价乘以此倍率一次。优先使用所选规格的倍率。'],
      ['pricing_variants', 'object[]', '按分辨率汇总的单价、计费方式与倍率。旧版本可能只提供模型级倍率。'],
    ],
    note: '如果更换了密钥，请重新查询模型和价格。未声明的能力建议省略。'
  },
  generate: {
    title: '创建视频', method: 'POST', path: '/v1/videos/generations', status: 202,
    summary: '提交 JSON 创建异步任务。收到 202 后保存 job_id 和 status_url，用它们查询进度。',
    fields: [
      ['Idempotency-Key', '必填 · header', '每个新任务使用独立的 1–128 位可打印 ASCII 字符串。重试同一请求时复用原值。'],
      ['Prefer', 'header', '可传 respond-async。创建接口默认异步返回。'],
      ['model', '必填 · string', '使用 GET /v1/models 返回的公开 ID。'],
      ['prompt', '必填 · string', '描述主体、动作和镜头。文字里的秒数与画幅需和参数一致。'],
      ['resolution', 'string', '从 resolutions 选择。没有默认档位时请显式指定。'],
      ['duration', 'integer', '正整数秒，按 durations 选择。'],
      ['max_amount', 'number', '可选，填入已确认的订单总价上限（美元，允许为零）。新任务超出上限时返回 409 VIDEO_PRICE_CHANGED，不冻结资金。'],
      ['aspect_ratio', 'string', '使用模型声明的画幅，例如 16:9。'],
      ['generation_mode', 'string', '仅在模型提供 generation_modes 时填写，需与素材组合匹配。'],
      ['quality', 'string', '从当前模型的 qualities 选择画质，分辨率使用 resolution。'],
      ['watermark', 'boolean', '仅在 supports_watermark 为 true 时传入。'],
      ['start_frame_url', 'string', '首帧图片地址。模型要求首帧时必填。'],
      ['end_frame_url', 'string', '仅在支持尾帧且已有首帧时传入。'],
      ['guidances', 'object', '参考图片、视频与音频。参考图片与首尾帧互斥。'],
      ['guidances.image_reference', 'object[]', '每项填 image.url 和 image.type。类型使用 UPLOADED，strength 可用 LOW、MID 或 HIGH，默认 MID。系统按数组顺序处理图片。'],
      ['guidances.video_reference_base', 'object[]', '每项填 video.url 和 video.type。匿名可读的链接也使用 UPLOADED。请搭配参考图片或首帧。'],
      ['guidances.audio_reference', 'object[]', '每项填 audio.url 和 audio.type，类型使用 UPLOADED。用于节奏参考，请搭配图片。'],
      ['audio', 'boolean', '默认关闭。仅在 supports_audio 为 true 时开启生成音轨。']
    ],
    note: '使用 application/json。不要发送额外字段、Base64 或 data URL。请省略未开放的画质、提示词增强等选项。'
  },
  jobs: {
    title: '查询任务进度', method: 'GET', path: jobPath, status: 200,
    summary: '建议从每 5 秒查询一次开始，长任务逐步延长至 30 秒。进入终态后停止查询。',
    fields: [
      jobId,
      ['pending', '等待中', '任务已进入队列。'],
      ['running', '生成中', '视频正在生成，请继续查询。'],
      ['settling', '结算中', '等待费用确认，继续查询。'],
      ['completed', '已完成', '读取 content_url，携带原密钥下载成片。临时成片请在生成完成后 24 小时内保存。'],
      ['failed', '生成失败', '检查 error.code、message 和 stage。排查时保留 job_id 和可用的 error.request_id。'],
      ['canceled', '已取消', '任务已经停止。']
    ],
    note: 'HTTP 200 表示本次查询成功。请检查返回的 status 确定任务结果。'
  },
  list: {
    title: '列出历史任务', method: 'GET', path: '/v1/videos/jobs', status: 200,
    summary: '按创建时间从新到旧返回当前密钥的任务。需要最新进度时，按 job_id 查询单个任务。',
    fields: [
      ['limit', 'query', '整数，默认 20，最多 100 条。'],
      ['data', 'object[]', '每项包含 job_id、model、status 和 status_url。'],
      ['created_at', 'string', '创建时间。updated_at 为最近更新时间，结束后可读取 finished_at。'],
      ['duration', 'integer', '视频秒数。resolution 和 aspect_ratio 分别为分辨率与画幅。'],
      ['amount', 'string', '金额字符串。结合 currency 和 settlement_status 确认实际扣款。']
    ],
    note: '这里按调用密钥列出任务。网页的「历史任务」按登录账号汇总，因此两边的记录数量可能不同。'
  },
  download: {
    title: '下载成片', method: 'GET', path: jobPath + '/content', status: 200,
    summary: '当任务状态为 completed 时，向 content_url 指向的地址发起鉴权请求，保存返回的二进制视频。',
    fields: [jobId, range, ['Authorization', '必填 · header', 'Bearer 加创建任务时使用的密钥。不要将密钥放入下载链接。']],
    note: '临时成片请在生成完成后 24 小时内下载或保存到素材库。已归档的成片和素材库副本不受此限制。请在服务端使用密钥，避免在前端暴露。'
  },
  cancel: {
    title: '取消任务', method: 'DELETE', path: jobPath, status: 200,
    summary: '仅限支持撤销的任务，且状态须为 pending 或 running。当前视频模型可能不支持取消。',
    fields: [jobId, ['status', 'string', '以返回状态为准。状态为 canceled 后才能确认取消。'], ['409', '不可取消', 'VIDEO_JOB_NOT_CANCELABLE 表示当前任务无法撤销。请查询最新任务状态。']],
    note: '此操作用于请求停止生成，会保留任务记录。'
  },
  uploads: {
    title: '上传参考素材', method: 'POST', path: '/v1/videos/uploads', status: 201,
    summary: '仅限 supports_uploads 为 true 的模型。当前模型若只接受链接，直接在创建请求中使用公开 HTTPS 地址即可。',
    fields: [
      ['model', 'query', '建议传入目标模型 ID。'],
      ['bind_media_id', 'query', '同一任务从第二份素材起，填入第一份返回的 media_id。'],
      ['file', '必填 · form', '使用 multipart/form-data，每次上传一个文件。'],
      ['type', 'form', '图片传 images，视频传 videos，音频传 audios。'],
      ['url', 'string', '将返回的 url 用于首尾帧或参考素材。'],
      ['expires_at', 'string', '临时素材失效时间。请在此之前提交任务。']
    ],
    note: '若返回 VIDEO_UPLOAD_UNSUPPORTED，请改用可直接访问的媒体地址。'
  },
  asset: {
    title: '读取已上传素材', method: 'GET', path: '/v1/videos/uploads/{media_id}/content', status: 200,
    summary: '使用上传时返回的 media_id 读取临时文件。按原文件类型保存响应内容。',
    fields: [['media_id', 'path', '上传响应里的素材编号。使用原密钥访问。'], range],
    note: '素材与成片的下载地址不同。成片请使用任务结果中的 content_url。'
  }
} satisfies Record<string, Operation>

export type Endpoint = keyof typeof operations
export type Topic = Endpoint | 'quickstart' | 'billing' | 'errors'
export type Language = 'cURL' | 'Python'
export const guides = [
  { id: 'models', label: '选择模型', hint: '先查可用 ID、画幅、时长和计价。' },
  { id: 'generate', label: '创建视频', hint: '提交一个镜头，保存返回的 job_id。' },
  { id: 'jobs', label: '查询进度', hint: '用 job_id 轮询，直到任务结束。' },
  { id: 'download', label: '下载成片', hint: '生成完成后，使用原密钥保存视频。' },
] as const

export function parseTopic(hash: string): Topic {
  const name = hash.slice(1)
  if (name === 'references') return 'generate'
  if (name === 'billing' || name === 'errors') return name
  return Object.prototype.hasOwnProperty.call(operations, name) ? name as Endpoint : 'quickstart'
}

const demoImage = 'https://example.com/frame.jpg'
const image: NonNullable<VideoGuidances['image_reference']>[number] = {
  image: { url: demoImage, type: 'UPLOADED' }, strength: 'MID'
}
type Media = Pick<CreateVideoRequest, 'start_frame_url' | 'end_frame_url' | 'guidances'>
const templates: { name: string; prompt: string; media: Media }[] = [
  { name: '文生视频', prompt: '雪山倒映在湖面上，镜头缓缓推向日出的方向。', media: {} },
  { name: '首帧', prompt: '镜头缓慢前移，湖面泛起细小波纹。', media: { start_frame_url: demoImage } },
  { name: '首尾帧', prompt: '从清晨自然过渡到黄昏，保持镜头固定。', media: { start_frame_url: demoImage, end_frame_url: 'https://example.com/end.jpg' } },
  { name: '参考图', prompt: '保留参考图的色调与山形，让云层向东飘动。', media: { guidances: { image_reference: [image] } } },
  { name: '图 + 视频', prompt: '沿用视频的运镜，呈现参考图中的湖景。', media: { guidances: { image_reference: [image], video_reference_base: [{ video: { type: 'UPLOADED', url: 'https://example.com/camera.mp4' } }] } } },
  { name: '图 + 音频', prompt: '按音乐节奏，交替展示参考图中的湖面与群山。', media: { guidances: { image_reference: [image], audio_reference: [{ audio: { type: 'UPLOADED', url: 'https://example.com/music.mp3' } }] } } }
]

export function exampleTemplates(model?: VideoOption) {
  if (!model) return templates
  const { requiresStartFrame, supportsStartFrame, supportsEndFrame, maxReferences, modes } = model
  const supportsText = !modes.length || modes.some(mode => /^(t2v|text_to_video|text2video)$/i.test(mode))
  const supported = [
    !requiresStartFrame && supportsText,
    supportsStartFrame && (!modes.length || modes.some(mode => !/^(first_last_frame_to_video|flf2v|frames2video)$/i.test(mode))),
    supportsStartFrame && supportsEndFrame,
    maxReferences.image > 0,
    maxReferences.image > 0 && maxReferences.video > 0,
    maxReferences.image > 0 && maxReferences.audio > 0
  ]
  return templates.filter((_, index) => supported[index])
}

export function createPayload(model: VideoOption | undefined, scenario: string): CreateVideoRequest | undefined {
  const choices = exampleTemplates(model)
  const selected = choices.find(option => option.name === scenario) ?? choices[0]
  if (!selected) return undefined
  return {
    model: model?.id ?? 'YOUR_MODEL_ID',
    prompt: selected.prompt,
    resolution: model?.defaultResolution ?? '720p',
    duration: model?.defaultDuration ?? 5,
    ...(model?.metadata.aspect_ratios?.length || model?.metadata.default_aspect_ratio
      ? { aspect_ratio: model.defaultAspectRatio } : {}),
    ...selected.media,
  }
}
