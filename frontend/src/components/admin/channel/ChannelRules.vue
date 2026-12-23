<template>
  <div class="pc-panel">
    <form id="price-rules-form" class="pc-body" @submit.prevent="review">
      <div class="pc-line">
        <span class="pc-chip">{{ channel.name }} · {{ platformDisplayName(platform) }}</span>
        <span class="pc-muted">{{ sectionGroups || '尚未关联分组' }}</span>
        <span class="pc-muted pc-push">Token 单价按百万填写，按次与图片按单次填写</span>
      </div>
      <fieldset v-for="(section, sIdx) of form.platforms" :key="section.platform" :disabled="saving || !!pending" class="min-w-0 space-y-4">
      <!-- Model Pricing -->
      <div>
        <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
          <label class="text-sm font-semibold">{{ t('admin.channels.form.modelPricing', 'Model Pricing') }}</label>
          <div class="flex flex-wrap items-center gap-3">
            <button v-if="section.platform !== 'xiaoapi'" type="button" :disabled="!!syncingPlatform"
              class="text-xs font-medium text-primary-600 dark:text-primary-400" data-testid="platform-domestic-price"
              @click="startOnline = false; quickIndex = sIdx">{{ quickLabel }}</button>
            <button
              v-if="supportsPricingModelSync(section.platform)"
              type="button"
              @click="syncLatestModels(sIdx)"
              :disabled="!!syncingPlatform"
              class="text-xs text-gray-500 hover:text-primary-600 disabled:opacity-50"
            >
              {{ syncingPlatform === section.platform ? t('admin.channels.form.syncingModels') : t('admin.channels.form.syncLatestModels') }}
            </button>
            <button type="button" @click="addPricingEntry(sIdx)" class="pc-btn">
              + {{ t('common.add', 'Add') }}
            </button>
          </div>
        </div>
        <p v-for="risk in sectionRisks(section)" :key="risk.name" class="my-2 text-xs text-amber-700 dark:text-amber-300">
          {{ risk.name }} ·
          <template v-if="risk.shadowed.length">{{ english ? 'Group prices take precedence for' : '以下模型优先使用分组价格' }} {{ risk.shadowed.join('、') }} </template>
          <template v-if="risk.peak">{{ english ? 'Group peak multiplier also applies during overlaps' : '时段重叠时还会叠加分组高峰倍率' }} ×{{ risk.peak }}</template>
        </p>
        <div
          v-if="section.model_pricing.length === 0"
          class="rounded border border-dashed border-gray-300 p-2 text-center text-xs text-gray-400 dark:border-dark-500"
        >
          {{ t('admin.channels.form.noPricingRules', 'No pricing rules yet. Click "Add" to create one.') }}
        </div>
        <div v-else class="space-y-2">
          <PricingEntryCard v-for="(entry, idx) in section.model_pricing" :key="(entry.sourceIndex ?? 'new') + '-' + idx"
            :linked-price="managed(entry)"
            :entry="entry"
            :platform="section.platform"
            enable-time-pricing
            enable-tier-multipliers
            @update="updatePricingEntry(sIdx, idx, $event)"
            @remove="removePricingEntry(sIdx, idx)"
          />
        </div>
      </div>

      <div class="border-t border-gray-200 pt-4 dark:border-dark-700">
        <div class="flex items-center justify-between">
          <div>
            <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.channels.form.applyPricingToAccountStats') }}
            </label>
            <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.channels.form.applyPricingToAccountStatsDesc') }}
            </p>
          </div>
          <Toggle
            :modelValue="form.apply_pricing_to_account_stats"
            @update:modelValue="form.apply_pricing_to_account_stats = $event"
          />
        </div>
      </div>
      <!-- Account Stats Pricing Rules (per-platform, always visible) -->
      <div class="mt-4 border-t border-gray-200 pt-4 dark:border-dark-700 space-y-3">
        <div class="flex items-center justify-between">
          <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.channels.form.accountStatsPricingRules') }}
          </h4>
          <button
            type="button"
            @click="addAccountStatsRule(sIdx)"
            class="pc-btn"
          >
            + {{ t('admin.channels.form.addRule') }}
          </button>
        </div>

        <!-- Filter rules for this platform's groups -->
        <p
          v-if="section.account_stats_pricing_rules.length === 0"
          class="text-xs italic text-gray-400 dark:text-gray-500"
        >
          {{ t('admin.channels.form.noRulesConfigured') }}
        </p>

        <div
          v-for="(rule, ruleIndex) in section.account_stats_pricing_rules"
          :key="ruleIndex"
          class="space-y-3 rounded-lg border border-gray-200 p-4 dark:border-dark-600"
        >
          <p v-if="isLinkedRule(rule)" class="pc-muted">
            {{ rule.pricing.flatMap(p => p.models).join('、') }} · 模型价格中的采购规则
            <span v-if="rule.group_ids.length"> · {{ rule.group_ids.map(getGroupNameById).join('、') }}</span>
            <span v-if="rule.account_ids.length"> · {{ rule.account_ids.map(getRuleAccountLabel).join('、') }}</span>
          </p>
          <template v-else>
          <div class="flex items-center justify-between">
            <input
              v-model="rule.name"
              :placeholder="t('admin.channels.form.ruleName')"
              class="bg-transparent text-sm font-medium text-gray-700 placeholder-gray-400 outline-none dark:text-gray-300"
            />
            <button type="button" @click="removeAccountStatsRule(sIdx, ruleIndex)" class="text-xs text-red-500 hover:text-red-700">
              {{ t('common.delete') }}
            </button>
          </div>

          <div>
            <label class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.channels.form.ruleGroups') }}</label>
            <div class="mt-1 flex flex-wrap gap-1">
              <label
                v-for="gid in new Set([...section.group_ids, ...rule.group_ids])"
                :key="gid"
                class="inline-flex cursor-pointer items-center gap-1 rounded-md border px-2 py-1 text-xs transition-colors"
                :class="rule.group_ids.includes(gid)
                  ? 'border-primary-300 bg-primary-50 dark:border-primary-700 dark:bg-primary-900/20'
                  : 'border-gray-200 hover:bg-gray-50 dark:border-dark-600 dark:hover:bg-dark-700'"
              >
                <input type="checkbox" :checked="rule.group_ids.includes(gid)" class="h-3 w-3 rounded border-gray-300 text-primary-600 focus:ring-primary-500" @change="rule.group_ids.includes(gid) ? rule.group_ids.splice(rule.group_ids.indexOf(gid), 1) : rule.group_ids.push(gid)" />
                <span :class="['font-medium', platformTextClass(section.platform)]">{{ getGroupNameById(gid) }}</span>
              </label>
            </div>
            <p v-if="!section.group_ids.length && !rule.group_ids.length" class="mt-1 text-xs text-gray-400">
              {{ t('admin.channels.form.noGroupsInChannel') }}
            </p>
          </div>

          <div>
            <label class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.channels.form.ruleAccounts') }}</label>
            <!-- Selected account chips -->
            <div class="mt-1 flex flex-wrap gap-1">
              <span
                v-for="accountId in rule.account_ids"
                :key="accountId"
                class="inline-flex items-center gap-1 rounded-md border border-primary-300 bg-primary-50 px-2 py-0.5 text-xs dark:border-primary-700 dark:bg-primary-900/20"
              >
                <span :class="['font-medium', platformTextClass(section.platform)]">{{ getRuleAccountLabel(accountId) }}</span>
                <button type="button" @click="removeRuleAccount(rule, accountId)" class="text-gray-400 hover:text-red-500">
                  <Icon name="x" size="xs" />
                </button>
              </span>
            </div>
            <!-- Account search input -->
            <div class="relative mt-1 rule-account-search-container">
              <input
                v-model="ruleAccountSearchKeyword[`${section.platform}-${ruleIndex}`]"
                type="text"
                class="input text-sm"
                :placeholder="t('admin.channels.form.searchAccountPlaceholder')"
                @input="onRuleAccountSearchInput(section.platform, ruleIndex)"
                @focus="onRuleAccountSearchFocus(section.platform, ruleIndex)"
              />
              <!-- Search results dropdown -->
              <div
                v-if="showRuleAccountDropdown[`${section.platform}-${ruleIndex}`] && (ruleAccountSearchResults[`${section.platform}-${ruleIndex}`]?.length ?? 0) > 0"
                class="absolute z-50 mt-1 max-h-48 w-full overflow-auto rounded-lg border bg-white shadow-lg dark:border-dark-600 dark:bg-dark-800"
              >
                <button
                  v-for="account in ruleAccountSearchResults[`${section.platform}-${ruleIndex}`]"
                  :key="account.id"
                  type="button"
                  @click="selectRuleAccount(rule, account, section.platform, ruleIndex)"
                  class="w-full px-3 py-2 text-left text-sm hover:bg-gray-100 dark:hover:bg-dark-700"
                  :class="{ 'opacity-50': rule.account_ids.includes(account.id) }"
                  :disabled="rule.account_ids.includes(account.id)"
                >
                  <span :class="platformTextClass(account.platform)">{{ account.name }}</span>
                  <span class="ml-2 text-xs text-gray-400">#{{ account.id }}</span>
                </button>
              </div>
            </div>
            <p class="mt-1 text-xs text-gray-400">
              {{ t('admin.channels.form.ruleAccountsHint') }}
            </p>
          </div>

          <div>
            <div class="mb-1 flex items-center justify-between">
              <label class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.channels.form.ruleModelPricing') }}</label>
              <button type="button" @click="addRulePricingEntry(sIdx, ruleIndex)" class="text-xs text-primary-600 hover:text-primary-700">
                + {{ t('common.add') }}
              </button>
            </div>
            <div v-if="rule.pricing.length === 0" class="rounded border border-dashed border-gray-300 p-2 text-center text-xs text-gray-400 dark:border-dark-500">
              {{ t('admin.channels.form.noPricingRules') }}
            </div>
            <div v-else class="space-y-2">
              <PricingEntryCard
                v-for="(entry, pIdx) in rule.pricing"
                :key="pIdx"
                :entry="entry"
                :platform="entry.rulePlatform || section.platform"
                enable-time-pricing
                @update="rule.pricing.splice(pIdx, 1, { ...entry, ...$event, rulePlatform: entry.rulePlatform })"
                @remove="removeRulePricingEntry(sIdx, ruleIndex, pIdx)"
              />
            </div>
          </div>
          </template>
        </div>
      </div>
      </fieldset>
      <div class="pc-line actions">
        <span class="pc-muted">{{ changed ? '草稿未保存' : '在此管理通配符、多模型、按次、图片、阶梯与独立采购规则' }}</span>
        <button type="button" class="pc-btn pc-push" :disabled="!changed || saving" @click="discard">放弃修改</button>
        <button type="submit" data-testid="rules-save" class="pc-btn primary" :disabled="!changed || saving || !!syncingPlatform">核对并保存</button>
      </div>
    </form>
    <DomesticPricingDialog v-if="quickSection" :channel="channel.name" :platform="quickSection.platform" :start-online="startOnline"
      :entries="quickSection.model_pricing" :groups="selectedPricingGroups(quickSection)"
      @close="quickIndex = -1" @apply="applyDomestic" />
    <ConfirmDialog :show="!!pending && !saving" :title="destructive ? '确认删除价格规则？' : '确认更新价格？'"
      :message="confirmation" :danger="destructive" :confirm-text="destructive ? '确认删除并保存' : '确认保存'"
      :cancel-text="t('common.cancel')" @cancel="pending = undefined" @confirm="save">
      <ul class="max-h-60 space-y-2 overflow-y-auto text-sm">
        <li v-for="(row, i) of reviewItems" :key="i" class="rounded-lg border border-gray-200 p-2 dark:border-dark-600">
          <strong class="break-all">{{ row.title }}</strong>
          <div v-for="(line, j) of row.changes" :key="j" class="mt-1 break-words text-xs text-gray-500 dark:text-gray-400">{{ line }}</div>
        </li>
      </ul>
    </ConfirmDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import { adminAPI } from '@/api/admin'
import type { PricingFormEntry } from '@/components/admin/channel/types'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import Toggle from '@/components/common/Toggle.vue'
import PricingEntryCard from '@/components/admin/channel/PricingEntryCard.vue'
import DomesticPricingDialog from '@/components/admin/channel/DomesticPricingDialog.vue'
import { groupConflicts } from '@/components/admin/channel/domesticPricing'
import { useKeyedDebouncedSearch } from '@/composables/useKeyedDebouncedSearch'

import type { Channel, UpdateChannelRequest } from '@/api/admin/channels'
import type { PriceAccount, PriceRecord } from '@/api/admin/priceCenter'
import type { AdminGroup } from '@/types'
import { createDefaultTimePricingForm, findModelConflict, isValidPositiveMultiplier, validateIntervals, validateReasoningEffortMultipliers, validateTimePricing } from './types'
import { createPriceSection, pricePatch, describeChanges, type PlatformSection, type FormPricingRule } from './channelRules'
import { platformTextClass } from '@/utils/platformColors'
import { supportsPricingModelSync, platformDisplayName } from '@/constants/platformCatalog'

const { t, locale } = useI18n()
const english = computed(() => locale?.value?.startsWith('en'))
const quickLabel = computed(() => english.value ? 'Domestic pricing' : '国产模型快配')
const appStore = useAppStore()

const props = defineProps<{
  channel: Channel
  groups: AdminGroup[]
  platform: string
  accounts?: PriceAccount[]
  plans?: PriceRecord[]
  quick?: boolean
  online?: boolean
}>()
const emit = defineEmits<{ saved: []; dirty: [value: boolean]; saving: [value: boolean] }>()
const allGroups = computed(() => props.groups)
const sectionGroups = computed(() => selectedPricingGroups(form.platforms[0]).map(g => g.name).join('、'))
const initial = () => ({
  platforms: [createPriceSection(props.channel, props.platform, props.groups)],
  apply_pricing_to_account_stats: !!props.channel.apply_pricing_to_account_stats
})
const form = reactive(initial())
const snapshot = JSON.stringify(form)
const changed = computed(() => JSON.stringify(form) !== snapshot)
watch(changed, value => emit('dirty', value), { flush: 'sync' })
const pending = shallowRef<UpdateChannelRequest>()
const reviewItems = shallowRef<ReturnType<typeof describeChanges>>([])
const saving = ref(false)
const confirmation = ref('')
const destructive = ref(false)
function isLinkedRule(rule: FormPricingRule) {
  if (rule.sourceIndex == null) return false
  const saved = props.channel.account_stats_pricing_rules[rule.sourceIndex]
  return /^价格中心·(账号|分组|全部)·.+ #[0-9a-f]{32}$/i.test(saved.name) &&
    saved.pricing?.length === 1 && saved.pricing[0].models?.length === 1
}
const managedModels = computed(() => new Set((props.plans || [])
  .filter(r => r.plan.platform === props.platform && !r.plan.cost_only)
  .map(r => r.plan.model.toLowerCase())))
const managed = (entry: PricingFormEntry) => entry.billing_mode === 'token' && entry.models.some(model => managedModels.value.has(model.trim().toLowerCase()))

function discard() {
  Object.assign(form, initial())
  pending.value = undefined
  ruleAccountSearchRunner.clearAll()
  clearAllRuleAccountSearchState()
}
const quickIndex = ref(-1)
const startOnline = ref(false)
const quickSection = computed(() => form.platforms[quickIndex.value])
function selectedPricingGroups(section: PlatformSection) {
  return allGroups.value.filter(g => section.group_ids.includes(g.id))
}
function sectionRisks(section: PlatformSection) {
  const models = section.model_pricing.filter(e => e.time_pricing.periods.length).flatMap(e => e.models)
  return models.length ? groupConflicts(selectedPricingGroups(section), models) : []
}

function sectionPricingEntries(section: PlatformSection): PricingFormEntry[] {
  return [...section.model_pricing, ...section.account_stats_pricing_rules.flatMap(rule => rule.pricing)]
}

function pricingEntryError(entry: PricingFormEntry): string | null {
  if (entry.billing_mode !== 'token' && entry.time_pricing?.periods.length) {
    return english.value ? 'Time pricing requires token billing.' : '分时定价仅支持按 Token 计费'
  }
  if (!isValidPositiveMultiplier(entry.fast_multiplier) ||
      !isValidPositiveMultiplier(entry.flex_multiplier) ||
      !isValidPositiveMultiplier(entry.ultrafast_multiplier)) {
    return t('admin.channels.form.multiplierPositive')
  }
  return validateReasoningEffortMultipliers(entry.reasoning_effort_multipliers, t) ||
    (entry.intervals?.length ? validateIntervals(entry.intervals, entry.billing_mode, t) : null) ||
    validateTimePricing(entry.time_pricing, t)
}

function applyDomestic(entries: PricingFormEntry[]) {
  const section = quickSection.value
  if (!section) return
  const locked = (rows: PricingFormEntry[]) => JSON.stringify(rows.filter(managed))
  if (locked(entries) !== locked(section.model_pricing)) {
    appStore.showError('包含已经关联报价的模型，请在「模型价格」中调整')
    return
  }
  section.model_pricing = entries
  quickIndex.value = -1
  appStore.showSuccess('已写入价格草稿，请核对并保存')
}

function addPricingEntry(sectionIdx: number) {
  form.platforms[sectionIdx].model_pricing.push({
    models: [],
    billing_mode: 'token',
    input_price: null,
    output_price: null,
    cache_write_price: null,
    cache_write_1h_price: null,
    cache_write_12h_price: null,
    cache_read_price: null,
    fast_multiplier: null,
    flex_multiplier: null,
    ultrafast_multiplier: null,
    reasoning_effort_multipliers: null,
    image_input_price: null,
    image_output_price: null,
    per_request_price: null,
    intervals: [],
    time_pricing: createDefaultTimePricingForm()
  })
}

const syncingPlatform = ref<string | null>(null)

async function syncLatestModels(sectionIdx: number) {
  const section = form.platforms[sectionIdx]
  if (!section || syncingPlatform.value || !supportsPricingModelSync(section.platform)) return
  const platform = section.platform
  syncingPlatform.value = platform
  try {
    const result = await adminAPI.channels.syncPricingModels(platform)
    // Collect all model names already present in this platform's pricing entries
    const existingModels = new Set<string>()
    for (const entry of section.model_pricing) {
      for (const m of entry.models) existingModels.add(m)
    }
    const newModels = result.models.filter(m => !existingModels.has(m))
    if (newModels.length === 0) {
      appStore.showSuccess(t('admin.channels.form.syncModelsAlreadyUpToDate'))
      return
    }
    // Add new models as a single new pricing entry (user fills in prices)
    section.model_pricing.push({
      models: newModels,
      billing_mode: 'token',
      input_price: null,
      output_price: null,
      cache_write_price: null,
      cache_write_1h_price: null,
      cache_write_12h_price: null,
      cache_read_price: null,
      fast_multiplier: null,
      flex_multiplier: null,
      ultrafast_multiplier: null,
      reasoning_effort_multipliers: null,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      intervals: [],
      time_pricing: createDefaultTimePricingForm()
    })
    appStore.showSuccess(t('admin.channels.form.syncModelsSuccess', { count: newModels.length }))
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.channels.form.syncModelsError')))
  } finally {
    syncingPlatform.value = null
  }
}

function updatePricingEntry(sectionIdx: number, idx: number, updated: PricingFormEntry) {
  const prices = form.platforms[sectionIdx].model_pricing
  prices.splice(idx, 1, { ...prices[idx], ...updated })
}

function removePricingEntry(sectionIdx: number, idx: number) {
  form.platforms[sectionIdx].model_pricing.splice(idx, 1)
}

// ── Account Stats Pricing helpers ──
function addAccountStatsRule(sectionIdx: number) {
  form.platforms[sectionIdx].account_stats_pricing_rules.push({
    name: '',
    group_ids: [],
    account_ids: [],
    pricing: []
  })
}

function addRulePricingEntry(sectionIdx: number, ruleIndex: number) {
  form.platforms[sectionIdx].account_stats_pricing_rules[ruleIndex].pricing.push({
    models: [],
    billing_mode: 'token',
    input_price: null,
    output_price: null,
    cache_write_price: null,
    cache_write_1h_price: null,
    cache_write_12h_price: null,
    cache_read_price: null,
    image_input_price: null,
    image_output_price: null,
    per_request_price: null,
    intervals: [],
    time_pricing: createDefaultTimePricingForm()
  })
}

function removeAccountStatsRule(sectionIdx: number, ruleIndex: number) {
  form.platforms[sectionIdx].account_stats_pricing_rules.splice(ruleIndex, 1)
  // Clear all search state since indices shift after removal
  ruleAccountSearchRunner.clearAll()
  clearAllRuleAccountSearchState()
}

function removeRulePricingEntry(sectionIdx: number, ruleIndex: number, pricingIndex: number) {
  form.platforms[sectionIdx].account_stats_pricing_rules[ruleIndex].pricing.splice(pricingIndex, 1)
}

function getGroupNameById(groupId: number): string {
  const group = allGroups.value.find(g => g.id === groupId)
  return group ? group.name : `#${groupId}`
}

// ── Account search for pricing rules ──
interface SimpleAccount { id: number; name: string; platform: string }

const ruleAccountSearchKeyword = ref<Record<string, string>>({})
const ruleAccountSearchResults = ref<Record<string, SimpleAccount[]>>({})
const showRuleAccountDropdown = ref<Record<string, boolean>>({})
// Cache: account ID → name, populated when search results are selected
const ruleAccountNameCache = ref<Record<number, string>>({})

const ruleAccountSearchRunner = useKeyedDebouncedSearch<SimpleAccount[]>({
  delay: 300,
  search: async (keyword, { key, signal }) => {
    const platform = key.slice(0, key.lastIndexOf('-'))
    const res = await adminAPI.accounts.list(1, 20, { platform, search: keyword }, { signal })
    return res.items.map(a => ({ id: a.id, name: a.name, platform: a.platform }))
  },
  onSuccess: (key, result) => { ruleAccountSearchResults.value[key] = result },
  onError: (key) => { ruleAccountSearchResults.value[key] = [] },
})

function onRuleAccountSearchInput(platform: string, ruleIndex: number) {
  const key = `${platform}-${ruleIndex}`
  showRuleAccountDropdown.value[key] = true
  ruleAccountSearchRunner.trigger(key, ruleAccountSearchKeyword.value[key] || '')
}

function onRuleAccountSearchFocus(platform: string, ruleIndex: number) {
  const key = `${platform}-${ruleIndex}`
  showRuleAccountDropdown.value[key] = true
  if (!ruleAccountSearchResults.value[key]?.length) {
    ruleAccountSearchRunner.trigger(key, ruleAccountSearchKeyword.value[key] || '')
  }
}

function selectRuleAccount(
  rule: { account_ids: number[] },
  account: SimpleAccount,
  platform: string,
  ruleIndex: number,
) {
  if (!rule.account_ids.includes(account.id)) {
    rule.account_ids.push(account.id)
    ruleAccountNameCache.value[account.id] = account.name
  }
  const key = `${platform}-${ruleIndex}`
  ruleAccountSearchKeyword.value[key] = ''
  showRuleAccountDropdown.value[key] = false
}

function removeRuleAccount(rule: { account_ids: number[] }, accountId: number) {
  const idx = rule.account_ids.indexOf(accountId)
  if (idx !== -1) rule.account_ids.splice(idx, 1)
}

function getRuleAccountLabel(accountId: number): string {
  const name = ruleAccountNameCache.value[accountId]
  return name ? `${name} #${accountId}` : `#${accountId}`
}

function handleRuleAccountClickOutside(event: MouseEvent) {
  const target = event.target as HTMLElement
  if (!target.closest('.rule-account-search-container')) {
    Object.keys(showRuleAccountDropdown.value).forEach(key => {
      showRuleAccountDropdown.value[key] = false
    })
  }
}

function clearAllRuleAccountSearchState() {
  ruleAccountSearchKeyword.value = {}
  ruleAccountSearchResults.value = {}
  showRuleAccountDropdown.value = {}
}
function review() {
  if (!changed.value || saving.value || pending.value) return
  const section = form.platforms[0]
  const patch = pricePatch(props.channel, props.groups, section, form.apply_pricing_to_account_stats)
  const fail = (message: string) => appStore.showError(message)
  if (!Object.keys(patch).length) {
    discard()
    return
  }
  const conflict = patch.model_pricing && findModelConflict(section.model_pricing.flatMap(entry => entry.models))
  if (conflict) return fail(t('admin.channels.modelConflict', { model1: conflict[0], model2: conflict[1] }))
  if (patch.account_stats_pricing_rules) {
    for (const [i, rule] of section.account_stats_pricing_rules.entries()) {
      if (!rule.group_ids.length && !rule.account_ids.length) return fail('采购规则 ' + (i + 1) + ' 需要至少一个分组或账号')
      if (!rule.pricing.length) return fail('采购规则 ' + (i + 1) + ' 缺少模型定价')
    }
  }
  const before = initial().platforms[0]
  const unchanged = new Set(sectionPricingEntries(before).map(entry => JSON.stringify(entry)))
  for (const entry of sectionPricingEntries(section)) {
    if (unchanged.has(JSON.stringify(entry))) continue
    if (!entry.models.length || entry.models.some(model => !model.trim())) {
      return fail(t('admin.channels.emptyModelsInPricing', { platform: platformDisplayName(props.platform) }))
    }
    if (entry.billing_mode !== 'token' &&
      (entry.per_request_price == null || entry.per_request_price === '') && !entry.intervals?.length) {
      return fail(t('admin.channels.form.perRequestPriceRequired'))
    }
    const error = pricingEntryError(entry)
    if (error) return fail(entry.models.join(', ') + ' · ' + error)
  }
  const currentModels = new Set(section.model_pricing.flatMap(p => p.models))
  const removedSales = before.model_pricing.flatMap(p => p.models).filter(model => !currentModels.has(model))
  const removedRules = before.account_stats_pricing_rules.filter(old => !section.account_stats_pricing_rules.some(rule => rule.sourceIndex === old.sourceIndex))
  const removedNested = before.account_stats_pricing_rules.some(old => {
    const current = section.account_stats_pricing_rules.find(rule => old.sourceIndex === rule.sourceIndex)
    return current && old.pricing.some(entry => !current.pricing.some(e => e.sourceIndex === entry.sourceIndex))
  })
  destructive.value = !!(removedRules.length || removedSales.length || removedNested || patch.clear_model_pricing || patch.clear_account_stats_pricing_rules)
  confirmation.value = [
    props.channel.name + ' · ' + platformDisplayName(props.platform),
    patch.model_pricing && '售价规则 ' + before.model_pricing.length + ' → ' + section.model_pricing.length + ' 条',
    patch.account_stats_pricing_rules && '采购规则 ' + before.account_stats_pricing_rules.length + ' → ' + section.account_stats_pricing_rules.length + ' 条',
    patch.apply_pricing_to_account_stats != null && '整个渠道的账号统计改为' + (form.apply_pricing_to_account_stats ? '应用渠道价格' : '不应用渠道价格'),
    removedSales.length && '移除 ' + removedSales.slice(0, 8).join('、') + (removedSales.length > 8 ? ' 等' : ''),
    removedNested && '将移除采购规则中的定价项',
    patch.clear_model_pricing && '将清空该渠道的全部模型售价',
    patch.clear_account_stats_pricing_rules && '将清空该渠道的全部独立采购规则',
    '保存后立即生效。高级规则不支持在调价记录中回滚。'
  ].filter(Boolean).join('。')
  reviewItems.value = describeChanges(before, section)
  pending.value = JSON.parse(JSON.stringify(patch))
}

async function save() {
  if (saving.value || !pending.value) return
  saving.value = true
  emit('saving', true)
  try {
    await adminAPI.channels.update(props.channel.id, pending.value)
    appStore.showSuccess('价格规则已更新')
    emit('dirty', false)
    emit('saved')
  } catch (e) {
    appStore.showError(extractApiErrorMessage(e, '价格规则保存失败，请重新核对渠道版本'))
  } finally {
    pending.value = undefined
    saving.value = false
    emit('saving', false)
  }
}

onMounted(() => {
  for (const account of props.accounts || []) ruleAccountNameCache.value[account.id] = account.name
  if (props.quick) {
    startOnline.value = !!props.online
    quickIndex.value = 0
  }
  document.addEventListener('click', handleRuleAccountClickOutside)
})
onUnmounted(() => {
  document.removeEventListener('click', handleRuleAccountClickOutside)
  ruleAccountSearchRunner.clearAll()
})
</script>

<style scoped>
.actions { position: sticky; bottom: 0; z-index: 2; background: var(--adm-surface); border-top: 1px solid var(--adm-line); padding: 12px 0 }
fieldset { margin: 0; padding: 0; border: 0 }
@media (max-width: 600px) {
  .actions .pc-muted { width: 100% }
}
</style>
