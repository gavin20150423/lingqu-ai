import type { VideoModel, CreateVideoRequest } from '@/api/video'
import { isRetiredVideoModel, resolveVideoCapability, type VideoModelCapability } from '@/utils/videoCapabilities'

type Pricing = {
  billing_unit: string
  resolution: string
  unit_price: string
  audio_unit_price?: string
  reference_video_multiplier?: number
  currency: string
}

export type VideoPriceOffer = Pricing & {
  // Only local fixtures carry a simulated free-slot snapshot, in scheduler order.
  sampleAvailable?: boolean
  reference_video_multiplier: number
  durations?: number[]
  aspect_ratios?: string[]
  supports_guidances?: boolean
  supports_start_frame?: boolean
  requires_start_frame?: boolean
  supports_end_frame?: boolean
  max_references?: VideoModel['max_references']
}

type PriceSelection = {
  aspectRatio?: string
  start?: boolean
  end?: boolean
  images?: number
  videos?: number
  audios?: number
}

export type ModelMetadata = VideoModel & {
  display_name?: string
  generation_modes?: string[]
  qualities?: string[]
  default_quality?: string
  supports_watermark?: boolean
  pricing_variants?: Pricing[]
  price_offers?: VideoPriceOffer[]
}

export type OutputPlan = CreateVideoRequest & {
  quality?: string
  generation_mode?: string
  watermark?: boolean
}

export type VideoOption = VideoModelCapability & {
  supportsUploads: boolean
  metadata: ModelMetadata
  modes: string[]
  qualities: string[]
}

const list = (values?: string[]) => Array.isArray(values)
  ? [...new Set(values.filter(value => typeof value === 'string' && !!value.trim()))] : []

// Keep retired sources available to history, never to a new generation.
export function videoOptions(rows: ModelMetadata[]): VideoOption[] {
  return rows.flatMap(row => {
    if (!row?.id || typeof row.id !== 'string' || isRetiredVideoModel(row)) return []
    const metadata = {
      ...row,
      resolutions: list(row.resolutions),
      durations: Array.isArray(row.durations)
        ? row.durations.filter(value => Number.isSafeInteger(value) && value > 0)
        : [],
      aspect_ratios: list(row.aspect_ratios),
    }
    const base = resolveVideoCapability(metadata)
    const value: VideoOption = {
      ...base,
      supportsUploads: row.supports_uploads === true,
      metadata,
      label: typeof row.display_name === 'string' && row.display_name.trim() || base.label,
      modes: list(row.generation_modes),
      qualities: list(row.qualities),
      aspectRatios: Object.fromEntries(base.resolutions.map(size => [size, base.aspectRatios['*']])),
    }
    if (value.requiresStartFrame && row.supports_start_frame == null) value.supportsStartFrame = true
    if (value.requiresStartFrame && !value.supportsStartFrame) return []
    if (!value.supportsStartFrame) value.supportsEndFrame = false
    if (value.requiresStartFrame) value.maxReferences.image = 0
    if (value.capabilitySource === 'aistartlab') {
      if (!value.supportsStartFrame && !value.maxReferences.image) {
        value.maxReferences.video = 0
        value.maxReferences.audio = 0
      }
    } else if (!value.maxReferences.image && !value.maxReferences.video) value.maxReferences.audio = 0
    if (!value.resolutions.length || !value.durations.length) return []
    if (!value.resolutions.includes(value.defaultResolution)) value.defaultResolution = value.resolutions[0]
    const ratios = value.aspectRatios[value.defaultResolution]
    if (!ratios.includes(value.defaultAspectRatio)) value.defaultAspectRatio = ratios[0]
    if (!value.durations.includes(value.defaultDuration)) value.defaultDuration = value.durations[0]
    return [value]
  })
}

export function modeName(value: string) {
  const labels: Record<string, string> = {
    text_to_video: '文生视频', image_to_video: '图生视频', video_to_video: '视频转绘',
    reference_to_video: '参考生视频', first_last_frame_to_video: '首尾帧生成',
    t2v: '文生视频', i2v: '图生视频', r2v: '参考生视频',
  }
  return labels[value.toLowerCase()] || value
}

const usd = new Intl.NumberFormat('en-US', {
  style: 'currency', currency: 'USD', minimumFractionDigits: 2, maximumFractionDigits: 8,
})

function matchesOffer(offer: VideoPriceOffer, duration: number, selection: PriceSelection) {
  if (offer.durations?.length && !offer.durations.some(seconds => Number(seconds) === duration)) return false
  if (selection.aspectRatio && offer.aspect_ratios?.length && !offer.aspect_ratios.includes(selection.aspectRatio)) return false
  // A catalogue entry may not specify a frame mode. Only explicit choices narrow the range.
  if (selection.start === false && offer.requires_start_frame) return false
  if (selection.start && offer.supports_start_frame === false) return false
  if (selection.end && offer.supports_end_frame === false) return false
  const { images = 0, videos = 0, audios = 0 } = selection
  if (offer.supports_guidances === false && (images || videos || audios)) return false
  const limits = offer.max_references
  return images <= (limits?.image ?? Infinity) &&
    videos <= (limits?.video ?? Infinity) &&
    audios <= (limits?.audio ?? Infinity)
}

const scale = BigInt(100_000_000)

// Rates are non-negative NUMERIC(20,8) decimals. Keep the integer representation
// through all multiplications, then round the order total once, just like the server.
function fixedRate(value: string | number) {
  let text = String(value).trim()
  // Local preview numbers such as 0.00000001 stringify as 1e-8.
  if (/e-/i.test(text)) {
    const numeric = Number(text)
    text = numeric.toFixed(8)
    if (!(numeric > 0) || Number(text) !== numeric) return undefined
  }
  const parts = /^(\d{1,12})(?:\.(\d{1,8})0*)?$/.exec(text)
  if (!parts) return undefined
  return BigInt(parts[1] + (parts[2] ?? '').padEnd(8, '0'))
}

export function priceLine(price: Pricing, duration: number, audio: boolean, multiplier: number) {
  if (price.billing_unit !== 'per_second' && price.billing_unit !== 'per_request') return undefined
  const base = fixedRate(price.unit_price)
  const extra = audio ? fixedRate(price.audio_unit_price ?? 0) : BigInt(0)
  const factor = fixedRate(multiplier)
  if (base === undefined || extra === undefined || factor === undefined || factor < scale) return undefined
  const perSecond = price.billing_unit === 'per_second'
  const total = (base + extra) * BigInt(perSecond ? duration : 1) * factor
  const rounded = (total + scale / BigInt(2)) / scale
  const value = Number(rounded.toString() + 'e-8')
  if (value >= 1e12) return undefined
  const unit = usd.format(Number((base + extra).toString() + 'e-8'))
  const unitLabel = unit + (perSecond ? '/秒 × ' + duration + ' 秒' : '/次')
    + (multiplier > 1 ? ' · 参考视频 ×' + multiplier : '')
  return { value, unitLabel }
}

export function priceQuote(
  model: VideoOption, resolution: string, duration: number, audio: boolean, videoReference: boolean,
  selection: PriceSelection = {},
): { min: number; max: number; count: number; label: string; unitLabel?: string; simulated?: string } | undefined {
  if (!Number.isSafeInteger(duration) || duration <= 0) return undefined
  const { price_offers: offers, pricing_variants: variants } = model.metadata
  const hasVideo = videoReference || (selection.videos ?? 0) > 0
  if (!offers?.length) {
    // Older catalogues may only have a model-wide multiplier.
    const price = Array.isArray(variants) && variants.find(v => v?.resolution === resolution && v.currency === 'USD')
    if (!price) return undefined
    const line = priceLine(price, duration, audio, hasVideo ? price.reference_video_multiplier ?? model.referenceVideoMultiplier : 1)
    if (!line) return undefined
    return { min: line.value, max: line.value, count: 1, label: usd.format(line.value), unitLabel: line.unitLabel }
  }

  const request = hasVideo && !selection.videos ? { ...selection, videos: 1 } : selection
  let min = Infinity, max = 0, count = 0
  let simulated: string | undefined
  let unitLabel: string | undefined
  for (const offer of offers) {
    if (offer?.resolution !== resolution || offer.currency !== 'USD' || !matchesOffer(offer, duration, request)) continue
    const line = priceLine(offer, duration, audio, hasVideo ? offer.reference_video_multiplier : 1)
    if (!line) continue
    // Several capability combinations can share the same price. Old catalogues may differ.
    if (!count) unitLabel = line.unitLabel
    else if (unitLabel !== line.unitLabel) unitLabel = undefined
    const { value } = line
    if (offer.sampleAvailable && simulated === undefined) simulated = usd.format(value)
    min = Math.min(min, value)
    max = Math.max(max, value)
    count++
  }
  if (!count) return undefined
  const label = min === max ? usd.format(min) : usd.format(min) + ' – ' + usd.format(max)
  return { min, max, count, label, unitLabel, simulated }
}

export function priceHint(
  model: VideoOption, resolution: string, duration: number, audio: boolean, videoReference: boolean,
  selection?: PriceSelection,
) {
  return priceQuote(model, resolution, duration, audio, videoReference, selection)?.label
}
