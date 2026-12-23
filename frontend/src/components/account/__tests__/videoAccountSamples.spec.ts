import { describe, expect, it } from 'vitest'

import { createEmptyVideoAccountSample, createVideoAccountSamples } from '../videoAccountSamples'
import type { VideoCapabilities } from '../videoCapabilities'
import { readXiaoVideoPricing, validateXiaoVideoPricing } from '../xiaoVideoPricing'
import { isLegacyVideoAccount } from '../xiaoVideoProtocol'

describe('createVideoAccountSamples', () => {
  it('provides eight simulated channels and four linked groups with distinct local IDs', () => {
    const { accounts, groups } = createVideoAccountSamples()
    expect(accounts).toHaveLength(8)
    expect(groups).toHaveLength(4)
    const ids = [...accounts, ...groups].map(item => item.id)
    expect(new Set(ids).size).toBe(12)
    expect(ids.every(id => id < 0)).toBe(true)
    expect(new Set(accounts.flatMap(account => account.group_ids ?? []))).toEqual(new Set(groups.map(group => group.id)))
    expect(accounts.filter(account => account.status === 'active')).toHaveLength(5)
    expect(accounts.filter(account => account.status === 'inactive')).toHaveLength(2)
    expect(accounts.filter(account => account.status === 'error')).toHaveLength(1)
    expect(new Set(accounts.map(account => account.credentials?.base_url)).size).toBe(8)
    for (const account of accounts) {
      expect(account.platform).toBe('xiaoapi')
      expect(account.credentials?.video_protocol).toBe('openai_sora')
      expect(isLegacyVideoAccount(account)).toBe(false)
      expect(account.credentials?.base_url).toMatch(/^https:\/\/[a-z0-9-]+\.example\.com\/v1$/)
      expect(account.credentials).not.toHaveProperty('api_key')
      expect(account.credentials_status?.has_api_key).toBe(true)
      expect(account.schedulable).toBe(account.status === 'active')
    }
  })

  it('provides a separate, unique public tariff for every purchased specification', () => {
    const { accounts, tariffs } = createVideoAccountSamples()
    const tariffKeys = tariffs.map(({ model, resolution }) => model + '/' + resolution)
    expect(new Set(tariffKeys).size).toBe(tariffs.length)
    const specs = new Set<string>()
    for (const { credentials } of accounts) {
      const pricing = readXiaoVideoPricing(credentials?.video_pricing)
      const mapping = credentials?.model_mapping as Record<string, string>
      const limits = credentials?.video_capabilities as Record<string, VideoCapabilities>
      expect(validateXiaoVideoPricing(pricing)).toBeNull()
      expect(new Set(pricing.map(row => row.model))).toEqual(new Set(Object.keys(mapping)))
      expect(new Set(Object.values(mapping))).toEqual(new Set(Object.keys(limits)))
      for (const row of pricing) {
        specs.add(row.model + '/' + row.resolution)
        expect(row.cost_per_unit).toBeGreaterThanOrEqual(0)
        expect(row.price_per_second).toBe(0)
        expect(limits[mapping[row.model]].durations).toContain(row.default_duration)
      }
    }
    expect(specs).toEqual(new Set(tariffKeys))
    for (const tariff of tariffs) {
      expect(tariff.unit_price).toBeGreaterThanOrEqual(0)
      expect(tariff.reference_video_multiplier).toBeGreaterThanOrEqual(1)
      expect(tariff).not.toHaveProperty('account_id')
      expect(tariff).not.toHaveProperty('cost_per_unit')
    }
  })

  it('uses model-specific stability history only for channels that serve the model', () => {
    const { accounts, stability } = createVideoAccountSamples()
    expect(stability.length).toBeGreaterThan(0)
    const keys = new Set<string>()
    for (const { account_id, model, successes, failures } of stability) {
      const account = accounts.find(a => a.id === account_id)
      expect(account).toBeDefined()
      expect(readXiaoVideoPricing(account?.credentials?.video_pricing).some(row => row.model === model)).toBe(true)
      expect(Number.isInteger(successes) && successes >= 0).toBe(true)
      expect(Number.isInteger(failures) && failures >= 0).toBe(true)
      keys.add(account_id + '/' + model)
    }
    expect(keys.size).toBe(stability.length)
  })

  it('creates fresh nested editor data each time', () => {
    const first = createVideoAccountSamples()
    const second = createVideoAccountSamples()
    first.groups[0].name = '已编辑'
    first.accounts[0].group_ids?.splice(0)
    const firstCaps = first.accounts[0].credentials?.video_capabilities as Record<string, VideoCapabilities>
    const secondCaps = second.accounts[0].credentials?.video_capabilities as Record<string, VideoCapabilities>
    const model = Object.keys(firstCaps)[0]
    firstCaps[model].durations?.push(99)
    first.tariffs[0].unit_price = 123
    first.stability[0].successes = 456
    expect(second.groups[0].name).not.toBe('已编辑')
    expect(second.accounts[0].group_ids?.length).toBeGreaterThan(0)
    expect(secondCaps[model].durations).not.toContain(99)
    expect(second.tariffs[0].unit_price).not.toBe(123)
    expect(second.stability[0].successes).not.toBe(456)
    expect(first.accounts[0].credentials?.video_pricing).not.toBe(second.accounts[0].credentials?.video_pricing)
  })
})

describe('createEmptyVideoAccountSample', () => {
  it('starts a new local account without any credentials, groups or usage history', () => {
    const account = createEmptyVideoAccountSample(-500)
    expect(account).toMatchObject({
      id: -500, name: '', notes: '', status: 'active', concurrency: 1, group_ids: [], last_used_at: null,
      credentials_status: { has_api_key: false },
      credentials: { video_protocol: 'openai_sora', base_url: '', model_mapping: {}, video_pricing: [], video_capabilities: {} }
    })
    expect(account.credentials).not.toHaveProperty('api_key')
    expect(account.current_concurrency).toBeUndefined()
    expect(account.quota_used).toBeUndefined()
    expect(account.group_ids).not.toBe(createEmptyVideoAccountSample(-501).group_ids)
  })
})
