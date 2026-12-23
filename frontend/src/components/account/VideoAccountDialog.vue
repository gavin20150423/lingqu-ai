<template>
  <BaseDialog :show="true" width="full" :title="dialogTitle" :show-close-button="!saving" @close="close">
    <div class="video-admin">
      <form id="video-account-form" novalidate @submit.prevent="save">
        <div v-if="sample" class="example-note"><Icon name="infoCircle" size="sm" />{{ label('sampleEditor') }}</div>
        <div v-if="isLegacy" class="warning">{{ label('legacyProtocolHint') }}</div>
        <fieldset v-if="!pricingOnly" class="config-grid" :disabled="busy || isLegacy">
          <section class="block-panel connection">
            <header class="title-line">
              <Icon name="link" size="sm" /><h2>{{ label('connect') }}</h2>
              <span v-if="isLegacy && selectedAccount" class="protocol" data-testid="xiao-legacy-protocol">{{ videoAccountProtocol(selectedAccount) }}</span>
              <span v-else class="protocol" data-testid="xiao-active-protocol">{{ label('protocolOpenAISora') }}</span>
              <button v-if="selectedAccount && !isLegacy && !sample" class="btn btn-sm btn-secondary push-right" type="button"
                :disabled="!!form.apiKey.trim() || !savedConnectionMatchesForm()" data-testid="xiao-test" @click="emit('test', selectedAccount)">
                <Icon name="bolt" size="xs" />{{ testing ? label('testing') : label('testConnection') }}
              </button>
            </header>
            <div class="connection-fields">
              <label class="double">{{ label('name') }}
                <input v-model="form.name" class="input" autocomplete="off" :placeholder="label('exampleName')" data-testid="xiao-name" />
              </label>
              <label>{{ label('status') }}
                <select v-model="form.status" class="input" data-testid="xiao-status">
                  <option value="active">{{ t('common.active') }}</option>
                  <option value="inactive">{{ t('common.inactive') }}</option>
                  <option v-if="form.status === 'error'" value="error">{{ label('errorStatus') }}</option>
                </select>
              </label>
              <label>{{ label('concurrency') }}
                <input v-model.number="form.concurrency" class="input" type="number" min="1" max="10000" step="1" data-testid="xiao-concurrency" />
              </label>
              <label class="double">{{ label('baseUrl') }}
                <input v-model="form.baseUrl" class="input" type="url" autocomplete="off" spellcheck="false" placeholder="https://api.example.com" data-testid="xiao-base-url" />
              </label>
              <label class="double">{{ label('apiKey') }}
                <input v-model="form.apiKey" class="input" type="password" autocomplete="new-password" data-testid="xiao-api-key"
                  :disabled="sample" :placeholder="sample ? label('sampleKey') : hasExistingApiKey ? label('apiKeyUnchanged') : t('admin.accounts.xiaoapi.apiKeyHint')" />
              </label>
              <p v-if="selectedAccount && !sample && !isLegacy && !savedConnectionMatchesForm() && !form.apiKey.trim()" class="warning">{{ label('unsafeChange') }}</p>
              <label class="double" :title="label('priorityHelp')">
                <span>{{ t('admin.accounts.priority') }} <Icon name="infoCircle" size="xs" /></span>
                <input v-model.number="form.priority" type="number" class="input" step="1" data-testid="xiao-priority" />
              </label>
              <label class="double">{{ label('notes') }}
                <input v-model="form.notes" class="input" :placeholder="label('optional')" data-testid="xiao-notes" />
              </label>
              <p class="priority-help">{{ label('priorityHelp') }}</p>
            </div>
          </section>
          <section class="block-panel access">
            <header class="title-line">
              <Icon name="users" size="sm" /><h2>{{ label('groupAccess') }}</h2>
              <router-link v-if="!sample" class="text-action push-right" to="/admin/groups" target="_blank">{{ label('manageGroups') }} <Icon name="externalLink" size="xs" /></router-link>
              <button v-if="!sample && !isLegacy" type="button" class="text-action" :disabled="groupsLoading" :title="label('refreshGroups')" @click="emit('refreshGroups')">
                <Icon name="refresh" size="sm" :class="{ 'animate-spin': groupsLoading }" />
              </button>
            </header>
            <div class="groups">
              <div v-if="availableGroups.length" class="group-list">
                <label v-for="group in availableGroups" :key="group.id" :class="{ chosen: form.groupIds.includes(group.id) }">
                  <input type="checkbox" :checked="form.groupIds.includes(group.id)" :data-testid="'xiao-group-' + group.id" @change="toggleGroup(group.id, $event)" />
                  {{ group.name }}<span v-if="group.status !== 'active'">{{ t('common.inactive') }}</span>
                </label>
              </div>
              <strong v-else>{{ label('noGroups') }}</strong>
              <p class="quiet">{{ availableGroups.length ? label('groupHint') : label('groupEmpty') }}</p>
            </div>
            <div class="public-api">
              <div class="title-line">
                <Icon name="terminal" size="sm" /><h2>{{ label('publicApi') }}</h2>
                <router-link class="text-action push-right" to="/docs/video-api" target="_blank">{{ label('docs') }} <Icon name="externalLink" size="xs" /></router-link>
              </div>
              <div v-for="{ api, title } in publicEndpoints" :key="title" class="endpoint">
                <b :class="{ post: api.method === 'POST' }">{{ api.method }}</b><code>{{ api.path }}</code><span>{{ label(title) }}</span>
              </div>
            </div>
          </section>
        </fieldset>

        <fieldset class="block-panel pricing" :disabled="busy || isLegacy">
          <header class="title-line">
            <Icon name="cube" size="sm" /><h2>{{ pricingOnly ? label('prices') : zh ? '模型与规格' : 'Models & specs' }}</h2>
            <span class="quiet">{{ t('admin.xiaoVideo.countSummary', { models: modelCount, rules: ruleCount }) }}</span>
            <button v-if="!isLegacy && !sample" type="button" class="btn btn-sm btn-secondary push-right" :disabled="fetchingModels" data-testid="xiao-fetch-models" @click="fetchUpstreamModels">
              <Icon name="download" size="xs" />{{ fetchingModels ? label('fetchingModels') : label('fetch') }}
            </button>
          </header>
          <div v-if="pricingOnly" class="tariff-setting">
            <label :title="label('refHint')">
              <span>{{ label('refFactor') }}</span>
              <input v-model.number="form.referenceMultiplier" class="input" type="number" min="1" step="0.1"
                :placeholder="t('admin.xiaoVideo.followDefault', { n: defaultReference })" data-testid="xiao-reference-multiplier" />
            </label>
            <span class="quiet">{{ label('refHint') }}</span>
          </div>
          <div v-else-if="!isLegacy" class="tariff-setting">
            <template v-if="isCreating">
              {{ zh ? '至少填写一个规格。导入的采购报价仅供核对，开户后可在价格中心调整成本和统一售价。' : 'At least one spec is required. Review imported quotes here, then manage costs and retail prices in the price center.' }}
            </template>
            <template v-else-if="selectedAccount">
              <span>{{ zh ? '修改映射会保留原规格和成本。新增对外模型请在价格中心补充规格。' : 'Changing a mapping keeps the existing specs and costs. Configure new public model specs in the price center.' }}</span>
              <RouterLink class="text-action push-right" :to="{ path: '/admin/price-center', query: { tab: 'video', section: 'purchase', account: selectedAccount.id, sample: sample ? '1' : '0' } }"
                @click.capture="guardPriceLink">{{ zh ? '管理采购成本' : 'Manage costs' }}<Icon name="arrowRight" size="xs"/></RouterLink>
            </template>
          </div>
          <div v-if="modelPickerOpen" class="catalog" data-testid="xiao-model-picker">
            <div class="title-line">
              <h3>{{ t('admin.xiaoVideo.fetchedModels', { count: upstreamModels.length }) }}</h3>
              <span class="quiet">{{ pricingSourceLabel }}</span>
              <button type="button" class="push-right" :title="t('common.close')" @click="modelPickerOpen = false"><Icon name="x" size="sm" /></button>
            </div>
            <div v-if="!pricingOnly" class="actions catalog-tools">
              <input v-model="modelSearch" class="input" :placeholder="label('searchModels')" :aria-label="label('searchModels')" data-testid="xiao-model-search" />
              <button class="text-action" type="button" @click="selectVisibleModels">{{ label('selectVisible') }}</button>
              <button class="text-action" type="button" @click="selectedUpstreamModels = []">{{ label('clearSelection') }}</button>
            </div>
            <p v-if="mappingOnly" class="quiet">{{ zh ? '这里只导入模型映射。请在价格中心核对规格与采购成本。' : 'Only mappings are imported here. Review specifications and costs in the price center.' }}</p>
            <p v-else class="quiet">{{ hasConvertiblePricing ? label(upstreamPricingSource === 'aistartlab_config' ? 'creditsCostHint' : 'usdCostHint') : label('noConvertiblePricing') }} {{ label('unchanged') }}</p>
            <p v-if="pricingOnly" class="quiet">{{ zh ? '已尝试补齐现有模型的空缺报价，保存后生效。新增映射请前往视频账号配置。' : 'Missing quotes for configured models are filled where possible. Save to apply. Add mappings in video accounts.' }}</p>
            <p v-if="pricingNoteLabel" class="warning" data-testid="xiao-pricing-note">{{ pricingNoteLabel }}</p>
            <div class="catalog-list" :class="{ quotes: pricingOnly }">
              <label v-for="model in filteredUpstreamModels" :key="model">
                <input v-if="!pricingOnly" type="checkbox" :checked="selectedUpstreamModels.includes(model)" :disabled="!canImportUpstreamModel(model)"
                  :data-testid="'xiao-upstream-model-' + model" @change="toggleUpstreamModel(model, $event)" />
                <strong>{{ model }}</strong>
                <span><small>{{ label('upstreamCost') }}</small>{{ modelCostSummary(model) }}</span>
                <span v-if="configuredUpstreamModels.has(model)" class="quiet">{{ label('modelConfigured') }}</span>
              </label>
              <span v-if="!filteredUpstreamModels.length">{{ label('noMatchingModels') }}</span>
            </div>
            <div v-if="!pricingOnly" class="actions">
              <button type="button" class="btn btn-primary btn-sm push-right" data-testid="xiao-import-models"
                :disabled="!selectedUpstreamModels.length" @click="importSelectedModels">{{ t('admin.xiaoVideo.importModels', { count: selectedUpstreamModels.length }) }}</button>
            </div>
          </div>
          <XiaoVideoConfigEditor v-model:mappings="mappings" v-model:pricing="pricing" :capabilities="capabilities" :reference-multiplier="effectiveReference"
            :mapping-only="mappingOnly" :pricing-only="pricingOnly" :setup-only="isCreating || isLegacy" />
        </fieldset>
      </form>
    </div>
    <template #footer>
      <div class="actions save-bar">
        <template v-if="!isLegacy">
          <span class="save-state" :class="{ changed: isDirty }">{{ isDirty ? label('draft') : isCreating ? label('untitled') : label('saved') }}</span>
          <span v-if="!pricingOnly && !form.groupIds.length" class="quiet">{{ label('noGroup') }}</span>
          <button v-if="isDirty" class="btn btn-ghost" type="button" :disabled="busy" @click="restore">{{ label('undo') }}</button>
        </template>
        <button class="btn btn-secondary push-right" type="button" :disabled="saving" data-testid="video-cancel" @click="close">{{ t(isLegacy ? 'common.close' : 'common.cancel') }}</button>
        <button v-if="!isLegacy" form="video-account-form" type="submit" class="btn btn-primary" data-testid="xiao-save" :disabled="busy || fetchingModels">
          <Icon name="check" size="sm" />{{ saving ? t('common.saving') : label(sample ? 'sampleSave' : 'saveChanges') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import XiaoVideoConfigEditor from '@/components/account/XiaoVideoConfigEditor.vue'
import { isLegacyVideoAccount, videoAccountProtocol, VIDEO_ACCOUNT_PROTOCOL } from '@/components/account/xiaoVideoProtocol'
import {
  createXiaoVideoPricingRule,
  isEmptyVideoRule,
  normalizeBillingUnit,
  normalizeXiaoVideoPricing,
  readXiaoVideoPricing,
  validateXiaoVideoPricing,
  type XiaoVideoModelMapping,
  type XiaoVideoPricingRule
} from '@/components/account/xiaoVideoPricing'
import { isValidWildcardPattern } from '@/composables/useModelWhitelist'
import { operations } from '@/components/video/videoApiReference'
import { buildVideoCapabilities } from '@/components/account/videoCapabilities'
import { useAppStore } from '@/stores/app'
import type { Account, AdminGroup } from '@/types'
import type { UpstreamModelSpec } from '@/api/admin/accounts'

type EditableStatus = 'active' | 'inactive' | 'error'

const AISTARTLAB_BASE_URL = 'https://api.video.aistarslab.com/openai'
const publicEndpoints = [
  { api: operations.models, title: 'models' },
  { api: operations.generate, title: 'submitVideo' },
  { api: operations.jobs, title: 'taskStatus' }
]

interface XiaoVideoForm {
  name: string
  notes: string
  baseUrl: string
  apiKey: string
  concurrency: number
  priority: number
  referenceMultiplier: number | ''
  status: EditableStatus
  groupIds: number[]
}

const { t, locale } = useI18n()
const zh = computed(() => !locale?.value?.startsWith('en'))
const label = (key: string) => t('admin.xiaoVideo.' + key)
const appStore = useAppStore()

const props = defineProps<{
  account: Account | null
  groups: AdminGroup[]
  sample: boolean
  testing: boolean
  groupsLoading: boolean
  pricingOnly?: boolean
}>()
const emit = defineEmits<{
  close: []
  saved: [created: boolean]
  sampleSave: [account: Account | null, changes: Partial<Account>]
  refreshGroups: []
  reload: []
  test: [account: Account]
}>()
const selectedAccount = ref<Account | null>(props.account)
const availableGroups = computed(() => props.groups)
const dialogTitle = computed(() => {
  if (props.pricingOnly) return label('prices') + ' · ' + selectedAccount.value?.name
  if (props.sample) return label(isCreating.value ? 'sampleNew' : 'sampleAccountLabel')
  return label(isCreating.value ? 'newAccountLabel' : isLegacy.value ? 'viewAccount' : 'editAccount')
})
const mappings = ref<XiaoVideoModelMapping[]>([])
const pricing = ref<XiaoVideoPricingRule[]>([createXiaoVideoPricingRule()])
const hasExistingApiKey = ref(false)
const saving = ref(false)
const fetchingModels = ref(false)
const modelPickerOpen = ref(false)
const upstreamModels = ref<string[]>([])
const upstreamModelSpecs = ref<UpstreamModelSpec[]>([])
const upstreamPricingSource = ref('none')
const upstreamPricingNote = ref('')
const selectedUpstreamModels = ref<string[]>([])
const modelSearch = ref('')
const baseline = ref('')
let catalogRequest = 0

const form = reactive<XiaoVideoForm>({
  name: '',
  notes: '',
  baseUrl: props.sample ? 'https://video.example.com/v1' : AISTARTLAB_BASE_URL,
  apiKey: '',
  concurrency: 1,
  priority: 0,
  referenceMultiplier: '',
  status: 'active',
  groupIds: []
})

const busy = computed(() => saving.value || props.testing)
const defaultReference = computed(() => form.baseUrl.toLowerCase().includes('aistarslab.com') ? 1.5 : 1)
const effectiveReference = computed(() => form.referenceMultiplier || defaultReference.value)
const capabilities = computed(() => buildVideoCapabilities(
  selectedAccount.value?.credentials?.video_capabilities,
  upstreamModelSpecs.value, mappings.value, pricing.value
))
const modelCount = computed(() => new Set([
  ...mappings.value.map(m => m.from.trim()), ...pricing.value.map(rule => rule.model.trim())
].filter(Boolean)).size)
const ruleCount = computed(() => pricing.value.filter(rule => rule.model.trim() && rule.resolution.trim()).length)
const isCreating = computed(() => !selectedAccount.value)
const isLegacy = computed(() => isLegacyVideoAccount(selectedAccount.value))
const mappingOnly = computed(() => !props.pricingOnly && !isCreating.value && !isLegacy.value)
const isDirty = computed(() => baseline.value !== formSnapshot())
const configuredUpstreamModels = computed(() => new Set(
  mappings.value.map((mapping) => mapping.to.trim()).filter(Boolean)
))
const filteredUpstreamModels = computed(() => {
  const query = modelSearch.value.trim().toLowerCase()
  if (!query) return upstreamModels.value
  return upstreamModels.value.filter((model) => model.toLowerCase().includes(query))
})
const specsByModel = computed(() => {
  const grouped = new Map<string, UpstreamModelSpec[]>()
  for (const spec of upstreamModelSpecs.value) {
    const id = spec.id.trim()
    if (!id) continue
    grouped.set(id, [...(grouped.get(id) ?? []), spec])
  }
  return grouped
})
const hasConvertiblePricing = computed(() =>
  upstreamModelSpecs.value.some((spec) => internalUnitCost(spec) !== null)
)
const pricingSourceLabel = computed(() => {
  if (upstreamPricingSource.value === 'aistartlab_config') return t('admin.xiaoVideo.pricingSourceAIStartLab')
  if (upstreamModelSpecs.value.some((spec) => spec.upstream_cost !== undefined)) {
    return t('admin.xiaoVideo.pricingSourceModelList')
  }
  return t('admin.xiaoVideo.pricingSourceNone')
})
const pricingNoteLabel = computed(() => {
  if (upstreamPricingNote.value === 'aistartlab_config_unavailable') return t('admin.xiaoVideo.pricingNoteAIStartLabUnavailable')
  if (upstreamPricingNote.value === 'incomplete_pricing') return t('admin.xiaoVideo.pricingNoteIncomplete')
  return ''
})

function formSnapshot(): string {
  return JSON.stringify({
    form: {
      ...form,
      groupIds: [...form.groupIds].sort((a, b) => a - b)
    },
    mappings: mappings.value,
    pricing: pricing.value,
    capabilities: capabilities.value
  })
}

function setBaseline() {
  baseline.value = formSnapshot()
}

function errorMessage(error: unknown, fallback: string): string {
  if (error && typeof error === 'object' && 'message' in error && typeof error.message === 'string') {
    return error.message
  }
  return fallback
}

function editableStatus(account: Account): EditableStatus {
  if (account.status === 'active' || account.status === 'inactive' || account.status === 'error') {
    return account.status
  }
  return 'inactive'
}

function readMappings(value: unknown): XiaoVideoModelMapping[] {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return []
  return Object.entries(value as Record<string, unknown>).flatMap(([from, rawTo]) => {
    if (typeof rawTo !== 'string') return []
    return [{ from, to: rawTo }]
  })
}

function resetForm() {
  Object.assign(form, {
    name: '',
    notes: '',
    baseUrl: props.sample ? 'https://video.example.com/v1' : AISTARTLAB_BASE_URL,
    apiKey: '',
    concurrency: 1,
    priority: 0,
    referenceMultiplier: '',
    status: 'active' as EditableStatus,
    groupIds: [] as number[]
  })
  mappings.value = []
  pricing.value = [createXiaoVideoPricingRule()]
  hasExistingApiKey.value = false
  resetUpstreamModelPicker()
  setBaseline()
}

function syncForm(account: Account) {
  const credentials = (account.credentials ?? {}) as Record<string, unknown>
  Object.assign(form, {
    name: account.name,
    notes: account.notes ?? '',
    baseUrl: typeof credentials.base_url === 'string' ? credentials.base_url : '',
    apiKey: '',
    concurrency: account.concurrency || 1,
    priority: account.priority ?? 0,
    referenceMultiplier: Number.isFinite(Number(credentials.reference_video_multiplier)) && Number(credentials.reference_video_multiplier) >= 1
      ? Number(credentials.reference_video_multiplier) : '',
    status: editableStatus(account),
    groupIds: [...(account.group_ids ?? [])]
  })
  mappings.value = readMappings(credentials.model_mapping)
  pricing.value = readXiaoVideoPricing(credentials.video_pricing)
  hasExistingApiKey.value = account.credentials_status?.has_api_key ?? typeof credentials.api_key === 'string'
  resetUpstreamModelPicker()
  setBaseline()
}

function confirmDiscard(): boolean {
  return !isDirty.value || window.confirm(t('admin.xiaoVideo.discardChanges'))
}

function canLeave() {
  return !saving.value && confirmDiscard()
}
defineExpose({ canLeave })

function guardPriceLink(e: MouseEvent) {
  if (canLeave()) return
  e.preventDefault()
  e.stopPropagation()
}

function close() {
  if (!saving.value && confirmDiscard()) emit('close')
}

function restore() {
  if (!confirmDiscard()) return
  if (selectedAccount.value) syncForm(selectedAccount.value)
  else resetForm()
}

function toggleGroup(groupId: number, event: Event) {
  const checked = (event.target as HTMLInputElement).checked
  if (checked && !form.groupIds.includes(groupId)) {
    form.groupIds = [...form.groupIds, groupId]
  } else if (!checked) {
    form.groupIds = form.groupIds.filter((id) => id !== groupId)
  }
}

watch([() => form.baseUrl, () => form.apiKey], resetUpstreamModelPicker, { flush: 'sync' })

function resetUpstreamModelPicker() {
  catalogRequest++
  fetchingModels.value = false
  modelPickerOpen.value = false
  upstreamModels.value = []
  upstreamModelSpecs.value = []
  upstreamPricingSource.value = 'none'
  upstreamPricingNote.value = ''
  selectedUpstreamModels.value = []
  modelSearch.value = ''
}

function savedConnectionMatchesForm(): boolean {
  if (!selectedAccount.value) return false
  const credentials = (selectedAccount.value.credentials ?? {}) as Record<string, unknown>
  const savedBaseURL = typeof credentials.base_url === 'string' ? credentials.base_url.trim() : ''
  return savedBaseURL === form.baseUrl.trim() && !isLegacy.value
}

async function fetchUpstreamModels() {
  if (busy.value || fetchingModels.value || isLegacy.value || props.sample) return
  if (!validBaseUrl(form.baseUrl.trim())) {
    appStore.showError(t('admin.xiaoVideo.validation.baseUrlInvalid'))
    return
  }

  const apiKey = form.apiKey.trim()
  const canUseSavedCredentials = Boolean(selectedAccount.value && !apiKey && savedConnectionMatchesForm())
  if (!apiKey && !canUseSavedCredentials) {
    appStore.showError(t('admin.xiaoVideo.fetchModelsApiKeyRequired'))
    return
  }

  const request = ++catalogRequest
  fetchingModels.value = true
  try {
    const result = canUseSavedCredentials && selectedAccount.value
      ? await adminAPI.accounts.syncUpstreamModels(selectedAccount.value.id)
      : await adminAPI.accounts.syncUpstreamModelsPreview({
          platform: 'xiaoapi',
          type: 'apikey',
          base_url: form.baseUrl.trim(),
          api_key: apiKey,
          video_protocol: VIDEO_ACCOUNT_PROTOCOL
        })
    if (request !== catalogRequest || isLegacy.value || props.sample) return
    const models = [...new Set(result.models.map((model) => model.trim()).filter(Boolean))]
      .sort((left, right) => left.localeCompare(right))
    if (models.length === 0) {
      modelPickerOpen.value = false
      appStore.showInfo(t('admin.xiaoVideo.noUpstreamModels'))
      return
    }
    upstreamModels.value = models
    upstreamModelSpecs.value = (result.model_specs ?? []).filter((spec) =>
      typeof spec.id === 'string' && models.includes(spec.id.trim())
    )
    upstreamPricingSource.value = result.pricing_source ?? 'none'
    upstreamPricingNote.value = result.pricing_note ?? ''
    if (!mappingOnly.value) fillMissingMappedPricing()
    selectedUpstreamModels.value = models.filter(canImportUpstreamModel)
    modelSearch.value = ''
    modelPickerOpen.value = true
  } catch (error) {
    if (request === catalogRequest) appStore.showError(errorMessage(error, t('admin.xiaoVideo.fetchModelsFailed')))
  } finally {
    if (request === catalogRequest) fetchingModels.value = false
  }
}

function toggleUpstreamModel(model: string, event: Event) {
  const checked = (event.target as HTMLInputElement).checked
  if (checked && !selectedUpstreamModels.value.includes(model)) {
    selectedUpstreamModels.value = [...selectedUpstreamModels.value, model]
  } else if (!checked) {
    selectedUpstreamModels.value = selectedUpstreamModels.value.filter((item) => item !== model)
  }
}

function selectVisibleModels() {
  const selected = new Set(selectedUpstreamModels.value)
  filteredUpstreamModels.value.forEach((model) => {
    if (canImportUpstreamModel(model)) selected.add(model)
  })
  selectedUpstreamModels.value = [...selected]
}

function nextPublicModelName(upstreamModel: string, usedNames: Set<string>): string {
  let candidate = upstreamModel
  let suffix = 2
  while (usedNames.has(candidate)) {
    candidate = `${upstreamModel}-${suffix}`
    suffix += 1
  }
  usedNames.add(candidate)
  return candidate
}

function specBillingUnit(spec: UpstreamModelSpec): 'per_second' | 'per_request' | null {
  const unit = spec.cost_unit?.trim().toLowerCase()
  if (unit === 'second') return 'per_second'
  if (unit === 'request') return 'per_request'
  return null
}

function internalUnitCost(spec: UpstreamModelSpec): number | null {
  const rawCost = spec.upstream_cost
  if (typeof rawCost !== 'number' || !Number.isFinite(rawCost) || rawCost < 0 || !specBillingUnit(spec)) return null

  const currency = spec.cost_currency?.trim().toUpperCase()
  if (currency === 'USD') return rawCost
  if (currency === 'CREDITS' && upstreamPricingSource.value === 'aistartlab_config') return rawCost / 100
  return null
}

function formatSpecCost(spec: UpstreamModelSpec): string {
  if (typeof spec.upstream_cost !== 'number' || !Number.isFinite(spec.upstream_cost) || spec.upstream_cost < 0) return ''
  const resolution = spec.resolution?.trim()
  const currency = spec.cost_currency?.trim().toUpperCase()
  const unit = spec.cost_unit?.trim().toLowerCase()
  const amount = spec.upstream_cost
  const value = currency === 'USD'
    ? `$${amount}`
    : currency === 'CREDITS'
      ? `${amount} ${t('admin.xiaoVideo.credits')}`
      : `${amount} ${currency || t('admin.xiaoVideo.unknownCurrency')}`
  const suffix = unit === 'second'
    ? t('admin.xiaoVideo.perSecondSuffix')
    : unit === 'request'
      ? t('admin.xiaoVideo.perRequestSuffix')
      : unit ? `/${unit}` : ''
  const internalCost = internalUnitCost(spec)
  const converted = internalCost === null || currency === 'USD'
    ? ''
    : t('admin.xiaoVideo.internalCostEquivalent', {
        price: String(internalCost),
        unit: specBillingUnit(spec) === 'per_request'
          ? t('admin.xiaoVideo.perRequestSuffix')
          : t('admin.xiaoVideo.perSecondSuffix')
      })
  return [resolution, `${value}${suffix}`, converted].filter(Boolean).join(' · ')
}

function effectiveModelSpecs(model: string): UpstreamModelSpec[] {
  const specs = specsByModel.value.get(model) ?? []
  const detailed = specs.filter((spec) =>
    Boolean(spec.resolution?.trim()) || Number.isFinite(Number(spec.upstream_cost))
  )
  return detailed.length > 0 ? detailed : specs
}

function modelCostSummary(model: string): string {
  const summaries = effectiveModelSpecs(model).map(formatSpecCost).filter(Boolean)
  return summaries.length > 0 ? summaries.join(' / ') : t('admin.xiaoVideo.costUnavailable')
}

function pricingSpecsForImport(model: string): UpstreamModelSpec[] {
  const specs = effectiveModelSpecs(model)
  const byResolution = new Map<string, UpstreamModelSpec>()
  for (const spec of specs) {
    const resolution = spec.resolution?.trim()
    if (!resolution || byResolution.has(resolution) || internalUnitCost(spec) === null) continue
    const duration = Number(spec.default_duration)
    if (Number.isInteger(duration) && duration > 0 && duration <= 3600) byResolution.set(resolution, spec)
  }
  return [...byResolution.values()]
}

function mappedPublicModels(upstreamModel: string): string[] {
  return mappings.value.flatMap((mapping) => {
    const publicModel = mapping.from.trim()
    return publicModel && mapping.to.trim() === upstreamModel ? [publicModel] : []
  })
}

function canImportUpstreamModel(upstreamModel: string): boolean {
  if (props.pricingOnly) return false
  const publicModels = mappedPublicModels(upstreamModel)
  if (publicModels.length === 0) return true
  if (mappingOnly.value) return false
  const specs = pricingSpecsForImport(upstreamModel)
  if (specs.length === 0) return false
  return publicModels.some((publicModel) => specs.some((spec) => {
    const resolution = spec.resolution?.trim()
    return !pricing.value.some((rule) => rule.model.trim() === publicModel && rule.resolution.trim() === resolution)
  }))
}

function addMissingSpecifications(publicModel: string, specs: UpstreamModelSpec[]) {
  const explicitDefaultIndex = specs.findIndex((spec) => spec.default_resolution === true)
  let hasDefault = pricing.value.some((rule) => rule.model.trim() === publicModel && rule.default_resolution)

  for (const [index, spec] of specs.entries()) {
    const resolution = spec.resolution?.trim()
    if (!resolution) continue
    const existing = pricing.value.find((rule) =>
      rule.model.trim() === publicModel && rule.resolution.trim() === resolution
    )
    if (existing) continue
    const cost = internalUnitCost(spec)
    if (cost === null) continue
    const preferredDefault = explicitDefaultIndex >= 0 ? index === explicitDefaultIndex : index === 0
    let rule = pricing.value.find(isEmptyVideoRule)
    if (!rule) {
      rule = createXiaoVideoPricingRule()
      pricing.value.push(rule)
    }
    rule.model = publicModel
    rule.resolution = resolution
    rule.billing_unit = specBillingUnit(spec) === 'per_request' ? 'per_request' : undefined
    rule.cost_per_unit = cost
    rule.default_duration = Number(spec.default_duration)
    rule.default_resolution = !hasDefault && preferredDefault
    if (rule.default_resolution) hasDefault = true
  }
}

function fillMissingMappedPricing() {
  // Existing rows already have a duration. Match the quote by model, resolution and unit.
  const targets = new Map(mappings.value.map(m => [m.from.trim(), m.to.trim()]))
  const prefixes = [...targets.keys()].filter(id => id.endsWith('*')).map(id => id.slice(0, -1))
  for (const rule of pricing.value) {
    if (rule.cost_per_unit != null && rule.cost_per_unit !== '') continue
    const id = rule.model.trim()
    if (!id || (!targets.has(id) && prefixes.some(prefix => id.startsWith(prefix)))) continue
    const specs = specsByModel.value.get(targets.get(id) ?? id) ?? []
    for (const spec of specs) {
      if (!spec.resolution?.trim() || spec.resolution.trim() !== rule.resolution.trim() ||
          specBillingUnit(spec) !== normalizeBillingUnit(rule.billing_unit)) continue
      const cost = internalUnitCost(spec)
      if (cost === null) continue
      rule.cost_per_unit = cost
      break
    }
  }
  for (const [publicModel, upstreamModel] of targets) {
    if (!publicModel || publicModel.endsWith('*')) continue
    addMissingSpecifications(publicModel, pricingSpecsForImport(upstreamModel))
  }
}

function importSelectedModels() {
  const selected = selectedUpstreamModels.value.filter(canImportUpstreamModel)
  if (selected.length === 0) {
    appStore.showInfo(t('admin.xiaoVideo.noModelsToImport'))
    return
  }

  const usedPublicNames = new Set(mappings.value.map((mapping) => mapping.from.trim()).filter(Boolean))
  let added = 0
  let withoutPricing = 0
  for (const upstreamModel of selected) {
    let publicModels = mappedPublicModels(upstreamModel)
    if (publicModels.length === 0) {
      const publicModel = nextPublicModelName(upstreamModel, usedPublicNames)
      mappings.value.push({ from: publicModel, to: upstreamModel })
      publicModels = [publicModel]
    }
    added += 1
    if (mappingOnly.value) continue
    const specs = pricingSpecsForImport(upstreamModel)
    if (specs.length === 0) {
      withoutPricing += 1
      continue
    }
    publicModels.forEach((publicModel) => addMissingSpecifications(publicModel, specs))
  }

  selectedUpstreamModels.value = []
  modelPickerOpen.value = false
  appStore.showSuccess(t('admin.xiaoVideo.modelsImported', { count: added }))
  if (withoutPricing > 0) {
    appStore.showInfo(t('admin.xiaoVideo.importedWithoutPricing', { count: withoutPricing }))
  }
}

function validBaseUrl(value: string): boolean {
  try {
    const url = new URL(value)
    return (url.protocol === 'http:' || url.protocol === 'https:') && !url.username && !url.password && !url.search && !url.hash
  } catch {
    return false
  }
}

function validateMappings(): string | null {
  const seen = new Set<string>()
  for (const mapping of mappings.value) {
    const from = mapping.from.trim()
    const to = mapping.to.trim()
    if (!from || !to) return 'required'
    if (!isValidWildcardPattern(from)) return 'wildcard'
    if (to.includes('*')) return 'targetWildcard'
    if (seen.has(from)) return 'duplicate'
    seen.add(from)
  }
  return null
}

function buildMappings(): Record<string, string> | null {
  const value: Record<string, string> = Object.create(null)
  for (const mapping of mappings.value) {
    value[mapping.from.trim()] = mapping.to.trim()
  }
  return Object.keys(value).length > 0 ? value : null
}

function validateForm(): boolean {
  if (!mappingOnly.value) {
    if (form.referenceMultiplier !== '' && (!Number.isFinite(form.referenceMultiplier) || form.referenceMultiplier < 1)) {
      appStore.showError(label('badReference'))
      return false
    }
    const pricingError = validateXiaoVideoPricing(pricing.value)
    if (pricingError) {
      appStore.showError(t(`admin.xiaoVideo.validation.spec.${pricingError}`))
      return false
    }
    if (props.pricingOnly) return true
  }
  if (!form.name.trim()) {
    appStore.showError(t('admin.xiaoVideo.validation.nameRequired'))
    return false
  }
  if (!validBaseUrl(form.baseUrl.trim())) {
    appStore.showError(t('admin.xiaoVideo.validation.baseUrlInvalid'))
    return false
  }
  if (!Number.isInteger(form.concurrency) || form.concurrency < 1 || form.concurrency > 10000) {
    appStore.showError(t('admin.xiaoVideo.validation.concurrencyInvalid'))
    return false
  }
  if (!Number.isSafeInteger(form.priority)) {
    appStore.showError(label('priorityInvalid'))
    return false
  }
  if (!props.sample && !form.apiKey.trim() && !hasExistingApiKey.value) {
    appStore.showError(t('admin.xiaoVideo.validation.apiKeyRequired'))
    return false
  }
  const mappingError = validateMappings()
  if (mappingError) {
    appStore.showError(t(`admin.xiaoVideo.validation.mapping.${mappingError}`))
    return false
  }
  return true
}

function buildCredentials(): Record<string, unknown> | undefined {
  const currentCredentials = (selectedAccount.value?.credentials ?? {}) as Record<string, unknown>
  const mappingsChanged = JSON.stringify(readMappings(currentCredentials.model_mapping)) !== JSON.stringify(mappings.value)
  const connectionChanged = !savedConnectionMatchesForm() || !!form.apiKey.trim()
  // PUT replaces the credentials document. An unrelated edit must never rewrite legacy pricing.
  if (mappingOnly.value && !mappingsChanged && !connectionChanged) return
  const credentials = { ...currentCredentials }
  delete credentials.api_key
  if (isCreating.value) credentials.video_protocol = VIDEO_ACCOUNT_PROTOCOL
  if (!props.pricingOnly && connectionChanged) {
    credentials.base_url = form.baseUrl.trim()
    if (!props.sample && form.apiKey.trim()) credentials.api_key = form.apiKey.trim()
  }
  if (!props.pricingOnly && mappingsChanged) {
    const mapping = buildMappings()
    if (mapping) credentials.model_mapping = mapping
    else delete credentials.model_mapping
  }
  if (!mappingOnly.value) {
    credentials.video_pricing = normalizeXiaoVideoPricing(pricing.value)
    if (form.referenceMultiplier !== '') credentials.reference_video_multiplier = form.referenceMultiplier
    else delete credentials.reference_video_multiplier
  }
  if (upstreamModelSpecs.value.length || mappingsChanged) {
    if (Object.keys(capabilities.value).length) credentials.video_capabilities = capabilities.value
    else delete credentials.video_capabilities
  }
  return credentials
}

async function save() {
  if (isLegacy.value || busy.value || fetchingModels.value) return
  if (!validateForm()) return
  saving.value = true
  try {
    const credentials = buildCredentials()
    const changes = {
      name: form.name.trim(),
      notes: form.notes.trim() || null,
      type: 'apikey' as const,
      concurrency: form.concurrency,
      priority: form.priority,
      group_ids: [...form.groupIds]
    }
    const update = {
      ...(props.pricingOnly ? {} : { ...changes, status: form.status }),
      ...(credentials ? { credentials } : {})
    }
    if (props.sample) {
      emit('sampleSave', selectedAccount.value, update)
      return
    }
    const creating = isCreating.value
    const current = selectedAccount.value
    if (current) {
      if (credentials) {
        const latest = await adminAPI.accounts.getById(current.id)
        if (latest.id !== current.id || latest.platform !== current.platform ||
            JSON.stringify(latest.credentials) !== JSON.stringify(current.credentials)) {
          appStore.showError(zh.value ? '账号配置或报价已变化，请重新打开后核对再保存。' : 'Account settings or prices changed. Reopen and review before saving.')
          return
        }
      }
      await adminAPI.accounts.update(current.id, update)
    } else if (credentials) {
      const saved = await adminAPI.accounts.create({
        ...changes, credentials, platform: 'xiaoapi', upstream_billing_probe_enabled: false
      })
      // A failed status update must not cause another create on retry.
      if (form.status !== 'active') {
        try {
          await adminAPI.accounts.update(saved.id, { status: form.status })
        } catch {
          selectedAccount.value = saved
          hasExistingApiKey.value = true
          form.apiKey = ''
          appStore.showError(label('inactiveCreate'))
          emit('reload')
          return
        }
      }
    }
    appStore.showSuccess(label(creating ? 'created' : 'updated'))
    emit('saved', creating)
  } catch (error) {
    appStore.showError(errorMessage(error, t('admin.xiaoVideo.saveFailed')))
  } finally {
    saving.value = false
  }
}

if (props.account) syncForm(props.account)
else resetForm()

onBeforeUnmount(() => { catalogRequest++ })
</script>

<style scoped>
.video-admin { font-family: Inter, 'Segoe UI', 'PingFang SC', 'Microsoft YaHei', sans-serif; color: var(--adm-text); font-size: 13px; min-width: 0; container-type: inline-size }
.video-admin form, .config-grid { display: grid; gap: 14px; min-width: 0; grid-template-columns: minmax(0, 1fr) }
.video-admin fieldset { min-width: 0; margin: 0; padding: 0 }
.video-admin .config-grid { grid-template-columns: minmax(0, 1.85fr) minmax(345px, 1fr) }
.actions, .title-line, .text-action, .connection-fields label > span, .group-list, .group-list label, .save-state {
  display: flex; gap: 8px; align-items: center; flex-wrap: wrap
}
.protocol { color: var(--adm-accent); background: var(--adm-selected); border-radius: 5px; padding: 3px 8px; font-size: 12px }
.tariff-setting { display:flex;align-items:center;flex-wrap:wrap;gap:10px;padding:14px 18px 0;font-size:12px;color:var(--adm-muted) }
.tariff-setting label { display:flex;align-items:center;flex-wrap:wrap;gap:8px;color:var(--adm-text) }
.tariff-setting input { width:134px }
.quiet, .save-state, .endpoint span { color: var(--adm-muted); font-size: 12px }
.push-right { margin-left: auto }
.block-panel { min-width: 0; background: var(--adm-surface); border: 1px solid var(--adm-line); border-radius: 11px }
.title-line { padding: 12px 18px; min-height: 52px; border-bottom: 1px solid var(--adm-line) }
.title-line h2, .title-line h3 { font-size: 14px; font-weight: 600 }
.connection-fields { display: grid; grid-template-columns: repeat(4,minmax(0,1fr)); gap: 14px 12px; padding: 16px 18px 18px }
.connection-fields label { display: grid; gap: 6px; min-width: 0; font-size: 12px }
.connection-fields .input { width: 100%; min-width: 0; padding-inline: 10px }
.connection-fields .double { grid-column: span 2 }
.connection-fields label > span { gap: 4px; cursor: help }
.connection-fields label svg { color: var(--adm-muted) }
.connection-fields .warning { grid-column: 1 / -1 }
.priority-help { grid-column: 1 / -1; font-size: 12px; color: var(--adm-muted); line-height: 1.55 }
.text-action { color: var(--adm-accent); font-size: 12px; gap: 4px }
.text-action:hover { text-decoration: underline }
.access { display: flex; flex-direction: column }
.groups { padding: 14px 18px; flex: 1 }
.group-list { gap: 6px; max-height: 120px; overflow-y: auto }
.group-list label { padding: 4px 8px; gap: 6px; background: var(--adm-raised); border-radius: 6px; cursor: pointer; font-size: 12px; overflow-wrap: anywhere }
.group-list input { width: 14px; height: 14px; border-radius: 4px }
.group-list label.chosen { background: var(--adm-selected); color: var(--adm-accent) }
.groups p { margin-top: 7px }
.public-api { margin: 0 18px; border-top: 1px solid var(--adm-line); padding: 10px 0 12px }
.public-api .title-line { border: 0; padding: 0; min-height: 24px; margin-bottom: 6px }
.endpoint { display: grid; gap: 6px; align-items: baseline; grid-template-columns: 36px minmax(0,1fr) auto; line-height: 24px }
.endpoint code, .endpoint b { font-family: ui-monospace, Consolas, monospace; font-size: 12px; overflow-wrap: anywhere }
.endpoint b { color: var(--adm-accent); font-size: 11px }
.endpoint .post { color: #16a181 }
.catalog { padding: 12px; margin: 14px 18px 2px; background: var(--adm-raised); border-radius: 7px }
.catalog .title-line { padding: 0; border: 0; min-height: 22px }
.catalog-tools { padding: 10px 0; gap: 14px }
.catalog-tools > input { width: min(265px, 100%) }
.catalog-list { max-height: 300px; overflow: auto; background: var(--adm-surface); border-radius: 6px; margin: 12px 0 }
.catalog-list label { display: grid; grid-template-columns: 16px 1fr 2fr 70px; gap: 12px; align-items: center; padding: 10px; font-size: 12px; overflow-wrap: anywhere }
.catalog-list label + label { border-top: 1px solid var(--adm-line) }
.catalog-list label:hover { background: var(--adm-hover) }
.catalog-list.quotes label { grid-template-columns: minmax(0,1fr) minmax(0,2fr) 70px }
.catalog-list small { display: block; color: var(--adm-muted) }
.warning { font-size: 12px; color: #cd7f20; border-radius: 6px; background: #efa73f14; padding: 8px 12px }
.save-bar { width: 100%; font-size: 13px }
.example-note { color: var(--adm-accent); display: flex; align-items: center; gap: 6px; font-size: 12px }
.title-line > svg { color: var(--adm-accent) }
.save-state::before { content: ''; width: 6px; height: 6px; border-radius: 50%; background: var(--adm-muted) }
.save-state.changed::before { background: #e3a437 }
@container (max-width: 960px) {
  .video-admin .config-grid { grid-template-columns: minmax(0,1fr) }
  .access { display: grid; grid-template-columns: minmax(0,1fr) minmax(325px,1fr); grid-template-rows: auto 1fr }
  .public-api { grid-column: 2; grid-row: 1 / span 2; border: none; padding-left: 18px; margin-left: 0; border-left: 1px solid var(--adm-line) }
  .catalog-list label { grid-template-columns: 16px minmax(0, 1fr); gap: 6px }
  .catalog-list label span { grid-column: 2 }
}
@container (max-width: 675px) {
  .access { display: flex }
  .public-api { margin: 0 12px; padding-left: 0; border: 0; border-top: 1px solid var(--adm-line) }
  .connection-fields { grid-template-columns: repeat(2,minmax(0,1fr)); padding: 12px }
  .groups, .title-line { padding: 12px }
  .catalog { margin-inline: 12px }
}
@container (max-width: 440px) {
  .pricing > .title-line .quiet { display: none }
  .endpoint code { font-size: 11px }
}
@media (max-width: 675px) {
  .save-state, .save-bar .quiet { display: none }
  .save-bar { gap: 4px }
  .save-bar .btn { padding-inline: 8px }
}
</style>
