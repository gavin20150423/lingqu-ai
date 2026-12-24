import { effectScope, nextTick, type EffectScope } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  cleanPlan, coverURL, format, fromRows, graph,
  prompts, secondsOf, share
} from '../plan'
import { published, revision, exampleById } from '../published'
import { examplesRevision } from '../publishedExamples'
import { thinniRevision } from '../publishedThinni'
import { usePlans } from '../usePlans'

const makePlan = () => fromRows(published.slice(0,3).map(row => ({
  text:row.original, sourceId:row.id, seconds:Math.round(row.outputInfo.seconds)
})), '分镜')

describe('published video workflows', () => {
  it('lists distinct works and preserves the six clips that share the author’s H3 graph', () => {
    expect(new Set(published.map(row=>row.id)).size).toBe(published.length)
    expect(new Set(published.map(row=>row.video)).size).toBe(published.length)
    expect(new Set(published.map(row=>row.json)).size).toBeGreaterThanOrEqual(55)
    const h3=published.filter(row=>row.sourceKind==='thinni')
    expect(h3).toHaveLength(6)
    expect(new Set(h3.map(row=>row.json)).size).toBe(1)
    expect(published.filter(row=>row.sourceKind==='examples')).toHaveLength(17)
  })
  it.each(published)('$title pairs an author, original output and JSON at the same revision', row => {
    expect(row.author).toBeTruthy()
    const sha={comfy:revision,examples:examplesRevision,thinni:thinniRevision}[row.sourceKind]
    const root='https://raw.githubusercontent.com/'+row.repoName+'/'+sha+'/'
    const blob='https://github.com/'+row.repoName+'/blob/'+sha+'/'
    const file=row.video.slice(root.length)
    expect(row.video).toBe(root+file)
    expect(row.videoPage).toBe(blob+file)
    expect(row.mirror).toBe('https://cdn.jsdelivr.net/gh/'+row.repoName+'@'+sha+'/'+file)
    expect(row.inputs.every(input=>input.url.startsWith(root))).toBe(true)
    if(row.sourceKind==='examples'){
      expect(row.repoName).toBe('comfyanonymous/ComfyUI_examples')
      expect(row.mediaType).toBe('animation')
      expect(row.preview).toBe(row.video)
      expect(file).toMatch(/\.webp$/)
      expect(row.json).toBe(blob+file.replace(/\.webp$/,'.json'))
      expect(row.sourcePage).toBe('https://comfyanonymous.github.io/ComfyUI_examples/'+file.split('/')[0]+'/')
    }else{
      expect(row.mediaType).toBe('video')
      expect(file).toMatch(/\.mp4$/)
      if(row.sourceKind==='thinni'){
        expect(row.repoName).toBe('Thinni63/comfyui-workflows')
        expect(row.json).toBe(blob+'minimax-h3-i2v-auto/workflow.json')
        expect(file).toMatch(/^minimax-h3-i2v-auto\/examples\/\w+_mute\.mp4$/)
        expect(row.preview).toBe('')
      }else{
        expect(row.repoName).toBe('Comfy-Org/workflow_templates')
        expect(row.json).toBe(blob+'templates/'+row.id+'.json')
        expect(file).toMatch(/^output\//)
        expect(row.preview).toBe(root+'templates/'+row.id+'-1.webp')
        expect(row.inputs.every(input=>input.url.startsWith(root+'input/'))).toBe(true)
      }
    }
    expect(row.remix.prompt.trim()).toBeTruthy()
    const kinds=row.remix.slots.map(slot=>slot.kind)
    const slots={t2v:[],i2v:['start'],flf:['start','end'],audio:['image','audio'],v2v:['image','video']}
    if(row.remix.mode==='reference'){
      expect(kinds.length).toBeGreaterThan(0)
      expect(kinds.every(kind=>kind==='image')).toBe(true)
    }else expect(kinds).toEqual(slots[row.remix.mode])
    expect(row.outputInfo.seconds).toBeGreaterThan(0)
    expect(exampleById(row.id)).toBe(row)
  })
  it('retains provenance without substituting illustrations or running imported URLs', () => {
    const plan=makePlan()
    const result=cleanPlan(JSON.parse(share(plan)).plan)
    expect(result.shots.map(shot=>shot.sourceId)).toEqual(published.slice(0,3).map(row=>row.id))
    expect(result.shots.every(shot=>coverURL(shot.cover)==='')).toBe(true)
    result.shots[0].sourceId='https://invalid.example/file.json'
    expect(cleanPlan(result).shots[0].sourceId).toBeUndefined()
    const nodes=graph(result,row=>coverURL(row.cover))
    expect(nodes[0].id).toBe('start')
    expect(nodes.at(-1)?.inputs).toEqual(result.shots.map(row=>row.id))
    expect(secondsOf(plan.shots)).toBe(secondsOf(result.shots))
  })
})

describe('workflow transfer', () => {
  it('replaces every subject literally, appends style once, and never mutates the template', () => {
    const plan = fromRows([{ text: '{主体}看向镜中，镜中也出现{主体}', seconds: 6, caption: '镜像' }], '样片')
    expect(() => prompts(plan)).toThrow('主体')
    plan.subject = ' $& 主角 '
    plan.style = ' 胶片 '
    expect(prompts(plan)).toEqual([{ text: '$& 主角看向镜中，镜中也出现$& 主角\n胶片', seconds: 6 }])
    expect(plan.shots[0]).toMatchObject({ text: '{主体}看向镜中，镜中也出现{主体}', caption: '镜像' })
    plan.shots[0].text = ' '
    expect(() => prompts(plan)).toThrow()
    plan.shots[0].text = 'a'.repeat(12000)
    expect(() => prompts(plan)).toThrow()
  })

  it('retains creative choices in a share but strips local art, extra fields and private node IDs', () => {
    const original = makePlan()
    original.shots[0].art = 'private-workspace-image'
    const extended = { ...original, internal: 'local-only',
      shots: original.shots.map(shot => ({ ...shot, preview: 'blob:private-media' })) }
    const json = share(extended)
    const exported = JSON.parse(json)
    expect(exported.format).toBe(format)
    expect(json).not.toContain(original.shots[0].id)
    expect(json).not.toMatch(/private-workspace-image|blob:private-media|local-only/)
    const roundTrip = cleanPlan(exported.plan)
    expect(prompts(roundTrip)).toEqual(prompts(original))
    expect(roundTrip.shots[0]).not.toHaveProperty('art')
    expect(cleanPlan(original, true).shots[0].art).toBe('private-workspace-image')
    expect(original.shots[0].art).toBe('private-workspace-image')
  })

  it('rejects invalid aspect, duration, count, cover or motion without losing valid boundaries', () => {
    const plan = makePlan()
    expect(() => cleanPlan({ ...plan, ratio: '5:0' })).toThrow()
    for (const count of [0, 51]) {
      expect(() => cleanPlan({ ...plan, shots: Array(count).fill(plan.shots[0]) })).toThrow()
    }
    for (const invalid of [
      ...[0, -1, 1.5, 31, NaN, '4'].map(seconds => ({ seconds })),
      { cover: '../film' }, { motion: '__proto__' }, { cover: 'constructor' }, { caption: 'a'.repeat(181) }
    ]) {
      expect(() => cleanPlan({ ...plan, shots: [plan.shots[0], { ...plan.shots[1], ...invalid }] })).toThrow()
    }
    const boundary = Array.from({ length: 50 }, (_, index) => ({ ...plan.shots[0], seconds: index ? 30 : 1 }))
    expect(cleanPlan({ ...plan, shots: boundary }).shots).toHaveLength(50)
  })
})

describe('personal video workflows', () => {
  let scope: EffectScope
  const load = (owner: number) => scope.run(() => usePlans(owner))!
  beforeEach(() => {
    localStorage.clear()
    scope = effectScope()
  })
  afterEach(() => {
    scope.stop()
    vi.restoreAllMocks()
    localStorage.clear()
  })

  it('restores draft, favorite and active template for the same owner only', async () => {
    const first = load(10)
    first.replace(makePlan())
    first.plan.value.name = '个人项目'
    first.plan.value.shots[0].art = 'personal-art-id'
    first.favorite(published[0].id)
    first.save()
    const savedId = first.own.value!.id
    first.plan.value.name = '未另存的改动'
    await nextTick()
    const restored = load(10)
    expect(restored.plan.value.name).toBe('未另存的改动')
    expect(restored.plan.value.shots[0].art).toBe('personal-art-id')
    expect(restored.dirty.value).toBe(true)
    expect(restored.own.value).toMatchObject({ id: savedId, data: { name: '个人项目' } })
    expect(restored.likes.value).toEqual([published[0].id])
    const second = load(11)
    expect(second.plan.value.name).toBe('未命名工作流')
    expect(second.plan.value.shots[0].art).toBeUndefined()
    expect(second.likes.value).toEqual([])
    expect(second.saved.value).toEqual([])
    expect(second.own.value).toBeUndefined()
    expect(second.dirty.value).toBe(false)
  })

  it('copies as a separate template and updates only the active copy', async () => {
    const state = load(12)
    state.plan.value.name = '序章'
    state.save()
    const original = state.own.value!
    const originalText = original.data.shots[0].text
    state.save(true)
    const copy = state.own.value!
    expect(copy.id).not.toBe(original.id)
    expect(copy.data.name).toBe('序章 副本')
    state.plan.value.shots[0].text = '新构图'
    state.save()
    await nextTick()
    const restored = load(12)
    expect(restored.saved.value).toHaveLength(2)
    expect(restored.own.value!.id).toBe(copy.id)
    expect(restored.own.value!.data.shots[0].text).toBe('新构图')
    expect(restored.saved.value[1].data.shots[0].text).toBe(originalText)
    expect(restored.dirty.value).toBe(false)
  })

  it('restores the selected shot and private techniques, including renamed favorites', async () => {
    const state = load(14)
    state.replace(makePlan())
    state.selected.value = state.plan.value.shots[2].id
    const cue = { title:'从水面升起', category:'运镜', cover:'boot', cue:'镜头缓慢上升', tip:'适合开场' }
    state.saveCue(cue)
    expect(() => state.saveCue(cue)).toThrow()
    expect(() => state.saveCue({...cue, title:'长文',cue:'x'.repeat(12001)})).toThrow()
    state.favorite(cue.title)
    state.saveCue({...cue,title:'水面摇升'},cue.title)
    await nextTick()
    const restored = load(14)
    expect(restored.shot.value).toBe(restored.plan.value.shots[2])
    expect(restored.likes.value).toEqual(['水面摇升'])
    expect(restored.cues.value[0]).toEqual({...cue,title:'水面摇升'})
    expect(load(15).custom.value).toHaveLength(0)
    vi.spyOn(window,'confirm').mockReturnValue(true)
    restored.removeCue('水面摇升')
    expect(restored.likes.value).toHaveLength(0)
    expect(restored.custom.value).toHaveLength(0)
  })

  it('replaces the draft on opening another template without a native confirm', () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    const state = load(13)
    state.plan.value.name = '编辑中'
    expect(state.replace(makePlan())).toBe(true)
    expect(confirm).not.toHaveBeenCalled()
    expect(state.plan.value.name).toBe(makePlan().name)
    expect(state.dirty.value).toBe(false)
  })
})
