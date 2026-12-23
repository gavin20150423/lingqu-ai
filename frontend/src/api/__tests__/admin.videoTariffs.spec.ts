import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  deleteVideoTariff, listVideoStability, listVideoTariffs, saveVideoTariff, type VideoTariff
} from '@/api/admin/videoTariffs'

const apiClient = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), delete: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient }))

const path = '/admin/video-tariffs'
const rule: VideoTariff = {
  model: 'public/model', resolution: '1080p + HDR', billing_unit: 'per_request',
  unit_price: 0, reference_video_multiplier: 1.5
}

describe('video tariff API', () => {
  beforeEach(() => vi.resetAllMocks())

  it('reads the list with cancellation, upserts one price and deletes by the exact pair', async () => {
    const { signal } = new AbortController()
    apiClient.get.mockResolvedValueOnce({ data: [rule] })
    apiClient.put.mockResolvedValueOnce({ data: rule })
    await expect(listVideoTariffs(signal)).resolves.toEqual([rule])
    expect(apiClient.get).toHaveBeenCalledWith(path, { signal })
    await expect(saveVideoTariff(rule)).resolves.toEqual(rule)
    expect(apiClient.put).toHaveBeenCalledWith(path, rule)
    await deleteVideoTariff(rule.model, rule.resolution)
    expect(apiClient.delete).toHaveBeenCalledWith(path, { params: { model: rule.model, resolution: rule.resolution } })
  })

  it('only queries real IDs, once each, in batches of at most 100', async () => {
    await expect(listVideoStability([-1, 0, 2.5, NaN])).resolves.toEqual([])
    expect(apiClient.get).not.toHaveBeenCalled()
    const ids = Array.from({ length: 100 }, (_, i) => i + 1)
    const first = { account_id: 1, model: 'public', successes: 8, failures: 2 }
    const last = { ...first, account_id: 101 }
    apiClient.get.mockResolvedValueOnce({ data: [first] }).mockResolvedValueOnce({ data: [last] })
    await expect(listVideoStability([...ids, 7, -2, 101])).resolves.toEqual([first, last])
    expect(apiClient.get).toHaveBeenNthCalledWith(1, path + '/stability', { params: { ids: ids.join(',') } })
    expect(apiClient.get).toHaveBeenNthCalledWith(2, path + '/stability', { params: { ids: '101' } })
  })
})
