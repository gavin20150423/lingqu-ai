import type { Dashboard, Group, Channel, Timeline, TimelinePoint } from './DispatchData'

const samples = new Map<string, TimelinePoint>()
export async function previewProbe(row: Channel) {
  await new Promise(resolve => setTimeout(resolve, 720))
  const success = row.dispatchHealthGrade !== 'unhealthy'
  const latencyMs = row.ttftMs || 480
  samples.set(row.id, { status: success ? 'healthy' : 'failed', checkedAt: new Date().toISOString(), pingMs: latencyMs })
  return { success, statusCode: success ? 200 : 503, latencyMs }
}
export function previewTimeline(row: Channel): Timeline {
  const points = (manual: boolean) => Array.from({ length: row.request24h ? 48 : 0 }, (_, i) => {
    const slot = (Number(row.id.slice(1)) + i * 7 + Number(manual)) % 19
    const status = row.dispatchHealthGrade === 'unhealthy' && slot < 9 ? 'failed'
      : row.dispatchHealthGrade === 'degraded' && slot < 6 ? 'degraded' : 'healthy'
    const latency = status === 'healthy' ? 320 + slot * 19 : 2320
    return { status, checkedAt: new Date(Date.now() - (48 - i) * (manual ? 600000 : 9000)).toISOString(),
      ...(manual ? { pingMs: latency } : { ttftMs: latency }) }
  })
  const sample = samples.get(row.id)
  return { accountId: row.id, usageTimeline: points(false), probeTimeline: [...points(true), ...(sample ? [sample] : [])] }
}

// Only loaded by the development server for an explicitly requested isolated preview.
export function previewDashboard(): Dashboard {
  const entries = [
    ['GPT 订阅', 'openai', 'OpenAI', 'gpt-5', 'stable_first'],
    ['Claude 专业版', 'anthropic', 'Anthropic', 'claude-sonnet', 'balanced'],
    ['Gemini 通用', 'gemini', 'Gemini', 'gemini-pro', 'cost_first'],
    ['DeepSeek 推理', 'deepseek', 'DeepSeek', 'deepseek-v4', 'stable_first'],
    ['Kimi 长文本', 'kimi', 'Kimi', 'kimi-k3', 'balanced'],
    ['Grok 订阅', 'grok', 'Grok', 'grok-4', 'stable_first'],
  ]
  const groups: Group[] = entries.map(([name, platform, , , dispatchStrategy], i) => ({
    id: 'demo-' + (i + 1), name, platform, dispatchStrategy
  }))
  const grades = ['healthy', 'degraded', 'healthy', 'unhealthy', 'paused', 'unknown', 'healthy', 'degraded', 'paused']
  const channels: Channel[] = Array.from({length: 36}, (_, i) => {
    const slot = (i * 5 + 1) % grades.length
    const n = (i + Math.floor(i / 6)) % entries.length
    const [, provider, providerLabel, model] = entries[n]
    const group = groups[n]
    const status = grades[slot]
    const enabled = status !== 'paused'
    const active = enabled && status !== 'unknown'
    const request24h = active ? 1650 - (i * 197 % 1620) : 0
    const failures = status === 'unhealthy' ? Math.ceil(request24h * .35) : status === 'degraded' ? Math.ceil(request24h * .07) : active ? i % 5 : 0
    const successRate = request24h ? Math.round(10000 * (request24h - failures) / request24h) / 100 : 0
    return {
      id: 'D' + (501 + i), name: ['星海', '青屿', '云杉', '远山', '北辰', '晨雾'][i % 6] + ' · ' + providerLabel + ' ' + String(i + 1).padStart(2, '0'),
      group, model, probeModel: model, provider, providerLabel, enabled, schedulable: enabled,
      healthDataAvailable: active, dispatchHealthGrade: status, request24h, manualPriority: 0,
      ttftMs: active ? (status === 'healthy' ? 340 : status === 'degraded' ? 1940 : 4680) + i * 17 : null,
      healthWindows: [{ window: '24h', requests: request24h, failures, successRate, slowRate: 0 }],
      dispatchScore: active ? { total: successRate - (i % 7) * 0.7 } : undefined
    }
  })
  return { channels, groups, updatedAt: new Date().toISOString(), runtime: { dispatchAutoRecover: true, dispatchFailOpen: true } }
}
