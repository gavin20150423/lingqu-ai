import type { VideoStability, VideoTariff } from '@/api/admin/videoTariffs'
import type { Account, AdminGroup } from '@/types'
import { channelStatus } from '@/components/account/videoAccountList'
import { buildVideoCapabilities, getVideoCapabilities } from '@/components/account/videoCapabilities'
import { readXiaoVideoPricing, validateXiaoVideoPricing } from '@/components/account/xiaoVideoPricing'
import { isLegacyVideoAccount, VIDEO_ACCOUNT_PROTOCOL } from '@/components/account/xiaoVideoProtocol'
import type { ModelMetadata, VideoPriceOffer } from './catalog'

export type VideoSampleGroup = { id: number; name: string; models: ModelMetadata[] }

type SampleRate = {
  order: number
  id: string
  preferred: boolean
  duration: number
  ratio?: string
  offer: VideoPriceOffer
}

function available(account: Account, now: number) {
  if (!Number.isSafeInteger(account.id) || account.id >= 0 || account.platform !== 'xiaoapi') return false
  if (!account.schedulable || channelStatus(account, now) !== 'active' || isLegacyVideoAccount(account)) return false
  if (account.overload_until && Date.parse(account.overload_until) > now) return false
  if (account.auto_pause_on_expired && account.expires_at != null && account.expires_at * 1000 <= now) return false
  return true
}

function sampleRates(account: Account, order: number, tariffs: VideoTariff[]): SampleRate[] {
  const credentials = account.credentials ?? {}
  const rules = readXiaoVideoPricing(credentials.video_pricing)
  if (validateXiaoVideoPricing(rules)) return []
  const mappings = Object.entries(credentials.model_mapping ?? {}).flatMap(([from, to]) =>
    typeof to === 'string' && to.trim() ? [{ from: from.trim(), to: to.trim() }] : []
  )
  const prefixes = mappings.filter(m => m.from.endsWith('*')).sort((a, b) => b.from.length - a.from.length)
  const capabilities = buildVideoCapabilities(credentials.video_capabilities, [], mappings, rules)

  return rules.flatMap(rule => {
    const id = rule.model.trim()
    const price = tariffs.find(t => t.model === id && t.resolution === rule.resolution.trim())
    if (!price) return []
    const mapping = mappings.find(m => m.from === id) ?? prefixes.find(m => id.startsWith(m.from.slice(0, -1)))
    const limits = getVideoCapabilities(capabilities, id, mapping?.to ?? id)
    const refs = limits?.max_references
    // Select individual fields here. Stored metadata can include an upstream
    // display name and other account-specific values that are not public.
    const offer: VideoPriceOffer = {
      sampleAvailable: account.concurrency <= 0 || (account.current_concurrency ?? 0) < account.concurrency,
      resolution: rule.resolution.trim(),
      currency: 'USD',
      billing_unit: price.billing_unit,
      unit_price: String(price.unit_price),
      audio_unit_price: '0',
      reference_video_multiplier: price.reference_video_multiplier,
      durations: limits?.durations,
      aspect_ratios: limits?.aspect_ratios,
      supports_guidances: limits?.supports_guidances,
      supports_start_frame: limits?.supports_start_frame,
      requires_start_frame: limits?.requires_start_frame,
      supports_end_frame: limits?.supports_end_frame,
      max_references: refs && { image: refs.image ?? 0, video: refs.video ?? 0, audio: refs.audio ?? 0 }
    }
    return { id, order, preferred: rule.default_resolution, duration: rule.default_duration, ratio: limits?.default_aspect_ratio, offer }
  })
}

function publicModel(rates: SampleRate[]): ModelMetadata {
  const primary = rates.find(rate => rate.preferred) ?? rates[0]
  const offers = [...rates].sort((a,b) => a.order-b.order).map(rate => rate.offer)
  const limit = (kind: 'image' | 'video' | 'audio') =>
    Math.max(...offers.map(offer => offer.max_references?.[kind] ?? 0))
  // The controls show the union. Quotes use each offer's own restrictions.
  return {
    id: primary.id,
    object: 'model',
    owned_by: 'video',
    capability_source: VIDEO_ACCOUNT_PROTOCOL,
    supports_uploads: false,
    supports_audio: false,
    resolutions: [...new Set(offers.map(offer => offer.resolution))],
    durations: [...new Set(rates.flatMap(rate => rate.offer.durations ?? [rate.duration]))].sort((a, b) => a - b),
    aspect_ratios: [...new Set(rates.flatMap(rate => rate.offer.aspect_ratios ?? [rate.ratio ?? '16:9']))],
    default_resolution: primary.offer.resolution,
    default_duration: primary.duration,
    default_aspect_ratio: primary.ratio ?? primary.offer.aspect_ratios?.[0] ?? '16:9',
    supports_guidances: offers.some(offer => offer.supports_guidances ?? !!offer.max_references),
    supports_start_frame: offers.some(offer => offer.supports_start_frame || offer.requires_start_frame),
    requires_start_frame: offers.every(offer => offer.requires_start_frame),
    supports_end_frame: offers.some(offer => offer.supports_end_frame),
    max_references: { image: limit('image'), video: limit('video'), audio: limit('audio') },
    reference_video_multiplier: Math.max(...offers.map(offer => offer.reference_video_multiplier)),
    price_offers: offers
  }
}

export function sampleVideoGroups(accounts: Account[], groups: AdminGroup[], tariffs: VideoTariff[]): VideoSampleGroup[] {
  const now = Date.now()
  const channels = accounts.filter(account => available(account, now))
  const byPriority = [...channels].sort((a,b) => a.priority-b.priority ||
    (a.last_used_at ?? '').localeCompare(b.last_used_at ?? '') || a.id-b.id)
  const rates = new Map(byPriority.map((account, order) => [account.id, sampleRates(account, order, tariffs)]))
  return groups.flatMap(({ id, name, status, platform }) => {
    if (!Number.isSafeInteger(id) || id >= 0 || status !== 'active' || platform !== 'xiaoapi') return []
    const byModel = new Map<string, SampleRate[]>()
    for (const channel of channels) {
      if (!channel.group_ids?.includes(id)) continue
      for (const rate of rates.get(channel.id) ?? []) {
        const variants = byModel.get(rate.id) ?? []
        variants.push(rate)
        byModel.set(rate.id, variants)
      }
    }
    if (!byModel.size) return []
    return [{ id, name, models: [...byModel.values()].map(publicModel) }]
  })
}

export type RouteScenario = 'normal' | 'busy' | 'unstable' | 'fallback'

// Admin-only explanation of this local scenario. Never share this result over
// the preview channel. Only the public catalogue above goes to the studio.
export function simulateVideoRoutes(accounts: Account[], stats: VideoStability[], tariff: VideoTariff, group: number, duration: number, reference: boolean, scenario: RouteScenario) {
  const now = Date.now()
  const rows = accounts.flatMap(account => {
    if (!account.group_ids?.includes(group)) return []
    const rule = readXiaoVideoPricing(account.credentials?.video_pricing)
      .find(r => r.model === tariff.model && r.resolution === tariff.resolution)
    if (!rule) return []
    const offer = sampleRates(account, 0, [tariff])[0]?.offer
    const raw = Number(account.credentials?.reference_video_multiplier)
    const multiplier = Number.isFinite(raw) && raw >= 1 ? raw
      : String(account.credentials?.base_url).toLowerCase().includes('aistarslab.com') ? 1.5 : 1
    const cost = typeof rule.cost_per_unit === 'number'
      ? Number((rule.cost_per_unit * (rule.billing_unit === 'per_request' ? 1 : duration) * (reference ? multiplier : 1)).toFixed(8)) : null
    const history = stats.find(row => row.account_id === account.id && row.model === tariff.model)
    const count = history ? history.successes + history.failures : 0
    let rate = history && count ? history.successes / count : 0
    if (scenario === 'unstable' && account.id === -105) rate = 0.85
    if (scenario === 'fallback' && (account.id === -105 || account.id === -101)) rate = account.id === -105 ? 0.85 : 0.93
    const tier = count < 10 ? 1 : rate >= 0.95 ? 0 : 2
    const busy = scenario === 'busy' && account.id === -105
    const reason = !available(account, now) ? 'inactive'
      : !offer || (offer.durations?.length && !offer.durations.includes(duration)) || (reference && (offer.supports_guidances === false || !offer.max_references?.video)) ? 'unsupported'
        : busy || !offer.sampleAvailable ? 'busy' : ''
    return [{ account, cost, rule, tier, rate, count, reason, busy }]
  })
  return rows.sort((a, b) => Number(!!a.reason) - Number(!!b.reason) || a.tier - b.tier ||
    (a.tier === 2 ? b.rate - a.rate : 0) || (a.cost ?? Infinity) - (b.cost ?? Infinity) ||
    a.account.priority - b.account.priority || (a.account.last_used_at ?? '').localeCompare(b.account.last_used_at ?? '') ||
    a.account.id - b.account.id)
}
