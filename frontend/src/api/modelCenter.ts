import { apiClient } from './client'
import type { ModelPlazaResponse } from './modelPlaza'

export interface CenterMetric {
  model: string
  success_rate: number | null
  avg_ms: number | null
  ttft_ms: number | null
}
export interface CenterMetrics {
  group_id: number
  window_hours: number
  errors_enabled: boolean
  models: CenterMetric[]
}

export async function getModelCenter(signal: AbortSignal) {
  return (await apiClient.get<ModelPlazaResponse>('/model-center', { signal })).data
}

export async function getCenterMetrics(group: number, names: string[], signal: AbortSignal) {
  const query = new URLSearchParams({ group_id: String(group) })
  for (const name of names) query.append('model', name)
  return (await apiClient.get<CenterMetrics>('/model-center/metrics?' + query, { signal })).data
}
