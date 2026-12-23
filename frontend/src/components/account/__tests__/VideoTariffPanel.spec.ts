import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import type { VideoTariff } from '@/api/admin/videoTariffs'
import type { AccountListItem } from '@/types'
import VideoTariffPanel from '../VideoTariffPanel.vue'

const api = vi.hoisted(() => ({ listVideoTariffs: vi.fn(), saveVideoTariff: vi.fn(), deleteVideoTariff: vi.fn() }))
vi.mock('@/api/admin/videoTariffs', () => api)
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key, locale: { value: 'zh' } }) }))

const rule: VideoTariff = {
  model: 'Video', resolution: '720p', billing_unit: 'per_second', unit_price: 0.12, reference_video_multiplier: 1.5
}
const account = (video_pricing: unknown) => ({ credentials: { video_pricing } }) as AccountListItem
const select = (name: string) => '[data-testid="tariff-' + name + '"]'
function panel(sample = true, accounts: AccountListItem[] = []) {
  const wrapper = mount(VideoTariffPanel, {
    attachTo: document.body,
    props: {
      sample, accounts, samples: [rule],
      'onUpdate:samples': (samples: VideoTariff[]) => { void wrapper.setProps({ samples }) }
    },
    global: { stubs: { Icon: true, teleport: true } }
  })
  return wrapper
}

enableAutoUnmount(afterEach)
describe('VideoTariffPanel', () => {
  beforeEach(() => { vi.resetAllMocks() })

  it('discovers exact public pairs on the current page and never copies prices, costs or account data', async () => {
    const unpriced = { model: ' Video ', resolution: ' 1080p ', price_per_second: 7, cost_per_unit: 9 }
    const wrapper = panel(true, [
      account([rule, unpriced, null, {}, { model: 'empty', resolution: ' ' }]),
      account([unpriced, { ...rule, model: 'video' }]), account(null)
    ])
    expect(wrapper.findAll(select('row'))).toHaveLength(3)
    await wrapper.get(select('missing')).trigger('click')
    expect(wrapper.findAll(select('fill'))).toHaveLength(2)
    await wrapper.get(select('search')).setValue('1080P')
    expect(wrapper.findAll(select('row'))).toHaveLength(1)
    await wrapper.get(select('fill')).trigger('click')
    expect(wrapper.get<HTMLInputElement>(select('model')).element.value).toBe('Video')
    expect(wrapper.get<HTMLInputElement>(select('price')).element.value).toBe('')
    await wrapper.get(select('price')).setValue('0')
    await wrapper.get(select('unit')).setValue('per_request')
    await wrapper.get(select('multiplier')).setValue('1.125')
    await wrapper.get(select('submit')).trigger('click')
    expect(wrapper.props('samples')[0]).toEqual({
      model: 'Video', resolution: '1080p', billing_unit: 'per_request', unit_price: 0, reference_video_multiplier: 1.125
    })
    expect(wrapper.find(select('row')).exists()).toBe(false)
    expect(api.listVideoTariffs).not.toHaveBeenCalled()
    expect(api.saveVideoTariff).not.toHaveBeenCalled()
  })

  it('edits and confirms deletion in memory, keeping the incoming sample unchanged', async () => {
    const wrapper = panel(true, [account([rule])])
    await wrapper.get(select('edit')).trigger('click')
    expect(wrapper.get<HTMLInputElement>(select('model')).element.readOnly).toBe(true)
    await wrapper.get(select('price')).setValue('0.00000001')
    await wrapper.get(select('submit')).trigger('click')
    expect(wrapper.props('samples')).toEqual([{ ...rule, unit_price: 1e-8 }])
    expect(wrapper.get(select('row')).text()).toContain('$0.00000001')
    expect(rule.unit_price).toBe(0.12)
    await wrapper.get(select('remove')).trigger('click')
    expect(wrapper.get(select('form')).text()).toContain('所有分组')
    expect(wrapper.props('samples')).toHaveLength(1)
    await wrapper.get(select('submit')).trigger('click')
    expect(wrapper.props('samples')).toEqual([])
    expect(wrapper.find(select('fill')).exists()).toBe(true)
    for (const request of Object.values(api)) expect(request).not.toHaveBeenCalled()
  })

  it('rejects blank identifiers, duplicate pairs, negative prices, invalid precision and low multipliers', async () => {
    const wrapper = panel()
    await wrapper.get(select('add')).trigger('click')
    for (const [model, price, multiplier] of [
      [' ', '0', '1'], [' Video ', '0', '1'], ['new', '', '1'], ['new', '-1', '1'],
      ['new', '0.000000001', '1'], ['new', '1000000000000', '1'], ['new', '1', '0.99'], ['new', '1', '']
    ]) {
      await wrapper.get(select('model')).setValue(model)
      await wrapper.get(select('resolution')).setValue('720p')
      await wrapper.get(select('price')).setValue(price)
      await wrapper.get(select('multiplier')).setValue(multiplier)
      await wrapper.get(select('submit')).trigger('click')
      expect(wrapper.get('[role="alert"]').text()).toBeTruthy()
      expect(wrapper.emitted('update:samples')).toBeUndefined()
    }
  })

  it('blocks editing on load failure, retries and applies only confirmed server changes', async () => {
    api.listVideoTariffs.mockRejectedValueOnce(new Error()).mockResolvedValueOnce([])
    const wrapper = panel(false)
    await flushPromises()
    expect(wrapper.get<HTMLButtonElement>(select('add')).element.disabled).toBe(true)
    await wrapper.get(select('retry')).trigger('click')
    await flushPromises()
    await wrapper.get(select('add')).trigger('click')
    expect(wrapper.get(select('form')).text()).toContain('所有分组')
    await wrapper.get(select('model')).setValue(' Video ')
    await wrapper.get(select('resolution')).setValue(' 720p ')
    await wrapper.get(select('price')).setValue('.12')
    await wrapper.get(select('multiplier')).setValue('1.5')
    api.saveVideoTariff.mockRejectedValueOnce(new Error()).mockResolvedValueOnce(rule)
    await wrapper.get(select('submit')).trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('失败')
    expect(wrapper.find(select('row')).exists()).toBe(false)
    await wrapper.get(select('submit')).trigger('click')
    await flushPromises()
    expect(api.saveVideoTariff).toHaveBeenLastCalledWith(rule)
    expect(wrapper.get(select('row')).text()).toContain('$0.12')
    await wrapper.get(select('remove')).trigger('click')
    expect(api.deleteVideoTariff).not.toHaveBeenCalled()
    await wrapper.get(select('submit')).trigger('click')
    await flushPromises()
    expect(api.deleteVideoTariff).toHaveBeenCalledWith('Video', '720p')
    expect(wrapper.find(select('row')).exists()).toBe(false)
    expect(wrapper.emitted('update:samples')).toBeUndefined()
  })

  it('discards stale requests and closes drafts when switching modes', async () => {
    let finish!: (rules: VideoTariff[]) => void
    api.listVideoTariffs.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = panel(false)
    await wrapper.setProps({ sample: true })
    expect(api.listVideoTariffs.mock.calls[0][0].aborted).toBe(true)
    finish([{ ...rule, model: 'live-only' }])
    await flushPromises()
    expect(wrapper.text()).not.toContain('live-only')
    await wrapper.get(select('edit')).trigger('click')
    api.listVideoTariffs.mockResolvedValueOnce([])
    await wrapper.setProps({ sample: false })
    await flushPromises()
    expect(wrapper.find(select('form')).exists()).toBe(false)
    expect(wrapper.find(select('row')).exists()).toBe(false)
  })
})
