import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { computed, reactive } from 'vue'
import { videoPreviewKey } from '../../videoPreview'
import { durationsFor } from '@/utils/videoCapabilities'
import { videoOptions, priceHint, type ModelMetadata, type OutputPlan } from '../catalog'
import { attachAssets, emptyAssets, libraryAsset, remoteAsset, submitVideo } from '../media'
import type { MediaAsset } from '@/api/mediaLibrary'
import VideoGenerator from '../VideoGenerator.vue'

const api = vi.hoisted(() => ({
  keys: vi.fn(), listModels: vi.fn(), create: vi.fn(), upload: vi.fn(),
}))
const account = reactive({ user:{id:7} })
const {post,get,route} = vi.hoisted(()=>({post:vi.fn(),get:vi.fn(),route:{query:{} as Record<string,string>}}))
vi.mock('@/api/client',()=>({apiClient:{post,get}}))

vi.mock('vue-router', () => ({ useRoute: () => route }))
vi.mock('@/stores', () => ({ useAuthStore: () => account }))
vi.mock('@/components/studio/preview', () => ({localPreview:true,displayWorkspaceName:(name:string)=>name}))
vi.mock('@/api/workspaceKeys', () => ({
  workspaceKeys: api.keys,
  usableKey: (key:{user_id:number},owner:number) => key.user_id===owner,
  supports: (key:{platform:string},purpose:string) => key.platform===purpose,
}))
vi.mock('@/api/video', () => ({
  VideoAPIError: class extends Error {},
  videoAPI:api,
}))

const model:ModelMetadata = {
  id:'seedance-2.0', object:'model', owned_by:'video', resolutions:['720p','1080p'],
  default_resolution:'720p', durations:[6,8,15], aspect_ratios:['16:9','9:16','9:21'],
  default_duration:8, supports_audio:false, supports_guidances:true,
  supports_start_frame:false, max_references:{image:2,video:0,audio:0},
  generation_modes:['text_to_video','image_to_video'],
  qualities:['standard','high'], default_quality:'high', supports_watermark:true,
  reference_video_multiplier:2, pricing_variants:[{
    billing_unit:'per_second', resolution:'720p', unit_price:'0.01', audio_unit_price:'0.005', currency:'USD',
  }],
}
const key = {id:20,user_id:7,group_id:70,key:'private-video-token',name:'测试视频',platform:'video'}
const open = () => mount(VideoGenerator,{global:{stubs:{RouterLink:RouterLinkStub}}})

beforeEach(()=>{
  route.query={}
  window.history.replaceState(null,'')
  account.user.id=7
  localStorage.clear()
  sessionStorage.clear()
  vi.resetAllMocks()
  api.keys.mockResolvedValue([key])
  api.listModels.mockResolvedValue([model])
  api.create.mockResolvedValue({job_id:'test-job'})
})

describe('video generation',()=>{
  it('brings a private remix into the generator once without fetching or sending the original',async()=>{
    const asset='d'.repeat(32)
    route.query={tab:'generate',asset,remix:'1'}
    window.history.replaceState({mediaIntent:asset},'')
    get.mockResolvedValue({data:{id:asset,kind:'image',name:'photo.png',mime:'image/png',size_bytes:550,video_reference_ready:true,prompt:'从@首帧开始缓慢推进'}})
    const view=mount(VideoGenerator,{global:{stubs:{MediaThumbnail:true,RouterLink:RouterLinkStub,Teleport:true}}})
    await flushPromises()
    expect(view.emitted('consumed')).toEqual([[asset]])
    expect(window.history.state.mediaIntent).toBeUndefined()
    expect(view.get('textarea').element.value).toBe('@图片1 从首帧开始缓慢推进')
    expect(get).toHaveBeenCalledTimes(1)
    expect(get.mock.calls[0][0]).toContain(asset)
    expect(api.create).not.toHaveBeenCalled()
    expect(api.upload).not.toHaveBeenCalled()
    expect(post).not.toHaveBeenCalled()
    view.unmount()
  })
  it('uses the private picker for draft-only generation without a group',async()=>{
    api.keys.mockResolvedValue([])
    const view=mount(VideoGenerator,{global:{stubs:{MediaPicker:true,RouterLink:RouterLinkStub,Teleport:true}}})
    await flushPromises()
    await view.get('textarea').setValue('移到@')
    await view.findAll('button').find(row=>row.text()==='从素材库选择')!.trigger('click')
    const picker=view.getComponent({name:'MediaPicker'})
    expect(picker.props('referenceOnly')).toBe(true)
    picker.vm.$emit('select',[{id:'c'.repeat(32),kind:'video',mime:'video/mp4',name:'test.mp4',size_bytes:1900,video_reference_ready:false}])
    await flushPromises()
    expect(view.get('textarea').element.value).toBe('移到@视频1 ')
    expect(view.text()).toContain('此素材暂时无法用于生成视频')
    expect(view.text()).not.toMatch(/存储尚未接通|渠道|上游|第三方/)
    expect(view.find('.generate').exists()).toBe(false)
    expect(api.create).not.toHaveBeenCalled()
    expect(post).not.toHaveBeenCalled()
    view.unmount()
  })
  it('previews the admin sample catalogue without creating keys, spending or replacing a real draft', async()=>{
    localStorage.setItem('lingqu:video:7:draft','original draft')
    const view=mount(VideoGenerator,{global:{provide:{[videoPreviewKey]:computed(()=>'1')}, stubs:{RouterLink:RouterLinkStub}}})
    await vi.waitFor(()=>expect(view.get('.quote-total strong').text()).toBe('$0.75'))
    expect(view.get('.quote-detail').text()).toContain('单价 $0.15/秒 × 5 秒')
    expect(view.text()).not.toMatch(/渠道|采购成本|上游/)
    expect(view.get('textarea').element.value).toBe('')
    await view.get('textarea').setValue('演示镜头')
    await view.get('.generate').trigger('click')
    expect(view.get('.matched').text()).toContain('$0.75')
    expect(view.findAllComponents(RouterLinkStub).map(link=>link.props('to'))).toContain('/videos?tab=story&sample=1')
    await view.get('#video-key-select').setValue('-2')
    expect(view.get('.quote-total strong').text()).toBe('$0.75')
    await view.get('.refresh').trigger('click')
    await flushPromises()
    expect(localStorage.getItem('lingqu:video:7:draft')).toBe('original draft')
    for(const fn of Object.values(api)) expect(fn).not.toHaveBeenCalled()
    view.unmount()
  })

  it.each([0, 0.25])('uses a per-request price of %s as the exact cap even when multiple settings match',async rate=>{
    const offer={...model.pricing_variants![0],billing_unit:'per_request',unit_price:String(rate),reference_video_multiplier:1}
    api.listModels.mockResolvedValue([{...model,price_offers:[offer,offer]}])
    const view=open()
    await flushPromises()
    view.vm.setPrompt('流云')
    await flushPromises()
    expect(view.get('.quote-total').text()).toContain('订单总价')
    expect(view.get('.quote-total strong').text()).toBe('$'+rate.toFixed(2))
    expect(view.get('.quote-detail').text()).toContain('单价 $'+rate.toFixed(2)+'/次')
    await view.get('.generate').trigger('click')
    await vi.waitFor(()=>expect(api.create).toHaveBeenCalledOnce())
    expect(api.create.mock.calls[0][1].max_amount).toBe(rate)
    view.unmount()
  })

  it('blocks generation when the catalogue has no price for the spec',async()=>{
    api.listModels.mockResolvedValue([{...model,pricing_variants:[]}])
    const view=open()
    await flushPromises()
    view.vm.setPrompt('流云')
    await flushPromises()
    expect(view.get('.generate').attributes('disabled')).toBeDefined()
    expect(view.get('.quote-total').text()).toContain('暂无报价')
    expect(api.create).not.toHaveBeenCalled()
    view.unmount()
  })

  it('preserves old catalogue ranges, protects the highest total and blocks unmatched options',async()=>{
    const offers=['0.05','0.10'].map(unit_price=>({...model.pricing_variants![0],unit_price,reference_video_multiplier:1}))
    api.listModels.mockResolvedValue([{...model,price_offers:offers}])
    const view=open()
    await flushPromises()
    view.vm.setPrompt('流云')
    await view.get('.output .segments:not(.ratios) button:last-child').trigger('click')
    expect(view.get('.generate').attributes('disabled')).toBeDefined()
    await view.get('.output .segments:not(.ratios) button:first-child').trigger('click')
    expect(view.get('.estimate').text()).toContain('$0.40 – $0.80')
    expect(view.get('.estimate').text()).not.toContain('单价')
    await view.get('.generate').trigger('click')
    await vi.waitFor(()=>expect(api.create).toHaveBeenCalledOnce())
    expect(api.create.mock.calls[0][1].max_amount).toBe(0.8)
    view.unmount()
  })
  it('respects server resolution settings and disabled capabilities',()=>{
    const [option] = videoOptions([model])
    expect(option.maxReferences).toEqual({image:2,video:0,audio:0})
    expect(option.supportsEndFrame).toBe(false)
    expect(option.supportsAudio).toBe(false)
    expect(option.aspectRatios['720p']).toEqual(['16:9','9:16','9:21'])
    expect(option.aspectRatios['1080p']).toContain('9:21')
    expect(durationsFor(option,'1080p')).toEqual([6,8,15])
    expect(priceHint(option,'720p',6,false,false)).toBe('$0.06')
    expect(priceHint(option,'720p',6,true,true)).toBe('$0.18')
    expect(priceHint(option,'1080p',6,true,true)).toBeUndefined()
    expect(videoOptions([{...model,id:'unknown',durations:[],default_duration:undefined}])).toEqual([])
  })

  it('hides retired protocols even with complete metadata and requires explicit upload support', () => {
    const retired = ['native', ' CTMOAI ', 'custom_json'].map(capability_source => ({ ...model, capability_source }))
    expect(videoOptions(retired)).toEqual([])
    const options = videoOptions([model, { ...model, capability_source: 'openai_sora' },
      { ...model, supports_uploads: true }, { ...model, capability_source: 'openai_sora', supports_uploads: true }])
    expect(options.map(option => option.supportsUploads)).toEqual([false, false, true, true])
    expect(videoOptions([{...model, supports_guidances: false}])[0].maxReferences.image).toBe(0)
    expect(videoOptions([{...model, max_references: { image: 0 }}])[0].maxReferences.image).toBe(0)
  })

  it('offers draft creation without fabricated models and switches drafts by account',async()=>{
    api.keys.mockRejectedValue(new Error('private-video-token'))
    const view=open()
    await flushPromises()
    expect(view.find('.video-model-card').exists()).toBe(false)
    expect(view.find('.generate').exists()).toBe(false)
    expect(view.findAllComponents(RouterLinkStub).map(link=>link.props('to')))
      .toEqual(expect.arrayContaining(['/videos?tab=edit','/videos?tab=story','/keys']))
    expect(view.text()).not.toContain(key.key)
    await view.get('.inspirations button').trigger('click')
    await view.get('.shot-actions .save-shot').trigger('click')
    const draft=(view.get('textarea').element as HTMLTextAreaElement).value
    expect(draft).toContain('保持商品主体')
    expect(view.emitted('saveShot')).toEqual([[draft,undefined]])
    account.user.id=9
    await flushPromises()
    expect((view.get('textarea').element as HTMLTextAreaElement).value).toBe('')
    account.user.id=7
    await flushPromises()
    expect((view.get('textarea').element as HTMLTextAreaElement).value).toBe(draft)
    expect(api.listModels).not.toHaveBeenCalled()
    expect(api.create).not.toHaveBeenCalled()
    view.unmount()
  })

  it('uses the selected shot duration, blocks duplicate submits and reuses an uncertain submission id',async()=>{
    let reject!: (error:Error)=>void
    api.create.mockImplementationOnce(()=>new Promise((_,fail)=>{reject=fail}))
    const view=open()
    expect(view.vm.setPrompt('云层翻涌，16:9',6)).toBe(true)
    await flushPromises()
    expect(api.keys).toHaveBeenCalledWith(7,'video',expect.any(Function))
    expect(view.text()).not.toContain(key.key)
    await view.get('.save-shot').trigger('click')
    expect(view.emitted('saveShot')).toEqual([['云层翻涌，16:9',6]])
    await view.get('.generate').trigger('click')
    await view.get('.generate').trigger('click')
    await vi.waitFor(()=>expect(api.create).toHaveBeenCalledTimes(1))
    expect(view.vm.setPrompt('其他镜头')).toBe(false)
    const [credential,plan,requestId]=api.create.mock.calls[0]
    expect(credential).toBe(key.key)
    expect(plan).toMatchObject({
      model:model.id, prompt:'云层翻涌', resolution:'720p', duration:6, aspect_ratio:'16:9',
      audio:false, quality:'high', watermark:false,
    })
    expect(plan).not.toHaveProperty('prompt_enhance')
    expect(plan).not.toHaveProperty('max_amount')
    reject(new TypeError('network error'))
    await flushPromises()
    expect(view.text()).toContain('重试本次生成')
    await view.get('.generate').trigger('click')
    await flushPromises()
    expect(api.create.mock.calls[1][2]).toBe(requestId)
    expect(view.emitted('created')).toEqual([['test-job',20]])
    expect(view.text()).toContain('查看进度')
    for (const storage of [localStorage,sessionStorage]) {
      for (let i=0;i<storage.length;i++) expect(storage.getItem(storage.key(i)!)).not.toContain(key.key)
    }
    view.unmount()
  })

  it('imports a workflow before models load and keeps production notes out of the request',async()=>{
    const view=open()
    expect(view.vm.setPrompt('雨幕里的剪影',6,'9:16','请上传所需素材')).toBe(true)
    await flushPromises()
    expect(view.text()).toContain('请上传所需素材')
    expect(api.create).not.toHaveBeenCalled()
    await view.get('.generate').trigger('click')
    await vi.waitFor(()=>expect(api.create).toHaveBeenCalledTimes(1))
    expect(api.create.mock.calls[0][1]).toMatchObject({prompt:'雨幕里的剪影',duration:6,aspect_ratio:'9:16'})
    expect(JSON.stringify(api.create.mock.calls[0][1])).not.toContain('请上传')
    view.unmount()
  })

  it('marks unavailable workflow settings for review before submission',async()=>{
    const view=open()
    await flushPromises()
    view.vm.setPrompt('雨后的倒影',3,'4:3')
    await flushPromises()
    expect(view.text()).toContain('工作流目标 4:3 · 3 秒')
    expect(view.text()).toContain('请确认后再提交')
    expect(api.create).not.toHaveBeenCalled()
    view.unmount()
  })

  it('ignores an old model result and discards foreign credentials after sign-in changes',async()=>{
    let resolve!: (models:ModelMetadata[])=>void
    api.listModels.mockImplementationOnce(()=>new Promise(done=>{resolve=done}))
    const view=open()
    await flushPromises()
    account.user.id=9
    resolve([model])
    await flushPromises()
    expect(api.listModels).toHaveBeenCalledTimes(1)
    expect(api.listModels.mock.calls[0][1].aborted).toBe(true)
    expect(view.find('.video-model-card').exists()).toBe(false)
    expect(view.find('.generate').exists()).toBe(false)
    view.unmount()
  })

  it('uses only session-authenticated opaque IDs for library inputs, including on URL-only models',async()=>{
    const assets=emptyAssets()
    const item:MediaAsset={
      id:'a'.repeat(32),name:'画面.png',kind:'image',mime:'image/png',size_bytes:1500,folder:'',
      source:'upload',prompt:'原始构图',created_at:'',favorite:false,has_thumbnail:true,video_reference_ready:true,
    }
    assets.image.push(libraryAsset(item,'image'))
    assets.video.push(libraryAsset({...item,id:'b'.repeat(32),kind:'video',mime:'video/mp4'},'video'))
    assets.audio.push(libraryAsset({...item,id:'c'.repeat(32),kind:'audio',mime:'audio/mpeg'},'audio'))
    const plan:OutputPlan={model:model.id,prompt:'推近'}
    const signal=new AbortController().signal
    await attachAssets(plan,assets,'MID',key.key,signal,vi.fn())
    expect(plan.guidances?.image_reference?.[0].image.url).toBe('media-library:'+item.id)
    expect(plan.guidances?.audio_reference?.[0].audio.url).toBe('media-library:'+'c'.repeat(32))
    expect(plan.guidances?.video_reference_base?.[0].video.url).toBe('media-library:'+'b'.repeat(32))
    expect(()=>remoteAsset('media-library:private-id')).toThrow()
    expect(()=>libraryAsset(item,'video')).toThrow()
    expect(()=>libraryAsset({...item,id:'../another'},'image')).toThrow()
    expect(()=>libraryAsset({...item,size_bytes:11*1024*1024},'image')).toThrow()
    const local=emptyAssets()
    local.start.push(libraryAsset({...item,video_reference_ready:false},'image'))
    await expect(submitVideo(key,plan,local,'blocked-request',signal)).rejects.toThrow('此素材暂时无法用于生成视频')
    expect(post).not.toHaveBeenCalled()
    post.mockResolvedValueOnce({data:{job_id:'private-job'}})
    expect(await submitVideo(key,plan,assets,'private-request',signal)).toEqual({job_id:'private-job'})
    expect(post).toHaveBeenCalledWith('/video/jobs',plan,expect.objectContaining({
      signal,headers:{'X-Video-Key-Id':'20',Prefer:'respond-async','Idempotency-Key':'private-request'},
    }))
    expect(JSON.stringify(post.mock.calls)).not.toMatch(/private-video-token|画面.png|原始构图|https?:/)
    expect(api.upload).not.toHaveBeenCalled()
    expect(api.create).not.toHaveBeenCalled()
  })

  it('keeps ordered references with strengths and avoids uploading public URLs',async()=>{
    const assets=emptyAssets()
    assets.image.push(remoteAsset('https://example.test/one.png'),remoteAsset('https://example.test/two.png'))
    assets.video.push(remoteAsset('https://example.test/one.mp4'))
    assets.audio.push(remoteAsset('https://example.test/one.wav'))
    const plan:OutputPlan={model:model.id,prompt:'光线变化'}
    await attachAssets(plan,assets,'HIGH',key.key,new AbortController().signal,vi.fn())
    expect(plan.guidances?.image_reference?.[1]).toEqual({
      strength:'HIGH',order:1,image:{url:'https://example.test/two.png',type:'UPLOADED'},
    })
    expect(plan.guidances?.video_reference_base).toHaveLength(1)
    expect(plan.guidances?.audio_reference).toHaveLength(1)
    expect(api.upload).not.toHaveBeenCalled()
    expect(()=>remoteAsset('https://username@example.test/file')).toThrow()
    expect(()=>remoteAsset('file:///image.jpg')).toThrow()
  })

  it('keeps reference identities across moves, removal, mode changes and submission',async()=>{
    api.listModels.mockResolvedValue([{...model,max_references:{image:4,video:1,audio:1}}])
    const view=open()
    await flushPromises()
    const add=async(name:string,url:string)=>{
      await view.get('.link-mode').trigger('click')
      const field=view.get('input[aria-label="'+name+'链接"]')
      await field.setValue('https://example.test/'+url)
      await field.trigger('keydown.enter')
    }
    await add('参考图片','one.png')
    await add('参考图片','two.png')
    await add('参考视频','travel.mp4')
    await add('参考音频','music.mp3')
    const field=view.get('textarea')
    await field.setValue('用@图片1 和@图片2 跟随 @视频1 和 ＠音频1，保留@图片2')
    await view.get('[aria-label="前移图片2"]').trigger('click')
    expect(field.element.value).toBe('用@图片2 和@图片1 跟随 @视频1 和 @音频1，保留@图片1')
    await view.get('[aria-label="移除图片1"]').trigger('click')
    expect(field.element.value).toBe('用@图片1 和@缺失图片1 跟随 @视频1 和 @音频1，保留@缺失图片1')
    expect(view.get('.generate').attributes('disabled')).toBeDefined()
    await view.get('.alert button').trigger('click')
    await view.get('[data-mode="text"]').trigger('click')
    expect(view.get('.generate').attributes('disabled')).toBeDefined()
    await view.get('[data-mode="references"]').trigger('click')
    await field.setValue('用@图片1 跟随 @视频1 和 ＠音频1')
    await view.get('.generate').trigger('click')
    await vi.waitFor(()=>expect(api.create).toHaveBeenCalledTimes(1))
    const plan=api.create.mock.calls[0][1]
    expect(plan.prompt).toBe('用@图片1 跟随 @视频1 和 @音频1')
    expect(plan.guidances.image_reference[0].image.url).toBe('https://example.test/one.png')
    expect(plan.guidances.video_reference_base[0].video.url).toBe('https://example.test/travel.mp4')
    expect(plan.guidances.audio_reference[0].audio.url).toBe('https://example.test/music.mp3')
    expect(localStorage.getItem('lingqu:video:7:draft')).toBe('用@图片1 跟随 @视频1 和 ＠音频1')
    expect(api.upload).not.toHaveBeenCalled()
    view.unmount()
  })

  it('supports frame drafts without a key, and never transfers files between users',async()=>{
    api.keys.mockResolvedValue([])
    const view=open()
    await flushPromises()
    await view.get('[data-mode="frames"]').trigger('click')
    for (const name of ['首帧','尾帧']) {
      await view.get('.link-mode').trigger('click')
      const field=view.get('input[aria-label="'+name+'链接"]')
      await field.setValue('https://example.test/'+name+'.png')
      await field.trigger('keydown.enter')
    }
    const field=view.get('textarea')
    await field.setValue('从@首帧 到@尾帧')
    await view.get('button.swap').trigger('click')
    expect(field.element.value).toBe('从@尾帧 到@首帧')
    const confirm = vi.spyOn(window,'confirm').mockReturnValueOnce(true)
    await view.get('.refresh').trigger('click')
    await flushPromises()
    expect(confirm).toHaveBeenCalledTimes(1)
    confirm.mockRestore()
    expect(view.findAll('.tile')).toHaveLength(2)
    account.user.id=9
    await flushPromises()
    expect(view.findAll('.tile')).toHaveLength(0)
    expect(field.element.value).toBe('')
    expect(api.create).not.toHaveBeenCalled()
    view.unmount()
  })

  it('enforces the image prerequisite for URL-based video references',async()=>{
    api.listModels.mockResolvedValue([{
      ...model, capability_source:'openai_sora', supports_start_frame:true, supports_end_frame:true,
      max_references:{image:1,video:1,audio:1},
    }])
    const view=open()
    await flushPromises()
    view.vm.setPrompt('海水轻拍礁石')
    const add=async(name:string,url:string)=>{
      await view.get('.link-mode').trigger('click')
      const field=view.get('input[aria-label="'+name+'链接"]')
      await field.setValue(url)
      await field.trigger('keydown.enter')
    }
    await add('参考视频','https://example.test/clip.mp4')
    expect(view.get('.generate').attributes('disabled')).toBeDefined()
    await view.get('[data-mode="frames"]').trigger('click')
    await add('首帧','https://example.test/one.png')
    await add('尾帧','https://example.test/two.png')
    await view.get('.generate').trigger('click')
    await vi.waitFor(()=>expect(api.create).toHaveBeenCalledTimes(1))
    expect(api.create.mock.calls[0][1]).toMatchObject({
      start_frame_url:'https://example.test/one.png', end_frame_url:'https://example.test/two.png',
    })
    expect(api.upload).not.toHaveBeenCalled()
    view.unmount()
  })
})
