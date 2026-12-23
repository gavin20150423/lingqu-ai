import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import { imageCapability } from '@/utils/imageCapabilities'
import { modelKind } from './catalog'

type RequestSpec = {
  label: string
  path: string
  body?: Record<string, unknown>
  headers?: string[]
  note?: string
  videoDocs?: boolean
}

const chat = '你好，请用一句话介绍自己。'
const image = '清晨的海边灯塔，水彩画风格'
const video = '镜头缓慢推向海边的灯塔，晨光洒在海面上。'
const discovery: RequestSpec = {
  label: '查询可用模型',
  path: '/v1/models',
  note: '暂未确认此模型的调用协议。可先用当前分组的密钥查询可用模型，再向管理员确认接入方式。'
}

function requestSpec(model: PlazaModel, group: Pick<ModelPlazaGroup, 'platform'>): RequestSpec {
  const id = model.name
  const platform = group.platform === 'composite' ? model.platform : group.platform
  const kind = modelKind(model)
  if (platform === 'xiaoapi' && group.platform === 'xiaoapi') {
    return {
      label: '视频生成', path: '/v1/videos/generations', videoDocs: true,
      body: { model: id, prompt: video, resolution: model.video_tariffs?.[0]?.resolution || undefined },
      headers: ['Idempotency-Key: $REQUEST_ID'],
      note: '请为每个新任务设置唯一的 REQUEST_ID，重试时复用。先用 GET /v1/models 确认规格及是否必填首帧，提交后按返回的 status_url 查询进度。'
    }
  }
  if (kind === 'video') {
    if (platform === 'grok') {
      return {
        label: '视频生成', path: '/v1/videos/generations', body: { model: id, prompt: video },
        note: '提交后使用返回的 request_id 查询进度，路径为 GET /v1/videos/{request_id}。'
      }
    }
    if (platform === 'openai' && /seedance/i.test(id)) {
      return {
        label: '视频任务', path: '/v1/contents/generations/tasks',
        body: { model: id, content: [{ type: 'text', text: video }] },
        note: '提交后使用返回的 id 查询进度，路径为 GET /v1/contents/generations/tasks/{id}。'
      }
    }
    return discovery
  }
  if (kind === 'other' || kind === 'audio' || /(?:^|[-_/])(?:realtime|stt)(?:$|[-_])/i.test(id)) {
    if (platform === 'openai' && /embed/i.test(id)) {
      return { label: '文本向量', path: '/v1/embeddings', body: { model: id, input: '海边的灯塔' } }
    }
    return discovery
  }
  const capability = kind === 'image' ? imageCapability(id, platform === 'antigravity' ? 'gemini' : platform) : undefined
  if (kind === 'image' && !capability) return discovery
  if (platform === 'gemini' || (platform === 'antigravity' && /gemini/i.test(id))) {
    // The public model ID is a path segment here, never a URL or query string.
    if (!/^[a-z0-9][a-z0-9_.-]*$/i.test(id)) return discovery
    const text = kind === 'image' ? image : chat
    return {
      label: 'Generate Content', path: '/v1beta/models/' + id + ':generateContent',
      body: {
        contents: [{ role: 'user', parts: [{ text }] }],
        generationConfig: capability ? { responseModalities: ['TEXT', 'IMAGE'] } : undefined
      }
    }
  }
  if (capability) {
    if (capability.requiresReference) {
      return {
        label: '图像编辑', path: '/v1/images/edits',
        body: { model: id, prompt: '改为水彩画风格', image: { url: 'https://example.com/image.jpg', type: 'image_url' } },
        note: '请把示例图片地址替换为可以公开读取的 HTTPS 图片链接。'
      }
    }
    return { label: '图像生成', path: '/v1/images/generations', body: { model: id, prompt: image } }
  }
  const messages = [{ role: 'user', content: chat }]
  if (platform === 'anthropic' || platform === 'antigravity') {
    return {
      label: 'Messages', path: '/v1/messages', headers: ['anthropic-version: 2023-06-01'],
      body: { model: id, max_tokens: 256, messages }
    }
  }
  if (['openai', 'grok', 'deepseek', 'kimi', 'zhipu', 'minimax', 'typesafe', 'opencode_go', 'command_code', 'cline', 'ollama_cloud'].includes(platform)) {
    return { label: 'Chat Completions', path: '/v1/chat/completions', body: { model: id, messages } }
  }
  return discovery
}

function endpointRoot(configured: string, origin: string) {
  try {
    const url = new URL(configured.trim() || origin, origin)
    if (!['https:', 'http:'].includes(url.protocol) || url.username || url.password) return origin
    return url.origin + url.pathname.replace(/\/+$/, '').replace(/\/v1(?:beta)?$/, '')
  } catch {
    return origin
  }
}

// Keep URL and JSON literal in POSIX shells, including quotes and command substitutions in aliases.
function literal(text: string) {
  return "'" + text.replace(/'/g, "'\\''") + "'"
}

export function apiGuide(model: PlazaModel, group: Pick<ModelPlazaGroup, 'platform'>, configured: string, origin: string) {
  const spec = requestSpec(model, group)
  const endpoint = endpointRoot(configured, origin) + spec.path
  const lines = [
    'curl --globoff ' + literal(endpoint),
    '  -H "Authorization: Bearer $API_KEY"',
    ...(spec.headers || []).map(header => '  -H "' + header + '"')
  ]
  if (spec.body) {
    lines.push("  -H 'Content-Type: application/json'", '  --data ' + literal(JSON.stringify(spec.body, null, 2)))
  }
  return {
    endpoint, label: spec.label, method: spec.body ? 'POST' : 'GET',
    note: spec.note, videoDocs: spec.videoDocs, code: lines.join(' \\\n')
  }
}
