import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import ImageWorkshopView from '../ImageWorkshopView.vue'

const mocked = vi.hoisted(()=>({
  generate:vi.fn(), get:vi.fn(), file:vi.fn(), upload:vi.fn(), listModels:vi.fn(),
  route:{query:{} as Record<string,string>}, replace:vi.fn(),
}))
vi.mock('vue-router',()=>({useRoute:()=>mocked.route,useRouter:()=>({replace:mocked.replace})}))
vi.mock('@/stores',()=>({useAuthStore:()=>({user:{id:7}})}))
vi.mock('@/components/layout/UserWorkspaceLayout.vue',()=>({default:{template:'<div><slot /></div>'}}))
vi.mock('@/components/media/MediaPicker.vue',()=>({default:{
  name:'MediaPicker', props:['kinds','max'], emits:['select','close'], template:'<div/>',
}}))
vi.mock('@/api/mediaLibrary',()=>({mediaLibrary:mocked}))
vi.mock('@/api/workspaceKeys',()=>({
  supports:()=>true, workspaceKeys:async()=>[{id:1,key:'mock-image-key',group:{platform:'openai'}}],
}))
vi.mock('@/api/imageWorkshop',()=>({
  imageJobs:new Map(),listImageModels:mocked.listModels,generateArtwork:mocked.generate,
  gallery:async()=>[{owner:7,id:'work',created:45,prompt:'星空',model:'gpt-image-2',blob:new Blob(['i'],{type:'image/png'})}],
}))
const item={kind:'image',id:'a'.repeat(32),name:'天空.png',mime:'image/png',size_bytes:2,prompt:'蓝天和白云'}
const open=()=>mount(ImageWorkshopView,{global:{stubs:{ModelIcon:true,PublicImage:true,Icon:true,Teleport:true}}})
beforeEach(()=>{
  vi.resetAllMocks()
  mocked.route.query={}
  mocked.listModels.mockResolvedValue(['gpt-image-2'])
  mocked.file.mockResolvedValue(new File(['i'],item.name,{type:'image/png'}))
  mocked.get.mockResolvedValue(item)
  vi.stubGlobal('ResizeObserver',class {observe(){} disconnect(){}})
  vi.stubGlobal('createImageBitmap',async()=>({width:80,height:40,close:vi.fn()}))
  vi.spyOn(HTMLCanvasElement.prototype,'getContext').mockReturnValue({drawImage:vi.fn(),clearRect:vi.fn()} as never)
  vi.spyOn(HTMLCanvasElement.prototype,'toBlob').mockImplementation(fn=>fn(new Blob(['png'],{type:'image/png'})))
  vi.stubGlobal('URL',class extends URL {
    static createObjectURL=vi.fn(()=> 'blob:'+crypto.randomUUID())
    static revokeObjectURL=vi.fn()
  })
})
afterEach(()=>{vi.restoreAllMocks();vi.unstubAllGlobals();window.history.replaceState(null,'')})
enableAutoUnmount(afterEach)
describe('image workshop private references',()=>{
  it('reads selected images at @ and blocks missing references after reorder and removal',async()=>{
    const view=open()
    await flushPromises()
    await view.get('textarea').setValue('参考@')
    await view.findAll('button').find(el=>el.text()==='从素材库选择')!.trigger('click')
    const picker=view.getComponent({name:'MediaPicker'})
    expect(picker.props('max')).toBe(16)
    picker.vm.$emit('select',[item,{...item,id:'b'.repeat(32)}])
    await flushPromises()
    expect(view.get('textarea').element.value).toBe('参考@图片1 @图片2 ')
    expect(mocked.file).toHaveBeenCalledTimes(2)
    await view.get('[title="设为主图"]').trigger('click')
    expect(view.get('textarea').element.value).toBe('参考@图片2 @图片1 ')
    await view.get('[aria-label="移除参考图 1"]').trigger('click')
    expect(view.get('textarea').element.value).toBe('参考@图片1 @缺失图片1 ')
    expect(view.get('.generate').attributes('disabled')).toBeDefined()
    expect(mocked.generate).not.toHaveBeenCalled()
  })
  it('imports a private remix while the image group is unavailable, without submitting',async()=>{
    mocked.listModels.mockResolvedValue([])
    mocked.route.query={asset:item.id,remix:'1'}
    window.history.replaceState({mediaIntent:item.id},'')
    const view=open()
    await flushPromises()
    expect(mocked.get).toHaveBeenCalledWith(item.id)
    expect(view.get('textarea').element.value).toBe('@图片1 蓝天和白云')
    expect(view.get('.generate').attributes('disabled')).toBeDefined()
    expect(mocked.generate).not.toHaveBeenCalled()
  })
  it('stores only the selected output with its prompt on explicit action',async()=>{
    const view=open()
    await flushPromises()
    expect(mocked.upload).not.toHaveBeenCalled()
    await view.findAll('.stage-head button').find(button=>button.text()==='存入素材库')!.trigger('click')
    expect(mocked.upload).toHaveBeenCalledWith(expect.any(File),{prompt:'星空'})
  })
})
