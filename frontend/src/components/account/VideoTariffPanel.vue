<template>
  <section class="tariffs" :aria-label="copy.title" :aria-busy="loading">
    <div class="toolbar">
      <label class="search">
        <Icon name="search" size="sm" />
        <input v-model="search" type="search" class="input" :placeholder="copy.search" :aria-label="copy.search" data-testid="tariff-search" />
      </label>
      <div class="filters">
        <button type="button" :aria-pressed="!onlyMissing" @click="onlyMissing = false">{{ copy.all }}</button>
        <button type="button" :aria-pressed="onlyMissing" data-testid="tariff-missing" @click="onlyMissing = true">
          {{ copy.missing }} <span v-if="!loading && !failed">{{ missing.length }}</span>
        </button>
      </div>
      <div class="actions">
        <button v-if="!sample" type="button" class="btn btn-secondary btn-icon" :disabled="loading || discovering || !!draft"
          :title="t('common.refresh')" :aria-label="t('common.refresh')" @click="load(); emit('refresh')">
          <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
        </button>
        <button type="button" class="btn btn-primary" :disabled="loading || failed || !!draft" data-testid="tariff-add" @click="open('add')">
          <Icon name="plus" size="sm" />{{ copy.add }}
        </button>
      </div>
    </div>
    <p class="hint"><Icon name="infoCircle" size="sm" />{{ copy.scope }} {{ discoveryFailed ? copy.discoveryFailed : discovering ? t('common.loading') : copy.source }}</p>
    <div class="ledger">
      <div v-if="loading || failed" class="empty" role="status">
        {{ failed ? copy.loadFailed : t('common.loading') }}
        <button v-if="failed" type="button" class="link" data-testid="tariff-retry" @click="load">{{ t('common.refresh') }}</button>
      </div>
      <div v-else-if="!rows.length" class="empty" role="status">
        {{ search.trim() ? copy.noResults : onlyMissing ? copy.noneMissing : copy.empty }}
        <button v-if="search || onlyMissing" type="button" class="link" @click="resetFilters">{{ t('common.reset') }}</button>
      </div>
      <table v-else :aria-label="copy.title">
        <thead>
          <tr>
            <th scope="col">{{ copy.model }}</th>
            <th scope="col">{{ copy.spec }}</th>
            <th scope="col">{{ copy.unit }}</th>
            <th scope="col">{{ copy.price }}</th>
            <th scope="col">{{ copy.reference }}</th>
            <th scope="col">{{ t('common.actions') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in rows" :key="keyOf(row)" data-testid="tariff-row">
            <th scope="row">{{ row.model }}</th>
            <td><span class="spec">{{ row.resolution }}</span></td>
            <template v-if="'unit_price' in row">
              <td :data-label="copy.unit">{{ copy[row.billing_unit] }}</td>
              <td :data-label="copy.price"><strong>${{ decimal.format(row.unit_price) }}</strong></td>
              <td :data-label="copy.reference">×{{ decimal.format(row.reference_video_multiplier) }}</td>
              <td>
                <div class="actions">
                  <button type="button" class="link" data-testid="tariff-edit" @click="open('edit', row)">{{ t('common.edit') }}</button>
                  <button type="button" class="remove" :title="t('common.delete')" data-testid="tariff-remove"
                    :aria-label="[t('common.delete'), row.model, row.resolution].join(' ')" @click="open('remove', row)">
                    <Icon name="trash" size="sm" />
                  </button>
                </div>
              </td>
            </template>
            <template v-else>
              <td colspan="3" class="pending">{{ copy.missing }}</td>
              <td><button type="button" class="link" data-testid="tariff-fill" @click="open('add', row)">{{ copy.fill }}</button></td>
            </template>
          </tr>
        </tbody>
      </table>
    </div>

    <BaseDialog :show="!!draft" :title="draft ? copy[draft.action] : ''" :width="draft?.action === 'remove' ? 'narrow' : 'normal'"
      :show-close-button="!saving" :close-on-escape="!saving" @close="draft = null">
      <form v-if="draft" :id="formId" data-testid="tariff-form" @submit.prevent="submit">
        <template v-if="draft.action === 'remove'">
          <p class="target">{{ draft.model }} · {{ draft.resolution }}</p>
          <p>{{ copy.removeHint }}</p>
        </template>
        <fieldset v-else :disabled="saving" class="editor" @input="error = ''">
          <label class="full">{{ copy.model }}
            <input v-model="draft.model" class="input" :readonly="draft.action === 'edit'" placeholder="video-pro"
              spellcheck="false" data-testid="tariff-model" :list="formId + '-models'" />
          </label>
          <datalist :id="formId + '-models'">
            <option v-for="name in models" :key="name" :value="name" />
          </datalist>
          <label>{{ copy.spec }}
            <input v-model="draft.resolution" class="input" :readonly="draft.action === 'edit'" placeholder="720p" data-testid="tariff-resolution" />
          </label>
          <label>{{ copy.unit }}
            <select v-model="draft.billing_unit" class="input" data-testid="tariff-unit">
              <option value="per_second">{{ copy.per_second }}</option>
              <option value="per_request">{{ copy.per_request }}</option>
            </select>
          </label>
          <label>{{ copy.price }}
            <input v-model="draft.price" class="input" inputmode="decimal" placeholder="0.00" data-testid="tariff-price" />
          </label>
          <label>{{ copy.reference }}
            <input v-model="draft.multiplier" class="input" inputmode="decimal" placeholder="1" data-testid="tariff-multiplier" />
          </label>
          <p class="full explanation">{{ copy.priceHint }}</p>
        </fieldset>
        <p class="notice">{{ sample ? copy.sample : copy.global }}</p>
        <p v-if="error" role="alert" class="error">{{ error }}</p>
      </form>
      <template #footer>
        <div class="actions">
          <button type="button" class="btn btn-secondary" :disabled="saving" @click="draft = null">{{ t('common.cancel') }}</button>
          <button type="submit" :form="formId" class="btn" :class="draft?.action === 'remove' ? 'btn-danger' : 'btn-primary'"
            :disabled="saving" data-testid="tariff-submit">
            <Icon v-if="saving" name="refresh" size="sm" class="animate-spin" />
            {{ draft?.action === 'remove' ? t('common.delete') : sample ? copy.apply : t('common.save') }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { deleteVideoTariff, listVideoTariffs, saveVideoTariff, type VideoTariff } from '@/api/admin/videoTariffs'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import type { AccountListItem } from '@/types'

type Spec = Pick<VideoTariff, 'model' | 'resolution'>
type Draft = Spec & {
  action: 'add' | 'edit' | 'remove'
  billing_unit: VideoTariff['billing_unit']
  price: string
  multiplier: string
}

const props = defineProps<{ sample: boolean; accounts: AccountListItem[]; discoveryFailed?: boolean; discovering?: boolean }>()
const emit = defineEmits<{ refresh: [] }>()
const samples = defineModel<VideoTariff[]>('samples', { required: true })
const { locale, t } = useI18n()
const copy = computed(() => locale?.value?.startsWith('en') ? {
  title: 'Platform prices', search: 'Search models or specs', all: 'All specs', missing: 'Unpriced',
  scope: 'Each public model and spec has one price across all groups. Generation requires a price.',
  source: 'Unpriced specs come from video accounts.',
  discoveryFailed: 'Account specifications unavailable. Refresh to check for unpriced specs.',
  model: 'Public model', spec: 'Spec', unit: 'Billing unit', price: 'Unit price (USD)', reference: 'Reference video multiplier',
  per_second: 'Per second', per_request: 'Per request', add: 'Add price', edit: 'Edit price', remove: 'Delete price', fill: 'Set price',
  removeHint: 'Deleting this price will prevent all groups from generating videos with this model and spec.',
  priceHint: 'Enter 0 for free generation. The multiplier applies only when a reference video is included.',
  global: 'Changes apply to all groups.', sample: 'Changes stay in this local preview only.', apply: 'Apply to sample',
  empty: 'No prices yet. Add a public model and spec to set a price.', noneMissing: 'No unpriced specs.',
  noResults: 'No matching specs.', loadFailed: 'Could not load prices.', changeFailed: 'Could not apply changes. Try again.',
  identityError: 'Enter a public model (1–128 characters) and spec (1–32 characters) without control characters.',
  duplicate: 'This price already exists. Edit the existing entry instead.',
  amountError: 'Price must be at least 0 and multiplier at least 1. Both must be below 10¹² with up to 8 decimal places.'
} : {
  title: '统一售价', search: '搜索公开模型或规格', all: '全部规格', missing: '待定价',
  scope: '同一公开模型和规格在所有分组使用统一售价，未定价的规格无法生成视频。',
  source: '待定价规格来自视频账号。',
  discoveryFailed: '未能读取账号规格，请刷新后核对待定价项目。',
  model: '公开模型', spec: '规格', unit: '计费方式', price: '统一单价 (USD)', reference: '参考视频售价倍率',
  per_second: '按秒', per_request: '按次', add: '新增售价', edit: '编辑售价', remove: '删除售价', fill: '补充售价',
  removeHint: '删除后，所有分组都将无法使用该模型的此规格生成视频。',
  priceHint: '单价填 0 表示免费。仅在提交参考视频时，单价才会乘以参考视频售价倍率。',
  global: '更改将对所有分组生效。', sample: '仅修改当前本地示例，刷新后还原。', apply: '应用到示例',
  empty: '暂无统一售价，请添加公开模型和规格的售价。', noneMissing: '没有待定价规格。',
  noResults: '没有匹配的模型或规格。', loadFailed: '统一售价加载失败。', changeFailed: '更改失败，请重试。',
  identityError: '请填写公开模型（1–128 个字符）和规格（1–32 个字符），不能包含控制字符。',
  duplicate: '该模型和规格已有售价，请编辑原有记录。',
  amountError: '单价须大于等于 0，倍率须大于等于 1。两者均须小于 1 万亿，最多保留 8 位小数。'
})

const appStore = useAppStore()
const formId = useId()
const decimal = new Intl.NumberFormat('en-US', { maximumFractionDigits: 8, useGrouping: false })
const search = ref('')
const onlyMissing = ref(false)
const live = ref<VideoTariff[]>([])
const loading = ref(false)
const failed = ref(false)
const draft = ref<Draft | null>(null)
const saving = ref(false)
const original = ref('')
function canLeave() {
  return !saving.value && (!draft.value || JSON.stringify(draft.value) === original.value || window.confirm(t('admin.xiaoVideo.discardChanges')))
}
defineExpose({ canLeave })
const error = ref('')
const rules = computed(() => props.sample ? samples.value : live.value)
const keyOf = ({ model, resolution }: Spec) => JSON.stringify([model.trim(), resolution.trim()])
const configured = computed(() => new Set(rules.value.map(keyOf)))
const missing = computed(() => {
  const specs = new Map<string, Spec>()
  for (const account of props.accounts) {
    const pricing = account.credentials?.video_pricing
    if (!Array.isArray(pricing)) continue
    // Only discover the public identity. Neither purchase costs nor legacy prices are sale defaults.
    for (const rule of pricing) {
      if (typeof rule?.model !== 'string' || typeof rule.resolution !== 'string') continue
      const spec = { model: rule.model.trim(), resolution: rule.resolution.trim() }
      if (!spec.model || !spec.resolution) continue
      const key = keyOf(spec)
      if (!configured.value.has(key)) specs.set(key, spec)
    }
  }
  return [...specs.values()]
})

const all = computed<(Spec | VideoTariff)[]>(() => [...missing.value, ...rules.value])
const models = computed(() => [...new Set(all.value.map(row => row.model))])
const rows = computed(() => {
  const query = search.value.trim().toLowerCase()
  const source: (Spec | VideoTariff)[] = onlyMissing.value ? missing.value : all.value
  return source.filter(row => (row.model + ' ' + row.resolution).toLowerCase().includes(query))
})

function resetFilters() {
  search.value = ''
  onlyMissing.value = false
}

let request: AbortController | undefined
async function load() {
  request?.abort()
  loading.value = false
  failed.value = false
  if (props.sample) return
  const controller = new AbortController()
  request = controller
  loading.value = true
  try {
    const result = await listVideoTariffs(controller.signal)
    if (!controller.signal.aborted) live.value = result
  } catch {
    if (!controller.signal.aborted) failed.value = true
  } finally {
    if (!controller.signal.aborted) loading.value = false
  }
}

watch(() => props.sample, () => {
  draft.value = null
  saving.value = false
  live.value = []
  resetFilters()
  void load()
}, { immediate: true })
onBeforeUnmount(() => {
  request?.abort()
  draft.value = null
})

function open(action: Draft['action'], row: Spec | VideoTariff = { model: '', resolution: '' }) {
  const rule = 'unit_price' in row ? row : undefined
  error.value = ''
  draft.value = {
    action, model: row.model, resolution: row.resolution,
    billing_unit: rule?.billing_unit ?? 'per_second',
    price: rule ? decimal.format(rule.unit_price) : '',
    multiplier: rule ? decimal.format(rule.reference_video_multiplier) : '1'
  }
  original.value = JSON.stringify(draft.value)
}

function validAmount(value: string, minimum: number) {
  return /^(?:\d+(?:\.\d{0,8})?|\.\d{1,8})$/.test(value.trim()) && Number(value) >= minimum && Number(value) < 1e12
}

async function submit() {
  const current = draft.value
  if (!current || saving.value || loading.value || failed.value) return
  const model = current.model.trim()
  const resolution = current.resolution.trim()
  const key = keyOf({ model, resolution })
  const removing = current.action === 'remove'
  if (!removing) {
    if (!model || !resolution || [...model].length > 128 || [...resolution].length > 32 || /\p{Cc}/u.test(model + resolution)) {
      error.value = copy.value.identityError
      return
    }
    if (current.action === 'add' && configured.value.has(key)) {
      error.value = copy.value.duplicate
      return
    }
    if (!validAmount(current.price, 0) || !validAmount(current.multiplier, 1)) {
      error.value = copy.value.amountError
      return
    }
  }
  saving.value = true
  error.value = ''
  try {
    const next = [...rules.value]
    const index = next.findIndex(row => keyOf(row) === key)
    if (removing) {
      if (!props.sample) await deleteVideoTariff(model, resolution)
      if (index >= 0) next.splice(index, 1)
    } else {
      const rule = {
        model, resolution, billing_unit: current.billing_unit,
        unit_price: Number(current.price), reference_video_multiplier: Number(current.multiplier)
      }
      const saved = props.sample ? rule : await saveVideoTariff(rule)
      if (index >= 0) next[index] = saved
      else next.unshift(saved)
    }
    // The user may have switched between the live and sample lists during the request.
    if (draft.value !== current) return
    if (props.sample) samples.value = next
    else live.value = next
    draft.value = null
    appStore.showSuccess(t(removing ? 'common.deleted' : 'common.saved'))
  } catch {
    if (draft.value === current) error.value = copy.value.changeFailed
  } finally {
    if (!draft.value || draft.value === current) saving.value = false
  }
}
</script>

<style scoped>
.tariffs { container-type: inline-size; color: var(--adm-text); font-size: 13px }
.toolbar, .filters, .actions, .hint { display: flex; align-items: center; gap: 10px }
.toolbar { flex-wrap: wrap }
.search { position: relative; width: clamp(225px, 25%, 350px) }
.search svg { position: absolute; left: 11px; top: 50%; transform: translateY(-50%); color: var(--adm-muted); pointer-events: none }
.search .input { width: 100%; padding-left: 35px }
.filters, .ledger { border: 1px solid var(--adm-line); background: var(--adm-surface) }
.filters { border-radius: 7px; padding: 3px; gap: 2px }
.filters button { color: var(--adm-muted); border-radius: 5px; padding: 4px 11px; font-size: 12px; white-space: nowrap }
.filters button[aria-pressed=true] { background: var(--adm-selected); color: var(--adm-accent); font-weight: 600 }
.filters span { padding-left: 3px; font-variant-numeric: tabular-nums }
.actions { justify-content: flex-end; margin-left: auto }
.hint, .explanation { font-size: 12px; color: var(--adm-muted) }
.hint { gap: 6px; margin: 12px 0 }
.hint svg { flex: none }
.ledger { border-radius: 10px; overflow: hidden }
.empty { display: grid; justify-items: center; align-content: center; gap: 12px; min-height: 200px; color: var(--adm-muted); padding: 18px }
table { width: 100%; table-layout: fixed; font-variant-numeric: tabular-nums }
th, td { padding: 12px 16px; text-align: left; overflow-wrap: anywhere }
thead th { color: var(--adm-muted); font-size: 12px; font-weight: 500; background: var(--adm-raised); padding-block: 10px }
thead th:first-child { width: 28% }
thead th:nth-child(2), thead th:nth-child(3) { width: 12% }
thead th:last-child, td:last-child { text-align: right }
thead th:last-child { width: 118px }
tbody tr { border-top: 1px solid var(--adm-line) }
tbody tr:hover { background: var(--adm-hover) }
tbody th, strong { font-weight: 600 }
.spec { display: inline-block; padding: 2px 7px; border-radius: 5px; background: var(--adm-raised); font-size: 12px; max-width: 100% }
.pending { color: light-dark(#9c5f13, #efb45b); font-size: 12px }
.link { color: var(--adm-accent); font-weight: 500 }
.link:hover { text-decoration: underline }
.remove { display: grid; place-items: center; width: 28px; height: 28px; border-radius: 5px; color: var(--adm-muted) }
.remove:hover { color: #ee5664; background: #ee566419 }
form { font-size: 13px; color: var(--adm-text) }
.editor { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); gap: 14px; min-width: 0 }
.editor label { display: grid; align-content: end; gap: 5px; font-weight: 500 }
.editor .input { width: 100%; min-width: 0; font-weight: 400 }
.editor input[readonly] { background: var(--adm-raised); color: var(--adm-muted) }
.full { grid-column: 1 / -1 }
.target { font-weight: 600; margin-bottom: 10px; overflow-wrap: anywhere }
.notice { border-radius: 6px; background: var(--adm-raised); margin-top: 14px; padding: 9px 12px }
.error { margin-top: 10px; color: light-dark(#be3541, #ff8188) }
@container (max-width: 770px) {
  .search { width: 100% }
  .toolbar { gap: 8px }
  table, tbody { display: block }
  thead { display: none }
  tbody tr { display: grid; grid-template-columns: minmax(0,1fr) minmax(0,1fr) auto; padding: 12px 14px; gap: 10px 12px; align-items: center }
  tbody tr:first-child { border-top: none }
  th, td { padding: 0 }
  tbody th { grid-column: 1 / 3 }
  td:nth-child(2) { text-align: right }
  td[data-label]::before { display: block; content: attr(data-label); font-size: 11px; color: var(--adm-muted); margin-bottom: 4px }
  td[data-label]:nth-last-child(2) { text-align: right }
  td:last-child { grid-column: 1 / -1; border-top: 1px solid var(--adm-line); padding-top: 8px }
  .pending { grid-column: 1 / 3 }
  .pending + td { grid-column: 3; border: none; padding: 0 }
}
@container (max-width: 420px) {
  .filters button { padding-inline: 7px }
  .toolbar .btn-primary { padding-inline: 8px }
  tbody tr { grid-template-columns: minmax(0,1fr) minmax(0,1fr) minmax(0,1.25fr) }
}
</style>
