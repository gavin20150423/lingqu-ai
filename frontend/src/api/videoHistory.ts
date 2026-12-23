import { apiClient } from './client'
import { cachedMediaBlob } from './mediaCache'
import type { VideoJob } from './video'

export type HistoryFilter = 'all' | 'active' | 'completed' | 'failed' | 'canceled'
export type HistoryJob = VideoJob & {
  key_id: number
  accessible: boolean
  cancelable: boolean
  library_asset_id?: string
  result_expires_at?: string
}
export interface HistoryQuery {
  page: number
  page_size: number
  status: HistoryFilter
  key_id?: number
  q?: string
}
export interface HistoryPage {
  page: number
  page_size: number
  counts: Record<HistoryFilter, number>
  data: HistoryJob[]
}

export type JobRef = Pick<HistoryJob, 'key_id' | 'job_id'>

type TimedResult = Pick<HistoryJob, 'result_expires_at'|'finished_at'|'updated_at'|'created_at'>
export function videoExpiresAt(job: TimedResult) {
  if (job.result_expires_at) {
    const expires = Date.parse(job.result_expires_at)
    if (Number.isFinite(expires)) return expires
  }
  for (const value of [job.finished_at, job.updated_at, job.created_at]) {
    if (!value) continue
    const timestamp = Date.parse(value)
    if (Number.isFinite(timestamp)) return timestamp + 24*60*60*1000
  }
  return 0
}

function path(job: JobRef) {
  if (!Number.isSafeInteger(job.key_id) || job.key_id < 1 ||
      !/^[\w.:-]{1,256}$/.test(job.job_id) || /^\.{1,2}$/.test(job.job_id)) {
    throw new Error('任务编号无效')
  }
  return '/video/jobs/' + encodeURIComponent(job.job_id)
}

// The session authorizes access. Never put a credential in a media URL.
function options(job: JobRef, signal: AbortSignal) {
  return { signal, headers: { 'X-Video-Key-Id': String(job.key_id) } }
}

export const videoHistory = {
  async list(params: HistoryQuery, signal: AbortSignal) {
    const { data } = await apiClient.get<HistoryPage>('/video/history', { params, signal })
    if (!data?.counts || !Array.isArray(data.data)) throw new Error('任务记录暂不可用')
    return data
  },
  async refresh(job: JobRef, signal: AbortSignal) {
    const { data } = await apiClient.get<VideoJob & TimedResult>(path(job), options(job, signal))
    return data
  },
  async cancel(job: JobRef, signal: AbortSignal) {
    const { data } = await apiClient.delete<VideoJob>(path(job), options(job, signal))
    return data
  },
  async result(job: JobRef, signal: AbortSignal): Promise<string> {
    const { data } = await apiClient.get<{ url: string }>(path(job) + '/result', options(job, signal))
    const link = new URL(data.url)
    if (link.protocol !== 'https:' || link.username || link.password || link.origin === location.origin) {
      throw new Error('成片暂不可用，请尝试保存到素材库。')
    }
    return link.href
  },
  async forEditing(job: VideoJob & JobRef & TimedResult, signal: AbortSignal) {
    path(job)
    if (job.status!=='completed' || videoExpiresAt(job)<=Date.now()) {
      throw new Error('成片已过期或暂不可用。如已保存，请从素材库导入。')
    }
    return cachedMediaBlob('video:' + job.job_id, async requestSignal => {
      const url = await videoHistory.result(job, requestSignal)
      // Provider CORS is needed for editing. Never attach our session or API key.
      const res = await fetch(url, { signal: requestSignal, credentials: 'omit', referrerPolicy: 'no-referrer' })
      if (!res.ok) throw new Error('成片已过期或暂不可用')
      const data = await res.blob()
      if (!data.size || /^(text\/|application\/json)/i.test(data.type)) throw new Error('视频文件不可用')
      return data
    }, signal)
  },
}
