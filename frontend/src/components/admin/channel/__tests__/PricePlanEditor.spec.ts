import { shallowMount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import type { Channel } from '@/api/admin/channels'
import type { ModelPricePlan } from '@/api/admin/priceCenter'
import IntervalRow from '../IntervalRow.vue'
import PricePlanEditor from '../PricePlanEditor.vue'
import { manualPrice } from '../priceDraft'

vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key }),
}))

function editor() {
  const plan = manualPrice('openai', 'model')
  plan.base.input_price = 1.23456789123456e-6
  plan.base.output_price = 2e-6
  plan.watch = true
  const wrapper = shallowMount(PricePlanEditor, {
    props: {
      initial: [plan], old: [plan], groups: [], accounts: [],
      channel: { id: 1 } as Channel, busy: false,
    },
  })
  return { wrapper, plan }
}

describe('PricePlanEditor context tiers', () => {
  it('keeps untouched prices at full precision and edits only the draft', async () => {
    const { wrapper, plan } = editor()
    await wrapper.get('.plan-tiers button').trigger('click')
    const row = wrapper.getComponent(IntervalRow)
    row.vm.$emit('update', { ...row.props('interval'), output_price: '3.5' })
    await nextTick()
    await wrapper.get('.bottom button').trigger('click')
    const [submitted] = wrapper.emitted('review')![0][0] as ModelPricePlan[]
    expect(submitted.base.intervals[0].output_price).toBe(3.5e-6)
    expect(submitted.base.intervals[0].input_price).toBe(plan.base.input_price)
    expect(submitted.watch).toBe(false)
    expect(plan.watch).toBe(true)
    expect(plan.base.intervals).toEqual([])
  })

  it('blocks review when two tiers both cover the entire context range', async () => {
    const { wrapper } = editor()
    await wrapper.get('.plan-tiers button').trigger('click')
    await wrapper.get('.plan-tiers button').trigger('click')
    await wrapper.get('.bottom button').trigger('click')
    expect(wrapper.get('[role="alert"]').text()).toContain('intervalValidation')
    expect(wrapper.emitted('review')).toBeUndefined()
  })
})
