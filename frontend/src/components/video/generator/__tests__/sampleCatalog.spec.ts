import { describe, expect, it } from 'vitest'

import { createVideoAccountSamples } from '@/components/account/videoAccountSamples'
import type { XiaoVideoPricingRule } from '@/components/account/xiaoVideoPricing'
import { priceQuote, videoOptions } from '../catalog'
import { sampleVideoGroups, simulateVideoRoutes, type RouteScenario } from '../sampleCatalog'

describe('sampleVideoGroups', () => {
  it('uses one retail price across channels and groups while preserving capability constraints', () => {
    const { accounts, groups, tariffs } = createVideoAccountSamples()
    const catalog = sampleVideoGroups(accounts, groups, tariffs)
    expect(catalog.map(group => group.id)).toEqual([-1, -2, -3])
    const standard = catalog[0].models
    expect(standard.filter(model => model.id === 'seedance-2.0')).toHaveLength(1)
    const [model] = videoOptions(standard)
    expect(model).toMatchObject({
      id: 'seedance-2.0', defaultResolution: '720p', defaultDuration: 5,
      resolutions: ['720p', '1080p'], durations: [5, 10], supportsUploads: false, supportsAudio: false,
      supportsEndFrame: true, requiresStartFrame: false, maxReferences: { image: 3, video: 1, audio: 0 }
    })
    const offers = model.metadata.price_offers!.filter(row => row.resolution === '720p')
    expect(offers).toHaveLength(3)
    for (const offer of offers) {
      expect(offer).toMatchObject({
        unit_price: '0.15', billing_unit: 'per_second', reference_video_multiplier: 1.5, audio_unit_price: '0'
      })
    }
    expect(priceQuote(model, '720p', 5, false, false)).toMatchObject({ count: 3, min: 0.75, max: 0.75, label: '$0.75' })
    expect(priceQuote(model, '1080p', 5, false, false)).toMatchObject({ count: 1, min: 1.25, max: 1.25 })
    expect(priceQuote(model, '720p', 5, false, true, { images: 1 })).toMatchObject({ count: 2, min: 1.125, max: 1.125 })
    expect(priceQuote(model, '720p', 10, false, false)?.count).toBe(1)
    expect(priceQuote(model, '720p', 5, false, false, { aspectRatio: '1:1' })?.count).toBe(1)
    expect(priceQuote(model, '720p', 5, false, false, { start: true, end: true })?.count).toBe(1)
    const [hd] = videoOptions(catalog[1].models)
    expect(priceQuote(hd, '720p', 5, false, false)).toMatchObject({ count: 1, min: 0.75, max: 0.75 })
  })

  it('keeps the quote independent of channel costs, markups, priorities and capacity', () => {
    const { accounts, groups, tariffs } = createVideoAccountSamples()
    const quote = (reference = false) => {
      const standard = sampleVideoGroups(accounts, groups, tariffs).find(group => group.id === -1)!
      const model = videoOptions(standard.models).find(m => m.id === 'seedance-2.0')!
      return priceQuote(model, '720p', 5, false, reference)
    }
    for (const account of accounts) {
      account.priority = -account.priority
      account.credentials!.video_markup_multiplier = 9
      account.credentials!.reference_video_multiplier = 7
      for (const rule of account.credentials!.video_pricing as XiaoVideoPricingRule[]) {
        rule.cost_per_unit = 4.5678
        rule.price_per_second = 1.234
        rule.audio_price_per_second = 0.987
      }
    }
    expect(quote()).toMatchObject({ min: 0.75, max: 0.75, simulated: '$0.75' })
    expect(quote(true)).toMatchObject({ min: 1.125, max: 1.125 })
    for (const account of accounts) account.current_concurrency = account.concurrency
    expect(quote()?.simulated).toBeUndefined()
    expect(quote()).toMatchObject({ min: 0.75, max: 0.75, count: 3 })
    accounts[0].current_concurrency = 0
    expect(quote()?.simulated).toBe('$0.75')
  })

  it('keeps account details and upstream metadata out of the public catalog', () => {
    const { accounts, groups, tariffs } = createVideoAccountSamples()
    const credentials = accounts[0].credentials!
    credentials.api_key = 'private-test-marker'
    const caps = credentials.video_capabilities as Record<string, Record<string, unknown>>
    Object.assign(Object.values(caps)[0], { display_name: 'internal-label', account_id: -101 })
    const rule = (credentials.video_pricing as XiaoVideoPricingRule[])[0]
    rule.cost_per_unit = 4.5678
    rule.price_per_second = 1.234
    rule.audio_price_per_second = 0.987
    const payload = JSON.stringify(sampleVideoGroups(accounts, groups, tariffs))
    expect(payload).not.toMatch(/private-test-marker|internal-label|account_id|api_key|https?:|example\.com/)
    expect(payload).not.toMatch(/cost_per_unit|price_per_second|markup|4\.5678|1\.234|0\.987|priority|successes|failures/)
    for (const account of accounts) {
      expect(payload).not.toContain(account.name)
      expect(payload).not.toContain(String(account.id))
      for (const target of Object.values(account.credentials?.model_mapping as Record<string, string>)) {
        expect(payload).not.toContain(target)
      }
    }
  })

  it('excludes real IDs, disabled groups, inactive channels, cooldowns and retired protocols', () => {
    const { accounts: [account], groups: [group], tariffs } = createVideoAccountSamples()
    const future = new Date(Date.now() + 60_000).toISOString()
    expect(sampleVideoGroups([
      { ...account, id: 1 },
      { ...account, status: 'inactive' },
      { ...account, status: 'error' },
      { ...account, schedulable: false },
      { ...account, temp_unschedulable_until: future },
      { ...account, rate_limit_reset_at: future },
      { ...account, overload_until: future },
      { ...account, expires_at: 1 },
      { ...account, credentials: { ...account.credentials, video_protocol: 'native' } }
    ], [group], tariffs)).toEqual([])
    expect(sampleVideoGroups([{ ...account, group_ids: [-1, 1] }], [
      { ...group, id: 1 }, { ...group, status: 'inactive' }
    ], tariffs)).toEqual([])
  })

  it('hides unpriced specifications even when purchase costs and legacy prices are present', () => {
    const { accounts: [account], groups, tariffs } = createVideoAccountSamples()
    const rules = account.credentials!.video_pricing as XiaoVideoPricingRule[]
    rules[0].price_per_second = 0.99
    expect(sampleVideoGroups([account], groups, [])).toEqual([])
    const onlyHD = tariffs.filter(t => t.model === 'seedance-2.0' && t.resolution === '1080p')
    const [standard] = sampleVideoGroups([account], groups, onlyHD)
    expect(standard.models).toHaveLength(1)
    const [regular] = videoOptions(standard.models)
    expect(regular.resolutions).toEqual(['1080p'])
    expect(regular.defaultResolution).toBe('1080p')
    expect(priceQuote(regular, '720p', 5, false, false)).toBeUndefined()
  })

  it('supports explicit zero and per-request retail tariffs independent of the cost unit', () => {
    const { accounts: [account], groups, tariffs } = createVideoAccountSamples()
    const tariff = tariffs.find(t => t.model === 'seedance-2.0' && t.resolution === '720p')!
    tariff.unit_price = 0
    const [standard] = sampleVideoGroups([account], groups, tariffs)
    const [regular, fast] = videoOptions(standard.models)
    expect(priceQuote(regular, '720p', 5, false, false)?.min).toBe(0)
    expect(priceQuote(fast, '720p', 8, false, false, { start: true })?.min).toBe(0.45)
    expect(priceQuote(fast, '720p', 8, false, false, { start: false })).toBeUndefined()
    tariff.unit_price = 1.04
    tariff.billing_unit = 'per_request'
    const [updated] = videoOptions(sampleVideoGroups([account], groups, tariffs)[0].models)
    expect(priceQuote(updated, '720p', 10, false, false)?.min).toBe(1.04)
    expect(priceQuote(updated, '720p', 10, false, true)?.min).toBe(1.56)
  })
})

function routeFixture() {
  const { accounts, stability, tariffs } = createVideoAccountSamples()
  const tariff = tariffs.find(t => t.model === 'seedance-2.0' && t.resolution === '720p')!
  const account = (id: number) => accounts.find(a => a.id === id)!
  const rule = (id: number) => (account(id).credentials!.video_pricing as XiaoVideoPricingRule[])
    .find(r => r.model === tariff.model && r.resolution === tariff.resolution)!
  const routes = (scenario: RouteScenario = 'normal', duration = 5, reference = false, group = -1) =>
    simulateVideoRoutes(accounts, stability, tariff, group, duration, reference, scenario)
  return { account, rule, stability, tariff, routes }
}

describe('simulateVideoRoutes', () => {
  it('ranks by reliability tier and total purchase cost across per-job and per-second suppliers', () => {
    const { routes, stability, tariff } = routeFixture()
    expect(routes()).toMatchObject([
      { account: { id: -105 }, tier: 0, rate: 0.97, cost: 0.25, reason: '' },
      { account: { id: -101 }, tier: 0, rate: 0.99, cost: 0.4, reason: '' },
      { account: { id: -104 }, tier: 2, rate: 0.78, cost: 0.15, reason: '' }
    ])
    Object.assign(stability.find(s => s.account_id === -104)!, { successes: 95, failures: 5 })
    expect(routes()[0]).toMatchObject({ account: { id: -104 }, tier: 0, cost: 0.15 })
    tariff.unit_price = 12
    tariff.billing_unit = 'per_request'
    expect(routes().map(r => r.cost)).toEqual([0.15, 0.25, 0.4])
  })

  it('models a busy preferred account, degraded reliability and fallback by success rate', () => {
    const { routes } = routeFixture()
    expect(routes('busy')).toMatchObject([
      { account: { id: -101 }, reason: '' },
      { account: { id: -104 }, reason: '' },
      { account: { id: -105 }, reason: 'busy' }
    ])
    expect(routes('unstable')).toMatchObject([
      { account: { id: -101 }, tier: 0 },
      { account: { id: -105 }, tier: 2, rate: 0.85 },
      { account: { id: -104 }, tier: 2, rate: 0.78 }
    ])
    expect(routes('fallback').map(r => [r.account.id, r.tier, r.rate])).toEqual([
      [-101, 2, 0.93], [-105, 2, 0.85], [-104, 2, 0.78]
    ])
    expect(routes()[0].account.id).toBe(-105)
  })

  it('uses only the requested model history and separates unproven channels at ten results', () => {
    const { stability, routes, tariff } = routeFixture()
    stability.unshift({ account_id: -105, model: 'unrelated', successes: 99, failures: 0 })
    const sample = stability.find(s => s.account_id === -105 && s.model === tariff.model)!
    Object.assign(sample, { successes: 9, failures: 0 })
    expect(routes()).toMatchObject([
      { account: { id: -101 }, tier: 0 },
      { account: { id: -105 }, tier: 1, count: 9 },
      { account: { id: -104 }, tier: 2 }
    ])
    sample.successes++
    expect(routes()[0]).toMatchObject({ account: { id: -105 }, tier: 0, count: 10 })
  })

  it('sorts unknown costs after known costs within the same tier and uses priority only to break ties', () => {
    const { account, routes, rule } = routeFixture()
    delete rule(-105).cost_per_unit
    rule(-105).price_per_second = 0
    expect(routes().map(r => [r.account.id, r.cost])).toEqual([[-101, 0.4], [-105, null], [-104, 0.15]])
    rule(-105).cost_per_unit = 0
    expect(routes()[0]).toMatchObject({ account: { id: -105 }, cost: 0 })
    rule(-105).cost_per_unit = rule(-101).cost_per_unit
    expect(routes()[0].account.id).toBe(-101)
    account(-105).priority = account(-101).priority
    expect(routes()[0].account.id).toBe(-105)
    account(-101).last_used_at = null
    expect(routes()[0].account.id).toBe(-101)
  })

  it('uses channel-specific reference costs and respects group, duration and availability limits', () => {
    const { account, routes, tariff } = routeFixture()
    tariff.reference_video_multiplier = 4
    expect(routes('normal', 5, true)).toMatchObject([
      { account: { id: -105 }, cost: 0.3, reason: '' },
      { account: { id: -101 }, cost: 0.6, reason: '' },
      { account: { id: -104 }, reason: 'unsupported' }
    ])
    expect(routes('normal', 10).filter(r => !r.reason).map(r => r.account.id)).toEqual([-101])
    expect(routes('normal', 5, false, -2).map(r => r.account.id)).toEqual([-101])
    account(-105).current_concurrency = account(-105).concurrency
    account(-101).status = 'inactive'
    expect(routes()).toMatchObject([
      { account: { id: -104 }, reason: '' },
      { account: { id: -105 }, reason: 'busy' },
      { account: { id: -101 }, reason: 'inactive' }
    ])
  })
})
