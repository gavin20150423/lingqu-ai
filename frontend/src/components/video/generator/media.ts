import { videoAPI, VideoAPIError, type CreatedVideoJob, type UploadedVideoMedia } from '@/api/video'
import type { MediaAsset } from '@/api/mediaLibrary'
import { videoMediaLimits, type ReferenceKind } from '@/utils/videoCapabilities'
import { imageReferenceGuidances, type ReferenceImageStrength } from '@/utils/videoWorkbench'
import type { OutputPlan } from './catalog'

export type MediaSlot = ReferenceKind | 'start' | 'end'
export const slotNames = { start:'首帧', end:'尾帧', image:'参考图片', video:'参考视频', audio:'参考音频' } as const
export const mediaTypes = {
  image:'image/png,image/jpeg,image/webp',
  video:'video/mp4,video/quicktime',
  audio:'audio/mpeg,audio/wav,audio/x-wav',
}
export const kindOf = (slot: MediaSlot): ReferenceKind => slot === 'start' || slot === 'end' ? 'image' : slot
export interface Asset {
  name: string
  library?: MediaAsset
  file?: File
  url?: string
  remote?: string
  uploaded?: UploadedVideoMedia
}
export type Assets = Record<MediaSlot, Asset[]>
export const emptyAssets = (): Assets => ({start:[], end:[], image:[], video:[], audio:[]})

export function dispose(assets: Asset[]) {
  for (const asset of assets) if (asset.url) URL.revokeObjectURL(asset.url)
}

export function remoteAsset(value: string): Asset {
  let url: URL
  try {
    url = new URL(value.trim())
  } catch {
    throw new Error('请输入完整的 HTTP(S) 素材链接。')
  }
  if (!['https:', 'http:'].includes(url.protocol) || !url.hostname || url.username || url.password) {
    throw new Error('请使用不含账号信息的公开 HTTP(S) 链接。')
  }
  return {name:url.hostname + url.pathname, remote:url.href}
}

export async function localAsset(file: File, kind: ReferenceKind): Promise<Asset> {
  if (!mediaTypes[kind].split(',').includes(file.type) || !file.size) throw new Error('请检查文件类型和大小。')
  const max = videoMediaLimits[kind].maxMiB
  if (file.size > max * 1024 * 1024) throw new Error('单个文件不能超过 ' + max + ' MiB。')
  return { file, name:file.name, url:URL.createObjectURL(file) }
}

// Keep library references separate from plain HTTP links. The authenticated
// workbench resolves ownership and hands the file to the selected provider.
export function libraryAsset(item:MediaAsset, kind:ReferenceKind):Asset {
  const limits = videoMediaLimits[kind]
  if (!/^[a-f0-9]{32}$/.test(item.id) || !Number.isSafeInteger(item.size_bytes) || item.size_bytes<=0) {
    throw Error('素材无效，请重新选择。')
  }
  if (item.kind !== kind || !mediaTypes[kind].split(',').includes(item.mime)) {
    throw Error('请选择 '+limits.formats+' 格式的素材。')
  }
  if (item.size_bytes > limits.maxMiB * 1024 * 1024) {
    throw Error('单个文件不能超过 '+limits.maxMiB+' MiB。')
  }
  return {name:item.name, library:item}
}

export function privateReferenceError(code:string) {
  if(code==='VIDEO_PRIVATE_REFERENCE_UNAVAILABLE')return '暂时无法引用这份素材，请换一份素材或稍后再试。'
  if(code==='VIDEO_RESOURCE_NOT_FOUND')return '素材已失效或无权访问，请从素材库重新选择。'
  return ''
}

export function libraryWarning(items:(Asset|undefined)[]) {
  return items.some(item=>item?.library && !item.library.video_reference_ready)
    ? '此素材暂时无法用于生成视频。你可以继续编辑，提交前请移除或替换它。'
    : ''
}

export async function submitVideo(
  key:{id:number;key:string}, plan:OutputPlan, assets:Assets, id:string, signal:AbortSignal,
) {
  const warning=libraryWarning(Object.values(assets).flat())
  if (warning)throw new Error(warning)
  if (!Object.values(assets).some(rows=>rows.some(row=>row.library))) {
    return videoAPI.create(key.key,plan,id,signal)
  }
  const { apiClient } = await import('@/api/client')
  signal.throwIfAborted()
  try {
    const {data}=await apiClient.post<CreatedVideoJob>('/video/jobs',plan,{
      headers:{'X-Video-Key-Id':String(key.id),Prefer:'respond-async','Idempotency-Key':id},
      signal, timeout:90000,
    })
    return data
  } catch(error) {
    const failure=error as {status?:number; error?:{code?:string};code?:string}
    throw new VideoAPIError('视频请求失败',failure?.status || 0,failure?.error?.code || failure?.code || '')
  }
}

// Upload only on explicit submission. Sequential uploads allow failed jobs to
// resume without racing the selected account or re-uploading completed files.
export async function attachAssets(
  request: OutputPlan, assets: Assets, strength: ReferenceImageStrength, key: string,
  signal: AbortSignal, onProgress: (done:number,total:number) => void,
) {
  const files: Asset[] = Object.values(assets).flat()
  let done = 0
  const urls = new Map<Asset, string>()
  const usable = (asset: Asset) => asset.uploaded?.url && asset.uploaded.media_id &&
    (!asset.uploaded.expires_at || Date.parse(asset.uploaded.expires_at) > Date.now() + 15000)
  let anchor = files.find(asset => asset.file && usable(asset))?.uploaded?.media_id
  for (const asset of files) {
    signal.throwIfAborted()
    if (asset.library) urls.set(asset,'media-library:'+asset.library.id)
    else if (asset.remote) urls.set(asset, asset.remote)
    else if (asset.file) {
      if (!asset.uploaded || !usable(asset)) {
        onProgress(done, files.length)
        asset.uploaded = await videoAPI.upload(key, asset.file, signal, request.model, anchor)
        anchor ||= asset.uploaded.media_id
      }
      if (!asset.uploaded.url) throw new Error('素材上传未完成，请重新添加。')
      urls.set(asset, asset.uploaded.url)
    } else throw new Error('请重新选择素材。')
    done++
  }
  const url = (asset: Asset) => urls.get(asset)!
  if (assets.start.length) request.start_frame_url = url(assets.start[0])
  if (assets.end.length) request.end_frame_url = url(assets.end[0])
  if (!assets.image.length && !assets.video.length && !assets.audio.length) return
  request.guidances = {}
  if (assets.image.length) request.guidances.image_reference = imageReferenceGuidances(assets.image.map(url), strength)
  if (assets.video.length) request.guidances.video_reference_base = assets.video.map(asset => ({video:{url:url(asset),type:'UPLOADED'}}))
  if (assets.audio.length) request.guidances.audio_reference = assets.audio.map(asset => ({audio:{url:url(asset),type:'UPLOADED'}}))
}
