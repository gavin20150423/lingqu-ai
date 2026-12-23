import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import ModelBrowser from '../ModelBrowser.vue'
import type { ModelCard } from '../catalog'

const catalog:ModelCard[]=[
  {id:'gpt-6.2-sol',context:500000,availability:88.9,rate:1,ttft:1100},
  {id:'gpt-6.3-astra',context:272000,availability:100,rate:1,ttft:2500},
  {id:'gpt-5.6-sol',sampling:'ready',rate:0},
]
function browser(models=catalog){
  return mount(ModelBrowser,{props:{catalog:models,model:'gpt-6.2-sol',loading:false,busy:false}})
}

describe('model browser',()=>{
  it('groups and collapses model families, then reveals matches when searching',async()=>{
    const wrapper=browser()
    expect(wrapper.findAll('.family')).toHaveLength(2)
    expect(wrapper.find('.vendors').exists()).toBe(false)
    expect(wrapper.get('.model.picked').text()).toContain('88.9%')
    expect(wrapper.get('.model.picked').text()).toContain('500K')
    await wrapper.get('.family').trigger('click')
    expect(wrapper.findAll('.model')).toHaveLength(1)
    expect(wrapper.get('.status').attributes('title')).toContain('没有已记录的请求')
    expect(wrapper.get('.rate').text()).toBe('0×')
    await wrapper.get('input').setValue('ASTRA')
    await wrapper.get('.model').trigger('click')
    expect(wrapper.emitted('pick')).toEqual([['gpt-6.3-astra']])
    wrapper.unmount()
  })
  it('sorts numeric metrics with missing samples last and resets filters across groups',async()=>{
    const wrapper=browser([...catalog,{id:'claude-opus-4-6'}])
    await wrapper.get('select').setValue('success')
    expect(wrapper.get('.model .name').text()).toBe('GPT-6.3 Astra')
    await wrapper.get('select').setValue('speed')
    expect(wrapper.get('.model .name').text()).toBe('GPT-6.2 Sol')
    await wrapper.get('select').setValue('context')
    expect(wrapper.get('.model .name').text()).toBe('GPT-6.2 Sol')
    await wrapper.findAll('.vendors button').find(b=>b.text()==='Anthropic')!.trigger('click')
    expect(wrapper.findAll('.model')).toHaveLength(1)
    await wrapper.setProps({catalog,busy:true})
    expect(wrapper.findAll('.model')).toHaveLength(3)
    expect(wrapper.get('.model').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })
})
