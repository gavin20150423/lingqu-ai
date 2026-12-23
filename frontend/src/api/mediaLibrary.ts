import { apiClient } from './client'
import { cachedMediaBlob, forgetMedia, mediaOwner, peekMedia, rememberMedia } from './mediaCache'
import { mediaThumbnail } from './mediaThumbnail'
import { confirmMediaAccess, mediaUsageRevision, type MediaAccessQuote } from './mediaAccess'
import { readDirectMedia, type MediaTicket } from './mediaDirect'
import { useAuthStore } from '@/stores/auth'

export { cachedMediaBlob } from './mediaCache'
export type MediaKind = 'image' | 'video' | 'audio'
export type MediaTier = 'normal' | 'vip' | 'svip'
export type MediaPurpose = 'play' | 'download' | 'reference'
export interface MediaAsset {
  id: string
  name: string
  kind: MediaKind
  mime: string
  size_bytes: number
  folder: string
  favorite: boolean
  prompt: string
  source: 'upload' | 'video'
  created_at: string
  job_id?: string
  has_thumbnail: boolean
  video_reference_ready?: boolean
}
export interface MediaPlan {
  tier: MediaTier
  min_spend: number
  storage_limit_bytes: number
  traffic_limit_bytes: number
  price_per_gb: number
  allow_overage: boolean
}
export interface MediaUsage extends MediaPlan {
  lifetime_spend: number
  tier_mode: 'auto' | 'manual'
  next_min_spend?: number
  next_tier?: 'vip' | 'svip'
  storage_bytes: number
  traffic_bytes: number
  free_bytes: number
  period: string
  max_upload_bytes: number
  backend: 'local' | 'tos'
  overage_cost: number
  overage_enabled: boolean
  monthly_cap: number
}
export interface MediaList {
  items: MediaAsset[]
  total: number
  usage: MediaUsage
  folders: string[]
}
interface MediaQuery {
  page: number
  page_size: number
  q?: string
  kind?: MediaKind
  favorite?: 1
  folder?: string
}
interface UploadOptions {
  name?: string
  prompt?: string
  folder?: string
  onProgress?: (value: number) => void
  signal?: AbortSignal
}

export const mediaTiers: Record<MediaTier, string> = { normal: '普通用户', vip: 'VIP', svip: 'SVIP' }
export const mediaKinds: Record<MediaKind, string> = { image: '图片', video: '视频', audio: '音频' }
export const GB = 1_000_000_000
export function formatMediaBytes(bytes: number) {
  if (!bytes) return '0 B'
  const unit = Math.min(4, Math.max(0, Math.floor(Math.log10(bytes) / 3)))
  return Number((bytes / 1000 ** unit).toFixed(2)) + ' ' + ['B', 'KB', 'MB', 'GB', 'TB'][unit]
}

const base = '/media-library'
const admin = '/admin' + base
function path(id: string) {
  if (!/^[\w-]{1,160}$/.test(id)) throw new Error('素材编号无效')
  return base + '/' + encodeURIComponent(id)
}

function contentKey(asset: MediaAsset) {
  return asset.source === 'video' && asset.job_id ? 'video:' + asset.job_id : 'asset:' + asset.id
}

function verifyOwner(owner: number) {
  if (owner !== mediaOwner()) throw new DOMException('账户已切换', 'AbortError')
}

const makingPosters = new Set<string>()
async function addPoster(asset: MediaAsset, blob: Blob) {
  if (asset.has_thumbnail || asset.kind === 'audio' || makingPosters.has(asset.id)) return
  makingPosters.add(asset.id)
  try {
    const owner = mediaOwner()
    const poster = await mediaThumbnail(blob.type === asset.mime ? blob : blob.slice(0, blob.size, asset.mime))
    if (!poster) return
    verifyOwner(owner)
    await apiClient.patch(path(asset.id) + '/thumbnail', poster, { headers: { 'Content-Type': 'image/jpeg' } })
    verifyOwner(owner)
    rememberMedia('thumb:' + asset.id, poster)
    asset.has_thumbnail = true
  } finally {
    makingPosters.delete(asset.id)
  }
}

function validateQuote(q: MediaAccessQuote, asset: MediaAsset, purpose: MediaPurpose) {
  if (!q?.access_id || q.purpose !== purpose || q.size_bytes !== asset.size_bytes || q.size_bytes <= 0 ||
      (q.direct !== undefined && typeof q.direct !== 'boolean') ||
      typeof q.confirmed !== 'boolean' || !Number.isFinite(q.cost) || q.cost < 0 ||
      ![q.size_bytes, q.free_bytes, q.traffic_bytes, q.paid_bytes, q.remaining_bytes].every(n => Number.isSafeInteger(n) && n >= 0) ||
      (!q.confirmed && q.free_bytes + q.traffic_bytes !== q.size_bytes) || q.paid_bytes > q.traffic_bytes ||
      (q.cost > 0 && !q.paid_bytes)) {
    throw new Error('无法核对素材流量，请刷新后重试')
  }
}

async function readOriginal(asset: MediaAsset, purpose: MediaPurpose, signal: AbortSignal) {
  const owner = mediaOwner()
  const url = path(asset.id)
  let refresh = false
  let paid = false
  try {
    // A stale quote must be replaced and shown again before the next billable read.
    for (let attempt = 0; ; attempt++) {
      if (signal.aborted) throw new DOMException('已取消读取素材', 'AbortError')
      verifyOwner(owner)
      const { data: quote } = await apiClient.post<MediaAccessQuote>(url + '/access-quote', { purpose }, { signal })
      verifyOwner(owner)
      validateQuote(quote, asset, purpose)
      if (!quote.confirmed && quote.traffic_bytes > 0) {
        await confirmMediaAccess(asset, quote, signal, attempt > 0)
      }
      if (signal.aborted) throw new DOMException('已取消读取素材', 'AbortError')
      verifyOwner(owner)
      refresh = true
      paid = quote.cost > 0
      try {
        if (quote.direct) {
          const { data } = await apiClient.post<MediaTicket>(url + '/direct', null, {
            params: { purpose }, signal, headers: { 'X-Media-Access': quote.access_id },
          })
          verifyOwner(owner)
          // Never retry a failed direct read through the authenticated proxy.
          return await readDirectMedia(data, asset, owner, signal)
        }
        const { data } = await apiClient.post<Blob>(url + '/content', null, {
          params: { purpose }, signal, responseType: 'blob', timeout: 180000,
          headers: { 'X-Media-Access': quote.access_id },
        })
        if (!data?.size || /^(text\/|application\/json)/i.test(data.type)) throw new Error('素材文件不可用')
        return data
      } catch (e) {
        if ((e as {status?: number})?.status !== 409 || attempt > 0) throw e
      }
    }
  } catch (e) {
    const status = (e as {status?: number})?.status
    if (status === 402 || status === 409) refresh = true
    throw e
  } finally {
    // A canceled download may already have started. Refresh even if its modal has closed.
    if (refresh && useAuthStore().user?.id === owner) {
      mediaUsageRevision.value++
      if (paid) void useAuthStore().refreshUser().catch(() => {})
    }
  }
}

async function content(asset: MediaAsset, purpose: MediaPurpose, signal?: AbortSignal) {
  const blob = await cachedMediaBlob(contentKey(asset), s => readOriginal(asset, purpose, s), signal)
  void addPoster(asset, blob).catch(() => {})
  return blob
}

export const mediaLibrary = {
  async list(params: MediaQuery, signal?: AbortSignal) {
    const { data } = await apiClient.get<MediaList>(base, { params, signal })
    return data
  },
  async get(id: string) {
    const { data } = await apiClient.get<MediaAsset>(path(id))
    return data
  },
  async update(id: string, patch: Partial<Pick<MediaAsset, 'name' | 'folder' | 'favorite'>>) {
    const { data } = await apiClient.patch<MediaAsset>(path(id), patch)
    return data
  },
  async remove(asset: MediaAsset) {
    await apiClient.delete(path(asset.id))
    forgetMedia(contentKey(asset))
    forgetMedia('thumb:' + asset.id)
  },
  async upload(file: File, options: UploadOptions = {}) {
    const owner = mediaOwner()
    const body = new FormData()
    body.append('file', file)
    if (options.name) body.append('name', options.name)
    if (options.folder) body.append('folder', options.folder)
    if (options.prompt) body.append('prompt', options.prompt)
    const poster = await mediaThumbnail(file)
    if (poster) body.append('thumbnail', poster, 'preview.jpg')
    verifyOwner(owner)
    const { data } = await apiClient.post<MediaAsset>(base, body, {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: 600000,
      signal: options.signal,
      onUploadProgress: event => {
        if (event.total) options.onProgress?.(Math.min(99, Math.round(event.loaded / event.total * 100)))
      },
    })
    verifyOwner(owner)
    rememberMedia(contentKey(data), file)
    if (poster && data.has_thumbnail) rememberMedia('thumb:' + data.id, poster)
    options.onProgress?.(100)
    return data
  },
  async fromVideo(input: { key_id: number; job_id: string; name?: string; prompt?: string }) {
    const owner = mediaOwner()
    const { data } = await apiClient.post<MediaAsset>(base + '/from-video', input, { timeout: 600000 })
    verifyOwner(owner)
    const blob = peekMedia('video:' + input.job_id)
    if (blob) void addPoster(data, blob).catch(() => {})
    return data
  },
  async thumbnail(id: string, signal?: AbortSignal) {
    const url = path(id) + '/thumbnail'
    return cachedMediaBlob('thumb:' + id, async requestSignal => {
      const { data } = await apiClient.get<Blob>(url, { responseType: 'blob', signal: requestSignal })
      if (!data?.size || data.type !== 'image/jpeg') throw new Error('缩略图暂不可用')
      return data
    }, signal)
  },
  content,
  cached(asset: MediaAsset) {
    return !!peekMedia(contentKey(asset))
  },
  async file(asset: MediaAsset, signal?: AbortSignal) {
    const blob = await content(asset, 'reference', signal)
    return new File([blob], asset.name, { type: asset.mime })
  },
  async overage(enabled: boolean, price_per_gb: number, monthly_cap?: number) {
    const { data } = await apiClient.put<MediaUsage>(base + '/overage', { enabled, price_per_gb, monthly_cap })
    return data
  },
}

function userPath(id: number) {
  if (!Number.isSafeInteger(id) || id < 1) throw new Error('用户编号无效')
  return admin + '/users/' + id
}

export const adminMediaLibrary = {
  async plans() {
    return (await apiClient.get<MediaPlan[]>(admin + '/plans')).data
  },
  async save(plans: MediaPlan[]) {
    return (await apiClient.put<MediaPlan[]>(admin + '/plans', { plans })).data
  },
  async usage(id: number, signal?: AbortSignal) {
    return (await apiClient.get<MediaUsage>(userPath(id), { signal })).data
  },
  async setTier(id: number, tier: MediaTier | 'auto') {
    return (await apiClient.put<MediaUsage>(userPath(id), { tier })).data
  },
}
