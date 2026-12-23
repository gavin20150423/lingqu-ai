<template>
  <button type="button" class="theme-button" :title="label" :aria-label="label" @click="toggleTheme">
    <Icon :key="isDark ? 'light' : 'dark'" :name="isDark ? 'sun' : 'moon'" size="md" aria-hidden="true" />
  </button>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { isDark, toggleTheme } from '@/composables/useAppearance'

const props = defineProps<{ lightLabel?: string; darkLabel?: string }>()
const label = computed(() => isDark.value ? props.lightLabel || '切换到浅色模式' : props.darkLabel || '切换到深色模式')
</script>

<style scoped>
.theme-button {
  flex: none;
  display: grid;
  width: 32px;
  height: 32px;
  place-items: center;
  border-radius: 8px;
  color: var(--adm-muted, var(--soft, currentColor));
  transition: color .16s, background-color .16s;
}
.theme-button:hover { color: var(--adm-accent, var(--accent, currentColor)); background: var(--adm-hover,var(--tile,#8299c029)) }
.theme-button:focus-visible { outline: 2px solid currentColor; outline-offset: 1px }
@media (prefers-reduced-motion:no-preference) {
  .theme-button :deep(svg) { animation: appear .24s ease-out }
  @keyframes appear { from { opacity:.4; transform:rotate(-35deg) scale(.7) } }
}
</style>
