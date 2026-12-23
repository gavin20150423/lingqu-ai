import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { reactive } from 'vue'
import { directorTurns, scriptModel, shotStream, shotTimes, type DirectorBrief } from '../director'
import DirectorPanel from '../DirectorPanel.vue'

const api = vi.hoisted(()=>({
  workspaceKeys:vi.fn(), verifyChatKey:vi.fn(), readModels:vi.fn(), streamChat:vi.fn()
}))
const account = reactive({user:{id:42}})
vi.mock('@/stores',()=>({useAuthStore:()=>account}))
vi.mock('@/api/workspaceKeys',()=>({
  workspaceKeys:api.workspaceKeys, verifyChatKey:api.verifyChatKey,
  usableKey:(item:{user_id:number},id:number)=>item.user_id===id,
  supports:()=>true,
}))
vi.mock('@/api/studioChat',()=>({readModels:api.readModels,streamChat:api.streamChat}))

const key={id:5,user_id:42,key:'private-user-value',name:'测试对话'}
const brief:DirectorBrief={
  subject:'雨夜追车',style:'黑色电影',ratio:'16:9',count:4,duration:20,pace:'steady'
}
const open=()=>mount(DirectorPanel,{
  props:{owner:account.user.id,initial:brief.subject,styleHint:brief.style,ratio:brief.ratio},
  global:{stubs:{Teleport:true}}
})
const response = (text:string) => async (_key:string,_model:string,_messages:unknown,_signal:AbortSignal,append:(chunk:string)=>void)=>{
  append(text)
  return {usage:{input:9,output:26,cached:2}}
}
const lines='{"text":"低机位跟车","caption":"入夜"}\n{"text":"穿过路口","caption":"出城"}'
beforeEach(()=>{
  vi.resetAllMocks()
  account.user.id=42
  api.workspaceKeys.mockResolvedValue([key])
  api.readModels.mockResolvedValue([{id:'gpt-image-2'},{id:'gpt-6.2-sol'},{id:'qwen3'},{id:'codex-auto-review'}])
  api.streamChat.mockImplementation(response(lines))
})

describe('video director',()=>{
  it('preserves exact running time, boundaries, and rhythm',()=>{
    for (const pace of ['steady','faster','slower'] as const) {
      for (const count of [1,4,12]) {
        for (const duration of [count,count*4+1,count*30-1,count*30]) {
          const t=shotTimes({...brief,count,duration,pace})
          expect(t).toHaveLength(count)
          expect(t.reduce((a,b)=>a+b,0)).toBe(duration)
          expect(t.every(n=>Number.isInteger(n)&&n>=1&&n<=30)).toBe(true)
        }
      }
    }
    expect(shotTimes({...brief,pace:'slower'})[0]).toBeLessThan(5)
    expect(shotTimes({...brief,pace:'faster'})[0]).toBeGreaterThan(5)
    expect(shotTimes({...brief,duration:135})).toEqual([])
    expect(shotTimes({...brief,count:4.5})).toEqual([])
    expect(shotTimes({...brief,count:0})).toEqual([])
  })

  it('accepts only text model candidates and keeps the brief separate from system instructions',()=>{
    expect(['gpt-image-2','grok-imagine','gemini-3.1-flash-image','qwen-image-3.0','doubao-seedream-5-0','codex-auto-review','whisper-1','model-openai-compact','seedance-2.0'].some(scriptModel)).toBe(false)
    expect(scriptModel('gpt-6.2-sol')).toBe(true)
    const [system,user]=directorTurns(brief)
    expect(system.content).not.toContain(brief.subject)
    expect(JSON.parse(user.content as string)).toMatchObject({故事:brief.subject,各镜时长秒:[5,5,5,5]})
  })

  it('streams rows, handles escaped strings across fragments, and refuses malformed or oversized rows',()=>{
    const out=vi.fn()
    const feed=shotStream([7,8],out)
    const row={text:'雪地的 } \\ 首都，"开场"。',caption:'旁白'}
    for (const char of JSON.stringify([row,{...row,seconds:40},row])) feed(char)
    expect(out.mock.calls).toEqual([[{...row,seconds:7}],[{...row,seconds:8}]])
    const extra=vi.fn()
    shotStream([4,5],extra)(JSON.stringify({shots:[row,{text:'3'.repeat(601)}]}))
    expect(extra).toHaveBeenCalledTimes(1)
    expect(()=>feed('x'.repeat(64000))).toThrow()
  })

  it('requires an explicit chargeable action, previews partial output and applies edited rows only',async()=>{
    const panel=open()
    await flushPromises()
    expect(api.workspaceKeys).toHaveBeenCalledWith(42,'chat',expect.any(Function))
    expect(api.streamChat).not.toHaveBeenCalled()
    expect(panel.findAll('#director-model option')).toHaveLength(2)
    expect(panel.text()).not.toContain(key.key)
    await panel.get('#director-model').setValue('qwen3')
    await panel.get('.write').trigger('click')
    await flushPromises()
    expect(api.verifyChatKey).toHaveBeenCalledTimes(1)
    expect(api.streamChat.mock.calls[0][1]).toBe('qwen3')
    expect(panel.findAll('article')).toHaveLength(2)
    expect(panel.text()).toContain('37 Token')
    expect(panel.text()).toContain('仅返回 2 个')
    await panel.get('article input[type=checkbox]').setValue(false)
    await panel.get('[aria-label="镜头 2 字幕"]').setValue('清晨')
    await panel.get('[aria-label="镜头 2 秒数"]').setValue(8)
    await panel.get('.apply').trigger('click')
    expect(panel.emitted('apply')).toEqual([[[{text:'穿过路口',caption:'清晨',seconds:8}],'16:9']])
    panel.unmount()
  })

  it('rewrites a single shot without altering neighbors and lets the user undo it',async()=>{
    const panel=open()
    await flushPromises()
    await panel.get('.write').trigger('click')
    await flushPromises()
    api.streamChat.mockImplementationOnce(response('{"text":"回望街角","caption":"闪回"}'))
    await panel.get('article .shot-bar button').trigger('click')
    await panel.get('.revision input').setValue('视线向后')
    await panel.get('.revision button').trigger('click')
    await flushPromises()
    const data=JSON.parse(api.streamChat.mock.calls[1][2][1].content)
    expect(data.后镜.text).toBe('穿过路口')
    expect(data.修改要求).toBe('视线向后')
    const texts=()=>panel.findAll('article textarea').map(el=>(el.element as HTMLTextAreaElement).value)
    expect(texts()).toEqual(['回望街角','穿过路口'])
    await panel.get('.review-head button').trigger('click')
    expect(texts()).toEqual(['低机位跟车','穿过路口'])
    panel.unmount()
  })

  it('discards late chunks after cancellation or sign-out',async()=>{
    api.streamChat.mockImplementation(()=>new Promise(()=>{}))
    const panel=open()
    await flushPromises()
    await panel.get('.write').trigger('click')
    await flushPromises()
    const [, , ,signal,feed]=api.streamChat.mock.calls[0]
    feed('{"text":"完成的镜头"}\n')
    await panel.get('.stop').trigger('click')
    expect(signal.aborted).toBe(true)
    feed(lines)
    expect(panel.findAll('article')).toHaveLength(1)
    await panel.get('.write').trigger('click')
    await flushPromises()
    account.user.id=52
    await flushPromises()
    expect(api.streamChat.mock.calls[1][3].aborted).toBe(true)
    expect(panel.emitted('close')).toHaveLength(1)
    expect(panel.findAll('article')).toHaveLength(0)
    panel.unmount()
  })

  it('never dispatches a request for stale credentials or a different owner',async()=>{
    api.verifyChatKey.mockRejectedValue(new Error(key.key))
    const panel=open()
    await flushPromises()
    await panel.get('.write').trigger('click')
    await flushPromises()
    expect(api.streamChat).not.toHaveBeenCalled()
    expect(panel.text()).not.toContain(key.key)
    panel.unmount()
    account.user.id=99
    const other=open()
    await flushPromises()
    expect(api.readModels).toHaveBeenCalledTimes(1)
    expect(other.get('.write').attributes('disabled')).toBeDefined()
    other.unmount()
  })
})
