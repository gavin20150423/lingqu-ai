import { effectScope, ref } from 'vue'
import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest'
import { useChatWebSearch } from '../useChatWebSearch'

const owner = ref<number>()
let scope = effectScope()
function openChat() {
  scope.stop()
  scope = effectScope()
  return scope.run(() => useChatWebSearch(() => owner.value))!
}
beforeEach(() => {
  localStorage.clear()
  owner.value = 8
})
afterEach(() => {
  scope.stop()
  vi.restoreAllMocks()
  localStorage.clear()
})

describe('chat web search consent', () => {
  it('starts off and remembers both choices across remounts without sending a message', () => {
    const first = openChat()
    expect(first.enabled.value).toBe(false)
    expect(localStorage.length).toBe(0)
    expect(first.setEnabled(true)).toBe(true)
    const next = openChat()
    expect(next.enabled.value).toBe(true)
    next.setEnabled(false)
    expect(openChat().enabled.value).toBe(false)
  })

  it('isolates preferences by user and does not write when no account is active', () => {
    const chat = openChat()
    chat.setEnabled(true)
    owner.value = undefined
    expect(chat.enabled.value).toBe(false)
    expect(chat.setEnabled(true)).toBe(false)
    owner.value = 42
    expect(chat.enabled.value).toBe(false)
    chat.setEnabled(false)
    owner.value = 8
    expect(chat.enabled.value).toBe(true)
    expect(localStorage.length).toBe(2)
  })

  it('only accepts explicit opt-in and follows changes from other tabs until disposal', () => {
    const chat = openChat()
    chat.setEnabled(true)
    const key = localStorage.key(0)!
    localStorage.setItem(key, 'invalid')
    window.dispatchEvent(new StorageEvent('storage', { key }))
    expect(chat.enabled.value).toBe(false)
    localStorage.setItem(key, 'true')
    window.dispatchEvent(new StorageEvent('storage', { key }))
    expect(chat.enabled.value).toBe(true)
    localStorage.clear()
    window.dispatchEvent(new StorageEvent('storage', { key: null }))
    expect(chat.enabled.value).toBe(false)
    scope.stop()
    localStorage.setItem(key, 'true')
    window.dispatchEvent(new StorageEvent('storage', { key }))
    expect(chat.enabled.value).toBe(false)
  })

  it('keeps working without storage and clears a stale opt-in when a write fails', () => {
    const chat = openChat()
    chat.setEnabled(true)
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('quota') })
    expect(chat.setEnabled(false)).toBe(true)
    expect(openChat().enabled.value).toBe(false)
    const tab = openChat()
    expect(tab.setEnabled(true)).toBe(false)
    expect(tab.enabled.value).toBe(true)
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked') })
    expect(openChat().enabled.value).toBe(false)
  })
})
