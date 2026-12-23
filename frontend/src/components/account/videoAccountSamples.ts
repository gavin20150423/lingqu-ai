import type { VideoStability, VideoTariff } from '@/api/admin/videoTariffs'
import type { Account, AdminGroup } from '@/types'
import type { VideoCapabilities } from './videoCapabilities'
import type { XiaoVideoPricingRule } from './xiaoVideoPricing'
import { VIDEO_ACCOUNT_PROTOCOL } from './xiaoVideoProtocol'

interface SampleModel {
  model: string
  upstream: string
  prices: Record<string, number>
  perRequest?: boolean
  durations: number[]
  ratios?: string[]
  frames?: 'first' | 'both' | 'required'
  images: number
  videos?: number
  audios?: number
}

interface SampleChannel {
  name: string
  host: string
  notes: string
  status: 'active' | 'inactive' | 'error'
  concurrency: number
  referenceMultiplier?: number
  groups: number[]
  minutesAgo: number | null
  models: SampleModel[]
}

function sampleGroup(name: string, index: number, created: string): AdminGroup {
  return {
    id: -(index + 1), name, description: null, platform: 'xiaoapi', status: 'active', sort_order: index,
    created_at: created, updated_at: created, subscription_type: 'standard', is_exclusive: false,
    rate_multiplier: 1, daily_limit_usd: null, weekly_limit_usd: null, monthly_limit_usd: null,
    video_rate_independent: false, video_rate_multiplier: 1,
    video_price_480p: null, video_price_720p: null, video_price_1080p: null,
    peak_rate_enabled: false, peak_start: '', peak_end: '', peak_rate_multiplier: 1,
    profit_control_enabled: false, profit_min_margin: 0, profit_safety_buffer: 0,
    model_pricing: [], model_routing: null, model_routing_enabled: false,
    fallback_group_id: null, fallback_group_id_on_invalid_request: null,
    allow_image_generation: false, allow_batch_image_generation: false, image_count_billing: false,
    image_rate_independent: false, image_rate_multiplier: 1,
    batch_image_discount_multiplier: 1, batch_image_hold_multiplier: 1,
    image_price_1k: null, image_price_2k: null, image_price_4k: null,
    audio_realtime_price_per_min: null, audio_tts_price_per_million_chars: null, audio_stt_price_per_hour: null,
    web_search_price_per_call: null, search_price_per_1k: null,
    allow_live: false, claude_code_only: false, long_context_pricing_enabled: false,
    require_oauth_only: false, require_privacy_set: false, mcp_xml_inject: false,
    force_openai_fast: false, force_openai_ultrafast: false, free_openai_fast: false
  }
}

function sampleCredentials(channel: SampleChannel) {
  const mapping: Record<string, string> = {}
  const pricing: XiaoVideoPricingRule[] = []
  const capabilities: Record<string, VideoCapabilities> = {}
  for (const spec of channel.models) {
    mapping[spec.model] = spec.upstream
    capabilities[spec.upstream] = {
      durations: spec.durations,
      aspect_ratios: spec.ratios ?? ['16:9', '9:16'],
      default_aspect_ratio: '16:9',
      supports_audio: false,
      supports_guidances: spec.images > 0,
      supports_start_frame: !!spec.frames,
      requires_start_frame: spec.frames === 'required',
      supports_end_frame: spec.frames === 'both',
      max_references: { image: spec.images, video: spec.videos ?? 0, audio: spec.audios ?? 0 }
    }
    Object.entries(spec.prices).forEach(([resolution, amount], index) => {
      pricing.push({
        model: spec.model, resolution, billing_unit: spec.perRequest ? 'per_request' : 'per_second',
        cost_per_unit: amount, price_per_second: 0, audio_price_per_second: 0,
        default_resolution: index === 0, default_duration: spec.durations[0]
      })
    })
  }
  return {
    base_url: `https://${channel.host}.example.com/v1`,
    video_protocol: VIDEO_ACCOUNT_PROTOCOL,
    video_markup_multiplier: 1.3,
    reference_video_multiplier: channel.referenceMultiplier ?? (channel.models.some(spec => spec.videos) ? 1.5 : 1),
    model_mapping: mapping, video_pricing: pricing, video_capabilities: capabilities
  }
}

export function createEmptyVideoAccountSample(id: number): Account {
  const now = new Date().toISOString()
  return {
    id, name: '', notes: '', platform: 'xiaoapi', type: 'apikey',
    credentials: {
      base_url: '', video_protocol: VIDEO_ACCOUNT_PROTOCOL, video_markup_multiplier: 1.3,
      model_mapping: {}, video_pricing: [], video_capabilities: {}
    },
    credentials_status: { has_api_key: false },
    group_ids: [], concurrency: 1, priority: 1, proxy_id: null,
    status: 'active', schedulable: true, error_message: null,
    created_at: now, updated_at: now, last_used_at: null,
    expires_at: null, auto_pause_on_expired: true,
    rate_limited_at: null, rate_limit_reset_at: null, overload_until: null,
    temp_unschedulable_until: null, temp_unschedulable_reason: null,
    session_window_start: null, session_window_end: null, session_window_status: null
  }
}

// Local preview only. All endpoints, prices and model limits are fictional.
export function createVideoAccountSamples() {
  const now = Date.now()
  const minutesAgo = (minutes: number) => new Date(now - minutes * 60_000).toISOString()
  const created = minutesAgo(30 * 24 * 60)
  const groups = ['视频标准组', '高清创作组', '团队项目组', '渠道测试组']
    .map((name, index) => sampleGroup(name, index, created))
  const channels: SampleChannel[] = [
    {
      name: '即梦创作', host: 'jimeng', notes: '商品短片与日常创作',
      status: 'active', concurrency: 6, groups: [-1, -2], minutesAgo: 2,
      models: [
        { model: 'seedance-2.0', upstream: '47:seedance-2.0-pro', prices: { '720p': 0.08, '1080p': 0.16 },
          durations: [5, 10], ratios: ['16:9', '9:16', '1:1'], frames: 'both', images: 3, videos: 1 },
        { model: 'seedance-2.0-fast', upstream: '47:seedance-2.0-fast', prices: { '720p': 0.25 }, perRequest: true,
          durations: [4, 6, 8], frames: 'required', images: 1 }
      ]
    },
    {
      name: '可灵专业版', host: 'kling', notes: '人物动作与镜头控制',
      status: 'active', concurrency: 8, groups: [-2, -3], minutesAgo: 13,
      models: [
        { model: 'kling-v3', upstream: 'kling-v3-pro', prices: { '1080p': 0.18, '720p': 0.11 },
          durations: [5, 10], ratios: ['16:9', '9:16', '1:1', '4:3'], frames: 'both', images: 4, videos: 2, audios: 1 }
      ]
    },
    {
      name: 'Veo 高清', host: 'veo', notes: '品牌广告与高清成片',
      status: 'active', concurrency: 4, groups: [-2], minutesAgo: 36,
      models: [
        { model: 'veo-3', upstream: 'veo-3.0-generate-hd', prices: { '1080p': 1.6 }, perRequest: true,
          durations: [8], frames: 'both', images: 2 },
        { model: 'veo-3-fast', upstream: 'veo-3.0-fast-generate', prices: { '720p': 0.09 },
          durations: [4, 6, 8], frames: 'first', images: 1 }
      ]
    },
    {
      name: '云帆视频', host: 'hailuo', notes: '快速预览分镜，按次采购',
      status: 'active', concurrency: 10, groups: [-1, -3], minutesAgo: 74,
      models: [
        { model: 'seedance-2.0', upstream: 'motion-standard', prices: { '720p': 0.15 }, perRequest: true,
          durations: [5], frames: 'first', images: 1 },
        { model: 'hailuo-2.3-fast', upstream: 'minimax-hailuo-2.3-fast', prices: { '480p': 0.03, '720p': 0.05 },
          durations: [6, 10], frames: 'first', images: 1 }
      ]
    },
    {
      name: '星河视频聚合', host: 'xinghe', notes: '通义万相与即梦双渠道',
      status: 'active', concurrency: 5, groups: [-1, -3], minutesAgo: 218, referenceMultiplier: 1.2,
      models: [
        { model: 'wan-2.6', upstream: 'wan-2.6-i2v', prices: { '720p': 0.06, '1080p': 0.12 },
          durations: [5, 8, 10], frames: 'required', images: 2, videos: 1 },
        { model: 'seedance-2.0', upstream: '51:seedance-2.0-standard', prices: { '720p': 0.05 },
          durations: [5], frames: 'first', images: 1, videos: 1 }
      ]
    },
    {
      name: 'PixVerse 特效', host: 'pixverse', notes: '暂停节日特效任务',
      status: 'inactive', concurrency: 3, groups: [-1, -4], minutesAgo: 1630,
      models: [
        { model: 'pixverse-v5', upstream: 'pixverse-v5-effects', prices: { '720p': 0.36 }, perRequest: true,
          durations: [5], frames: 'first', images: 1 }
      ]
    },
    {
      name: 'Runway 分镜', host: 'runway', notes: '测试组试用',
      status: 'error', concurrency: 2, groups: [-4], minutesAgo: 3180,
      models: [
        { model: 'runway-gen4', upstream: 'runway-gen4-turbo', prices: { '720p': 0.1 },
          durations: [5, 10], frames: 'both', images: 2 }
      ]
    },
    {
      name: 'Luma 备用', host: 'luma', notes: '备用文生视频渠道',
      status: 'inactive', concurrency: 1, groups: [-4], minutesAgo: null,
      models: [
        { model: 'luma-ray-2', upstream: 'luma-ray-2-flash', prices: { '720p': 0.04 },
          durations: [5, 9], images: 0 }
      ]
    }
  ]
  const accounts = channels.map((channel, index): Account => ({
    ...createEmptyVideoAccountSample(-(101 + index)),
    priority: channel.host === 'xinghe' ? 2 : 1,
    name: channel.name, notes: channel.notes,
    credentials: sampleCredentials(channel), credentials_status: { has_api_key: true },
    group_ids: channel.groups, concurrency: channel.concurrency,
    current_concurrency: channel.status === 'active' ? Math.min(channel.concurrency, (index * 3 + 4) % 5) : 0,
    status: channel.status, schedulable: channel.status === 'active',
    error_message: channel.status === 'error' ? '上游响应超时' : null,
    created_at: created, updated_at: minutesAgo(24 * 60),
    last_used_at: channel.minutesAgo === null ? null : minutesAgo(channel.minutesAgo)
  }))
  // These are independent retail fixtures. Edits to account costs cannot change them.
  function price(model: string, resolution: string, unit_price: number, reference_video_multiplier = 1, billing_unit: VideoTariff['billing_unit'] = 'per_second'): VideoTariff {
    return { model, resolution, unit_price, reference_video_multiplier, billing_unit }
  }
  const tariffs = [
    price('seedance-2.0', '720p', 0.15, 1.5), price('seedance-2.0', '1080p', 0.25, 1.5),
    price('seedance-2.0-fast', '720p', 0.45, 1, 'per_request'),
    price('kling-v3', '720p', 0.18, 1.5), price('kling-v3', '1080p', 0.29, 1.5),
    price('veo-3', '1080p', 2.4, 1, 'per_request'), price('veo-3-fast', '720p', 0.14),
    price('hailuo-2.3-fast', '480p', 0.06), price('hailuo-2.3-fast', '720p', 0.09),
    price('wan-2.6', '720p', 0.12, 1.5), price('wan-2.6', '1080p', 0.2, 1.5),
    price('pixverse-v5', '720p', 0.55, 1, 'per_request'), price('runway-gen4', '720p', 0.17),
    price('luma-ray-2', '720p', 0.08)
  ]
  const stability: VideoStability[] = [
    { account_id: -101, model: 'seedance-2.0', successes: 99, failures: 1 },
    { account_id: -105, model: 'seedance-2.0', successes: 97, failures: 3 },
    { account_id: -104, model: 'seedance-2.0', successes: 78, failures: 22 },
    { account_id: -102, model: 'kling-v3', successes: 52, failures: 2 },
    { account_id: -103, model: 'veo-3', successes: 6, failures: 0 },
    { account_id: -107, model: 'runway-gen4', successes: 4, failures: 12 }
  ]
  return { accounts, groups, tariffs, stability }
}

// Both preview pages share in-memory edits. Hard reload still restores the fixture.
let session: ReturnType<typeof createVideoAccountSamples> | undefined
export function videoAccountSampleSession() {
  return session ??= createVideoAccountSamples()
}
