import type { VideoJob, VideoJobStatus } from '@/api/video'

export const taskStatus = {
  pending: '排队中', running: '生成中', settling: '结算中',
  completed: '已完成', failed: '失败', canceled: '已取消',
} as const

export function inProgress(status: VideoJobStatus) {
  return status === 'pending' || status === 'running' || status === 'settling'
}

const clock = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle:'h23',
})
export function jobTime(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '—' : clock.format(date)
}
export function expiryTime(timestamp: number, compact=false) {
  if (!timestamp) return '暂无到期时间'
  const value = clock.format(timestamp)
  return compact ? value.slice(5) : value
}
export function formatAmount(job: VideoJob) {
  const amount = Number(job.amount)
  if (!Number.isFinite(amount)) return '—'
  const digits = amount !== 0 && Math.abs(amount) < 0.01 ? 8 : 4
  return (job.currency === 'USD' ? '$' : job.currency + ' ') +
    amount.toLocaleString('en-US', {minimumFractionDigits:2, maximumFractionDigits:digits})
}
export function settlement(job: VideoJob) {
  switch (job.settlement_status) {
    case 'held': return '预授权'
    case 'captured': return '已结算'
    case 'released': return '已释放'
    default: return '待确认'
  }
}
export function failureInfo(job: VideoJob) {
  const reasons: Record<string, string> = {
    VIDEO_REQUEST_INVALID: '请检查视频描述和生成参数。',
    VIDEO_MODEL_INVALID: '该模型暂不可用，请更换模型。',
    VIDEO_PROMPT_INVALID: '请调整视频描述后重试。',
    VIDEO_RESOLUTION_INVALID: '请改用模型支持的分辨率。',
    VIDEO_DURATION_INVALID: '请改用模型支持的视频时长。',
    VIDEO_ASPECT_RATIO_INVALID: '请改用模型支持的画幅。',
    VIDEO_MEDIA_INVALID: '请检查参考素材的格式、数量和可访问性。',
    VIDEO_OPTION_UNSUPPORTED: '请检查模型支持的生成选项。',
    VIDEO_CAPACITY_EXHAUSTED: '视频生成繁忙，请稍后重试。',
    RATE_LIMIT_EXCEEDED: '请求过于频繁，请稍后重试。',
    INTERNAL_ERROR: '视频服务暂时不可用，请稍后重试。',
  }
  const code = job.error?.upstream_code || job.error?.code || ''
  if (['CONTENT_POLICY_VIOLATION', 'SAFETY_FILTER_TRIGGERED', 'MODERATION_FAILED'].includes(code)) {
    return '内容检查未通过，请调整视频描述或参考素材。'
  }
  return Object.prototype.hasOwnProperty.call(reasons,code) ? reasons[code] : '这次生成未完成。如果多次失败，请复制诊断信息并联系支持。'
}
const stages: Record<string, string> = {
  validation:'参数校验', queued:'排队', processing:'视频生成', content:'成片保存',
  settlement:'费用结算', upstream_generation:'视频生成',
}
export function jobFields(job: VideoJob) {
  const rows = [
    ['任务编号', job.job_id],
    ['提交时间', jobTime(job.created_at)],
    ['生成参数', [job.model, job.resolution, job.duration + ' 秒', job.aspect_ratio].join(' · ')],
    [job.finished_at ? '结束时间' : '最近更新', jobTime(job.finished_at || job.updated_at)],
    ['费用状态', job.settlement_status === 'released' && job.status === 'failed'
      ? formatAmount(job) + ' 预授权已释放，失败任务未扣费'
      : formatAmount(job) + ' ' + settlement(job)],
  ]
  if (job.status === 'failed') {
    const stage = job.error?.stage || ''
    const requestId = job.error?.request_id
    rows.push(['失败阶段', Object.prototype.hasOwnProperty.call(stages,stage) ? stages[stage] : '视频生成'])
    if (requestId && /^[\w.:-]{1,128}$/.test(requestId) && !/provider|upstream|vendor/i.test(requestId)) {
      rows.push(['请求追踪号', requestId])
    }
    if (job.error?.failed_at) rows.push(['失败时间', jobTime(job.error.failed_at)])
  }
  return rows
}
