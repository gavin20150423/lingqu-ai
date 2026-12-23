import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createVideoAccountSamples } from '@/components/account/videoAccountSamples'
import type { XiaoVideoPricingRule } from '@/components/account/xiaoVideoPricing'
import { priceQuote, videoOptions } from '../generator/catalog'
import { sampleVideoGroups, type VideoSampleGroup } from '../generator/sampleCatalog'
import { previewGroups, shareVideoPreview } from '../videoPreview'

const mode = vi.hoisted(() => ({ localPreview: true }))
vi.mock('@/components/studio/preview', () => mode)

class PreviewChannel {
  static open = new Set<PreviewChannel>()
  onmessage?: (event: { data: unknown }) => void

  constructor(readonly name: string) {
    PreviewChannel.open.add(this)
  }

  postMessage(data: unknown) {
    for (const peer of PreviewChannel.open) {
      if (peer !== this && peer.name === this.name) peer.onmessage?.({ data })
    }
  }

  close() {
    PreviewChannel.open.delete(this)
  }
}

function standardQuote(groups: VideoSampleGroup[]) {
  const group = groups.find(g => g.id === -1)!
  const model = videoOptions(group.models).find(m => m.id === 'seedance-2.0')!
  return priceQuote(model, '720p', 5, false, false)
}

describe('video preview catalogue exchange', () => {
  beforeEach(() => {
    mode.localPreview = true
    vi.stubGlobal('BroadcastChannel', PreviewChannel)
  })

  afterEach(() => {
    PreviewChannel.open.clear()
    vi.useRealTimers()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('loads the standalone preview from retail fixtures without opening a channel', async () => {
    const groups = await previewGroups('1')
    expect(standardQuote(groups)).toMatchObject({ min: 0.75, max: 0.75, label: '$0.75' })
    expect(JSON.stringify(groups)).not.toMatch(/cost_per_unit|price_per_second|account_id|video_pricing|api_key/)
    expect(PreviewChannel.open.size).toBe(0)
  })

  it('sends only the public projection and reflects retail edits without sharing editor state', async () => {
    const { accounts, groups, tariffs } = createVideoAccountSamples()
    const credentials = accounts[0].credentials!
    credentials.api_key = 'fixture-marker'
    const rule = (credentials.video_pricing as XiaoVideoPricingRule[])[0]
    rule.cost_per_unit = 9.87654
    rule.price_per_second = 8.54321
    const write = vi.spyOn(Storage.prototype, 'setItem')
    const stop = shareVideoPreview('edited', () => sampleVideoGroups(accounts, groups, tariffs))
    const initial = await previewGroups('edited')
    expect(standardQuote(initial)?.label).toBe('$0.75')
    const payload = JSON.stringify(initial)
    expect(payload).not.toMatch(/fixture-marker|account_id|api_key|example\.com|model_mapping|video_pricing|priority|successes|failures/)
    expect(payload).not.toMatch(/cost_per_unit|price_per_second|video_markup_multiplier|9\.87654|8\.54321/)
    expect(payload).not.toContain(accounts[0].name)
    expect(payload).not.toContain('47:seedance-2.0-pro')
    rule.cost_per_unit = 0
    expect(standardQuote(await previewGroups('edited'))?.label).toBe('$0.75')
    tariffs.find(t => t.model === 'seedance-2.0' && t.resolution === '720p')!.unit_price = 0.2
    expect(standardQuote(await previewGroups('edited'))?.label).toBe('$1.00')
    expect(standardQuote(initial)?.label).toBe('$0.75')
    expect(write).not.toHaveBeenCalled()
    expect(PreviewChannel.open.size).toBe(1)
    stop?.()
    expect(PreviewChannel.open.size).toBe(0)
  })

  it('isolates preview IDs and closes the receiver after a timeout instead of using unrelated rates', async () => {
    vi.useFakeTimers()
    const project = vi.fn(() => [])
    const stop = shareVideoPreview('one', project)
    const result = expect(previewGroups('two')).rejects.toThrow('示例已断开')
    await vi.advanceTimersByTimeAsync(2500)
    await result
    expect(project).not.toHaveBeenCalled()
    expect(PreviewChannel.open.size).toBe(1)
    stop?.()
  })

  it('disables both preview sources and sharing outside local preview mode', async () => {
    mode.localPreview = false
    expect(shareVideoPreview('editor', () => [])).toBeUndefined()
    await expect(previewGroups('editor')).rejects.toThrow('示例仅在本地提供')
    await expect(previewGroups('1')).rejects.toThrow('示例仅在本地提供')
    expect(PreviewChannel.open.size).toBe(0)
  })
})
