import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { reactive, ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import VideoHistoryView from '../VideoHistoryView.vue'
import { videoExpiresAt, type HistoryJob, type HistoryPage } from '@/api/videoHistory'
import { expiryTime } from '@/components/video/history/taskDisplay'

const mocks = vi.hoisted(() => ({
  fromVideo:vi.fn(),result:vi.fn(),
  list: vi.fn(), refresh: vi.fn(), content: vi.fn(), cancel:vi.fn(), showSuccess:vi.fn(), showError:vi.fn(),
}))
const account = reactive({ user: { id: 11 } })
const route = reactive({ query:{} as Record<string,string> })
vi.mock('@/api/videoHistory', async importOriginal => ({
  ...await importOriginal<typeof import('@/api/videoHistory')>(),videoHistory:mocks,
}))
vi.mock('@/api/mediaLibrary', () => ({mediaLibrary:mocks}))
vi.mock('@/api/groups', () => ({ userGroupsAPI:{getAvailable:async()=>[]} }))
vi.mock('@/stores', () => ({ useAuthStore: () => account }))
vi.mock('@/stores/app', () => ({ useAppStore: () => mocks }))
vi.mock('vue-router', () => ({useRoute:()=>route,useRouter:()=>({replace:vi.fn()})}))
vi.mock('@vueuse/core', () => ({useMediaQuery:()=>ref(false)}))
vi.mock('@/components/layout/UserWorkspaceLayout.vue', () => ({default:{template:'<div><slot /></div>'}}))

const sample:HistoryJob = {
  job_id:'vidjob_failure_123456',key_id:7,accessible:true,cancelable:false,
  status:'failed',model:'model-test',resolution:'720p',duration:10,aspect_ratio:'16:9',
  amount:'3.00000000',currency:'USD',created_at:'2026-08-08T12:00:00Z',
  updated_at:'2026-08-08T12:01:00Z',finished_at:'2026-08-08T12:01:00Z',
  settlement_status:'released',status_url:'/api/v1/video/jobs/vidjob_failure_123456',
  error:{code:'VIDEO_GENERATION_FAILED',message:'sensitive provider message',stage:'processing',
    upstream_code:'VIDEO_RESOLUTION_INVALID',request_id:'req_failure_123',failed_at:'2026-08-08T12:01:00Z'},
}
function response(...data: HistoryJob[]):HistoryPage {
  const counts = {all:data.length,active:0,completed:0,failed:0,canceled:0}
  for(const job of data){
    if(job.status==='completed' || job.status==='failed' || job.status==='canceled') counts[job.status]++
    else counts.active++
  }
  return {page:1,page_size:16,counts,data}
}
function view() {
  return mount(VideoHistoryView,{global:{stubs:{RouterLink:RouterLinkStub, PublishedFilm:true, Icon:true}}})
}

beforeEach(()=>{
  window.localStorage.clear()
  vi.useFakeTimers({now:new Date('2026-08-08T13:01:00Z')})
  account.user.id=11
  route.query={}
  vi.resetAllMocks()
  mocks.list.mockResolvedValue(response(sample))
})
afterEach(()=>{ vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

describe('VideoHistoryView', () => {
  it('starts retention at the explicit expiry or falls back in finish, update, creation order',()=>{
    const update='2026-08-08T16:05:00Z'
    const job={...sample,updated_at:update}
    expect(videoExpiresAt({...job,result_expires_at:update})).toBe(Date.parse(update))
    expect(videoExpiresAt(job)).toBe(Date.parse('2026-08-09T12:01:00Z'))
    expect(videoExpiresAt({...job,result_expires_at:'invalid',finished_at:undefined})).toBe(Date.parse('2026-08-09T16:05:00Z'))
    expect(videoExpiresAt({...job,finished_at:'',updated_at:''})).toBe(Date.parse('2026-08-09T12:00:00Z'))
  })
  it('removes original actions at expiry and leaves an active player alone until it ends',async()=>{
    const deadline=Date.now()+1500
    const job={...sample,status:'completed' as const,result_expires_at:new Date(deadline).toISOString()}
    mocks.list.mockResolvedValue(response(job))
    mocks.result.mockResolvedValue('https://media.example.test/video.mp4')
    const wrapper=view()
    await flushPromises()
    expect(wrapper.get('.inspector').text()).toContain('成片保留24小时')
    expect(wrapper.get('.inspector').text()).toContain(expiryTime(deadline))
    expect(wrapper.get('.task .expires').text()).toContain('到期')
    await wrapper.get('.inspector .play').trigger('click')
    await flushPromises()
    const video=wrapper.get('.inspector video')
    await video.trigger('play')
    await vi.advanceTimersByTimeAsync(1499)
    expect(wrapper.get('.quick-save button').text()).toContain('保存到素材库')
    await vi.advanceTimersByTimeAsync(1)
    expect(wrapper.get('.task .expires').text()).toContain('已过期')
    expect(wrapper.get('.inspector video').element).toBe(video.element)
    expect(wrapper.find('.quick-save button').exists()).toBe(false)
    expect(wrapper.get('.inspector').text()).not.toMatch(/下载视频|加入剪辑|保存到素材库/)
    await video.trigger('ended')
    expect(wrapper.find('.inspector video').exists()).toBe(false)
    expect(wrapper.find('.inspector .play').exists()).toBe(false)
    expect(mocks.result).toHaveBeenCalledTimes(1)
    expect(mocks.list).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })
  it('keeps a saved copy available for viewing and remix after the original expires',async()=>{
    const id='a'.repeat(32)
    mocks.list.mockResolvedValue(response({...sample,status:'completed',accessible:false,
      result_expires_at:new Date(Date.now()-1000).toISOString(),library_asset_id:id}))
    const wrapper=view()
    await flushPromises()
    expect(wrapper.get('.inspector').text()).toContain('成片已过期')
    expect(wrapper.get('.quick-save').text()).toContain('已保存')
    expect(wrapper.get('.inspector').text()).not.toMatch(/下载视频|播放视频|加入剪辑/)
    const links=wrapper.findAllComponents(RouterLinkStub)
    expect(links.find(link=>link.text()==='查看素材库')?.props('to')).toEqual({path:'/media-library',query:{asset:id}})
    expect(links.find(link=>link.text()==='做同款')?.props('to')).toMatchObject({query:{asset:id,remix:'1'}})
    expect(mocks.result).not.toHaveBeenCalled()
    expect(mocks.fromVideo).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it.each(['.inspector .play','.quick-save button'])('locks original actions on a server expiry response for %s',async selector=>{
    mocks.list.mockResolvedValue(response({...sample,status:'completed'}))
    mocks.result.mockRejectedValue({status:410})
    mocks.fromVideo.mockRejectedValue({status:410})
    const wrapper=view()
    await flushPromises()
    await wrapper.get(selector).trigger('click')
    await flushPromises()
    expect(wrapper.get('.inspector').text()).toContain('成片已过期')
    expect(wrapper.get('.inspector').text()).not.toMatch(/播放视频|下载视频|加入剪辑/)
    expect(wrapper.find('.quick-save button').exists()).toBe(false)
    wrapper.unmount()
  })
  it('resolves short-lived provider links on demand for direct playback and download',async()=>{
    const job={...sample,status:'completed' as const}
    const source='https://media.example.test/video.mp4'
    mocks.list.mockResolvedValue(response(job))
    mocks.result.mockResolvedValueOnce(source+'?play').mockResolvedValueOnce(source+'?download')
    const click=vi.spyOn(HTMLAnchorElement.prototype,'click').mockImplementation(()=>{})
    const wrapper=view()
    await flushPromises()
    expect(mocks.result).not.toHaveBeenCalled()
    await wrapper.get('.inspector .play').trigger('click')
    await flushPromises()
    expect(mocks.result).toHaveBeenCalledWith(job,expect.any(AbortSignal))
    expect(wrapper.get('.inspector video').attributes('src')).toBe(source+'?play')
    await wrapper.get('.inspector button.primary').trigger('click')
    await flushPromises()
    expect(mocks.result).toHaveBeenCalledTimes(2)
    expect(click).toHaveBeenCalledTimes(1)
    expect(click.mock.contexts[0]).toMatchObject({href:source+'?download',target:'_blank',rel:'noopener noreferrer'})
    expect(mocks.content).not.toHaveBeenCalled()
    expect(mocks.fromVideo).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it.each(['.play','button.primary'])('explains a missing direct link on %s without proxy or automatic save',async selector=>{
    mocks.list.mockResolvedValue(response({...sample,status:'completed'}))
    mocks.result.mockRejectedValue({status:422})
    const wrapper=view()
    await flushPromises()
    await wrapper.get('.inspector '+selector).trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('暂时无法打开成片，请先保存到素材库')
    expect(wrapper.text()).not.toMatch(/上游|渠道|供应商|直链/)
    expect(wrapper.find('.inspector video').exists()).toBe(false)
    expect(mocks.content).not.toHaveBeenCalled()
    expect(mocks.fromVideo).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('rejects unsafe links without invoking the proxy or a download',async()=>{
    mocks.list.mockResolvedValue(response({...sample,status:'completed'}))
    mocks.result.mockResolvedValue('javascript:alert(1)')
    const click=vi.spyOn(HTMLAnchorElement.prototype,'click').mockImplementation(()=>{})
    const wrapper=view()
    await flushPromises()
    await wrapper.get('.inspector button.primary').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('暂时无法打开成片，请先保存到素材库')
    expect(click).not.toHaveBeenCalled()
    expect(mocks.content).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('saves a completed row without opening it and shares saved state with the inspector',async()=>{
    const job={...sample,status:'completed' as const,job_id:'vidjob_pending_save'}
    const id='b'.repeat(32)
    let finish!:(value:{id:string})=>void
    mocks.fromVideo.mockImplementationOnce(()=>new Promise(resolve=>{finish=resolve}))
    mocks.list.mockResolvedValue(response(sample,job))
    const wrapper=view()
    await flushPromises()
    expect(wrapper.text()).toContain('播放、下载不计素材流量')
    expect(wrapper.text()).toContain('未保存的成片不占个人空间')
    expect(wrapper.findAll('.quick-save button')).toHaveLength(1)
    await wrapper.get('.quick-save button').trigger('click')
    expect(wrapper.get('.quick-save button').attributes('disabled')).toBeDefined()
    expect(wrapper.get('.inspector').text()).toContain('生成失败')
    await wrapper.findAll('.task')[1].trigger('click')
    expect(wrapper.get('.inspector .save button').attributes('disabled')).toBeDefined()
    await wrapper.get('.inspector .save button').trigger('click')
    expect(mocks.fromVideo).toHaveBeenCalledTimes(1)
    expect(mocks.fromVideo).toHaveBeenCalledWith(expect.objectContaining({key_id:job.key_id,job_id:job.job_id}))
    finish({id})
    await flushPromises()
    expect(wrapper.get('.quick-save').text()).toContain('已保存')
    expect(wrapper.get('.inspector .save').text()).toContain('做同款')
    expect(mocks.content).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('honors the server library ID on remount and allows saving again after deletion',async()=>{
    const job={...sample,status:'completed' as const}
    const id='a'.repeat(32)
    mocks.list.mockResolvedValueOnce(response({...job,library_asset_id:id})).mockResolvedValue(response(job))
    const wrapper=view()
    await flushPromises()
    expect(wrapper.find('.quick-save button').exists()).toBe(false)
    expect(wrapper.find('.inspector .save button').exists()).toBe(false)
    const link=wrapper.findAllComponents(RouterLinkStub).find(node=>node.text()==='做同款')
    expect(link?.props('to')).toMatchObject({query:{asset:id,remix:'1'},state:{mediaIntent:id}})
    await wrapper.get('[aria-label="刷新任务"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('.quick-save button').text()).toContain('保存到素材库')
    expect(wrapper.get('.inspector .save button').text()).toContain('保存到素材库')
    expect(mocks.fromVideo).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('retains a successful save across a poll started before the save completed',async()=>{
    const job={...sample,status:'completed' as const}
    let finish!:(value:HistoryPage)=>void
    mocks.list.mockResolvedValueOnce(response(job)).mockImplementationOnce(()=>new Promise(resolve=>{finish=resolve}))
    mocks.fromVideo.mockResolvedValue({id:'c'.repeat(32)})
    const wrapper=view()
    await flushPromises()
    await wrapper.get('[aria-label="刷新任务"]').trigger('click')
    await wrapper.get('.quick-save button').trigger('click')
    await flushPromises()
    finish(response(job))
    await flushPromises()
    expect(wrapper.find('.quick-save button').exists()).toBe(false)
    expect(wrapper.get('.inspector .save').text()).toContain('做同款')
    wrapper.unmount()
  })
  it('re-enables saving after an import failure without revealing internal messages',async()=>{
    mocks.list.mockResolvedValue(response({...sample,status:'completed'}))
    mocks.fromVideo.mockRejectedValueOnce(new Error('private details'))
    const wrapper=view()
    await flushPromises()
    await wrapper.get('.quick-save button').trigger('click')
    await flushPromises()
    expect(mocks.showError).toHaveBeenCalledWith(expect.stringContaining('剩余空间'))
    expect(wrapper.get('.inspector .save button').attributes('disabled')).toBeUndefined()
    expect(wrapper.get('.quick-save button').attributes('disabled')).toBeUndefined()
    expect(wrapper.text()).not.toContain('private')
    wrapper.unmount()
  })
  it('saves an owned output by job ID and offers remix without loading the video',async()=>{
    const job={...sample,status:'completed' as const,job_id:'vidjob_saved',model:'family/model'}
    mocks.list.mockResolvedValue(response(job))
    mocks.fromVideo.mockResolvedValue({id:'e'.repeat(32)})
    const wrapper=view()
    await flushPromises()
    await wrapper.get('.inspector .save button').trigger('click')
    await flushPromises()
    expect(mocks.fromVideo).toHaveBeenCalledWith(expect.objectContaining({
      key_id:job.key_id,job_id:job.job_id,name:'family-model-ob_saved.mp4',
    }))
    expect(mocks.content).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('做同款')
    wrapper.unmount()
  })
  it('loads the whole account, shows diagnostics and omits raw upstream text', async()=>{
    const wrapper=view()
    await flushPromises()
    expect(mocks.list).toHaveBeenCalledWith(expect.objectContaining({status:'all',key_id:undefined}),expect.any(AbortSignal))
    for(const value of ['生成失败','vidjob_failure_123456','请改用模型支持的分辨率','req_failure_123','预授权已释放，失败任务未扣费']) {
      expect(wrapper.text()).toContain(value)
    }
    const copy=vi.fn()
    vi.stubGlobal('navigator',{clipboard:{writeText:copy}})
    await wrapper.get('button[title="复制全部诊断信息"]').trigger('click')
    expect(copy).toHaveBeenCalledWith(expect.stringContaining('vidjob_failure_123456'))
    expect(wrapper.text()+copy.mock.calls[0][0]).not.toMatch(/sensitive provider|VIDEO_RESOLUTION_INVALID|上游|渠道|供应商|直链/)
    wrapper.unmount()
  })
  it('keeps creation and real local drafts available without a key or fake jobs',async()=>{
    localStorage.setItem('lingqu:video:11:draft','日出时的海岸线')
    mocks.list.mockResolvedValue(response())
    const wrapper=view()
    await flushPromises()
    expect(wrapper.text()).toContain('日出时的海岸线')
    expect(wrapper.text()).toContain('还没有视频任务')
    expect(wrapper.text()).toContain('还未开通视频生成')
    expect(wrapper.text()).not.toContain('创建 Key')
    expect(wrapper.findAll('.task')).toHaveLength(0)
    account.user.id=12
    await flushPromises()
    expect(wrapper.text()).not.toContain('日出时的海岸线')
    wrapper.unmount()
  })
  it('distinguishes a failed request from an empty result and retries',async()=>{
    mocks.list.mockRejectedValueOnce(Error('private details'))
    const wrapper=view()
    await flushPromises()
    expect(wrapper.text()).toContain('重新加载')
    expect(wrapper.text()).not.toMatch(/private|还没有视频任务/)
    await wrapper.get('[role=alert] button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain(sample.job_id)
    wrapper.unmount()
  })
  it('uses task deep links without revealing credentials or offering disabled actions',async()=>{
    const job = {...sample,status:'completed' as const,accessible:false,job_id:'vidjob_done',key_id:2}
    route.query={job_id:job.job_id,key_id:'2'}
    mocks.list.mockResolvedValue(response(job))
    const wrapper=view()
    await flushPromises()
    expect(mocks.list).toHaveBeenCalledWith(expect.objectContaining({q:job.job_id,key_id:2}),expect.any(AbortSignal))
    expect(wrapper.text()).toContain('仅可查看记录')
    expect(wrapper.text()).not.toMatch(/播放视频|加入剪辑|下载视频|保存到素材库/)
    expect(mocks.content).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('refreshes an inspected active job and stops polling after completion',async()=>{
    const active = {...sample,status:'running' as const,settlement_status:'held'}
    const completed = {...sample,status:'completed' as const,settlement_status:'captured'}
    mocks.list.mockResolvedValueOnce(response(active)).mockResolvedValue(response(completed))
    mocks.refresh.mockResolvedValue(completed)
    const wrapper=view()
    await flushPromises()
    expect(wrapper.text()).not.toContain('取消任务')
    expect(wrapper.find('.quick-save').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(6600)
    expect(mocks.refresh).toHaveBeenCalledWith(active,expect.any(AbortSignal))
    expect(wrapper.text()).toContain('播放视频')
    expect(wrapper.text()).toContain('加入剪辑')
    expect(wrapper.get('.quick-save button').text()).toContain('保存到素材库')
    expect(mocks.content).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(15000)
    expect(mocks.list).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })
  it('discards a stale search response and handles server pages',async()=>{
    const first=response(sample)
    first.counts.all=46
    let resolveOld!:(value:HistoryPage)=>void
    mocks.list.mockResolvedValueOnce(first).mockResolvedValueOnce(first)
      .mockImplementationOnce(()=>new Promise<HistoryPage>(resolve=>{resolveOld=resolve}))
    const wrapper=view()
    await flushPromises()
    await wrapper.get('[aria-label="下一页"]').trigger('click')
    await flushPromises()
    expect(mocks.list.mock.calls[1][0].page).toBe(2)
    await wrapper.get('input').setValue('old')
    await vi.advanceTimersByTimeAsync(320)
    await wrapper.get('input').setValue('new')
    await vi.advanceTimersByTimeAsync(320)
    expect(mocks.list.mock.calls[3][0]).toMatchObject({page:1,q:'new'})
    expect(mocks.list.mock.calls[2][1].aborted).toBe(true)
    resolveOld(response())
    await flushPromises()
    expect(wrapper.text()).toContain(sample.job_id)
    wrapper.unmount()
  })
})
