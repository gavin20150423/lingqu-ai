import type { QualityResult, QualitySample, QualityState } from '@/api/monitorQuality'

export const stateLabels: Record<QualityState, string> = {
  pending: '待检测',
  baseline: '积累基线',
  normal: '稳定',
  watch: '单次波动',
  decline: '连续下降',
  failed: '请求失败',
  invalid: '输出不合规',
  stale: '数据过期',
  unscored: '仅作品',
  render_failed: '渲染失败',
  judge_failed: '评审失败',
}

export const visionTask = 'pelican-svg-vision-v1'

// Historic drawings stay accessible, but unlike scores must not form one trend.
export function sameScale(sample: QualitySample, result: QualityResult) {
  if (result.scale_id) return sample.task === visionTask && sample.scale_id === result.scale_id
  const latest = result.history?.[0]
  return sample.task === latest?.task && sample.scale_id === latest?.scale_id
}

export function ratingLabel(sample: QualitySample) {
  return sample.task === visionTask ? '视觉评分' : '旧版结构分'
}

export const visionCost = '每轮生成 1 次，另评审 1 次。低分时最多追加 2 次复评，复用原作品。'
export const generateCost = '每轮只生成 1 次，保存作品，不调用评审模型。'
export const usageNote = '生成不设输出 Token 上限，各密钥按实际用量扣费或消耗订阅额度。'

const localTime = new Intl.DateTimeFormat('zh-CN', {
  month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
})

export function checkTime(timestamp?: string | null) {
  return timestamp && Number.isFinite(Date.parse(timestamp)) ? localTime.format(new Date(timestamp)) : '—'
}

export function cadence(minutes: number) {
  if (minutes % 1440 === 0) return minutes / 1440 + ' 天'
  if (minutes % 60 === 0) return minutes / 60 + ' 小时'
  return minutes + ' 分钟'
}
