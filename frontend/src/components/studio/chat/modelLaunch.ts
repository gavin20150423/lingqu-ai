import type { LocationQuery } from 'vue-router'
import type { ApiKey } from '@/types'
import { keysAPI } from '@/api/keys'
import { userGroupsAPI } from '@/api/groups'
import { supports, usableKey } from '@/api/workspaceKeys'
import { isChatModel } from './catalog'

export interface ChatTarget {
  group: number
  model: string
}

// The URL only selects an existing, accessible model. It cannot supply a key or prompt.
export function chatTarget(query: LocationQuery): ChatTarget | undefined {
  const { model, group } = query
  if (model === undefined && group === undefined) return
  if (typeof model !== 'string' || !model || model.length > 512 || model.trim() !== model ||
      !isChatModel(model) || typeof group !== 'string' || !/^[1-9]\d*$/.test(group) || !Number.isSafeInteger(Number(group))) {
    throw new Error('模型或分组无效，请回到模型中心重新选择。')
  }
  return { model, group: Number(group) }
}

export async function chatTargetKeys(target: ChatTarget, owner: number, current: () => number | undefined) {
  // Unlike normal workspace entry, following a link must never provision a new key.
  const [available, all] = await Promise.all([userGroupsAPI.getAvailable(), keysAPI.listAll(100)])
  if (current() !== owner) throw new Error('登录账号已切换，请重新打开工作区。')
  const groups = new Map(available.filter(g => g.status === 'active').map(g => [g.id, g]))
  if (!groups.has(target.group)) throw new Error('当前账号无法使用此分组，请检查订阅或选择其他分组。')
  const keys: ApiKey[] = []
  for (const key of all) {
    if (!key.group_id || !usableKey(key, owner) || (key.group && key.group.id !== key.group_id)) continue
    const group = groups.get(key.group_id)
    if (!group) continue
    const resolved = { ...key, group }
    if (supports(resolved, 'chat')) keys.push(resolved)
  }
  const key = keys.find(k => k.group_id === target.group)
  if (!key) {
    const hasKey = all.some(k => k.user_id === owner && k.group_id === target.group)
    throw new Error(hasKey
      ? '该分组当前没有可用于智能体的密钥，请检查密钥状态或选择其他分组。'
      : '此分组还没有密钥，请先在密钥管理中为该分组创建密钥。')
  }
  return { keys, key }
}

export function chatTargetModel(target: ChatTarget, key: ApiKey, models: readonly { id: string }[]): string {
  const match = key.group_id === target.group && models.find(m => m.id === target.model)
  if (!match) throw new Error('所选模型在此分组暂不可用，请从模型列表中重新选择。')
  return match.id
}
