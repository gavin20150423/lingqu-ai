import { describe, expect, it } from 'vitest'
import { imageCapability, imageDimensions } from '../imageCapabilities'

describe('image capabilities', () => {
  it.each([
    ['gpt-image-1-mini', 'GPT', 16],
    ['gpt-image-2.6-sunburst', 'GPT', 16],
    ['grok-imagine-image-2.0', 'Grok', 5],
    ['gemini-2.5-flash-image', 'Gemini', 3],
    ['gemini-3-pro-image-preview', 'Gemini', 14],
    ['gemini-3.1-flash-lite-image', 'Gemini', 1],
    ['gemini-3.1-flash-image-preview', 'Gemini', 14],
    ['doubao-seedream-3-0-t2i-250415', 'Seedream', 0],
    ['seedream-4.0', 'Seedream', 14],
    ['doubao-seedream-4-5-251128', 'Seedream', 14],
    ['seedream-5.0-lite', 'Seedream', 14],
    ['doubao-seedream-5-0-pro', 'Seedream', 10],
    ['seedream-5.0-flash', 'Seedream', 10],
    ['seedream-5.5', 'Seedream', 10],
    ['qwen-image-2.1-turbo', 'Qwen', 10],
    ['qwen-image-3.0-pro', 'Qwen', 3]
  ] as const)('maps %s and resolves every supported preset', (model, family, maxReferences) => {
    const cap = imageCapability(model)!
    expect(cap).toMatchObject({ family, maxReferences, mask: family === 'GPT' })
    expect(cap.sizes[cap.defaultSize]).toBeTruthy()
    const choices = Object.keys(cap.qualities)
    if (!choices.length) choices.push('')
    expect(choices).toContain(cap.defaultQuality)
    for (const size of Object.keys(cap.sizes)) {
      for (const quality of choices) {
        const pixels = imageDimensions(cap, size, quality)
        if (family === 'Grok') expect(pixels).toBe(size)
        else expect(pixels).toMatch(/^\d+x\d+$/)
      }
    }
  })

  it('does not infer image support from a partial match or a key on an incompatible route', () => {
    for (const model of ['gpt-image-2-other','grok-imagine-video','gemini-3-pro','seedream-4.0-edit','qwen-image-edit']) {
      expect(imageCapability(model)).toBeUndefined()
    }
    expect(imageCapability('gpt-image-2', 'grok')).toBeUndefined()
    expect(imageCapability('grok-imagine-image', 'gemini')).toBeUndefined()
    expect(imageCapability('gemini-3.1-flash-image', 'anthropic')).toBeUndefined()
  })

  it('keeps the Seedream 5.5 tiers and dimensions separate from the 5.0 lite API', () => {
    const lite = imageCapability('doubao-seedream-5-0-lite')!
    const current = imageCapability('doubao-seedream-5-5')!
    expect(Object.keys(current.qualities)).toEqual(['1K', '1.5K', '2K'])
    expect(imageDimensions(current, '16:9', '1.5K')).toBe('2048x1152')
    expect(imageDimensions(lite, '16:9', '4K')).toBe('5504x3040')
  })
})
