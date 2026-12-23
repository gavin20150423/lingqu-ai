// Loaded only by the local Studio preview. Never writes to usage logs or channel settings.
import type {
  HealthState, MonitorConfig, MonitorDimensions, MonitorErrorRow, MonitorFilter,
  MonitorHealth, MonitorMatrixGroupBy, MonitorMatrixRow, MonitorMetric, MonitorSnapshot,
} from '@/api/channelMonitorV2'
import type { QualityResult, QualityState } from '@/api/monitorQuality'
import complete from './fixtures/pelican-complete.svg?url'
import short from './fixtures/pelican-short.svg?url'
import partial from './fixtures/pelican-partial.svg?url'

const qualityPictures: Record<string, string> = { complete, short, partial }

const catalog: [string, string[], string[]][] = [
  ['OpenAI', ['标准', '旗舰', '编程加速', '长上下文'], ['gpt-6.2-sol', 'gpt-6.3-astra', 'gpt-5.6-terra', 'gpt-5.6-sol', 'gpt-5.4', 'gpt-5.4-mini', 'gpt-5.3-codex', 'gpt-4o']],
  ['Anthropic', ['Claude 标准', 'Claude Max', '海外专线'], ['claude-opus-4-8', 'claude-sonnet-4-6', 'claude-haiku-4-5', 'claude-opus-4-6', 'claude-sonnet-4-5', 'claude-opus-4-5']],
  ['Google', ['Gemini Pro', 'Flash 高速', '多模态'], ['gemini-3.1-pro', 'gemini-3-flash', 'gemini-2.5-pro', 'gemini-2.5-flash', 'gemini-3.1-flash-lite']],
  ['DeepSeek', ['通用', '深度推理', '高并发'], ['deepseek-v4.1-flash', 'deepseek-v4-pro', 'deepseek-v4-flash', 'deepseek-reasoner', 'deepseek-chat']],
  ['Qwen', ['通义标准', '代码专线', '视觉理解'], ['qwen-max', 'qwen-plus', 'qwen3-coder', 'qwen3-vl-plus', 'qwen3.5-flash', 'qwen3.5-plus']],
  ['Moonshot', ['Kimi 通用', '长文本'], ['kimi-k3.1-pro', 'kimi-k3', 'kimi-k2.5', 'moonshot-v1-128k']],
  ['xAI', ['Grok 标准', '快速推理'], ['grok-4', 'grok-4.1-fast', 'grok-4-fast', 'grok-code-fast-1']],
  ['智谱', ['通用', '编程套餐'], ['glm-5', 'glm-4.7', 'glm-4.6', 'glm-4.5-air']],
  ['MiniMax', ['国内专线', '海外专线'], ['MiniMax-M4', 'MiniMax-M3', 'MiniMax-M2.7', 'MiniMax-M2.5']],
]
const windows = { '90m': [18, 300], '24h': [24, 3600], '7d': [14, 43200], '30d': [30, 86400] }
const config: MonitorConfig = {
  enabled: true, version: 1, refresh_interval_seconds: 300, group_ids: [], platforms: [],
  health_thresholds: {
    minimum_sample: 50, warning_error_rate: .05, critical_error_rate: .2, target_ttft_ms: 3000,
    warning_ttft_ms: 3000, critical_ttft_ms: 10000, warning_cache_rate: .4, critical_cache_rate: .1,
    error_weight: .6, ttft_weight: .2, cache_weight: .2,
  },
}

const groups = catalog.flatMap(([platform, names, models], index) =>
  names.map((name, slot) => ({
    platform, name, id: 90001 + index * 10 + slot,
    models: models.filter((_, i) => i % names.length === slot || (i + 1) % names.length === slot),
  })),
)
const dimensions: MonitorDimensions = {
  platforms: catalog.map(([value]) => ({ value, label: value, request_count: 0 })),
  groups: groups.map(({ id, name, platform }) => ({ id, name, platform, request_count: 0 })),
  models: catalog.flatMap(([platform, , models]) => models.map(value => ({ value, label: value, platform, request_count: 0 }))),
}

interface Sample {
  volume: number
  errors: number
  ms: number
  cache: number
  tokens: number
}

// Stable incidents within a window keep drill-down, regrouping and refresh consistent.
function sample(index: number, variant: number, slot: number, count: number, seconds: number): Sample {
  const seed = index * 13 + variant * 7 + slot * 19 + count
  const age = count - slot - 1
  const outage = (index === 5 && age < 5) || (index === 9 && age <= 9 && age >= 7)
  const slow = (index === 2 && age >= 3 && age < 7) || (index === 12 && age < 9) ||
    (index % 4 === 3 && (slot + index) % 13 < 2)
  const quiet = index === groups.length - 1 && age < 6
  const volume = quiet ? 0 : Math.round(seconds * (0.7 + seed % 21 / 10))
  const errorRate = outage ? .46 + variant * .055 : slow ? .079 + variant * .012 : .0005 * (seed % 7) + .001 * (index % 8)
  return {
    volume, errors: Math.round(volume * errorRate),
    ms: 310 + (index * 191 + slot * 27 + variant * 53) % 1350 + (outage ? 10400 : slow ? 5200 : 0),
    cache: volume * (outage ? .08 : slow ? .28 : .48 + (seed % 38) / 100),
    tokens: volume * (790 + seed % 21 * 150),
  }
}

function summarize(points: Sample[], seconds: number): { metrics: MonitorMetric; health: MonitorHealth } {
  const total = points.reduce((sum, point) => ({
    volume: sum.volume + point.volume, errors: sum.errors + point.errors,
    ms: sum.ms + point.ms * point.volume, cache: sum.cache + point.cache, tokens: sum.tokens + point.tokens,
  }), { volume: 0, errors: 0, ms: 0, cache: 0, tokens: 0 })
  const n = total.volume
  const error = n ? total.errors / n : 0
  const ttft = n ? Math.round(total.ms / n) : 0
  const cache = n ? total.cache / n : 0
  const latency = (ms: number) => ({
    sample_count: n - total.errors, p50_ms: n ? ms : null, avg_ms: n ? Math.round(ms * 1.1) : null,
    p95_ms: n ? Math.round(ms * 1.8) : null,
  })
  const score = (value: number) => Math.max(0, Math.min(100, Math.round(value)))
  const reliability = score(100 - error * 360)
  const speed = score(102 - ttft / 105)
  const reuse = score(15 + cache * 135)
  const overall = score(.6 * reliability + .2 * speed + .2 * reuse)
  const state = (v: number): HealthState => !n ? 'unknown' : v >= 80 ? 'healthy' : v >= 50 ? 'warning' : 'critical'
  return {
    metrics: {
      request_count: n, success_requests: n - total.errors, error_requests: total.errors,
      error_rate: error, token_count: total.tokens, rpm: n * 60 / seconds, tpm: total.tokens * 60 / seconds,
      ttft: latency(ttft), duration: latency(ttft + 3290), cache_rate: cache,
      cache_rate_numerator: total.cache, cache_rate_denominator: n,
    },
    health: {
      minimum_sample: 50, overall: state(overall), error_rate: state(reliability), ttft: state(speed), cache: state(reuse),
      score: n ? overall : null, error_rate_score: n ? reliability : null, ttft_score: n ? speed : null, cache_score: n ? reuse : null,
    },
  }
}

export function monitorSamples(filter: MonitorFilter, groupBy: MonitorMatrixGroupBy, now = Date.now()) {
  const [count, seconds] = windows[filter.range]
  const step = seconds * 1000
  const end = Math.floor(now / step) * step
  const stamp = (i: number) => new Date(end - (count - i) * step).toISOString()
  const coverage = {
    requested_start: stamp(0), requested_end: stamp(count), coverage_start: stamp(0), data_through: stamp(count),
    computed_at: new Date(now).toISOString(), aggregation_lag_seconds: (now - end) / 1000, coverage_complete: true,
    bucket_seconds: seconds,
  }
  const entries = groups.flatMap((group, index) => group.models.map((model, variant) => ({
    group, model, points: Array.from({ length: count }, (_, i) => sample(index, variant, i, count, seconds)),
  }))).filter(({ group, model }) =>
    (!filter.platforms.length || filter.platforms.includes(group.platform)) &&
    (!filter.groupIds.length || filter.groupIds.includes(group.id)) &&
    (!filter.models.length || filter.models.includes(model)))

  function series(rows: typeof entries) {
    const summary = summarize(rows.flatMap(r => r.points), count * seconds)
    const buckets = Array.from({ length: count }, (_, i) => ({
      bucket_start: stamp(i), ...summarize(rows.map(r => r.points[i]), seconds),
    }))
    return { ...summary, buckets }
  }

  const partitions = new Map<string, typeof entries>()
  const models = new Map<string, typeof entries>()
  for (const row of entries) {
    const { platform, id } = row.group
    const key = [platform, groupBy.includes('group') ? id : '', groupBy.includes('model') ? row.model : ''].join('/')
    if (!partitions.has(key)) partitions.set(key, [])
    partitions.get(key)!.push(row)
    if (!models.has(row.model)) models.set(row.model, [])
    models.get(row.model)!.push(row)
  }
  const items: MonitorMatrixRow[] = Array.from(partitions.values(), rows => {
    const { group, model } = rows[0]
    const result = series(rows)
    return {
      platform: group.platform, ...result, buckets: result.buckets.filter(b => b.metrics.request_count),
      ...(groupBy.includes('group') && { group_id: group.id, group_name: group.name }),
      ...(groupBy.includes('model') && { model }),
    }
  })
  const { metrics, health, buckets } = series(entries)
  const snapshot: MonitorSnapshot = { config, coverage, metrics, health, trend: buckets }
  const modelRows = Array.from(models, ([model, rows]) => ({
    model, platform: rows[0].group.platform, ...summarize(rows.flatMap(r => r.points), count * seconds),
  }))
  const categories = ['rate_or_capacity', 'timeout', 'upstream_5xx', 'transport_or_stream']
  const errors: MonitorErrorRow[] = metrics.error_requests ? categories.map((category, i) => {
    const count = Math.floor(metrics.error_requests * [0, .42, .73, .91][i])
    const next = Math.floor(metrics.error_requests * [.42, .73, .91, 1][i])
    return { category, count: next - count, rate: (next - count) / metrics.error_requests }
  }).filter(e => e.count > 0) : []
  const users = entries.slice(0, 8).map((entry, i) => ({
    display_label: '示例用户 ' + String(i + 1).padStart(2, '0'), is_self: false, can_drilldown: false,
    metrics: summarize(entry.points, seconds * count).metrics,
  })).sort((a, b) => b.metrics.request_count - a.metrics.request_count).map((row, i) => ({ ...row, rank: i + 1 }))
  function exampleCheck(index: number, tail: [number, QualityState][]): QualityResult {
    const group = groups[index]
    const scores: [number, QualityState][] = [
      ...tail, [90, 'normal'], [100, 'normal'], [85, 'normal'], [90, 'normal'], [100, 'normal'],
      [90, 'normal'], [90, 'normal'], [85, 'baseline'], [90, 'baseline'], [100, 'baseline'],
    ]
    return {
      group_id: group.id, group_name: group.name, model: group.models[0],
      status: scores[0][1], baseline: 90,
      history: scores.map(([score, status], i) => ({
        checked_at: new Date(now - (i * 60 + index + 4) * 60000).toISOString(), score, status,
        preview_id: score >= 90 ? 'complete' : score >= 75 ? 'short' : 'partial',
      })),
    }
  }
  const quality = [
    exampleCheck(0, [[100, 'normal'], [90, 'normal']]),
    exampleCheck(4, [[65, 'decline'], [70, 'watch']]),
    exampleCheck(7, [[75, 'watch'], [90, 'normal']]),
  ]
  return { dimensions, snapshot, matrix: { coverage, group_by: groupBy, items }, models: modelRows, errors, users, quality, qualityPictures }
}
