import { effectScope, ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import type { ReasoningEffort } from '@/api/studioChat'
import { useChatEffort } from '../useChatEffort'

const allLevels: ReasoningEffort[] = ['low', 'medium', 'high', 'xhigh', 'max']
const userId = ref<number>()
const levels = ref<ReasoningEffort[]>([])
let scope = effectScope()

function openChat() {
  scope.stop()
  scope = effectScope()
  return scope.run(() => useChatEffort(() => userId.value, () => levels.value))!
}

beforeEach(() => {
  localStorage.clear()
  userId.value = 8
  levels.value = [...allLevels]
})

afterEach(() => {
  scope.stop()
  localStorage.clear()
})

describe('chat reasoning effort preference', () => {
  it.each(allLevels)('starts on automatic and remembers %s before the first message', value => {
    const chat = openChat()
    expect(chat.effort.value).toBeUndefined()
    expect(chat.setEffort(value)).toBe(true)
    expect(chat.effort.value).toBe(value)
    expect(openChat().effort.value).toBe(value)
  })

  it('remembers a reset to automatic after reopening the page', () => {
    openChat().setEffort('xhigh')
    const chat = openChat()
    expect(chat.setEffort(undefined)).toBe(true)
    expect(chat.effort.value).toBeUndefined()
    expect(openChat().effort.value).toBeUndefined()
  })

  it('isolates the choice when signing out and switching accounts', () => {
    const chat = openChat()
    chat.setEffort('high')
    userId.value = undefined
    expect(chat.effort.value).toBeUndefined()
    userId.value = 42
    expect(chat.effort.value).toBeUndefined()
    chat.setEffort('low')
    userId.value = 8
    expect(chat.effort.value).toBe('high')
    userId.value = 42
    expect(openChat().effort.value).toBe('low')
  })

  it('keeps the preference while models load or the selected model limits reasoning', () => {
    openChat().setEffort('max')
    levels.value = []
    const chat = openChat()
    expect(chat.effort.value).toBeUndefined()
    levels.value = ['low', 'medium']
    expect(chat.effort.value).toBeUndefined()
    levels.value = [...allLevels]
    expect(chat.effort.value).toBe('max')
    expect(openChat().effort.value).toBe('max')
  })

  it('ignores an invalid stored choice', () => {
    openChat().setEffort('medium')
    const key = localStorage.key(0)!
    localStorage.setItem(key, 'invalid')
    expect(openChat().effort.value).toBeUndefined()
  })
})
