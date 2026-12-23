import { buildGatewayUrl } from './url'

export type VideoJobStatus =
  | 'pending'
  | 'running'
  | 'settling'
  | 'completed'
  | 'failed'
  | 'canceled'

export interface VideoModel {
  id: string
  object: 'model'
  owned_by: string
  capability_source?: 'openai_sora' | 'mixed' | string
  supports_uploads?: boolean
  resolutions: string[]
  default_resolution?: string
  default_duration?: number
  default_aspect_ratio?: string
  durations?: number[]
  aspect_ratios?: string[]
  supports_audio?: boolean
  supports_guidances?: boolean
  supports_start_frame?: boolean
  requires_start_frame?: boolean
  supports_end_frame?: boolean
  max_references?: { image?: number; video?: number; audio?: number }
  reference_video_multiplier?: number
}

export interface UploadedVideoMedia {
  media_id: string
  url: string
  type: 'image' | 'video' | 'audio' | string
  expires_at: string
}

export interface VideoGuidances {
  image_reference?: Array<{
    image: { url: string; type: 'UPLOADED' }
    strength?: 'LOW' | 'MID' | 'HIGH'
    order?: number
  }>
  video_reference_base?: Array<{
    video: { url: string; type: 'UPLOADED' }
  }>
  audio_reference?: Array<{
    audio: { url: string; type: 'UPLOADED' }
  }>
}

export interface CreateVideoRequest {
  model: string
  prompt: string
  max_amount?: number
  resolution?: string
  duration?: number
  aspect_ratio?: string
  audio?: boolean
  prompt_enhance?: 'AUTO' | 'ON' | 'OFF'
  start_frame_url?: string
  end_frame_url?: string
  guidances?: VideoGuidances
}

export interface CreatedVideoJob {
  job_id: string
  status: VideoJobStatus
  status_url: string
}

export interface VideoJobError {
  code: string
  message: string
  stage?: string
  upstream_code?: string
  request_id?: string
  failed_at?: string
  task_id?: string
}

export interface VideoJob {
  job_id: string
  status: VideoJobStatus
  model: string
  resolution: string
  duration: number
  aspect_ratio: string
  amount: string
  currency: string
  created_at: string
  updated_at: string
  finished_at?: string
  settlement_status?: string
  status_url: string
  content_url?: string
  error?: VideoJobError
}

interface ListEnvelope<T> {
  object: 'list'
  data: T[]
}

export class VideoAPIError extends Error {
  status: number
  code: string
  requestId: string
  retryAfter: string

  constructor(message: string, status: number, code = '', response?: Response) {
    super(message)
    this.name = 'VideoAPIError'
    this.status = status
    this.code = code
    this.requestId = response?.headers.get('X-Request-Id') || ''
    this.retryAfter = response?.headers.get('Retry-After') || ''
  }
}

function videoHeaders(apiKey: string, extra?: HeadersInit): Headers {
  const headers = new Headers(extra)
  headers.set('Authorization', `Bearer ${apiKey}`)
  headers.set('Accept', 'application/json')
  return headers
}

async function parseVideoError(response: Response): Promise<VideoAPIError> {
  const message = '视频请求未完成，请检查任务状态后再试。'
  let code = ''
  try {
    const payload = await response.json() as {
      error?: { code?: string }
      code?: string
    }
    // UI error messages are derived locally from the status and public code.
    code = payload.error?.code || payload.code || ''
  } catch {
    // Upstream error pages are intentionally not exposed to the user.
  }
  return new VideoAPIError(message, response.status, code, response)
}

async function videoRequest<T>(apiKey: string, path: string, init: RequestInit = {}): Promise<T> {
  const response = await fetch(buildGatewayUrl(path), {
    ...init,
    headers: videoHeaders(apiKey, init.headers),
  })
  if (!response.ok) throw await parseVideoError(response)
  return response.json() as Promise<T>
}

export async function listVideoModels(apiKey: string, signal?: AbortSignal): Promise<VideoModel[]> {
  const result = await videoRequest<ListEnvelope<VideoModel>>(apiKey, '/v1/models', { signal })
  return result.data
}

export async function uploadVideoMedia(
  apiKey: string,
  file: File,
  signal?: AbortSignal,
  model?: string,
  bindMediaID?: string,
): Promise<UploadedVideoMedia> {
  const form = new FormData()
  form.append('file', file, file.name)
  const mediaType = file.type.startsWith('video/')
    ? 'videos'
    : file.type.startsWith('audio/') ? 'audios' : 'images'
  form.append('type', mediaType)
  const params = new URLSearchParams()
  if (model) params.set('model', model)
  if (bindMediaID) params.set('bind_media_id', bindMediaID)
  return videoRequest<UploadedVideoMedia>(apiKey, '/v1/videos/uploads' + (params.size ? '?' + params : ''), {
    method: 'POST',
    body: form,
    signal,
  })
}

export async function createVideo(
  apiKey: string,
  request: CreateVideoRequest,
  idempotencyKey: string,
  signal?: AbortSignal,
): Promise<CreatedVideoJob> {
  return videoRequest<CreatedVideoJob>(apiKey, '/v1/videos/generations', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'Prefer': 'respond-async',
      'Idempotency-Key': idempotencyKey,
    },
    body: JSON.stringify(request),
    signal,
  })
}

export async function listVideoJobs(
  apiKey: string,
  limit = 20,
  signal?: AbortSignal,
): Promise<VideoJob[]> {
  const safeLimit = Math.max(1, Math.min(100, Math.trunc(limit)))
  const result = await videoRequest<ListEnvelope<VideoJob>>(
    apiKey,
    `/v1/videos/jobs?limit=${safeLimit}`,
    { signal },
  )
  return result.data
}

export function getVideoJob(apiKey: string, jobId: string, signal?: AbortSignal): Promise<VideoJob> {
  return videoRequest<VideoJob>(apiKey, `/v1/videos/jobs/${encodeURIComponent(jobId)}`, { signal })
}

export function cancelVideoJob(apiKey: string, jobId: string, signal?: AbortSignal): Promise<VideoJob> {
  return videoRequest<VideoJob>(apiKey, `/v1/videos/jobs/${encodeURIComponent(jobId)}`, {
    method: 'DELETE',
    signal,
  })
}

export async function fetchVideoContent(
  apiKey: string,
  jobId: string,
  download = false,
  signal?: AbortSignal,
): Promise<Blob> {
  const suffix = download ? '?download=1' : ''
  const response = await fetch(
    buildGatewayUrl(`/v1/videos/jobs/${encodeURIComponent(jobId)}/content${suffix}`),
    { headers: videoHeaders(apiKey), signal },
  )
  if (!response.ok) throw await parseVideoError(response)
  return response.blob()
}

export const videoAPI = {
  listModels: listVideoModels,
  upload: uploadVideoMedia,
  create: createVideo,
  listJobs: listVideoJobs,
  getJob: getVideoJob,
  cancelJob: cancelVideoJob,
  fetchContent: fetchVideoContent,
}
