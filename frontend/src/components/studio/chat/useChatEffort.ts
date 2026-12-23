import { computed } from 'vue'
import type { ReasoningEffort } from '@/api/studioChat'
import { useChatPreference } from './useChatPreference'

export function useChatEffort(owner: () => number | undefined, levels: () => readonly ReasoningEffort[]) {
  const { preference, save } = useChatPreference(owner, 'effort')
  const effort = computed(() => levels().find(level => level === preference.value))
  function setEffort(value?: ReasoningEffort) {
    return save(value ?? null)
  }
  return { effort, setEffort }
}
