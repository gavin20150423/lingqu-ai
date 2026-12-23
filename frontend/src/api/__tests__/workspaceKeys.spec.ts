import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ApiKey, Group } from '@/types'
import { keysAPI } from '../keys'
import { userGroupsAPI } from '../groups'
import { verifyChatKey, workspaceKeys } from '../workspaceKeys'

vi.mock('../keys', () => ({ keysAPI: { listAll: vi.fn(), create: vi.fn(), getById: vi.fn() } }))
vi.mock('../groups', () => ({ userGroupsAPI: { getAvailable: vi.fn() } }))
const preview = vi.hoisted(() => ({ localPreview: true }))
vi.mock('@/components/studio/preview', () => preview)

const text = { id:1, status:'active', platform:'openai', name:'文本' } as Group
const image = { ...text, id:2, name:'图工坊 · 生产直连', allow_image_generation:true }
const mixed = { ...image, id:3, name:'综合', image_count_billing:true }
const demo = { ...text, id:4, name:'本地体验' }
const production = { ...text, id:6, name:'生产直连' }
const owner = () => 12
const key = (group: Group) => ({
  id: group.id, group, group_id:group.id, key:'test', user_id:12, status:'active'
} as ApiKey)

beforeEach(() => {
  preview.localPreview = true
  vi.mocked(keysAPI.listAll).mockResolvedValue([])
  vi.mocked(userGroupsAPI.getAvailable).mockResolvedValue([image, text])
  vi.mocked(keysAPI.create).mockImplementation(async (_,id) => key(id===2 ? image : text))
})
afterEach(() => vi.resetAllMocks())

describe('workspace key setup', () => {
  it('only exposes live chat keys in preview, regardless of key order or display name', async () => {
    vi.mocked(keysAPI.listAll).mockResolvedValue([key(demo),key(image),key(production),key(mixed)])
    expect(await workspaceKeys(12,'chat',owner)).toEqual([key(production)])
    expect(keysAPI.create).not.toHaveBeenCalled()
  })

  it('rejects an open tab if the active key was moved or disabled before sending', async () => {
    const selected = key(production)
    vi.mocked(keysAPI.getById).mockResolvedValueOnce(selected)
    await expect(verifyChatKey(selected,owner)).resolves.toBeUndefined()
    for (const next of [
      {...selected,group:demo,group_id:demo.id},
      {...selected,group:{...production,status:'inactive'} as Group},
      {...selected,group_id:demo.id}, {...selected,key:'rotated'}, {...selected,user_id:9}
    ]) {
      vi.mocked(keysAPI.getById).mockResolvedValueOnce(next)
      await expect(verifyChatKey(selected,owner)).rejects.toThrow('变更')
    }
  })

  it('uses the same existing key for both tools when its group supports both', async () => {
    preview.localPreview = false
    vi.mocked(keysAPI.listAll).mockResolvedValue([key(mixed)])
    await workspaceKeys(12,'chat',owner)
    await workspaceKeys(12,'image',owner)
    expect(keysAPI.create).not.toHaveBeenCalled()
    expect(userGroupsAPI.getAvailable).not.toHaveBeenCalled()
  })

  it('rechecks reassignment for a chat launched from a specific group outside preview', async () => {
    preview.localPreview=false
    const selected=key(text)
    vi.mocked(keysAPI.getById).mockResolvedValueOnce(selected)
    await expect(verifyChatKey(selected,owner,true)).resolves.toBeUndefined()
    vi.mocked(keysAPI.getById).mockResolvedValueOnce({...selected,group_id:mixed.id,group:mixed})
    await expect(verifyChatKey(selected,owner,true)).rejects.toThrow('变更')
  })

  it('creates one key for simultaneous requests and restores group info on create', async () => {
    vi.mocked(keysAPI.create).mockResolvedValueOnce({ ...key(image), group:undefined })
    const results = await Promise.all([workspaceKeys(12,'image',owner), workspaceKeys(12,'image',owner)])
    expect(keysAPI.create).toHaveBeenCalledTimes(1)
    expect(keysAPI.create).toHaveBeenCalledWith('图像创作 · 自动创建',2)
    expect(results[0][0].group).toEqual(image)
  })

  it('stops without the live group even when demo and image keys exist', async () => {
    vi.mocked(keysAPI.listAll).mockResolvedValue([key(demo),key(image)])
    await expect(workspaceKeys(12,'chat',owner)).rejects.toThrow('暂无可用的对话模型')
    expect(keysAPI.create).not.toHaveBeenCalled()
  })

  it('creates a production chat key instead of falling back to local demo data', async () => {
    vi.mocked(keysAPI.listAll).mockResolvedValue([key(demo)])
    vi.mocked(userGroupsAPI.getAvailable).mockResolvedValue([text, production])
    vi.mocked(keysAPI.create).mockResolvedValue(key(production))
    const items = await workspaceKeys(12,'chat',owner)
    expect(items).toEqual([key(production)])
    expect(keysAPI.create).toHaveBeenCalledWith('智能体 · 自动创建',6)
  })

  it.each(['grok', 'gemini'] as const)('creates an image key for an enabled %s group only', async platform => {
    const group = { ...image, platform }
    vi.mocked(userGroupsAPI.getAvailable).mockResolvedValue([
      { ...group, id:8, allow_image_generation:false }, group
    ])
    vi.mocked(keysAPI.create).mockResolvedValueOnce(key(group))
    expect(await workspaceKeys(12,'image',owner)).toEqual([key(group)])
    expect(keysAPI.create).toHaveBeenCalledWith('图像创作 · 自动创建',2)
  })

  it('uses the new video creation name when provisioning a video key', async () => {
    const group = { ...image, platform:'xiaoapi' as const }
    vi.mocked(userGroupsAPI.getAvailable).mockResolvedValue([group])
    vi.mocked(keysAPI.create).mockResolvedValueOnce(key(group))
    await workspaceKeys(12,'video',owner)
    expect(keysAPI.create).toHaveBeenCalledWith('视频创作 · 自动创建',2)
  })

  it('keeps canvas image tools available while preparing a live chat key', async () => {
    vi.mocked(keysAPI.listAll).mockResolvedValue([key(image),key(demo)])
    vi.mocked(userGroupsAPI.getAvailable).mockResolvedValue([demo,image,production])
    vi.mocked(keysAPI.create).mockResolvedValue(key(production))
    const keys=await workspaceKeys(12,'canvas',owner)
    expect(keys).toContainEqual(key(production))
    expect(keys).toContainEqual(key(image))
  })

  it('does not replace a disabled production key with a demo key', async () => {
    vi.mocked(keysAPI.listAll).mockResolvedValue([key(demo),{...key(production),quota:1,quota_used:1}])
    vi.mocked(userGroupsAPI.getAvailable).mockResolvedValue([demo,production])
    await expect(workspaceKeys(12,'chat',owner)).rejects.toThrow('额度已用完')
    expect(keysAPI.create).not.toHaveBeenCalled()
  })

  it('chooses a permitted subscription group before a paid standard group',async()=>{
    preview.localPreview = false
    const sub = {...text, id:9,subscription_type:'subscription'} as Group
    vi.mocked(userGroupsAPI.getAvailable).mockResolvedValue([text,sub])
    vi.mocked(keysAPI.create).mockResolvedValue(key(sub))
    await workspaceKeys(12,'chat',owner)
    expect(keysAPI.create).toHaveBeenCalledWith(expect.any(String),9)
  })

  it('does not create replacements to bypass an existing limit or disablement',async()=>{
    for(const extra of [{status:'inactive' as const},{quota:2,quota_used:2},{expires_at:'2000-01-01'}]){
      vi.mocked(keysAPI.listAll).mockResolvedValue([{...key(image),...extra}])
      await expect(workspaceKeys(12,'image',owner)).rejects.toThrow('已停用')
    }
    expect(keysAPI.create).not.toHaveBeenCalled()
  })

  it('does not grant access through another user, an inactive group or a text-only group',async()=>{
    vi.mocked(keysAPI.listAll).mockResolvedValue([{...key(image),user_id:34}])
    vi.mocked(userGroupsAPI.getAvailable).mockResolvedValue([{...image,status:'inactive'},text])
    await expect(workspaceKeys(12,'image',owner)).rejects.toThrow('暂无可用的生图分组')
    expect(keysAPI.create).not.toHaveBeenCalled()
  })

  it('stops on a changed account and recovers from a failed list request', async () => {
    let id=12
    vi.mocked(keysAPI.listAll).mockRejectedValueOnce(new Error('offline'))
    await expect(workspaceKeys(12,'image',owner)).rejects.toThrow('offline')
    vi.mocked(userGroupsAPI.getAvailable).mockImplementationOnce(async()=>{id=3;return [image]})
    await expect(workspaceKeys(12,'image',()=>id)).rejects.toThrow('已切换')
    expect(keysAPI.create).not.toHaveBeenCalled()
    await workspaceKeys(12,'image',owner)
    expect(keysAPI.create).toHaveBeenCalledTimes(1)
  })
})
