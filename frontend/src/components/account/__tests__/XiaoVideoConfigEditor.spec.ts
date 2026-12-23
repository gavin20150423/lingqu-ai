import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key })
  }
})

import XiaoVideoConfigEditor from '../XiaoVideoConfigEditor.vue'

function mountEditor() {
  return mount(XiaoVideoConfigEditor, {
    props: {
      pricing: [
        {
          model: 'seedance-public',
          resolution: '720p',
          cost_per_unit: 0.12,
          price_per_second: 0.5,
          audio_price_per_second: 0.03,
          default_resolution: true,
          default_duration: 8
        }
      ],
      mappings: []
    },
    global: {
      stubs: { Icon: true }
    }
  })
}

describe('XiaoVideoConfigEditor', () => {
  it('edits arbitrary public-to-upstream model mappings', async () => {
    const wrapper = mountEditor()

    await wrapper.get('[data-testid="xiao-add-mapping"]').trigger('click')
    await wrapper.get('[data-testid="xiao-mapping-public-0"]').setValue('video-public')
    await wrapper.get('[data-testid="xiao-mapping-upstream-0"]').setValue('provider-model-v3')

    expect((wrapper.props('mappings') as Array<{ from: string; to: string }>)[0]).toEqual({
      from: 'video-public',
      to: 'provider-model-v3'
    })
  })

  it('treats a blank cost as unknown and an explicit zero as zero without changing legacy prices', async () => {
    const wrapper = mountEditor()
    const cost = wrapper.get('[data-testid="xiao-cost-unit-0"]')
    expect(wrapper.find('[data-testid="xiao-price-base-0"]').exists()).toBe(false)
    await cost.setValue('')
    expect(wrapper.get('.cost').text()).toContain('—')
    await cost.setValue('0')
    expect(wrapper.get('.cost').text()).toContain('$0.00')
    expect(wrapper.props('pricing')[0]).toMatchObject({
      cost_per_unit: 0, price_per_second: 0.5, audio_price_per_second: 0.03
    })
  })

  it('follows a public model rename and calculates per-request costs without a duration multiplier', async () => {
    const wrapper = mountEditor()
    await wrapper.setProps({
      mappings: [{ from: 'seedance-public', to: 'vendor' }],
      capabilities: { vendor: { durations: [4, 8], max_references: { video: 0 } } },
      referenceMultiplier: 1.5
    })
    const name = wrapper.get('[data-testid="xiao-mapping-public-0"]')
    await name.setValue('')
    await name.setValue('cinema')
    expect((wrapper.get('[data-testid="xiao-price-model-0"]').element as HTMLInputElement).value).toBe('cinema')
    expect(wrapper.get('.limits').text()).toContain('4 / 8 s')
    expect(wrapper.get('.cost').text()).toContain('$0.96')
    expect(wrapper.get('.reference').text()).toContain('—')
    await wrapper.get('[data-testid="xiao-price-unit-0"]').setValue('per_request')
    expect(wrapper.get('.cost').text()).toContain('$0.12')
    await wrapper.setProps({ capabilities: { vendor: { max_references: { video: 1 } } } })
    expect(wrapper.get('.reference').text()).toContain('$0.18')
  })

  it('keeps only one default resolution for the same model', async () => {
    const wrapper = mountEditor()

    await wrapper.get('[data-testid="xiao-add-pricing"]').trigger('click')
    await wrapper.get('[data-testid="xiao-price-model-1"]').setValue('seedance-public')
    await wrapper.get('[data-testid="xiao-price-resolution-1"]').setValue('1080p')
    await wrapper.get('[data-testid="xiao-price-default-1"]').setValue(true)

    const pricing = wrapper.props('pricing') as Array<{ default_resolution: boolean }>
    expect(pricing.map((item) => item.default_resolution)).toEqual([false, true])
    expect(pricing[1]).toMatchObject({ cost_per_unit: '', price_per_second: 0 })
  })
})
