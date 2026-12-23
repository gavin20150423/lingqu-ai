import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { initAppearance, isDark, toggleTheme } from '../useAppearance'

describe('shared appearance', () => {
  let dispose: (() => void) | undefined
  beforeEach(() => {
    localStorage.clear()
  })
  afterEach(() => {
    dispose?.()
    vi.restoreAllMocks()
    localStorage.clear()
    document.documentElement.classList.remove('dark')
  })

  it.each(['lingqu:admin-theme', 'theme'])('honors existing %s and saves changes on reload', legacy => {
    localStorage.setItem(legacy, 'light')
    dispose = initAppearance()
    expect(isDark.value).toBe(false)
    toggleTheme()
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    expect(localStorage.getItem('lingqu:appearance')).toBe('dark')
    dispose()
    localStorage.setItem(legacy, 'light')
    dispose = initAppearance()
    expect(isDark.value).toBe(true)
  })

  it('follows another tab without writing back or accepting invalid choices', () => {
    dispose = initAppearance()
    const notify = (newValue: string) => window.dispatchEvent(new StorageEvent('storage', {
      key: 'lingqu:appearance', newValue
    }))
    notify('light')
    expect(isDark.value).toBe(false)
    expect(localStorage.getItem('lingqu:appearance')).toBeNull()
    notify('bad')
    expect(isDark.value).toBe(false)
    dispose()
    notify('dark')
    expect(isDark.value).toBe(false)
  })

  it('still allows both modes if persistent storage is disabled', () => {
    const blocked = () => { throw new Error('Storage disabled') }
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(blocked)
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(blocked)
    dispose = initAppearance()
    expect(isDark.value).toBe(true)
    toggleTheme()
    expect(isDark.value).toBe(false)
    toggleTheme()
    expect(isDark.value).toBe(true)
  })
})
