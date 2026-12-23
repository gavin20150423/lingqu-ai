import { describe, expect, it } from 'vitest'

import { buildVideoCapabilities, getVideoCapabilities } from '../videoCapabilities'
import { createXiaoVideoPricingRule } from '../xiaoVideoPricing'

const price = (model: string) => ({ ...createXiaoVideoPricingRule(), model, resolution: '720p' })

describe('buildVideoCapabilities', () => {
  it('combines resolutions under the upstream ID without importing a catalog or pricing alias', () => {
    const capabilities = buildVideoCapabilities(undefined, [
      { id: ' 47:movie ', resolution: '720p', durations: [8, 4], aspect_ratios: [' 16:9 ', '9:16'] },
      { id: '47:movie', resolution: '1080p', durations: [4, 6], aspect_ratios: ['16:9'], default_aspect_ratio: '16:9' },
      { id: 'movie', durations: [1] },
      { id: '51:movie', durations: [2] },
      { id: 'other', supports_audio: true }
    ], [{ from: ' movie ', to: ' 47:movie ' }], [price('movie')])
    expect(capabilities).toEqual({
      '47:movie': { durations: [4, 6, 8], aspect_ratios: ['16:9', '9:16'], default_aspect_ratio: '16:9' }
    })
  })

  it('replaces refreshed limits, preserves absent fields and models, and removes deleted models', () => {
    const previous = {
      main: {
        durations: [4, 8], aspect_ratios: ['16:9'], default_aspect_ratio: '16:9',
        max_references: { image: 3, video: 2, audio: 1 },
        supports_guidances: true, supports_start_frame: true, requires_start_frame: true, supports_end_frame: true
      },
      skipped: { supports_audio: false },
      deleted: { durations: [10] }
    }
    const result = buildVideoCapabilities(previous, [{
      id: 'main', aspect_ratios: ['9:16'], supports_guidances: false,
      supports_start_frame: false, requires_start_frame: false, supports_end_frame: false,
      max_references: { image: 0, video: 0, audio: 0 }
    }], [{ from: 'public', to: 'main' }], [price('skipped')])
    expect(result).toEqual({
      main: {
        durations: [4, 8], aspect_ratios: ['9:16'],
        supports_guidances: false, supports_start_frame: false, requires_start_frame: false, supports_end_frame: false,
        max_references: { image: 0, video: 0, audio: 0 }
      },
      skipped: { supports_audio: false }
    })
    expect(previous.main.default_aspect_ratio).toBe('16:9')
    expect(previous.main.max_references.video).toBe(2)
    expect(buildVideoCapabilities(previous, [], [], [])).toEqual({})
  })

  it('keeps flag-only rows and manual mappings without inferring support from price data', () => {
    const result = buildVideoCapabilities({ old: { durations: [7] } }, [
      { id: 'old', upstream_cost: 0.3, default_duration: 5 },
      { id: 'manual', supports_start_frame: true, requires_start_frame: true, supports_end_frame: false },
      { id: 'priced', resolution: '720p', default_duration: 8, cost_unit: 'second' },
      { id: 'direct', max_references: { image: 1, video: 0, audio: 0 } }
    ], [{ from: 'alias', to: 'manual' }], [price('old'), price('priced'), price(' direct ')])
    expect(result).toEqual({
      old: { durations: [7] },
      manual: { supports_start_frame: true, requires_start_frame: true, supports_end_frame: false },
      direct: { max_references: { image: 1, video: 0, audio: 0 } }
    })
  })

  it('uses the preferred channel for bare names and does not save wildcard-matched aliases', () => {
    const result = buildVideoCapabilities(null, [
      { id: '51:movie', durations: [1] },
      { id: '47:movie', durations: [2] },
      { id: 'sale-hd', durations: [3] }
    ], [{ from: 'sale-*', to: 'movie' }], [price('sale-hd')])
    expect(result).toEqual({ '47:movie': { durations: [2] } })
  })

  it('does not change the existing channel of a bare mapping during a partial refresh', () => {
    const previous = { '51:movie': { durations: [4], supports_watermark: false, generation_modes: ['text2video'] } }
    const result = buildVideoCapabilities(previous, [
      { id: '47:movie', durations: [9] },
      { id: '51:movie', durations: [4, 8] }
    ], [{ from: 'public', to: 'movie' }], [price('public')])
    expect(result).toEqual({
      '51:movie': { durations: [4, 8], supports_watermark: false, generation_modes: ['text2video'] }
    })
  })

  it('sanitizes invalid metadata and does not interpret object prototype names as capabilities', () => {
    const result = buildVideoCapabilities({
      malformed: ['4'],
      alias: {
        supports_audio: 'false', supports_end_frame: false, durations: [0, '2', 4, -1, 1.5, 3601],
        aspect_ratios: [' ', 7, ' 3:2 '], max_references: { image: 0, video: -1, audio: 1.5, other: 5 }
      }
    }, [], [{ from: 'alias', to: 'real' }], [price('malformed'), price('constructor')])
    expect(result).toEqual({
      real: { supports_end_frame: false, durations: [4], aspect_ratios: ['3:2'], max_references: { image: 0 } }
    })
    expect(getVideoCapabilities(result, '__proto__', 'constructor')).toBeUndefined()
  })
})

describe('getVideoCapabilities', () => {
  it('looks up the explicit channel, resolves bare IDs deterministically and falls back to saved aliases', () => {
    const map = { '51:m': { durations: [4] }, '47:m': { durations: [8] }, public: { durations: [9] } }
    expect(getVideoCapabilities(map, 'public', ' 51:m ')).toBe(map['51:m'])
    expect(getVideoCapabilities(map, 'public', 'm')).toBe(map['47:m'])
    expect(getVideoCapabilities(map, 'public', 'unlisted')).toBe(map.public)
    expect(getVideoCapabilities(map, 'none', '48:m')).toBeUndefined()
    const aliases = { '51:m': map['51:m'], '48:m': map['47:m'] }
    expect(getVideoCapabilities(aliases, 'public', 'm')).toBe(aliases['48:m'])
  })
})
