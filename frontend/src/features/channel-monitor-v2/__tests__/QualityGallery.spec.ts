import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { QualityResult, QualitySample } from '@/api/monitorQuality'
import QualityGallery from '../QualityGallery.vue'
import PublicQuality from '../PublicQuality.vue'
import { monitorSamples } from '../localSamples'

const api = vi.hoisted(() => ({ publicQuality: vi.fn(), qualityPreview: vi.fn(), qualityFrames: vi.fn() }))
vi.mock('@/api/monitorQuality', () => api)
const global = { stubs: {
  BaseDialog: { props:['show'], template:'<section v-if="show"><slot /></section>' },
  Icon:true,
} }
const filter = { range:'90m' as const, platforms:[], models:[], groupIds:[] }
const image = 'data:image/svg+xml;base64,PHN2Zy8+'
const history: QualitySample[] = Array.from({ length:12 }, (_, i) => ({
  checked_at:new Date(1_790_000_000_000 - i * 3600000).toISOString(),
  status:'normal', score:100 - i, preview_id:'draw-' + i,
  checks:[{ label:'车架连接两轮轴', earned:20, max:20 }],
}))
const result: QualityResult = {
  group_id:9, model:'chat-v1', group_name:'示例组', status:'normal', baseline:90, history,
}
beforeEach(() => {
  vi.resetAllMocks()
  api.qualityPreview.mockResolvedValue(image)
  api.publicQuality.mockResolvedValue([result])
})

describe('按次查看巡检绘图', () => {
  it('视觉作品展示分项依据，旧结构分与其他版本不混入当前趋势', async () => {
    const current: QualitySample = {
      ...history[0], task:'pelican-svg-vision-v1', scale_id:'latest', moving:true, reviews:3, has_frames:true,
      checks:[{ label:'动作协调', earned:14, max:20, reason:'左脚与踏板分离' }],
    }
    const rows: QualitySample[] = [
      current, { ...history[1], task:current.task, scale_id:'previous' }, { ...history[2], task:'pelican-html-v1' },
    ]
    api.publicQuality.mockResolvedValueOnce([{ ...result, scale_id:'latest', history:rows }])
    const w = mount(PublicQuality, { global, props:{ filter, examples:false, revision:1, groups:[] } })
    await flushPromises()
    expect(w.findAll('.sequence .missing')).toHaveLength(2)
    await w.get('.gallery-trigger').trigger('click')
    await flushPromises()
    expect(w.get('.checks').text()).toContain('左脚与踏板分离')
    expect(w.get('aside').text()).toContain('3 次评审')
    expect(w.get('figure img').attributes('src')).toBe(image)
    expect(api.qualityFrames).not.toHaveBeenCalled()
    api.qualityFrames.mockResolvedValueOnce('data:image/png;base64,Zm9v')
    await w.get('.modes button:last-child').trigger('click')
    await flushPromises()
    expect(api.qualityFrames).toHaveBeenCalledWith(9, 'chat-v1', 'draw-0', false, expect.anything())
    expect(w.get('.frame-view img').attributes('src')).toBe('data:image/png;base64,Zm9v')
    await w.get('button[aria-label="上一次"]').trigger('click')
    expect(w.find('.frame-view').exists()).toBe(false)
    expect(w.text()).toContain('此前的评审配置')
    await w.get('button[aria-label="上一次"]').trigger('click')
    expect(w.text()).toContain('旧版结构分')
    expect(w.find('aside').exists()).toBe(false)
    w.unmount()
  })
  it.each(['judge_failed','render_failed','unscored'] as const)('状态 %s 仅保留作品，显示未评分', async status => {
    const record: QualitySample = { ...history[0], task:'pelican-svg-vision-v1', status, score:null, checks:[] }
    const w = mount(QualityGallery, { global, props:{ result:{ ...result, history:[record] } } })
    await w.get('.gallery-trigger').trigger('click')
    await flushPromises()
    expect(w.get('.selection').text()).toContain('未评分')
    expect(w.get('figure img').attributes('src')).toBe(image)
    expect(w.find('.state-note').exists()).toBe(true)
    w.unmount()
  })
  it('列表仅取前两项的最新图，点击趋势柱打开对应记录，不展示内部明细', async () => {
    api.publicQuality.mockResolvedValue([result, { ...result, group_id:10 }, { ...result, group_id:11 }])
    const w = mount(PublicQuality, { global, props:{ filter, examples:false, revision:1, groups:[] } })
    await flushPromises()
    await w.get('footer button').trigger('click')
    await flushPromises()
    expect(api.qualityPreview).toHaveBeenCalledTimes(2)
    expect(w.findAll('.gallery-trigger img')).toHaveLength(2)
    expect(w.findAll('.gallery-trigger')).toHaveLength(3)
    await w.get('.sequence button').trigger('click')
    await flushPromises()
    expect(api.qualityPreview).toHaveBeenLastCalledWith(9, 'chat-v1', 'draw-11', false, expect.anything())
    expect(w.findAll('.timeline button')).toHaveLength(12)
    expect(w.get('.selection time').attributes('datetime')).toBe(history[11].checked_at)
    expect(w.get('.selection').text()).toContain('89 分')
    expect(w.get('figure img').attributes('src')).toBe(image)
    expect(w.find('figure svg').exists()).toBe(false)
    expect(w.text()).not.toContain('车架连接两轮轴')
    await w.get('button[aria-label="下一次"]').trigger('click')
    await flushPromises()
    expect(api.qualityPreview).toHaveBeenLastCalledWith(9, 'chat-v1', 'draw-10', false, expect.anything())
    await w.get('button[aria-label="上一次"]').trigger('click')
    await flushPromises()
    expect(api.qualityPreview).toHaveBeenCalledTimes(4)
    w.unmount()
  })
  it('管理员只在打开时加载，跳到另一条时终止上次请求，保持选中条目的得分明细', async () => {
    let finish!: (value: string) => void
    api.qualityPreview.mockImplementationOnce(() => new Promise<string>(resolve => { finish = resolve }))
    const w = mount(QualityGallery, { global, props:{ result, admin:true } })
    expect(api.qualityPreview).not.toHaveBeenCalled()
    await w.get('.gallery-trigger').trigger('click')
    const signal = api.qualityPreview.mock.calls[0][4]
    await w.get('.timeline button').trigger('click')
    expect(signal.aborted).toBe(true)
    finish('data:image/svg+xml;base64,b2xk')
    await flushPromises()
    expect(api.qualityPreview).toHaveBeenLastCalledWith(9, 'chat-v1', 'draw-11', true, expect.anything())
    expect(w.get('.checks').text()).toContain('车架连接两轮轴')
    expect(w.get('figure img').attributes('src')).toBe(image)
    await w.setProps({ result:{ ...result, history:[history[0]] } })
    expect(w.find('figure').exists()).toBe(false)
    w.unmount()
  })
  it('历史未留存、失败、不合规时保留记录，不请求图片、不复用其他绘图', async () => {
    const records: QualitySample[] = [
      { ...history[0], preview_id:undefined },
      { ...history[1], preview_id:undefined, status:'failed', score:null },
      { ...history[2], preview_id:undefined, status:'invalid', score:null },
    ]
    const w = mount(QualityGallery, { global, props:{ result:{ ...result, history:records } } })
    await w.get('.gallery-trigger').trigger('click')
    expect(w.get('figure').text()).toContain('没有留存绘图')
    await w.get('button[aria-label="上一次"]').trigger('click')
    expect(w.get('figure').text()).toContain('请求失败')
    await w.get('button[aria-label="上一次"]').trigger('click')
    expect(w.get('figure').text()).toContain('格式检查')
    expect(api.qualityPreview).not.toHaveBeenCalled()
    w.unmount()
  })
  it('重试加载失败的图片，切换身份后不复用先前的图', async () => {
    api.qualityPreview.mockRejectedValueOnce(new Error('gone'))
    const w = mount(QualityGallery, { global, props:{ result, admin:true } })
    await w.get('.gallery-trigger').trigger('click')
    await flushPromises()
    expect(w.get('figure').text()).toContain('加载失败')
    await w.get('figure button').trigger('click')
    await flushPromises()
    expect(w.get('figure img').attributes('src')).toBe(image)
    await w.setProps({ admin:false })
    expect(w.find('figure').exists()).toBe(false)
    await w.get('.gallery-trigger').trigger('click')
    expect(api.qualityPreview).toHaveBeenLastCalledWith(9, 'chat-v1', 'draw-0', false, expect.anything())
    w.unmount()
  })
  it('本地演示使用独立示例图，标明非实测且不调用线上预览', async () => {
    const { quality, qualityPictures } = monitorSamples(filter, 'platform')
    const w = mount(PublicQuality, { global, props:{
      filter, examples:true, revision:0, groups:[], samples:quality, pictures:qualityPictures,
    } })
    await w.get('.gallery-trigger').trigger('click')
    expect(w.get('figure img').attributes('src')).toBe(qualityPictures.complete)
    expect(w.get('.gallery').text()).toContain('非模型实测')
    expect(api.qualityPreview).not.toHaveBeenCalled()
    expect(api.publicQuality).not.toHaveBeenCalled()
    w.unmount()
  })
})
