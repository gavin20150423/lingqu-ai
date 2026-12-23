import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import PilotMembership from '../PilotMembership.vue'
import { pilotAction } from '../usePilotAction'

const api=vi.hoisted(() => ({pilotGet:vi.fn(),pilotPut:vi.fn(),pilotPost:vi.fn()}))
vi.mock('../api',() => api)
vi.mock('@/components/common/BaseDialog.vue', () => ({
  default:{template:'<div><slot/></div>'}
}))
const authorize=vi.fn((action:()=>Promise<unknown>) => action())
async function open(enabled=true){
  const wrapper=mount(PilotMembership,{props:{enabled,isolated:true},global:{provide:{[pilotAction]:authorize}}})
  await flushPromises()
  return wrapper
}
beforeEach(() => {
  vi.clearAllMocks()
  vi.spyOn(window,'confirm').mockReturnValue(true)
  api.pilotGet.mockResolvedValue({
    groups:[{id:'3',name:'标准组',platform:'openai',rateMultiplier:1.25,autoAssignAccountsByRate:true,autoAssignMaxRate:1,_revision:'g1'}],
    accounts:[
      {id:'5',name:'账号甲',platform:'openai',schedulable:true,dynamicGroupEnabled:true,_revision:'a1'},
      {id:'8',name:'账号乙',platform:'gemini',schedulable:false,dynamicGroupEnabled:false,_revision:'a2'}
    ],
    bindings:[{account:'5',group:'3',automatic:true}]
  })
})
afterEach(() => vi.restoreAllMocks())

describe('分组归属',() => {
  it('只读可筛选绑定和未分组账号，不展示写入操作',async()=>{
    const w=await open(false)
    expect(w.text()).toContain('标准组 · 自动')
    expect(w.find('[role=switch]').exists()).toBe(false)
    expect(w.text()).not.toContain('新增分组')
    await w.findAll('.pm-groups button')[1].trigger('click')
    expect(w.text()).not.toContain('账号甲')
    expect(w.text()).toContain('账号乙')
    await w.get('input[aria-label=搜索账号]').setValue('openai')
    expect(w.text()).toContain('没有符合条件的账号')
    expect(authorize).not.toHaveBeenCalled()
    w.unmount()
  })
  it('修改规则只发倍率上限和版本，保留计费倍率',async()=>{
    const w=await open()
    await w.get('.pm-members button').trigger('click')
    expect(w.text()).not.toContain('账号乙')
    await w.get('.pm-summary button').trigger('click')
    await w.get('input[type=number]').setValue(0.8)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(api.pilotPut).toHaveBeenCalledWith('groups/3/dynamic',{_revision:'g1',autoAssignAccountsByRate:true,autoAssignMaxRate:0.8})
    expect(authorize).toHaveBeenCalledOnce()
    expect(api.pilotGet).toHaveBeenCalledTimes(2)
    w.unmount()
  })
  it('暂停调度和退出自动分组分别提交、分别刷新',async()=>{
    const w=await open()
    await w.get('.pm-change').trigger('click')
    await flushPromises()
    await w.get('[role=switch]').trigger('click')
    await flushPromises()
    expect(api.pilotPut.mock.calls).toEqual([
      ['channels/5/scheduling',{_revision:'a1',enabled:false}],
      ['channels/5/dynamic-group',{_revision:'a1',enabled:false}]
    ])
    expect(authorize).toHaveBeenCalledTimes(2)
    expect(api.pilotGet).toHaveBeenCalledTimes(3)
    w.unmount()
  })
  it('新增分组默认手动绑定',async()=>{
    const w=await open()
    await w.get('.dp-primary').trigger('click')
    await w.get('form input').setValue('追加组')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(api.pilotPost).toHaveBeenCalledWith('groups',{name:'追加组',platform:'openai',autoAssignAccountsByRate:false,autoAssignMaxRate:null})
    expect(authorize).toHaveBeenCalledOnce()
    w.unmount()
  })
})
