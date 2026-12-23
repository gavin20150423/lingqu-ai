import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { keysAPI } from '@/api/keys'
import { userGroupsAPI } from '@/api/groups'
import type { ApiKey, Group } from '@/types'
import { chatTarget, chatTargetKeys, chatTargetModel } from '../modelLaunch'

vi.mock('@/api/keys', () => ({ keysAPI: { listAll: vi.fn(), create: vi.fn() } }))
vi.mock('@/api/groups', () => ({ userGroupsAPI: { getAvailable: vi.fn() } }))
const preview = vi.hoisted(() => ({localPreview:false}))
vi.mock('@/components/studio/preview',()=>preview)

const group = { id:3, platform:'openai', name:'分组 3', status:'active' } as Group
const other = { ...group, id:4 }
const key = (g:Group) => ({ id:10+g.id, group_id:g.id, group:g, status:'active', user_id:7, key:'test' } as ApiKey)
const target = { model:'DeepSeek/DeepSeek-V4.1-Flash', group:3 }
beforeEach(()=>{
  preview.localPreview=false
  vi.mocked(userGroupsAPI.getAvailable).mockResolvedValue([other,group])
  vi.mocked(keysAPI.listAll).mockResolvedValue([key(other),key(group)])
})
afterEach(()=>{
  expect(keysAPI.create).not.toHaveBeenCalled()
  vi.resetAllMocks()
})

describe('launch a chat from the model center',()=>{
  it('accepts paired IDs and ignores unrelated query data',()=>{
    expect(chatTarget({})).toBeUndefined()
    expect(chatTarget({prompt:'do not send'})).toBeUndefined()
    expect(chatTarget({group:'3',model:target.model,prompt:'do not send'})).toEqual(target)
  })
  it('rejects incomplete, repeated, hidden or malformed selections',()=>{
    expect(()=>chatTarget({model:target.model})).toThrow('无效')
    expect(()=>chatTarget({group:'3'})).toThrow('无效')
    for(const group of [null,'','-1','0','3.0','1e3','9007199254740992',['3','4']]) {
      expect(()=>chatTarget({group,model:target.model})).toThrow('无效')
    }
    for(const model of [null,'','  ',['foo','bar'],'codex-auto-review','gpt-5-openai-compact','gpt-image-2']) {
      expect(()=>chatTarget({group:'3',model})).toThrow('无效')
    }
  })
  it('chooses only the requested group and exact raw model ID',async()=>{
    const result=await chatTargetKeys(target,7,()=>7)
    expect(result.key).toEqual(key(group))
    expect(result.keys).toHaveLength(2)
    const models=[{id:'gpt-6.2-sol'},{id:target.model.toLowerCase()},{id:target.model}]
    expect(chatTargetModel(target,result.key,models)).toBe(target.model)
    expect(()=>chatTargetModel(target,result.key,models.slice(0,2))).toThrow('暂不可用')
    expect(()=>chatTargetModel(target,key(other),models)).toThrow('暂不可用')
  })
  it('does not fall back or bypass account limits when access is missing',async()=>{
    for(const blocked of [
      {user_id:8},{group:other},{status:'inactive' as const},{quota:1,quota_used:1},{expires_at:'2001-03-01'}
    ]) {
      vi.mocked(keysAPI.listAll).mockResolvedValueOnce([key(other),{...key(group),...blocked}])
      await expect(chatTargetKeys(target,7,()=>7)).rejects.toThrow('密钥')
    }
    vi.mocked(userGroupsAPI.getAvailable).mockResolvedValueOnce([other])
    await expect(chatTargetKeys(target,7,()=>7)).rejects.toThrow('无法使用')
    await expect(chatTargetKeys(target,7,()=>88)).rejects.toThrow('已切换')
  })
  it('retains the local preview restriction even when an active non-chat key exists',async()=>{
    preview.localPreview=true
    await expect(chatTargetKeys(target,7,()=>7)).rejects.toThrow('密钥')
  })
})
