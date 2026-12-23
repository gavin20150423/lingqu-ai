import { afterEach, describe, expect, it } from 'vitest'
import { nextTick } from 'vue'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import ReferencePrompt from '../ReferencePrompt.vue'
import { consumeMediaIntent, missingMentions, rememberPrompt, remixPrompt, submittedPrompt } from '../referenceText'

const media = [
  {kind:'image' as const,label:'图片1',name:'森林.png',url:'blob:trees'},
  {kind:'video' as const,label:'视频1',name:'雾气.mp4',url:'blob:mist'},
  {kind:'audio' as const,label:'音频1',name:'风声.wav'},
  {kind:'start' as const,label:'首帧',name:'夜空',url:'https://private.test/signed'},
]
enableAutoUnmount(afterEach)
const open = (modelValue='',references=media,maxlength=5000) => {
  const view=mount(ReferencePrompt,{
    props:{
      id:'draft',references,maxlength,modelValue,
      'onUpdate:modelValue':(text:string) => { void view.setProps({modelValue:text}) },
    },
    global:{stubs:{Teleport:true}},
  })
  return view
}

describe('video prompt references', () => {
  it('isolates saved job descriptions by user and omits URLs',()=>{
    rememberPrompt(23,'job','移动镜头')
    rememberPrompt(23,'url','https://private.example')
    expect(submittedPrompt(23,'job')).toBe('移动镜头')
    expect(submittedPrompt(24,'job')).toBeUndefined()
    expect(submittedPrompt(23,'url')).toBeUndefined()
  })
  it('offers private media from an @ query and inserts the chosen material at the original caret', async () => {
    const view=open('',[])
    await view.setProps({library:true,linksOnly:true})
    const field=view.get('textarea')
    await field.setValue('镜头推向@海边')
    await view.findAll('button').find(row=>row.text()==='从素材库选择')!.trigger('click')
    expect(view.emitted('library')).toHaveLength(1)
    expect(view.emitted('add')).toBeUndefined()
    view.vm.insert('图片1 @图片2')
    expect(field.element.value).toBe('镜头推向@图片1 @图片2 ')
  })
  it('never binds previous material slots to the output when remixing', () => {
    const next=remixPrompt('从@首帧向＠尾帧移动，参考@图片10','视频1')
    expect(next).toBe('@视频1 从首帧向尾帧移动，参考图片10')
    expect(missingMentions(next,['视频1'])).toEqual([])
    const previous=window.history.state
    window.history.replaceState({mediaIntent:'exact',position:7},'')
    try {
      expect(consumeMediaIntent('exact')).toBe(true)
      expect(window.history.state).toEqual({position:7})
    } finally { window.history.replaceState(previous,'') }
  })
  it('marks only unavailable labels, including deleted material and multi-digit slots', () => {
    const text='@图片1转向＠图片10，与@首帧叠加，@尾帧 @缺失图片1 @尾帧 user@domain.test'
    expect(missingMentions(text,['图片1','首帧'])).toEqual(['图片10','尾帧','缺失图片1'])
    const view=open(text)
    expect(view.findAll('mark')).toHaveLength(6)
    expect(view.findAll('mark.missing')).toHaveLength(4)
    expect(view.get('textarea').element.value).toBe(text)
  })
  it('filters by name, handles the full-width marker and never loads remote image URLs', async () => {
    const view=open()
    const field=view.get('textarea')
    await field.setValue('镜头移动到＠')
    expect(view.findAll('[role=option]')).toHaveLength(4)
    expect(view.findAll('img')).toHaveLength(1)
    expect(view.get('img').attributes('src')).toBe('blob:trees')
    await field.setValue('镜头移动到＠森林')
    expect(view.findAll('[role=option]')).toHaveLength(1)
    await view.get('[role=option]').trigger('click')
    expect(field.element.value).toBe('镜头移动到@图片1 ')
    expect(view.find('[role=listbox]').exists()).toBe(false)
  })
  it('supports keyboard navigation and escapes without modifying the pending query', async () => {
    const view=open()
    const field=view.get('textarea')
    await field.setValue('@')
    await field.trigger('keydown',{key:'ArrowUp'})
    expect(view.get('[aria-selected=true]').text()).toContain('首帧')
    await field.trigger('keydown',{key:'ArrowDown'})
    await field.trigger('keydown',{key:'ArrowDown'})
    await field.trigger('keydown',{key:'Enter'})
    expect(field.element.value).toBe('@视频1 ')
    await field.setValue('@视频1 @图')
    await field.trigger('keydown',{key:'Escape'})
    expect(view.find('[role=listbox]').exists()).toBe(false)
    expect(field.element.value).toBe('@视频1 @图')
  })
  it('does not capture IME confirmation, and inserts at a selection within the native maxlength', async () => {
    const view=open('海浪起伏',media,7)
    const field=view.get('textarea')
    field.element.setSelectionRange(1,3)
    await view.get('.trigger').trigger('click')
    await field.trigger('keydown',{key:'Enter',isComposing:true})
    expect(field.element.value).toBe('海浪起伏')
    await view.findAll('[role=option]')[0].trigger('click')
    expect(field.element.value).toBe('海@图片1 伏')
    expect(field.element.selectionStart).toBe(6)
    view.vm.insert('音频1')
    await nextTick()
    expect(field.element.value).toBe('海@图片1 伏')
    expect(view.text()).toContain('字数上限')
  })
  it('lets the empty picker request an upload and emits paste and drop files without sending text', async () => {
    const view=open('',[])
    const field=view.get('textarea')
    await field.setValue('@')
    await view.get('.add').trigger('click')
    expect(view.emitted('add')).toHaveLength(1)
    const img=new File(['a'],'image.png',{type:'image/png'})
    await field.trigger('paste',{clipboardData:{files:[img]}})
    await field.trigger('drop',{dataTransfer:{files:[img]}})
    expect(view.emitted('files')).toEqual([[[img]],[[img]]])
    view.vm.insert('首帧')
    expect(field.element.value).toBe('@首帧 ')
    await view.setProps({disabled:true})
    await field.trigger('paste',{clipboardData:{files:[img]}})
    expect(view.emitted('files')).toHaveLength(2)
  })
})
