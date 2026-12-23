import { describe, expect, it } from 'vitest'
import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import { buildCatalog, displayPrice, groupLabel, modelKind, money, success } from '../catalog'

function model(name: string, input = 2, output = 4): PlazaModel {
  return {
    name, platform: 'openai', official_pricing: null,
    pricing: {
      billing_mode: 'token', input_price: input / 1e6, output_price: output / 1e6, cache_read_price: null,
      cache_write_price: null, image_input_price: null, image_output_price: null, per_request_price: null, intervals: []
    }
  }
}

function group(id: number, name: string, ...models: PlazaModel[]) {
  return {
    id, name, models, rate_multiplier: 1, platform: 'openai', subscription_type: 'standard'
  } as ModelPlazaGroup
}

const at = new Date('2026-06-15T02:00:00Z')

describe('customer model center', () => {
  it('never mixes output price, account rate and group from separate offers', () => {
    const g = group(1, '标准', model('gpt-4.1', 1, 1))
    const low = group(2, '订阅', model('gpt-4.1', 3, 12))
    low.user_rate_multiplier = 0.2
    const rows = buildCatalog([g, low], at, 'UTC')
    expect(rows).toHaveLength(1)
    expect(rows[0].offers).toHaveLength(2)
    expect(rows[0].offer.group.id).toBe(2)
    expect(displayPrice(rows[0].offer, 1e6)).toMatchObject({ value: '$0.6', output: '$2.4' })
    expect(displayPrice(buildCatalog([g, low], at, 'UTC', 1)[0].offer, 1e3)).toMatchObject({ value: '$0.001', output: '$0.001' })
  })
  it('reselects the lowest input rate on a peak boundary and excludes unknown prices', () => {
    const first = model('deepseek-chat', 1)
    first.time_pricing = { timezone: 'Asia/Shanghai', periods: [{ start_time: '10:00', end_time: '12:00', multiplier: 3 }] }
    const groups = [group(1, 'A', first), group(2, 'B', model(first.name)), group(3, 'C', { ...first, pricing: null })]
    expect(buildCatalog(groups, at, 'UTC')[0].offer.group.id).toBe(2)
    expect(buildCatalog(groups, new Date(+at - 1), 'UTC')[0].offer.group.id).toBe(1)
    expect(buildCatalog(groups, at, 'UTC', 4)).toEqual([])
  })
  it('keeps the public id, suppresses hidden aliases, avoids local fixture names', () => {
    const g = group(1, '生产直连', ...['GPT-6.3-Astra', 'codex-auto-review', 'gpt-6-sol-openai-compact', 'private/*'].map(id => model(id)))
    expect(groupLabel(g)).toBe('通用对话')
    const results = buildCatalog([g], at, 'UTC')
    expect(results.map(m => m.id)).toEqual(['GPT-6.3-Astra'])
    expect(results[0].title).toBe('GPT-6.3 Astra')
  })
  it('distinguishes real zero, small numbers and missing data', () => {
    expect(money(0)).toBe('$0')
    expect(money(3e-9, 1000)).toBe('$0.000003')
    expect(money(null)).toBe('—')
    expect(success(0)).toBe('0%')
    expect(success(.9999)).toBe('>99.9%')
    expect(success(null)).toBe('—')
  })
  it('groups image, speech, embedding and video models by supported task', () => {
    expect(['gpt-image-2.5', 'grok-imagine', 'gemini-3-pro-image-preview', 'whisper-1', 'text-embedding-3', 'seedance-2'].map(id => modelKind(model(id))))
      .toEqual(['image', 'image', 'image', 'audio', 'other', 'video'])
    const video = { ...model('example'), pricing: null, video_tariffs: [
      { resolution: '1080p', billing_unit: 'per_second' as const, unit_price: .15, reference_video_multiplier: 2 },
      { resolution: '720p', billing_unit: 'per_second' as const, unit_price: .09, reference_video_multiplier: 1 }
    ] }
    const g = group(1, 'video', video)
    g.rate_multiplier = 20
    const row = buildCatalog([g], at, 'UTC')[0]
    expect(row.kind).toBe('video')
    expect(displayPrice(row.offer, 1e6)).toMatchObject({ value: '$0.09', suffix: '/ 秒 起' })
  })
})
