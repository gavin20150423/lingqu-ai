<template>
  <Select class="pilot-select" :model-value="modelValue" :options="items" dropdown-class="pilot-select-menu"
    :disabled="disabled" :searchable="searchable" :search-placeholder="searchPlaceholder"
    :aria-label="ariaLabel" :id="id" :placeholder="placeholder" empty-text="没有匹配的选项"
    @update:model-value="update">
    <template #selected="{ option }">
      <span class="ps-value">
        <Icon v-if="grouped" name="grid" size="sm" class="ps-grid" />
        <span class="ps-label">{{ option?.label || placeholder }}</span>
        <span v-if="option?.hint" class="ps-hint">{{ option.hint }}</span>
      </span>
    </template>
    <template #option="{ option, selected }">
      <span class="ps-value" :title="option.label">
        <PlatformIcon v-if="option.platform" :platform="option.platform" size="sm" />
        <Icon v-else-if="grouped" name="grid" size="sm" />
        <span class="ps-label">{{ option.label }}</span>
        <span v-if="option.hint" class="ps-hint">{{ option.hint }}</span>
      </span>
      <Icon v-if="selected" name="check" size="sm" class="ps-check" />
      <span v-else class="ps-spacer" />
    </template>
  </Select>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import Select from '@/components/common/Select.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{
  modelValue?: string
  options: readonly { value: string; label: string; hint?: string; disabled?: boolean; platform?: string }[]
  ariaLabel?: string
  id?: string
  grouped?: boolean
  searchable?: boolean
  disabled?: boolean
  searchPlaceholder?: string
  placeholder?: string
}>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()
const items = computed(() => props.options.map(item => ({
  ...item, description: [item.platform, '#' + item.value].join(' ')
})))
function update(value: unknown) {
  if (typeof value === 'string') emit('update:modelValue', value)
}
</script>

<style scoped>
.pilot-select { min-width: 0; max-width: 100% }
.pilot-select :deep(.select-trigger[aria-expanded=true]) { border-color:var(--adm-accent); box-shadow:0 0 0 2px color-mix(in srgb,var(--adm-accent) 12%,transparent) }
.ps-value { display: flex; align-items: center; gap: 8px; flex: 1; min-width: 0; font-weight: 500 }
.ps-grid, .ps-hint { color: var(--adm-muted) }
.ps-label { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; max-width: min(65vw, 320px) }
.ps-hint { margin-left: auto; white-space: nowrap; font-size: 12px; font-variant-numeric: tabular-nums }
.ps-check, .ps-spacer { color: var(--adm-accent); width: 16px; flex: none }
@media(max-width:480px) {
  .pilot-select .ps-hint { display:none }
}
</style>
<style>
html.admin-workspace body .pilot-select-menu {
  max-height: min(385px, 48dvh); display: flex; flex-direction: column;
  box-shadow: 0 12px 36px rgb(4 15 35 / 16%), 0 2px 5px rgb(4 15 35 / 8%);
}
html.admin-workspace .pilot-select-menu .select-options { position: relative; padding: 4px; overscroll-behavior: contain; scrollbar-width: thin }
html.admin-workspace .pilot-select-menu .select-search-input { min-width: 0; font-size: 13px; color: var(--adm-text) }
html.admin-workspace .pilot-select-menu .select-search { padding: 10px 12px; color: var(--adm-muted) }
html.admin-workspace .pilot-select-menu .select-option { border-radius: 5px; gap: 12px; min-height: 35px; padding: 7px 9px }
html.admin-workspace .pilot-select-menu .select-option-selected { color: var(--adm-accent); background: var(--adm-selected) }
html.admin-workspace .pilot-select-menu .select-option-focused { box-shadow: inset 0 0 0 1px var(--adm-line) }
</style>
