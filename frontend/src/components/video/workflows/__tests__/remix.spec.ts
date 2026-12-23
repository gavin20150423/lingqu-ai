import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { computed, reactive } from 'vue'
import { videoPreviewKey } from '../../videoPreview'
import { videoOptions, type ModelMetadata } from '../../generator/catalog'
import { published } from '../published'
import { closestSettings, groupAssets, matchRemix, orderFor } from '../remix'
import RemixDialog from '../RemixDialog.vue'

const api = vi.hoisted(() => ({
  keys: vi.fn(), listModels: vi.fn(), upload: vi.fn(), create: vi.fn(), gallery: vi.fn(),
}))
const account = reactive({user:{id:8}})
const post = vi.hoisted(()=>vi.fn())
vi.mock('@/api/client',()=>({apiClient:{post}}))
vi.mock('@/stores', () => ({useAuthStore:() => account}))
vi.mock('@/components/studio/preview', () => ({localPreview:true,displayWorkspaceName:(name:string)=>name}))
vi.mock('@/api/workspaceKeys', () => ({
  NoVideoGroupError:class extends Error {},
  workspaceKeys:api.keys,
  usableKey:(key:{user_id:number},owner:number) => key.user_id === owner,
  supports:(key:{platform:string},kind:string) => key.platform === kind,
}))
vi.mock('@/api/video', () => ({videoAPI:api, VideoAPIError:class extends Error {}}))
vi.mock('@/api/imageWorkshop', () => ({gallery:api.gallery}))

const key = { id:12, user_id:8, name:'视频', key:'test-credential', platform:'video' }
const model: ModelMetadata = {
  id:'video-test', object:'model', owned_by:'video', display_name:'测试模型',
  supports_start_frame:true, supports_end_frame:true, supports_uploads:true, supports_audio:true,
  generation_modes:['text_to_video','image_to_video','first_last_frame_to_video','reference_to_video'],
  aspect_ratios:['16:9','9:16'], durations:[4,5,10], resolutions:['720p'], qualities:['standard','high'],
  pricing_variants:[{currency:'USD',billing_unit:'per_second',resolution:'720p',unit_price:'0.02'}],
  max_references:{image:8,video:2,audio:2},
}
const first = published[0]
const paired = published[1]
const text = published.find(item => item.remix.mode === 't2v')!
const open = (item=first) => mount(RemixDialog,{
  props:{owner:8,item},
  global:{stubs:{RouterLink:RouterLinkStub, Teleport:true, PublishedFilm:true}},
})
const file = (name:string) => new File(['image'],name,{type:'image/png'})
const drop = async (w:ReturnType<typeof open>,i:number,name:string) => {
  await w.findAll('.drop')[i].trigger('drop',{dataTransfer:{files:[file(name)]}})
  await flushPromises()
}
beforeEach(() => {
  vi.resetAllMocks()
  account.user.id=8
  localStorage.clear()
  URL.createObjectURL=vi.fn(() => 'blob:local')
  URL.revokeObjectURL=vi.fn()
  api.keys.mockResolvedValue([key])
  api.listModels.mockResolvedValue([model])
  api.upload.mockImplementation((_key:string,f:File) => Promise.resolve({media_id:f.name,url:'https://media.test/'+f.name}))
  api.create.mockResolvedValue({job_id:'job'})
})
afterEach(() => {
  vi.restoreAllMocks()
})

describe('remix capability mapping', () => {
  it('matches every published recipe without dropping its required inputs', () => {
    const [m]=videoOptions([model])
    for (const item of published) {
      const match=matchRemix(m,item.remix.slots)!
      expect(match,item.id).toBeTruthy()
      expect(match.destinations).toHaveLength(item.remix.slots.length)
      const output=closestSettings(m,item.outputInfo)
      const plan=orderFor(match,{...output,audio:false,quality:''},item.remix.prompt)
      expect(plan.prompt.length).toBeGreaterThan(0)
      if (item.remix.slots.length) expect(() => groupAssets(match,item.remix.slots,[])).toThrow()
    }
  })
  it('rejects incompatible models and respects explicit frame and resolution limits', () => {
    const [textOnly,refsOnly,stillRequired,advertised]=videoOptions([
      {...model,generation_modes:['t2v']},
      {...model,supports_start_frame:false,generation_modes:['r2v']},
      {...model,requires_start_frame:true},
      {...model,id:'seedance-2.0',resolutions:['720p','1080p'],durations:[6,12,15]},
    ])
    expect(matchRemix(textOnly,first.remix.slots)).toBeUndefined()
    expect(matchRemix(refsOnly,paired.remix.slots)).toBeUndefined()
    expect(matchRemix(refsOnly,first.remix.slots)).toMatchObject({mode:'r2v',destinations:['image']})
    expect(matchRemix(stillRequired,[])).toBeUndefined()
    expect(closestSettings(advertised,{width:700,height:1200,seconds:15},'1080p')).toMatchObject({seconds:15,aspect:'9:16'})
  })
})

describe('remix dialog', () => {
  it('fills a URL-only template from a private library image, replaces it, and sends only the final ID', async()=>{
    api.listModels.mockResolvedValue([{...model,supports_uploads:false}])
    const w=mount(RemixDialog,{
      props:{owner:8,item:first},
      global:{stubs:{RouterLink:RouterLinkStub,Teleport:true,PublishedFilm:true,MediaPicker:true}},
    })
    await flushPromises()
    for(const id of ['a'.repeat(32),'b'.repeat(32)]){
      await w.get('[aria-label^="从素材库选择"]').trigger('click')
      const picker=w.getComponent({name:'MediaPicker'})
      expect(picker.props('kinds')).toEqual(['image'])
      picker.vm.$emit('select',[{id,kind:'image',name:id+'.png',mime:'image/png',size_bytes:512,video_reference_ready:true}])
      await flushPromises()
    }
    expect(w.find('input[type=url]').exists()).toBe(false)
    expect(w.text()).not.toContain('a'.repeat(32))
    expect(w.text()).toContain('b'.repeat(32))
    expect(post).not.toHaveBeenCalled()
    post.mockResolvedValueOnce({data:{job_id:'saved-job'}})
    await w.get('.generate').trigger('click')
    await vi.waitFor(()=>expect(post).toHaveBeenCalledTimes(1))
    expect(post.mock.calls[0][1].start_frame_url).toBe('media-library:'+'b'.repeat(32))
    expect(api.upload).not.toHaveBeenCalled()
    expect(api.create).not.toHaveBeenCalled()
    w.unmount()
  })
  it('uses the preview catalogue even on refresh and keeps real submit disabled',async()=>{
    const w=mount(RemixDialog,{props:{owner:8,item:first},
      global:{provide:{[videoPreviewKey]:computed(()=>'1')},stubs:{RouterLink:RouterLinkStub,Teleport:true,PublishedFilm:true}}})
    await vi.waitFor(()=>expect(w.get('.model-select').text()).toContain('视频标准组'))
    expect(w.get('footer strong').text()).toBe('$0.75')
    expect(w.get('footer small').text()).toContain('$0.15/秒 × 5 秒')
    expect(w.get('footer').text()).not.toMatch(/渠道|采购成本|上游/)
    await w.get('input[type=url]').setValue('https://example.test/photo.png')
    expect(w.get('.generate').attributes('disabled')).toBeDefined()
    await w.findAll('button').find(el=>el.text().includes('刷新'))!.trigger('click')
    await flushPromises()
    for(const fn of [api.keys,api.listModels,api.create,api.upload]) expect(fn).not.toHaveBeenCalled()
    w.unmount()
  })

  it('only charges the reference multiplier for a populated optional slot and submits the cap',async()=>{
    const item={...first,remix:{...first.remix,slots:[{kind:'image' as const,label:'图片'},{kind:'video' as const,label:'视频',optional:true}]}}
    api.listModels.mockResolvedValue([{...model,supports_uploads:false,price_offers:[{...model.pricing_variants![0],reference_video_multiplier:2}]}])
    const w=open(item)
    await flushPromises()
    await w.get('input[data-slot="0"]').setValue('https://example.test/photo.png')
    expect(w.get('footer strong').text()).toBe('$0.08')
    expect(w.get('footer small').text()).toBe('单价 $0.02/秒 × 4 秒')
    await w.get('input[data-slot="1"]').setValue('https://example.test/shot.mp4')
    expect(w.get('footer strong').text()).toBe('$0.16')
    expect(w.get('footer small').text()).toContain('参考视频 ×2')
    await w.get('input[data-slot="1"]').setValue('')
    await w.get('.generate').trigger('click')
    await flushPromises()
    expect(api.create.mock.calls[0]?.[1]).toMatchObject({max_amount:0.08})
    w.unmount()
  })
  it('keeps a live native textarea and the picker inside the modal with real teleport targets', async () => {
    const w=mount(RemixDialog,{
      attachTo:document.body,
      props:{owner:8,item:first},
      global:{stubs:{RouterLink:RouterLinkStub,PublishedFilm:true}},
    })
    try {
      await flushPromises()
      const dialog=new DOMWrapper(document.querySelector('dialog.remix')!)
      const field=dialog.get('textarea')
      field.element.focus()
      await field.setValue('镜头对准@')
      expect(dialog.get('.ref-popup').text()).toContain('添加素材')
      expect(dialog.get('textarea').element).toBe(field.element)
      await field.trigger('paste',{clipboardData:{files:[file('a.png')]}})
      await flushPromises()
      expect(field.element.value).toBe('镜头对准@首帧 ')
      expect(dialog.find('.ref-popup').exists()).toBe(false)
      expect(document.activeElement).toBe(field.element)
      expect(api.upload).not.toHaveBeenCalled()
    } finally { w.unmount() }
  })
  it('inserts recipe mentions for pasted materials, rejects missing ones and adapts frame references', async () => {
    api.listModels.mockResolvedValue([{...model,supports_start_frame:false,generation_modes:['r2v']}])
    const w=open()
    await flushPromises()
    await w.get('textarea').setValue('移动到@')
    await w.get('textarea').trigger('paste',{clipboardData:{files:[file('cover.png')]}})
    await flushPromises()
    expect(w.findAll('.slot img'),w.get('footer').text()).toHaveLength(1)
    expect(w.get('textarea').element.value).toBe('移动到@首帧 ')
    expect(api.upload).not.toHaveBeenCalled()
    await w.get('textarea').setValue('从@首帧过渡至@尾帧')
    expect(w.get('.generate').attributes('disabled')).toBeDefined()
    expect(w.get('mark.missing').text()).toBe('@尾帧')
    await w.get('textarea').setValue('从＠首帧慢慢拉远')
    await w.get('.generate').trigger('click')
    await flushPromises()
    expect(api.create.mock.calls[0][1].prompt).toBe('从@图片1慢慢拉远')
    expect(api.create.mock.calls[0][1].guidances.image_reference[0].image.url).toBe('https://media.test/cover.png')
    w.unmount()
  })
  it('uses stable slot numbers locally and renumbers only populated destinations on submission', async () => {
    const w=open({...first,remix:{mode:'reference',prompt:'画面随镜头移动',slots:[
      {kind:'image',label:'环境',optional:true},{kind:'image',label:'主角'},
    ]}})
    await flushPromises()
    await drop(w,1,'subject.png')
    const field=w.get('textarea')
    field.element.setSelectionRange(0,0)
    await w.get('[aria-label="引用主角"]').trigger('click')
    expect(field.element.value).toBe('@图片2 画面随镜头移动')
    await w.get('.generate').trigger('click')
    await flushPromises()
    expect(api.upload).toHaveBeenCalledTimes(1)
    expect(api.create.mock.calls[0][1].prompt).toBe('@图片1 画面随镜头移动')
    w.unmount()
  })
  it('fills only empty matching slots on a multi-file drop and blocks a dangling label after removal', async () => {
    const w=open(paired)
    await flushPromises()
    await w.get('textarea').setValue('')
    await w.get('textarea').trigger('drop',{dataTransfer:{files:[file('a.png'),file('b.png'),file('c.png')]}})
    await flushPromises()
    expect(w.findAll('.slot img'),w.get('footer').text()).toHaveLength(2)
    expect(w.get('textarea').element.value).toBe('@首帧 @尾帧 ')
    expect(w.get('[role=alert]').text()).toContain('1 个文件')
    await w.get('.slot [aria-label^=移除]').trigger('click')
    expect(w.get('mark.missing').text()).toBe('@首帧')
    expect(w.get('.generate').attributes('disabled')).toBeDefined()
    expect(api.upload).not.toHaveBeenCalled()
    w.unmount()
  })
  it('only submits replacements selected by the owner and binds the uploads to one account', async () => {
    api.keys.mockResolvedValue([{...key,user_id:4},{...key,platform:'chat'},{...key,id:11,key:'bad'},key])
    api.listModels.mockRejectedValueOnce(new Error('not available'))
    const w=open(paired)
    await flushPromises()
    expect(api.keys).toHaveBeenCalledWith(8,'video',expect.any(Function))
    expect(api.listModels).toHaveBeenCalledTimes(2)
    expect(w.text()).toContain('$0.10')
    expect(w.html()).not.toContain(key.key)
    expect(w.get('.generate').attributes('disabled')).toBeDefined()
    await drop(w,0,'start.png')
    expect(w.get('.generate').attributes('disabled')).toBeDefined()
    await drop(w,1,'end.png')
    expect(api.upload).not.toHaveBeenCalled()
    expect(api.create).not.toHaveBeenCalled()
    await w.get('textarea').setValue('云朵散开')
    await w.get('.generate').trigger('click')
    await flushPromises()
    expect(api.upload).toHaveBeenCalledTimes(2)
    expect(api.upload.mock.calls[1].slice(3)).toEqual([model.id,'start.png'])
    expect(api.create).toHaveBeenCalledWith(key.key,expect.objectContaining({
      prompt:'云朵散开',model:model.id,generation_mode:'first_last_frame_to_video',
      start_frame_url:'https://media.test/start.png',end_frame_url:'https://media.test/end.png',
    }),expect.any(String),expect.any(AbortSignal))
    expect(w.emitted('created')).toEqual([['job',12]])
    expect(localStorage.length).toBe(0)
    w.unmount()
    expect(URL.revokeObjectURL).toHaveBeenCalledTimes(2)
  })
  it('offers only owner artwork and never uploads after an account switch', async () => {
    api.gallery.mockResolvedValue([
      {owner:9,id:1,prompt:'other',blob:file('a.png')},
      {owner:8,id:2,prompt:'mine',blob:file('b.png')},
    ])
    const w=open()
    await flushPromises()
    await w.findAll('.slot button').find(row=>row.text()==='我的作品')!.trigger('click')
    await flushPromises()
    expect(w.findAll('.artworks img')).toHaveLength(1)
    expect(w.get('.artworks img').attributes('alt')).toBe('mine')
    await w.get('.artworks button').trigger('click')
    await flushPromises()
    expect(w.get('.generate').attributes('disabled')).toBeUndefined()
    account.user.id=9
    await w.get('.generate').trigger('click')
    expect(w.emitted('close')).toBeTruthy()
    expect(api.upload).not.toHaveBeenCalled()
    expect(api.create).not.toHaveBeenCalled()
    w.unmount()
  })
  it('requires an explicit public link for remote models, and reuses the submission ID on a retry', async () => {
    api.listModels.mockResolvedValue([{...model,capability_source:'openai_sora',supports_uploads:undefined}])
    api.create.mockRejectedValueOnce(new Error('unknown upstream detail'))
    const w=open()
    await flushPromises()
    expect(w.find('input[type=file]').exists()).toBe(false)
    await w.get('input[type=url]').setValue('file:///test.png')
    expect(w.get('.generate').attributes('disabled')).toBeDefined()
    await w.get('input[type=url]').setValue('https://mine.test/asset.png')
    await w.get('.generate').trigger('click')
    await flushPromises()
    expect(w.get('[role=alert]').text()).toContain('未确认')
    expect(w.text()).not.toContain('upstream')
    await w.get('.generate').trigger('click')
    await flushPromises()
    expect(api.upload).not.toHaveBeenCalled()
    expect(api.create.mock.calls[1][2]).toEqual(api.create.mock.calls[0][2])
    expect(api.create.mock.calls[1][1].start_frame_url).toBe('https://mine.test/asset.png')
    expect(localStorage.length).toBe(0)
    w.unmount()
  })
  it('previews replacement files locally without a group and waits for an explicit submission', async () => {
    api.keys.mockResolvedValueOnce([])
    const w=open(paired)
    await flushPromises()
    await drop(w,0,'start.png')
    await drop(w,1,'end.png')
    expect(w.findAll('.slot img')).toHaveLength(2)
    expect(w.get('.generate').attributes('disabled')).toBeDefined()
    await w.get('fieldset .row button').trigger('click')
    await flushPromises()
    expect(w.findAll('.slot img')).toHaveLength(2)
    expect(w.get('.generate').attributes('disabled')).toBeUndefined()
    expect(api.upload).not.toHaveBeenCalled()
    expect(api.create).not.toHaveBeenCalled()
    w.unmount()
  })
  it('retains editable drafts when no group is available and lets a text template accept a first frame', async () => {
    api.keys.mockRejectedValueOnce(new Error('no group'))
    const w=open(text)
    await flushPromises()
    expect(w.text()).toContain('查看密钥与分组')
    expect(w.get('.generate').attributes('disabled')).toBeDefined()
    await w.get('textarea').setValue('画面随镜头展开')
    w.unmount()
    const next=open(text)
    await flushPromises()
    expect(next.get('textarea').element.value).toBe('画面随镜头展开')
    expect(next.get('.generate').attributes('disabled')).toBeUndefined()
    await next.findAll('[aria-label="同款输入方式"] button')[1].trigger('click')
    expect(next.get('.generate').attributes('disabled')).toBeDefined()
    await drop(next,0,'my.png')
    expect(next.get('.generate').attributes('disabled')).toBeUndefined()
    expect(api.upload).not.toHaveBeenCalled()
    expect(api.create).not.toHaveBeenCalled()
    next.unmount()
  })
  it('keeps both input modes independent of the global toggle control in the 暮色飞车 dialog', async () => {
    api.keys.mockResolvedValueOnce([])
    const w=open(published.find(item => item.id==='video_minimax_h3_t2v')!)
    await flushPromises()
    const group=w.get('[role="group"][aria-label="同款输入方式"]')
    expect(group.classes()).not.toContain('switch')
    expect(group.findAll('button').map(b=>b.text())).toEqual(['文字描述','使用我的首帧'])
    expect(group.get('[aria-pressed=true]').text()).toBe('文字描述')
    await group.findAll('button')[1].trigger('click')
    expect(w.get('[aria-label="同款输入方式"] [aria-pressed=true]').text()).toBe('使用我的首帧')
    expect(w.find('input[type=file]').exists()).toBe(true)
    expect(w.get('.notice').text()).toContain('查看密钥与分组')
    expect(api.upload).not.toHaveBeenCalled()
    expect(api.create).not.toHaveBeenCalled()
    w.unmount()
  })
})
