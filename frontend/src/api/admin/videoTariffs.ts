import { apiClient } from '../client'

export type VideoTariff = {
  model: string
  resolution: string
  billing_unit: 'per_second' | 'per_request'
  unit_price: number
  reference_video_multiplier: number
}

export type VideoStability = {
  account_id: number
  model: string
  successes: number
  failures: number
}

const path = '/admin/video-tariffs'

export async function listVideoTariffs(signal?: AbortSignal): Promise<VideoTariff[]> {
  const { data } = await apiClient.get<VideoTariff[]>(path, { signal })
  return data
}

export async function saveVideoTariff(rule: VideoTariff): Promise<VideoTariff> {
  const { data } = await apiClient.put<VideoTariff>(path, rule)
  return data
}

export async function deleteVideoTariff(model: string, resolution: string): Promise<void> {
  await apiClient.delete(path, { params: { model, resolution } })
}

export async function listVideoStability(ids: number[]): Promise<VideoStability[]> {
  const unique = [...new Set(ids.filter(id => Number.isSafeInteger(id) && id > 0))]
  const results: VideoStability[] = []
  // The endpoint accepts at most 100 account IDs per query.
  for (let index = 0; index < unique.length; index += 100) {
    const params = { ids: unique.slice(index, index + 100).join(',') }
    const { data } = await apiClient.get<VideoStability[]>(path + '/stability', { params })
    results.push(...data)
  }
  return results
}
