import { aspectRatiosFor, durationsFor } from '@/utils/videoCapabilities'
import { normalizeVideoPrompt, validateVideoPromptParameters } from '@/utils/videoWorkbench'
import type { OutputPlan, VideoOption } from '../generator/catalog'
import { emptyAssets, type Asset, type MediaSlot } from '../generator/media'
import type { RemixSlot } from './published'

export interface RemixMatch {
  model: VideoOption
  /** One destination for each user-selected material, preserving input order. */
  destinations: MediaSlot[]
  mode?: string
}

function supportedMode(modes: string[], kinds: MediaSlot[]) {
  if (!modes.length) return undefined
  const refs = ['omni_reference', 'reference_to_video', 'r2v']
  const image = ['image_to_video', 'i2v', 'image2video']
  const names = !kinds.length ? ['text_to_video', 't2v', 'text2video']
    : kinds.includes('end') ? ['first_last_frame_to_video', 'flf2v', 'frames2video', ...image]
    : kinds.includes('video') ? ['video_to_video', 'v2v', ...refs]
    : kinds.includes('audio') ? ['audio_to_video', 'ia2v', ...refs]
    : kinds.includes('start') ? [...image, 'first_frame_to_video']
    : kinds.length > 1 ? [...refs, 'multi_image_to_video']
    : [...refs, ...image]
  for (const name of names) {
    const match = modes.find(m => m.toLowerCase() === name)
    if (match) return match
  }
  return null
}

/** Never silently drop a reference or substitute a pair of loose images for a first/last frame. */
export function matchRemix(model: VideoOption, slots: RemixSlot[]): RemixMatch | undefined {
  const kinds = slots.map(s => s.kind)
  const count = (kind: MediaSlot) => kinds.filter(k => k === kind).length
  if (count('start') > 1 || count('end') > 1 || (count('end') && !count('start'))) return
  if (count('end') && !model.supportsEndFrame) return
  if (count('start') && count('image')) return
  if (count('video') > model.maxReferences.video || count('audio') > model.maxReferences.audio) return
  if (count('audio') && !(count('video') || count('image') || count('start'))) return
  // Some providers use image_reference for one input, others require a start frame.
  const possibilities = [kinds]
  if (count('start') && !count('end')) possibilities.push(kinds.map(k => k === 'start' ? 'image' : k))
  if (count('image') === 1) possibilities.push(kinds.map(k => k === 'image' ? 'start' : k))
  for (const destinations of possibilities) {
    if (destinations.includes('start') && !model.supportsStartFrame) continue
    if (model.requiresStartFrame && !destinations.includes('start')) continue
    if (destinations.filter(k => k === 'image').length > model.maxReferences.image) continue
    if (model.capabilitySource === 'aistartlab') {
      if ((count('video') || count('audio')) && !destinations.some(k => k === 'image' || k === 'start')) continue
    } else if (count('audio') && !count('video') && !destinations.includes('image')) continue
    const mode = supportedMode(model.modes, destinations)
    if (mode !== null) return { model, destinations, mode }
  }
}

export function groupAssets(match: RemixMatch, slots: RemixSlot[], picks: (Asset | undefined)[]) {
  const grouped = emptyAssets()
  if (match.destinations.length !== slots.length) throw Error('素材要求已变更，请重新选择。')
  slots.forEach((slot, i) => {
    const pick = picks[i]
    if (!pick && !slot.optional) throw Error('请先添加' + slot.label + '。')
    if (pick) grouped[match.destinations[i]].push(pick)
  })
  return grouped
}

export function closestSettings(model: VideoOption, target: { width: number; height: number; seconds: number }, resolution?: string) {
  const ratio = target.width / target.height
  const choices = resolution ? [resolution] : [model.defaultResolution, ...model.resolutions]
  const variants = choices.flatMap(size => {
    const durations = durationsFor(model, size)
    const seconds = durations.reduce((a, b) => Math.abs(a-target.seconds) <= Math.abs(b-target.seconds) ? a : b)
    return aspectRatiosFor(model, size).map(aspect => {
      const [w,h] = aspect.split(':').map(Number)
      const difference = w && h ? Math.abs(Math.log((w / h) / ratio)) : Number.MAX_VALUE
      return { resolution:size, aspect, seconds, difference }
    })
  })
  return variants.sort((a,b) => a.difference - b.difference || Math.abs(a.seconds-target.seconds)-Math.abs(b.seconds-target.seconds))[0]
}

export interface Settings {
  resolution: string
  seconds: number
  aspect: string
  quality: string
  audio: boolean
}

export function orderFor(match: RemixMatch, settings: Settings, description: string): OutputPlan {
  const { model, mode } = match
  const { resolution, seconds, aspect, quality, audio } = settings
  const params = { aspectRatio:aspect, duration:seconds }
  const conflict = validateVideoPromptParameters(description, params)
  if (conflict) throw Error(conflict)
  const prompt = normalizeVideoPrompt(description.trim(),params).replace(/[，,；;\s]+$/u,'')
  if (!prompt) throw Error('请填写画面描述。')
  if (description.length > model.promptLimit) throw Error('请将描述缩短到 '+model.promptLimit+' 字以内。')
  if (!model.resolutions.includes(resolution) || !aspectRatiosFor(model,resolution).includes(aspect) ||
      !durationsFor(model,resolution).includes(seconds) || (quality && !model.qualities.includes(quality))) {
    throw Error('请重新选择此模型支持的参数。')
  }
  const plan: OutputPlan = {
    model:model.id, prompt, resolution, duration:seconds, aspect_ratio:aspect,
    audio:model.supportsAudio && audio
  }
  if (quality) plan.quality=quality
  if (mode) plan.generation_mode=mode
  return plan
}
