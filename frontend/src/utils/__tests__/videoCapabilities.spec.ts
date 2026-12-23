import { describe, expect, it } from 'vitest'
import type { VideoModel } from '@/api/video'
import { aspectRatiosFor, durationsFor, resolveVideoCapability, videoMediaLimits } from '../videoCapabilities'

function model(id: string, resolutions: string[], overrides: Partial<VideoModel> = {}): VideoModel {
  return { id, object: 'model', owned_by: 'video', resolutions, ...overrides }
}

describe('video capabilities', () => {
  it('uses advertised durations, aspect ratios and audio settings regardless of the public ID', () => {
    const capability = resolveVideoCapability(model('seedance-2.0', ['480p', '720p', '1080p'], {
      supports_audio: false, durations: [15, 6, 15], aspect_ratios: ['9:21', '16:9'],
    }))

    expect(capability.supportsAudio).toBe(false)
    expect(durationsFor(capability, '1080p')).toEqual([6, 15])
    expect(aspectRatiosFor(capability, '720p')).toContain('9:21')
    expect(aspectRatiosFor(capability, '480p')).toContain('9:21')
  })

  it('does not infer media support or duration from a known model name', () => {
    const capability = resolveVideoCapability(model('ltx-2.3-fast', ['1440p']))

    expect(capability.resolutions).toEqual(['1440p'])
    expect(capability.defaultResolution).toBe('1440p')
    expect(capability.durations).toEqual([])
    expect(capability.supportsStartFrame).toBe(false)
    expect(capability.supportsPromptEnhance).toBe(false)
  })

  it('preserves safe runtime values for newly configured upstream models', () => {
    const capability = resolveVideoCapability(model('future-video-model', ['900p'], {
      default_duration: 7,
      default_aspect_ratio: '4:3',
      supports_audio: true,
      supports_guidances: true,
    }))

    expect(capability.label).toBe('future-video-model')
    expect(capability.durations).toEqual([7])
    expect(capability.supportsAudio).toBe(true)
    expect(capability.maxReferences.image).toBe(1)
  })

  it('keeps upload boundaries aligned with the user-facing capability panel', () => {
    expect(videoMediaLimits.image.maxMiB).toBe(10)
    expect(videoMediaLimits.video.maxMiB).toBe(99)
    expect(videoMediaLimits.audio.maxMiB).toBe(15)
  })

  it('keeps pricing aliases independent from provider-specific presets', () => {
    const capability = resolveVideoCapability(model('grok-imagine-video-1.5', ['400p', '720p']))
    expect(capability.label).toBe('grok-imagine-video-1.5')
    expect(capability.id).toBe('grok-imagine-video-1.5')
    expect(capability.defaultDuration).toBe(0)
    expect(capability.requiresStartFrame).toBe(false)
  })

  it('keeps explicit OpenAI / Sora defaults', () => {
    const capability = resolveVideoCapability(model('seedance-2.0', ['720p'], {
      capability_source: 'openai_sora',
      default_duration: 10,
      default_aspect_ratio: '16:9',
      supports_audio: false,
    }))

    expect(capability.capabilitySource).toBe('aistartlab')
    expect(capability.durations).toEqual([10])
    expect(capability.supportsStartFrame).toBe(false)
    expect(capability.maxReferences).toEqual({ image: 0, video: 0, audio: 0 })
  })

  it('does not invent a five-second duration when upstream metadata is missing', () => {
    const capability = resolveVideoCapability(model('future-video-model', ['720p'], {
      capability_source: 'openai_sora',
    }))

    expect(capability.defaultDuration).toBe(0)
    expect(capability.durations).toEqual([])
  })
})
