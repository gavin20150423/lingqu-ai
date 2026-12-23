import { apiClient } from './client'

export type QualityState = 'pending' | 'baseline' | 'normal' | 'watch' | 'decline' | 'failed' | 'invalid' | 'stale'
  | 'unscored' | 'render_failed' | 'judge_failed'

export interface QualitySample {
  checked_at: string
  task?: 'pelican-html-v1' | 'pelican-svg-vision-v1'
  scale_id?: string
  motion?: 'smil' | 'css' | 'script' | 'static'
  preview_id?: string
  score: number | null
  status: QualityState
  checks?: Array<{ label: string; earned: number; max: number; reason?: string }>
  reviews?: number
  moving?: boolean
  has_frames?: boolean
  summary?: string
}

export interface QualityResult {
  group_id: number
  group_name: string
  model: string
  status: QualityState
  baseline: number | null
  scale_id?: string
  history: QualitySample[] | null
}

export interface PlanSettings {
  group_id: number
  api_key_id: number
  model: string
  judge_key_id?: number
  judge_model?: string
  interval_minutes: number
  enabled: boolean
  published: boolean
  participate?: boolean
}

export interface QualityPlan extends QualityResult, PlanSettings {
  id: number
  participating: boolean
  can_edit: boolean
  running: boolean
  next_run_at: string | null
  last_error?: string
}

const adminPath = '/admin/channel-monitor-v2/quality'

export async function publicQuality(signal?: AbortSignal) {
  // Even admins browsing the user portal only see published, scoped results.
  const response = await apiClient.get<{ items: QualityResult[] }>('/channel-monitor-v2/quality', { signal })
  return response.data.items || []
}

export async function listQualityPlans(signal?: AbortSignal) {
  const response = await apiClient.get<{ items: QualityPlan[] }>(adminPath, { signal })
  return response.data.items || []
}

export async function saveQualityPlan(id: number | null, settings: PlanSettings, confirmCost: boolean) {
  const { group_id, api_key_id, model, interval_minutes, enabled, published } = settings
  const data = { group_id, api_key_id, model, interval_minutes, enabled, published, confirm_cost: confirmCost,
    ...(settings.judge_key_id === undefined ? {} : { judge_key_id: settings.judge_key_id, judge_model: settings.judge_model || '' }),
    ...(settings.participate === undefined ? {} : { participate: settings.participate }) }
  if (id == null) await apiClient.post(adminPath, data)
  else await apiClient.put(`${adminPath}/${id}`, data)
}

export async function setQualityParticipation(groupID: number, participating: boolean, confirmCost: boolean) {
  await apiClient.put(`${adminPath}/groups/${groupID}`, { participating, confirm_cost: confirmCost })
}

export async function qualityPreview(groupID: number, model: string, previewID: string, admin: boolean, signal?: AbortSignal) {
  const path = admin ? adminPath : '/channel-monitor-v2/quality'
  const response = await apiClient.get<{ svg_base64?: string; html_base64?: string }>(`${path}/preview`, {
    params: { group_id: groupID, model, preview_id: previewID }, signal,
  })
  if (response.data.html_base64) {
    const bytes = Uint8Array.from(atob(response.data.html_base64), c => c.charCodeAt(0))
    return { html:new TextDecoder().decode(bytes) }
  }
  if (!response.data.svg_base64) throw new Error('没有可查看的巡检作品')
  return 'data:image/svg+xml;base64,' + response.data.svg_base64
}

export async function runQualityPlan(id: number, confirmCost: boolean) {
  await apiClient.post(`${adminPath}/${id}/run`, { confirm_cost: confirmCost })
}

export async function qualityFrames(groupID: number, model: string, previewID: string, admin: boolean, signal?: AbortSignal) {
  const path = admin ? adminPath : '/channel-monitor-v2/quality'
  const response = await apiClient.get<{ png_base64?: string }>(`${path}/preview`, {
    params: { group_id: groupID, model, preview_id: previewID, frames: 1 }, signal,
  })
  if (!response.data.png_base64) throw new Error('未找到评审画面')
  return 'data:image/png;base64,' + response.data.png_base64
}

export async function deleteQualityPlan(id: number) {
  await apiClient.delete(`${adminPath}/${id}`)
}
