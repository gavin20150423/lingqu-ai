<template>
  <div class="model-field">
    <div class="model-label">
      <label :for="fieldId">{{ label }}</label>
      <button type="button" class="load-models" :disabled="busy || !selected || fetchingModels"
              :aria-label="label + ' · 获取模型'" :aria-busy="fetchingModels" @click="fetchModels">
        <Icon name="refresh" size="xs" :class="{ 'motion-safe:animate-spin':fetchingModels }" />
        {{ fetchingModels ? '获取中…' : '获取模型' }}
      </button>
    </div>
    <div class="model-picker">
      <input :id="fieldId" ref="modelInput" v-model.trim="modelID" class="input"
             role="combobox" :aria-controls="fieldId + 's'" aria-autocomplete="list"
             :aria-expanded="showModels" :aria-activedescendant="showModels && highlighted >= 0 ? fieldId + '-option-' + highlighted : undefined"
             maxlength="160" placeholder="搜索或输入模型 ID" autocomplete="off" :disabled="busy" required
             @focus="openModels" @click="openModels" @input="filterModels" @blur="modelMenu = false"
             @keydown="modelKeydown" />
      <Icon name="chevronDown" size="sm" class="caret" aria-hidden="true" />
      <div v-show="showModels" :id="fieldId + 's'" ref="modelList" role="listbox" aria-label="可选模型" class="model-list">
        <div v-for="(model, index) in visibleModels" :id="fieldId + '-option-' + index" :key="model"
             role="option" :aria-selected="model === modelID" :class="{ highlighted: highlighted === index }"
             @mousedown.prevent @click="pickModel(model)">
          {{ model }}
          <Icon v-if="model === modelID" name="check" size="sm" />
        </div>
      </div>
    </div>
    <small v-if="modelError" role="alert">{{ modelError }}</small>
    <small v-else-if="fetchedModels" role="status">
      {{ fetchedModels.length ? '当前密钥返回 ' + fetchedModels.length + ' 个模型。' : '当前密钥未返回模型，可手动输入模型 ID。' }}
    </small>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { keysAPI } from '@/api/keys'
import { getChatModels } from '@/api/studioChat'
import { usableKey } from '@/api/workspaceKeys'
import { useAuthStore } from '@/stores/auth'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{
  fieldId: string
  label: string
  selected?: { id:number; group:number }
  suggestions: string[]
  busy: boolean
  owner?: number
}>()
const modelID = defineModel<string>({ default:'' })
const auth = useAuthStore()
const fetchedModels = shallowRef<string[] | null>(null)
const fetchingModels = ref(false)
const modelError = ref('')
const modelMenu = ref(false)
const query = ref('')
const highlighted = ref(-1)
const modelInput = ref<HTMLInputElement>()
const modelList = ref<HTMLElement>()
let modelRequest: AbortController | undefined
const models = computed(() => fetchedModels.value ?? props.suggestions)
const visibleModels = computed(() => query.value ? models.value.filter(id => id.toLowerCase().includes(query.value)) : models.value)
const showModels = computed(() => modelMenu.value && visibleModels.value.length > 0 && !props.busy)

watch([() => props.selected?.id, () => props.selected?.group, () => auth.user?.id], () => {
  modelRequest?.abort()
  fetchingModels.value = false
  fetchedModels.value = null
  modelError.value = ''
  modelMenu.value = false
}, { flush:'sync' })
onBeforeUnmount(() => modelRequest?.abort())

async function fetchModels() {
  const { selected:key, owner } = props
  if (!owner || auth.user?.id !== owner || !key || fetchingModels.value || props.busy) return
  const controller = new AbortController()
  modelRequest = controller
  fetchingModels.value = true
  modelError.value = ''
  try {
    // Recheck group membership on demand, without retaining a secret in form state.
    const live = await keysAPI.getById(key.id)
    if (controller.signal.aborted) return
    if (owner !== auth.user?.id || live.id !== key.id || live.group_id !== key.group || (live.group && live.group.id !== key.group) || !usableKey(live, owner)) {
      modelError.value = '密钥或分组已变更，请重新打开计划。'
      fetchedModels.value = []
      return
    }
    const ids = await getChatModels(live.key, controller.signal)
    if (controller.signal.aborted) return
    fetchedModels.value = [...new Set(ids.map(id => id.trim()).filter(id => id && !/^sk-/i.test(id) && !id.includes(live.key)))]
    if (fetchedModels.value.length && !props.busy && !modelMenu.value) {
      await nextTick()
      if (controller.signal.aborted) return
      modelInput.value?.focus()
      modelInput.value?.select()
      openModels()
    }
  } catch {
    if (!controller.signal.aborted) {
      modelError.value = '未能获取模型，请检查密钥及分组后重试，或直接输入模型 ID。'
      fetchedModels.value = []
    }
  } finally {
    if (modelRequest === controller) fetchingModels.value = false
  }
}
function openModels() {
  if (modelMenu.value) return
  query.value = ''
  highlighted.value = -1
  modelMenu.value = true
  if (modelList.value) modelList.value.scrollTop = 0
}
function filterModels(e: Event) {
  query.value = (e.target as HTMLInputElement).value.trim().toLowerCase()
  highlighted.value = -1
  modelMenu.value = true
}
function pickModel(model: string) {
  modelID.value = model
  modelMenu.value = false
}
function modelKeydown(e: KeyboardEvent) {
  if (e.isComposing) return
  if (e.key === 'Escape' && showModels.value) {
    e.stopPropagation()
    modelMenu.value = false
  } else if (e.key === 'Enter' && showModels.value) {
    e.preventDefault()
    if (visibleModels.value[highlighted.value]) pickModel(visibleModels.value[highlighted.value])
    else modelMenu.value = false
  } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    openModels()
    if (!showModels.value) return
    e.preventDefault()
    const n = visibleModels.value.length
    highlighted.value = e.key === 'ArrowDown' ? (highlighted.value + 1) % n : (highlighted.value <= 0 ? n - 1 : highlighted.value - 1)
    modelList.value?.children[highlighted.value]?.scrollIntoView?.({ block:'nearest' })
  }
}
</script>

<style scoped>
.model-label,.load-models,.model-list [role=option] { display:flex; align-items:center; gap:6px }
.model-label,.model-list [role=option] { justify-content:space-between }
.model-field { display:grid; gap:5px; min-width:0 }
.load-models { color:var(--adm-accent); font-size:12px; font-weight:550; padding:3px 6px; border-radius:6px }
.load-models:hover { background:var(--adm-selected) }
.load-models:disabled { opacity:.6; cursor:not-allowed }
.model-picker { position:relative; min-width:0 }
.model-picker .input { font-size:13px; width:100%; padding-right:32px }
.caret { position:absolute; right:12px; top:50%; transform:translateY(-50%); color:var(--adm-muted); pointer-events:none }
.model-list { position:absolute; inset:calc(100% + 4px) 0 auto; z-index:3; max-height:min(190px,32vh); overflow-y:auto; overscroll-behavior:contain;
  border:1px solid var(--adm-line); border-radius:10px; padding:4px; background:var(--adm-surface); box-shadow:0 8px 20px #0f172a20 }
.model-list [role=option] { border-radius:6px; padding:8px 10px; cursor:pointer; overflow-wrap:anywhere }
.model-list [role=option]:is(:hover,.highlighted,[aria-selected=true]) { color:var(--adm-accent); background:var(--adm-selected) }
.model-label label { font-weight:550 }
small { font-size:12px; line-height:1.65; display:block; color:var(--adm-muted); font-weight:400 }
[role=alert] { color:#bc334b }
.dark [role=alert] { color:#ff91a3 }
</style>
