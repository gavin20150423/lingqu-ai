import type { VideoModel } from '@/api/video'

export type VideoCreationMode = 'text' | 'frames' | 'references'
export type ReferenceKind = 'image' | 'video' | 'audio'

export const videoMediaLimits = {
  image: { formats: 'PNG / JPG / WEBP', maxMiB: 10 },
  video: { formats: 'MP4 / MOV', maxMiB: 99 },
  audio: { formats: 'MP3 / WAV', maxMiB: 15 },
} as const

export interface VideoModelCapability {
  id: string
  label: string
  resolutions: string[]
  durations: number[]
  aspectRatios: Record<string, string[]>
  defaultResolution: string
  defaultDuration: number
  defaultAspectRatio: string
  promptLimit: number
  supportsAudio: boolean
  supportsStartFrame: boolean
  requiresStartFrame: boolean
  supportsEndFrame: boolean
  supportsPromptEnhance: boolean
  maxReferences: Record<ReferenceKind, number>
  referenceVideoMultiplier: number
  capabilitySource: 'aistartlab' | 'mixed' | 'unknown'
}

const retiredSources = new Set(['native', 'ctmoai', 'custom_json'])

export function isRetiredVideoModel(model: VideoModel) {
  return retiredSources.has(model.capability_source?.trim().toLowerCase() ?? '')
}

export function resolveVideoCapability(model: VideoModel): VideoModelCapability {
  const resolutions = model.resolutions.length
    ? model.resolutions
    : model.default_resolution ? [model.default_resolution] : []
  const modelDurations = (model.durations ?? []).filter((value) => Number.isInteger(value) && value > 0)
  const defaultDuration = Number(model.default_duration) > 0 ? Number(model.default_duration) : modelDurations[0] || 0
  const durations = modelDurations.length ? [...new Set(modelDurations)].sort((a, b) => a - b) : (defaultDuration > 0 ? [defaultDuration] : [])
  const ratios = (model.aspect_ratios ?? []).filter((value) => typeof value === 'string' && value.trim())
  const limit = (kind: ReferenceKind) => {
    const value = model.max_references?.[kind] ?? (kind === 'image' && model.supports_guidances && !model.max_references ? 1 : 0)
    return model.supports_guidances !== false && Number.isSafeInteger(value) && value > 0 ? value : 0
  }
  return {
    id: model.id,
    label: model.id,
    resolutions,
    durations,
    aspectRatios: { '*': ratios.length ? ratios : [model.default_aspect_ratio || '16:9'] },
    defaultResolution: model.default_resolution || resolutions[0],
    defaultDuration,
    defaultAspectRatio: model.default_aspect_ratio || '16:9',
    promptLimit: 5000,
    supportsAudio: model.supports_audio === true,
    supportsStartFrame: model.supports_start_frame === true,
    requiresStartFrame: model.requires_start_frame === true,
    supportsEndFrame: model.supports_end_frame === true,
    supportsPromptEnhance: false,
    maxReferences: { image: limit('image'), video: limit('video'), audio: limit('audio') },
    referenceVideoMultiplier: Number(model.reference_video_multiplier) > 1
      ? Number(model.reference_video_multiplier)
      : 1,
    capabilitySource: model.capability_source === 'openai_sora' ? 'aistartlab'
      : model.capability_source === 'mixed' ? 'mixed' : 'unknown',
  }
}

export function aspectRatiosFor(capability: VideoModelCapability, resolution: string): string[] {
  return capability.aspectRatios[resolution] || capability.aspectRatios['*'] || [capability.defaultAspectRatio]
}

export function durationsFor(capability: VideoModelCapability, _resolution: string): number[] {
  return capability.durations
}

export function createIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `video-${crypto.randomUUID()}`
  }
  return `video-${Date.now()}-${Math.random().toString(36).slice(2, 12)}`
}
