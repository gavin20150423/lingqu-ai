import { computed, onScopeDispose, ref, watch } from 'vue'

// Store explicit choices immediately, even before a conversation has messages.
// Model capabilities and temporary restrictions never modify the saved value.
export function useChatPreference(owner: () => number | undefined, name: 'web-search' | 'effort') {
  const preference = ref<string | null>(null)
  const key = computed(() => {
    const id = owner()
    return id && id > 0 ? 'lingqu:chat:' + name + ':user:' + id : ''
  })

  function restore() {
    try {
      preference.value = key.value ? window.localStorage.getItem(key.value) : null
    } catch {
      preference.value = null
    }
  }
  watch(key, restore, { immediate: true, flush: 'sync' })

  function save(value: string | null) {
    if (!key.value) return false
    preference.value = value
    try {
      if (value === null) window.localStorage.removeItem(key.value)
      else window.localStorage.setItem(key.value, value)
      return true
    } catch {
      return false
    }
  }

  function sync(event: StorageEvent) {
    if (event.key === key.value || event.key === null) restore()
  }
  window.addEventListener('storage', sync)
  onScopeDispose(() => window.removeEventListener('storage', sync))
  return { preference, save }
}
