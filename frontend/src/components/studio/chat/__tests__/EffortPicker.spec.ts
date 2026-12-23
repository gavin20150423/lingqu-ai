import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import EffortPicker from '../EffortPicker.vue'
import type { ReasoningEffort } from '@/api/studioChat'

function createPicker() {
  const levels: ReasoningEffort[]=['low','medium','high','xhigh','max']
  return mount(EffortPicker,{
    attachTo: document.body,
    props: { levels,disabled:false },
  })
}
let picker: ReturnType<typeof createPicker>
afterEach(()=>{
  picker?.unmount()
  vi.restoreAllMocks()
})

describe('reasoning slider',()=>{
  it('previews during drag and commits the nearest level once on release',async()=>{
    picker=createPicker()
    await picker.get('.effort-trigger').trigger('click')
    const slider=picker.get('[role="slider"]')
    const element=slider.element as HTMLElement
    element.setPointerCapture=vi.fn()
    vi.spyOn(element,'getBoundingClientRect').mockReturnValue({left:20,width:226} as DOMRect)
    const pointer=async(type:string,clientX:number)=>{
      const e=new MouseEvent(type,{button:0,clientX,bubbles:true})
      Object.defineProperty(e,'pointerId',{value:1})
      element.dispatchEvent(e)
      await nextTick()
    }
    await pointer('pointerdown',33)
    await pointer('pointermove',181)
    expect(slider.attributes('aria-valuetext')).toBe('极高')
    expect(picker.emitted('update:modelValue')).toBeUndefined()
    await pointer('pointerup',181)
    expect(picker.emitted('update:modelValue')).toEqual([['xhigh']])
    await pointer('pointerdown',255)
    expect(slider.attributes('aria-valuetext')).toBe('Ultra')
    await pointer('pointercancel',255)
    expect(picker.emitted('update:modelValue')).toHaveLength(1)
    await pointer('pointerdown',33)
    await pointer('pointerup',260)
    expect(picker.emitted('update:modelValue')?.at(-1)).toEqual(['max'])
  })
  it('supports keyboard changes, reset, dismiss and group limits',async()=>{
    picker=createPicker()
    await picker.setProps({levels:['low','medium','high'],modelValue:'medium'})
    await picker.get('.effort-trigger').trigger('click')
    const card=picker.get('.effort-card')
    expect(card.findAll('button')).toHaveLength(1)
    expect(card.get('button').attributes('aria-label')).toBe('恢复自动思考强度')
    expect(card.text()).toBe('中')
    const slider=picker.get('[role="slider"]')
    await slider.trigger('keydown',{key:'End'})
    await slider.trigger('keydown',{key:'Home'})
    await picker.get('.reset').trigger('click')
    expect(picker.emitted('update:modelValue')).toEqual([['high'],['low'],[undefined]])
    await slider.trigger('keydown',{key:'Escape'})
    expect(picker.get('.effort-trigger').attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(picker.get('.effort-trigger').element)
  })
})
