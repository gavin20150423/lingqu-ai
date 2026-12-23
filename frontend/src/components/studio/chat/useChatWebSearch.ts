import { computed } from 'vue'
import { useChatPreference } from './useChatPreference'

export function useChatWebSearch(owner: () => number | undefined) {
  const { preference, save } = useChatPreference(owner, 'web-search')
  const enabled = computed(() => preference.value === 'true')
  function setEnabled(value: boolean) {
    // If a write fails, try to remove a stale opt-in on opt-out.
    return save(String(value)) || (!value && save(null))
  }
  return { enabled, setEnabled }
}
