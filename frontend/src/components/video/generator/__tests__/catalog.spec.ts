import { describe, expect, it } from 'vitest'
import { priceHint, priceQuote, videoOptions, type VideoPriceOffer } from '../catalog'

const base: VideoPriceOffer = {
  resolution: '720p', currency: 'USD', billing_unit: 'per_second',
  unit_price: '0.05', audio_unit_price: '0.01', reference_video_multiplier: 1.5,
}

function option(...offers: Partial<VideoPriceOffer>[]) {
  return videoOptions([{
    id: 'video-public', object: 'model', owned_by: 'video',
    resolutions: ['720p', '1080p'], durations: [4, 8], aspect_ratios: ['16:9', '9:16'],
    reference_video_multiplier: 3, supports_audio: true,
    pricing_variants: [{ ...base, unit_price: '0.09', reference_video_multiplier: undefined }],
    price_offers: offers.map(offer => ({ ...base, ...offer })),
  }])[0]
}

describe('video price quotes', () => {
  it('shows the shared unit rate once and applies the reference multiplier once, even with multiple matches', () => {
    const offer = { unit_price: '0.15', audio_unit_price: '0' }
    const model = option(offer, { ...offer, aspect_ratios: ['16:9'] }, { ...offer, durations: [5] })
    expect(priceQuote(model, '720p', 5, false, false)).toMatchObject({
      count: 3, min: 0.75, max: 0.75, label: '$0.75', unitLabel: '$0.15/秒 × 5 秒',
    })
    expect(priceQuote(model, '720p', 5, true, true, {videos: 2})).toMatchObject({
      count: 3, min: 1.125, max: 1.125, label: '$1.125', unitLabel: '$0.15/秒 × 5 秒 · 参考视频 ×1.5',
    })
    expect(priceQuote(option({billing_unit: 'per_request', unit_price:'0'}), '720p', 8, false, false))
      .toMatchObject({ label: '$0.00', unitLabel: '$0.00/次' })
  })

  it('keeps the billing unit, audio rate and video multiplier on each offer together', () => {
    const model = option(
      {},
      { billing_unit: 'per_request', unit_price: '0.60', audio_unit_price: '0.20', reference_video_multiplier: 1 },
      { resolution: '1080p', unit_price: '2' },
    )
    expect(priceHint(model, '720p', 8, false, false)).toBe('$0.40 – $0.60')
    expect(priceQuote(model, '720p', 8, true, true)).toEqual({
      min: 0.72, max: 0.8, count: 2, label: '$0.72 – $0.80',
    })
    expect(priceHint(model, '720p', 8, true, false, { videos: 2 })).toBe('$0.72 – $0.80')
    expect(priceHint(model, '1080p', 8, false, false)).toBe('$16.00')
  })

  it('distinguishes unknown frame choices from an explicit request without a start frame', () => {
    const model = option(
      { requires_start_frame: true, supports_end_frame: false },
      { unit_price: '0.10', supports_start_frame: false, supports_end_frame: false },
      { unit_price: '0.15', requires_start_frame: true, supports_start_frame: true, supports_end_frame: true },
    )
    expect(priceQuote(model, '720p', 8, false, false)?.count).toBe(3)
    expect(priceHint(model, '720p', 8, false, false, { start: false })).toBe('$0.80')
    expect(priceHint(model, '720p', 8, false, false, { start: true })).toBe('$0.40 – $1.20')
    expect(priceHint(model, '720p', 8, false, false, { start: true, end: true })).toBe('$1.20')
  })

  it('uses only offers matching the requested duration, aspect ratio and reference counts', () => {
    const model = option(
      { durations: [4] }, { aspect_ratios: ['9:16'] }, { supports_guidances: false },
      { max_references: { image: 1 } }, { max_references: { video: 0 } }, { max_references: { audio: 0 } },
      {
        unit_price: '0.10', durations: [8], aspect_ratios: ['16:9'],
        supports_guidances: true, max_references: { image: 2, video: 1, audio: 1 },
      },
    )
    const settings = { aspectRatio: '16:9', images: 2, videos: 1, audios: 1 }
    expect(priceQuote(model, '720p', 8, false, true, settings)).toEqual({
      min: 1.2, max: 1.2, count: 1, label: '$1.20', unitLabel: '$0.10/秒 × 8 秒 · 参考视频 ×1.5',
    })
    expect(priceHint(model, '720p', 8, false, true, { ...settings, images: 3 })).toBeUndefined()
    expect(priceHint(option({ max_references: { video: 0 } }), '720p', 8, false, true)).toBeUndefined()
  })

  it('preserves zero, tiny amounts and equal totals from different rate formulas', () => {
    expect(priceHint(option({ unit_price: '0' }), '720p', 8, false, false)).toBe('$0.00')
    expect(priceHint(option({ unit_price: '0.00000001' }), '720p', 8, false, false)).toBe('$0.00000008')
    const model = option({}, { unit_price: '0.48', audio_unit_price: '0', billing_unit: 'per_request' })
    expect(priceQuote(model, '720p', 8, true, false)).toEqual({
      min: 0.48, max: 0.48, count: 2, label: '$0.48',
    })
  })

  it('rounds half up to eight decimals only after multiplying duration and reference rates', () => {
    const tiny = option({unit_price: '0.00000001', reference_video_multiplier: 1.5})
    expect(priceQuote(tiny, '720p', 5, false, true)).toMatchObject({
      label: '$0.00000008', min: 0.00000008, max: 0.00000008,
    })
    expect(priceQuote(option({unit_price: String(1e-8)}), '720p', 5, false, true)?.max).toBe(0.00000008)
    const fraction = option({unit_price: '0.33333333', reference_video_multiplier: 1.5, billing_unit: 'per_request'})
    expect(priceQuote(fraction, '720p', 8, false, true)).toMatchObject({ label: '$0.50', max: 0.5 })
    expect(priceQuote(option({unit_price:'0.000000001'}), '720p', 5, false, false)).toBeUndefined()
    expect(priceQuote(option({unit_price:'200000000000'}), '720p', 5, false, false)).toBeUndefined()
  })

  it('does not substitute a legacy rate for unmatched or invalid offers', () => {
    const model = option(
      { currency: 'EUR' }, { billing_unit: 'hour' }, { unit_price: '' }, { unit_price: '-1' },
      { unit_price: 'NaN' }, { audio_unit_price: '-0.02' }, { reference_video_multiplier: 0 },
    )
    expect(priceQuote(model, '720p', 8, true, true)).toBeUndefined()
    expect(priceHint(option({ resolution: '1080p' }), '720p', 8, false, false)).toBeUndefined()
  })

  it('uses the legacy variant and model multiplier only for catalogues without offers', () => {
    const model = option()
    expect(priceHint(model, '720p', 8, true, true)).toBe('$2.40')
    delete model.metadata.price_offers
    expect(priceQuote(model, '720p', 8, true, true)).toEqual({
      min: 2.4, max: 2.4, count: 1, label: '$2.40', unitLabel: '$0.10/秒 × 8 秒 · 参考视频 ×3',
    })
    model.metadata.pricing_variants![0].reference_video_multiplier = 1.5
    expect(priceQuote(model, '720p', 8, true, true)?.label).toBe('$1.20')
  })
})
