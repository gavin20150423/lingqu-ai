import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import OpsEditor from '../OpsEditor.vue'
import PilotSelect from '../PilotSelect.vue'
import type { OpsKind } from '../OpsForm'

const mocks = vi.hoisted(() => ({
  pilotGet:vi.fn(), pilotPost:vi.fn(), pilotPut:vi.fn(), pilotDelete:vi.fn()
}))
vi.mock('../api', () => mocks)
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: { template:'<div><slot/><slot name="footer"/></div>' }
}))
const open = (kind:OpsKind,id?:string,isolated=true) => mount(OpsEditor,{
  props: { kind, id, isolated, probeAllowed:!isolated }
})
beforeEach(() => {
  vi.resetAllMocks()
  vi.spyOn(window, 'confirm').mockReturnValue(true)
})
afterEach(() => vi.restoreAllMocks())

describe('运营配置', () => {
  it('账号类型使用自定义下拉，公网 HTTP 地址有明文风险提示', async () => {
    const editor = open('account', undefined, false)
    await flushPromises()
    const service = editor.getComponent(PilotSelect)
    expect(service.props('options').map(option => option.value)).toEqual(['sub2api', 'newapi'])
    expect(service.props('modelValue')).toBe('sub2api')
    service.vm.$emit('update:modelValue', 'newapi')
    await editor.get('input[type=url]').setValue('http://192.0.2.10:8080')
    expect(editor.text()).toContain('明文传输')
    expect(editor.find('input[inputmode=numeric]').exists()).toBe(true)
    await editor.get('input[type=url]').setValue('https://example.invalid')
    expect(editor.text()).not.toContain('明文传输')
    editor.unmount()
  })
  it('隔离新增账号只提交设置，不允许填写真实密钥', async () => {
    const editor = open('account')
    await flushPromises()
    expect(editor.find('input[type=password]').exists()).toBe(false)
    await editor.get('input[placeholder="便于识别的名称"]').setValue('预览上游')
    await editor.get('form').trigger('submit')
    await flushPromises()
    const [path,data] = mocks.pilotPost.mock.calls[0]
    expect(path).toBe('channel-balances/accounts')
    expect(data.name).toBe('预览上游')
    expect(data.base_url).toBe('https://example.invalid')
    expect(data).not.toHaveProperty('key')
    expect(data).not.toHaveProperty('sub2api_password')
    expect(editor.emitted('saved')).toBeTruthy()
    editor.unmount()
  })
  it('编辑账号只提交改动项，保留旧版 BIGINT 用户编号、地址路径和凭据', async () => {
    mocks.pilotGet.mockResolvedValue({ items:[{id:22, name:'原名',type:'newapi',
      _revision:'v1',has_key:true,base_url:'https://example.invalid',upstream_user_id:'9007199254740999'}] })
    const editor = open('account','22',false)
    await flushPromises()
    expect((editor.get('input[inputmode=numeric]').element as HTMLInputElement).value).toBe('9007199254740999')
    expect(editor.get('input[type=url]').attributes('disabled')).toBeDefined()
    await editor.get('input[placeholder="便于识别的名称"]').setValue('新名')
    await editor.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.pilotPut).toHaveBeenCalledWith('channel-balances/accounts/22',{_revision:'v1',name:'新名'})
    editor.unmount()
  })
  it('保存自动刷新时遇到版本冲突，保留输入', async () => {
    mocks.pilotGet.mockResolvedValue({_revision:'v2',auto_refresh_minutes:15})
    mocks.pilotPut.mockRejectedValue({status:409})
    const editor=open('schedule')
    await flushPromises()
    await editor.get('input').setValue(20)
    await editor.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.pilotPut).toHaveBeenCalledWith('channel-balances/settings',{_revision:'v2',auto_refresh_minutes:20})
    expect(editor.text()).toContain('设置已发生变化')
    expect(editor.emitted('saved')).toBeUndefined()
    expect((editor.get('input').element as HTMLInputElement).value).toBe('20')
    editor.unmount()
  })
  it('通知渠道仅传入用户操作，未填写的保密项目不参与覆盖',async()=>{
    mocks.pilotGet.mockResolvedValue({_revision:'v',smtp_port:587,email_enabled:true,has_email_recipients:true})
    const editor=open('notifications',undefined,false)
    await flushPromises()
    await editor.findAll('input[type=checkbox]')[2].setValue(false)
    await editor.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.pilotPut).toHaveBeenCalledWith('notification/config',{_revision:'v',email_enabled:false})
    editor.unmount()
  })
})
