import { describe, expect, it } from 'vitest'
import { channelStatus, channelSummary } from '../videoAccountList'
import { createEmptyVideoAccountSample } from '../videoAccountSamples'

const units = { second: '/s', request: '/job' }
describe('video channel rows', () => {
  it('separates per-job and per-second costs, keeps zero and hides URL secrets', () => {
    const row = createEmptyVideoAccountSample(-1)
    row.group_ids = [7, 8]
    row.credentials = {
      base_url: 'https://user:password@example.com:8080/private/path?key=redacted',
      video_pricing: [
        { model: 'public', resolution: '720p', price_per_second: 5, cost_per_unit: 0 },
        { model: 'public', resolution: '1080p', price_per_second: 7, cost_per_unit: 0.5 },
        { model: 'other', billing_unit: 'per_request', cost_per_unit: 1.4 },
        { model: 'other', cost_per_unit: '' }
      ]
    }
    const result = channelSummary(row, new Map([[7, 'video']]), units)
    expect(result.host).toBe('example.com:8080')
    expect(result.models).toEqual(['public', 'other'])
    expect(result.prices).toEqual(['$0–0.5/s', '$1.4/job'])
    expect(result.groups).toEqual(['video', '#8'])
    expect(result.percent).toBeNull()
  })
  it('omits unknown costs without falling back to historic sales prices', () => {
    const row = createEmptyVideoAccountSample(-1)
    row.credentials = {
      video_pricing: [
        { model: 'legacy', price_per_second: 0.2 },
        { model: 'other', cost_per_unit: null, price_per_second: 0 },
        { model: 'other', cost_per_unit: -1 },
        { model: 'other', cost_per_unit: Number.NaN }
      ]
    }
    const result = channelSummary(row, new Map(), units)
    expect(result.models).toEqual(['legacy', 'other'])
    expect(result.prices).toEqual([])
  })
  it('matches the gateway temporary hold, rate limit and scheduler precedence', () => {
    const account = createEmptyVideoAccountSample(-1)
    account.schedulable = false
    account.temp_unschedulable_until = new Date(2000).toISOString()
    account.rate_limit_reset_at = new Date(3000).toISOString()
    expect(channelStatus(account, 1000)).toBe('temp_unschedulable')
    expect(channelStatus(account, 2000)).toBe('rate_limited')
    expect(channelStatus(account, 3000)).toBe('unschedulable')
    account.status = 'inactive'
    expect(channelStatus(account, 1000)).toBe('inactive')
  })
})
