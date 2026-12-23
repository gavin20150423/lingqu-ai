import { keysAPI } from './keys'
import { userGroupsAPI } from './groups'
import type { ApiKey, Group } from '@/types'
import { isImageCreationKey, isWorkshopGroup, isWorkshopKey } from '@/utils/creationAccess'
import { localPreview } from '@/components/studio/preview'

type Purpose = 'chat' | 'image' | 'canvas' | 'video'
const pending = new Map<string, Promise<ApiKey[]>>()

export function usableKey(key: ApiKey, owner: number) {
  return key.user_id === owner && !!key.key && key.status === 'active' &&
    (!key.expires_at || Date.parse(key.expires_at) > Date.now()) &&
    (!key.quota || key.quota_used < key.quota) && (!key.group || key.group.status === 'active')
}

function liveChatGroup(group?: Group) {
  return group?.status === 'active' && group.platform === 'openai' && group.name === '生产直连'
}

export function supports(key: ApiKey, purpose: Purpose) {
  if (purpose === 'image') return isWorkshopKey(key)
  if (purpose === 'video') return key.group?.platform === 'xiaoapi'
  if (localPreview) return liveChatGroup(key.group) && key.group_id === key.group?.id
  if (purpose === 'canvas') return key.group?.platform === 'openai'
  return key.group?.platform !== 'xiaoapi'
}

function priority(group: Group, purpose: Purpose) {
  return (group.require_oauth_only ? 8 : 0) + (group.subscription_type === 'subscription' ? 0 : 2)
    + (purpose === 'chat' && group.allow_image_generation ? 1 : 0)
}

// An open tab may outlive a key reassignment in the admin console.
export async function verifyChatKey(key: ApiKey, current: () => number | undefined, checkGroup = false) {
  if (!localPreview && !checkGroup) return
  const latest = await keysAPI.getById(key.id)
  if (current() !== key.user_id || latest.id !== key.id || latest.key !== key.key ||
      (latest.group && latest.group.id !== key.group_id) ||
      latest.group_id !== key.group_id || !usableKey(latest, key.user_id) || !supports(latest, 'chat')) {
    throw new Error('对话密钥已变更或不可用，请刷新页面后重试。')
  }
}

async function prepare(owner: number, purpose: Purpose, current: () => number | undefined) {
  const check = () => {
    if (owner !== current()) throw new Error('登录账号已切换，请重新打开工作区。')
  }
  check()
  const all = (await keysAPI.listAll(100)).filter(k => k.user_id === owner)
  check()
  // Canvas needs the image and video keys too. Chat must only receive text keys.
  const keys = all.filter(k => usableKey(k, owner) && (purpose !== 'chat' || supports(k, purpose)))
  if (keys.some(k => supports(k, purpose))) return keys

  const groups = await userGroupsAPI.getAvailable()
  check()
  const candidates = groups.filter(group => {
    if (group.status !== 'active') return false
    if (purpose === 'video') return group.platform === 'xiaoapi'
    if (purpose === 'image') return isWorkshopGroup(group)
    if (group.platform !== 'openai') return false
    return !localPreview || liveChatGroup(group)
  }).sort((a, b) => priority(a, purpose) - priority(b, purpose))
  // Never create a replacement to bypass a disabled key, expiry or a spending limit.
  const group = candidates.find(g => !all.some(k => k.group_id === g.id))
  if (!group) {
    if (purpose === 'canvas' && keys.some(isImageCreationKey)) return keys
    if (candidates.length) throw new Error('现有密钥已停用、过期或额度已用完，请在密钥管理中检查。')
    if (localPreview && (purpose === 'chat' || purpose === 'canvas')) {
      throw new Error('当前账号暂无可用的对话模型，请检查密钥权限。')
    }
    if (purpose === 'video') throw new NoVideoGroupError()
    throw new Error(purpose === 'image' ? '当前账号暂无可用的生图分组。' : '当前账号暂无适用的模型分组。')
  }

  const name = { chat: '智能体', image: '图像创作', canvas: 'AI 创作', video: '视频创作' }[purpose]
  const created = await keysAPI.create(name + ' · 自动创建', group.id)
  check()
  const key = { ...created, group: created.group ?? group }
  if (!usableKey(key, owner) || key.group_id !== group.id || !supports(key, purpose)) {
    throw new Error('暂时无法启用创作密钥，请稍后重试。')
  }
  return [key, ...keys]
}

// Serialize across tabs too, since a shared OpenAI group may serve both tools.
export class NoVideoGroupError extends Error {
  constructor() { super('当前账号未开通视频分组，请联系管理员开通。') }
}

export function workspaceKeys(owner: number, purpose: Purpose, current: () => number | undefined): Promise<ApiKey[]> {
  const name = 'lingqu-keys-' + owner
  const id = name + '-' + purpose
  const existing = pending.get(id)
  if (existing) return existing
  const run = () => prepare(owner, purpose, current)
  const jobs = [...pending].filter(([key]) => key.startsWith(name + '-')).map(([, promise]) => promise)
  const job: Promise<ApiKey[]> = (navigator.locks ? navigator.locks.request(name, run) : Promise.allSettled(jobs).then(run))
    .finally(() => pending.delete(id))
  pending.set(id, job)
  return job
}
