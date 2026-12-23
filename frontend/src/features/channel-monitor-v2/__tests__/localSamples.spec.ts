import { describe, expect, it } from 'vitest'
import { monitorSamples } from '../localSamples'
import type { MonitorFilter } from '@/api/channelMonitorV2'

const all: MonitorFilter = { range: '90m', platforms: [], groupIds: [], models: [] }

describe('local channel monitor examples', () => {
  it.each([['90m', 18], ['24h', 24], ['7d', 14], ['30d', 30]] as const)('aligns all summaries for %s', (range, slots) => {
    const sample = monitorSamples({ ...all, range }, 'platform_group')
    expect(sample.dimensions.platforms).toHaveLength(9)
    expect(sample.matrix.items).toHaveLength(24)
    expect(sample.models).toHaveLength(46)
    expect(sample.snapshot.trend).toHaveLength(slots)
    const total = sample.snapshot.metrics.request_count
    for (const rows of [sample.models, sample.matrix.items, sample.snapshot.trend]) {
      expect(rows.reduce((sum, row) => sum + row.metrics.request_count, 0)).toBe(total)
    }
    expect(sample.errors.reduce((sum, e) => sum + e.count, 0)).toBe(sample.snapshot.metrics.error_requests)
    expect(sample.matrix.items.some(row => row.buckets.length < slots)).toBe(true)
    expect(sample.matrix.items.some(row => row.buckets.some(b => b.health.overall === 'critical'))).toBe(true)
  })

  it('keeps model drill-down and the platform catalog consistent', () => {
    const unfiltered = monitorSamples(all, 'platform_model')
    const model = unfiltered.models[0]
    const sample = monitorSamples({ ...all, platforms: [model.platform], models: [model.model] }, 'platform_group_model')
    expect(sample.models).toEqual([model])
    expect(sample.snapshot.metrics).toEqual(model.metrics)
    expect(sample.dimensions).toEqual(unfiltered.dimensions)
    expect(sample.matrix.items.every(row => row.model === model.model)).toBe(true)
    const id = sample.matrix.items[0].group_id!
    const group = monitorSamples({ ...all, groupIds: [id] }, 'platform')
    expect(group.matrix.items).toHaveLength(1)
    expect(group.matrix.items[0].group_id).toBeUndefined()
    expect(group.matrix.items[0].platform).toBe(model.platform)
  })

  it('leaves an impossible selection empty', () => {
    const sample = monitorSamples({ ...all, groupIds: [-1] }, 'platform_group')
    expect(sample.snapshot.health.overall).toBe('unknown')
    expect(sample.matrix.items).toHaveLength(0)
    expect(sample.models).toHaveLength(0)
    expect(sample.errors).toHaveLength(0)
    expect(sample.users).toHaveLength(0)
  })
})
