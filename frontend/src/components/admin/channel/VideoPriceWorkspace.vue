<template>
  <section class="video-accounts">
      <div v-if="localPreview" class="preview-switch">
        <div class="modes">
          <button type="button" :aria-pressed="!sample" :disabled="locked || loading" data-testid="video-live" @click="setMode(false)">{{ label('realMode') }}</button>
          <button type="button" :aria-pressed="sample" :disabled="locked || loading" data-testid="video-sample" @click="setMode(true)">{{ label('sampleMode') }}</button>
        </div>
        <span v-if="sample" class="example-warning"><Icon name="infoCircle" size="sm" />{{ label('sampleListHint') }}</span>
        <a v-if="sample && previewId" class="btn btn-secondary preview-link" target="_blank" rel="noopener"
          :href="'/videos?tab=generate&sample=1&preview=' + previewId" data-testid="preview-studio">
          <Icon name="play" size="sm"/>{{ label('previewStudio') }}
        </a>
      </div>
      <nav v-if="!accountsOnly" class="channel-tabs" :aria-label="zh ? '视频价格' : 'Video pricing'">
        <button v-for="item in tabs" :key="item.id" :data-testid="'video-tab-' + item.id" :aria-current="tab === item.id ? 'page' : undefined"
          type="button" :disabled="locked || switching" @click="switchTab(item.id)">{{ item.name }}</button>
        <RouterLink class="link config-link" :to="{ path: '/admin/xiao-video', query: sampleParams }">
          <Icon name="server" size="sm"/>{{ zh ? '视频账号配置' : 'Video accounts' }}
        </RouterLink>
      </nav>
      <VideoTariffPanel v-if="tab === 'tariffs' && initialized" ref="tariffPanel" :key="String(sample)"
        v-model:samples="sampleTariffs" :sample="sample" :accounts="sample ? sampleAccounts : accounts"
        :discovery-failed="failed" :discovering="loading" @refresh="loadPage" />
      <VideoRoutingPreview v-else-if="sample && tab === 'routing' && VideoRoutingPreview" :accounts="sampleAccounts"
        :groups="sampleGroups" :tariffs="sampleTariffs" :stats="sampleStability" @edit="edit" />
      <template v-else-if="tab === 'accounts' || tab === 'purchase'">
      <div class="toolbar">
        <label class="search-field">
          <Icon name="search" size="sm" />
          <input v-model="search" type="search" class="input" :placeholder="label('listSearch')" :aria-label="label('listSearch')"
            data-testid="video-search" @keydown.enter.prevent="applySearch" />
        </label>
        <select v-model="status" class="input" data-testid="video-status" :aria-label="label('status')">
          <option value="">{{ label('allStatuses') }}</option>
          <option v-for="(title, id) in statuses" :key="id" :value="id">{{ title }}</option>
        </select>
        <select v-model="group" class="input" data-testid="video-group" :aria-label="label('groupLabel')">
          <option value="">{{ label('allGroups') }}</option>
          <option value="ungrouped">{{ label('accessMissing') }}</option>
          <option v-for="item in groups" :key="item.id" :value="String(item.id)">{{ item.name }}</option>
        </select>
        <select v-model="sort" class="input sort" data-testid="video-order" :aria-label="label('sortAccounts')">
          <option value="created_at">{{ label('recentFirst') }}</option>
          <option value="last_used_at">{{ label('lastUse') }}</option>
          <option value="name">{{ label('byName') }}</option>
        </select>
        <button v-if="filtered || search" class="link" type="button" @click="clearFilters">{{ t('common.reset') }}</button>
        <div class="main-actions">
          <button class="btn btn-secondary btn-icon" type="button" :disabled="locked || loading" :title="t('common.refresh')" :aria-label="t('common.refresh')" @click="refresh">
            <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
          </button>
          <RouterLink v-if="accountsOnly" class="btn btn-secondary price-link" :to="pricingDestination('tariffs')" data-testid="video-prices">
            <Icon name="calculator" size="sm"/>{{ zh ? '价格中心' : 'Price center' }}
          </RouterLink>
          <button v-if="accountsOnly" class="btn btn-primary" data-testid="xiao-add-upstream" type="button" :disabled="locked || loading" @click="openNew">
            <Icon name="plus" size="sm" />{{ label(sample ? 'sampleNew' : 'addAccount') }}
          </button>
        </div>
      </div>
      <section class="ledger" :aria-label="label('account')" :aria-busy="loading">
        <div class="head" aria-hidden="true">
          <span>{{ label('channel') }}</span>
          <span>{{ label('status') }}</span>
          <span>{{ label('groupLabel') }}</span>
          <span>{{ label('modelLabel') }}</span>
          <span :title="label('priceTooltip')">{{ label('priceLabel') }} <Icon name="infoCircle" size="xs" /></span>
          <span>{{ label('inUse') }}</span>
          <span>{{ label('lastUse') }}</span>
          <span>{{ t('common.actions') }}</span>
        </div>
        <div v-if="failed || (!rows.length && loading)" role="status" class="empty">
          {{ failed ? label('loadFailed') : t('common.loading') }}
          <button v-if="failed" type="button" class="link" @click="refresh">{{ t('common.refresh') }}</button>
        </div>
        <div v-else-if="!rows.length" class="empty">
          <Icon :name="filtered ? 'search' : 'server'" size="xl" />
          <h2>{{ label(filtered ? 'noResults' : 'emptyAccount') }}</h2>
          <button v-if="filtered" class="link" type="button" @click="clearFilters">{{ t('common.reset') }}</button>
          <p v-else>{{ label('listEmpty') }}</p>
        </div>
        <div v-else class="rows" :class="{ pending: loading }" role="list" :inert="loading">
          <article v-for="row in rows" :key="row.account.id" class="item" data-testid="video-row" role="listitem">
            <button type="button" class="identity" :disabled="locked" @click="edit(row.account)">
              <span class="monogram" :class="'color-' + (Math.abs(row.account.id) % 6)" aria-hidden="true">{{ row.initial }}</span>
              <span class="title">
                <strong :title="row.account.name">{{ row.account.name }}</strong>
                <small :title="row.host">{{ row.host || '—' }}</small>
              </span>
            </button>
            <div class="state">
              <span :class="['flag', row.status]">{{ statuses[row.status] }}</span>
              <small v-if="row.legacy">{{ label('viewAccount') }}</small>
              <small v-else-if="row.status === 'error' && row.account.error_message" :title="row.account.error_message">{{ row.account.error_message }}</small>
              <small v-else :title="label('priorityHelp')">{{ t('admin.accounts.priority') }} {{ row.account.priority ?? 0 }}</small>
            </div>
            <div class="group-cell cell">
              <span class="caption">{{ label('groupLabel') }}</span>
              <div v-if="row.groups.length" class="tags" :title="row.groups.join(' · ')">
                <span v-for="(name, index) in row.groups.slice(0, 2)" :key="index">{{ name }}</span>
                <small v-if="row.groups.length > 2">+{{ row.groups.length - 2 }}</small>
              </div>
              <small v-else>{{ label('accessMissing') }}</small>
            </div>
            <div class="cell model-cell">
              <span class="caption">{{ label('modelLabel') }}</span>
              <div v-if="row.models.length" class="models" :title="row.models.join(' · ')">
                <span v-for="model in row.models.slice(0, 2)" :key="model">{{ model }}</span>
                <small v-if="row.models.length > 2">+{{ row.models.length - 2 }}</small>
              </div>
              <small v-else>—</small>
            </div>
            <div class="cell price-cell">
              <span class="caption">{{ label('priceLabel') }}</span>
              <RouterLink v-if="accountsOnly && !row.legacy" class="prices price-jump" :to="pricingDestination('purchase', row.account.id)"
                :title="zh ? '前往价格中心配置采购成本' : 'Edit purchase costs in price center'">
                <span v-for="price in row.prices" :key="price">{{ price }}</span>
                <span v-if="!row.prices.length">{{ label('missing') }}</span>
              </RouterLink>
              <div v-else-if="row.prices.length" class="prices"><span v-for="price in row.prices" :key="price">{{ price }}</span></div>
              <small v-else>{{ label('missing') }}</small>
            </div>
            <div class="cell capacity-cell">
              <span class="caption">{{ label('inUse') }}</span>
              <div>
                <span>{{ row.account.current_concurrency ?? '—' }} <small>/ {{ row.account.concurrency }}</small></span>
                <div v-if="row.percent !== null" class="meter"><i :style="{ width: row.percent + '%' }" /></div>
              </div>
            </div>
            <div class="cell last-cell">
              <span class="caption">{{ label('lastUse') }}</span>
              <time :title="row.account.last_used_at ? formatDateTime(row.account.last_used_at) : undefined">{{ formatRelativeTime(row.account.last_used_at) }}</time>
              <small class="stability" :title="zh ? '近 24 小时，全部模型的已结束任务' : 'All models, completed and failed jobs in 24h'">{{ rateText(row.account.id) }}</small>
            </div>
            <div class="operations">
              <button v-if="accountsOnly && !sample && !row.legacy" class="icon-link" type="button" :disabled="locked"
                :title="label('testConnection')" :aria-label="label('testConnection') + ' ' + row.account.name" @click="testConnection(row.account)">
                <Icon :name="testingId === row.account.id ? 'refresh' : 'bolt'" :class="{ 'animate-spin': testingId === row.account.id }" size="sm" />
              </button>
              <button class="link" :data-testid="'video-edit-' + row.account.id" type="button" :disabled="locked" @click="edit(row.account)">
                <Icon v-if="detailId === row.account.id" name="refresh" class="animate-spin" size="xs" />
                {{ row.legacy || accountsOnly ? t(row.legacy ? 'common.view' : 'common.edit') : (zh ? '编辑采购价' : 'Edit cost') }}
              </button>
              <button v-if="accountsOnly" class="icon-link remove" :data-testid="'video-delete-' + row.account.id" type="button" :disabled="locked"
                :title="t('common.delete')" :aria-label="t('common.delete') + ' ' + row.account.name" @click="pendingDelete = row.account">
                <Icon name="trash" size="sm" />
              </button>
            </div>
          </article>
        </div>
        <Pagination v-if="total > 0 && !failed" :total="total" :page="page" :page-size="pageSize" :show-jump="total > pageSize * 5"
          @update:page="page = $event" @update:page-size="resizePage" />
      </section>
      </template>
    <VideoAccountDialog v-if="editing" ref="editor" :pricing-only="!accountsOnly" :account="selected" :groups="groups" :groups-loading="groupsLoading" :sample="sample" :testing="testingId !== null"
      @refresh-groups="refreshGroups" @test="testConnection" @close="closeEditor" @saved="finishSave" @sample-save="saveSample" @reload="loadPage" />
    <ConfirmDialog :show="!!pendingDelete" :danger="true" :title="label(sample ? 'deleteSample' : 'deleteAccount')"
      :message="t('admin.xiaoVideo.deleteConfirm', { name: pendingDelete?.name })"
      :confirm-text="t('common.delete')" @confirm="removeAccount" @cancel="pendingDelete = null" />
  </section>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, inject, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { routerKey } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import VideoTariffPanel from '@/components/account/VideoTariffPanel.vue'
import { listVideoStability, type VideoStability, type VideoTariff } from '@/api/admin/videoTariffs'
import Pagination from '@/components/common/Pagination.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import VideoAccountDialog from '@/components/account/VideoAccountDialog.vue'
import { isLegacyVideoAccount } from '@/components/account/xiaoVideoProtocol'
import { localPreview } from '@/components/studio/preview'
import { shareVideoPreview } from '@/components/video/videoPreview'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { formatDateTime, formatRelativeTime } from '@/utils/format'
import { useAppStore } from '@/stores/app'
import type { Account, AccountListItem, AdminGroup } from '@/types'
import { channelStatus, channelSummary } from '@/components/account/videoAccountList'

const props = defineProps<{ accountsOnly?: boolean }>()
const { t, locale } = useI18n()
const zh = computed(() => locale.value?.startsWith('zh') ?? true)
const VideoRoutingPreview = import.meta.env.DEV ? defineAsyncComponent(() => import('@/components/account/VideoRoutingPreview.vue')) : null
const label = (key: string) => t('admin.xiaoVideo.' + key)
const appStore = useAppStore()
const router = inject(routerKey, null)
const params = new URLSearchParams(window.location.search)
const initial = (key: string) => router ? router.currentRoute.value.query[key] : params.get(key)
const targetId = Number(initial('account'))
const sample = ref(false)
const initialized = ref(false)
const tab = ref(props.accountsOnly ? 'accounts' : 'tariffs')
const editor = ref<InstanceType<typeof VideoAccountDialog>>()
const tariffPanel = ref<InstanceType<typeof VideoTariffPanel>>()
function canLeave() {
  return (editor.value?.canLeave() ?? true) && (tariffPanel.value?.canLeave() ?? true)
}
defineExpose({ canLeave })
const sampleParams = computed(() => localPreview ? { sample: sample.value ? '1' : '0' } : {})
function pricingDestination(section: string, id?: number) {
  return { path: '/admin/price-center', query: { tab: 'video', section, ...sampleParams.value, ...(id ? { account: id } : {}) } }
}
const tabs = computed(() => [
  { id: 'tariffs', name: zh.value ? '统一售价' : 'Retail prices' },
  { id: 'purchase', name: zh.value ? '渠道采购价' : 'Purchase costs' },
  ...(sample.value ? [{ id: 'routing', name: zh.value ? '调度预览' : 'Routing preview' }] : [])
])
const sampleTariffs = ref<VideoTariff[]>([])
const sampleStability = ref<VideoStability[]>([])
const liveStability = ref<VideoStability[]>([])
const totals = computed(() => {
  const map = new Map<number, { ok: number; all: number }>()
  for (const row of sample.value ? sampleStability.value : liveStability.value) {
    const value = map.get(row.account_id) ?? { ok: 0, all: 0 }
    value.ok += row.successes
    value.all += row.successes + row.failures
    map.set(row.account_id, value)
  }
  return map
})
function rateText(id: number) {
  const v = totals.value.get(id)
  if (!v?.all) return '24h · —'
  return v.all < 10 ? (zh.value ? '样本不足' : 'Low sample') : '24h · ' + Number((100 * v.ok / v.all).toFixed(1)) + '%'
}
const switching = ref(false)
const sampleAccounts = ref<Account[]>([])
const sampleGroups = ref<AdminGroup[]>([])
let sampleSession: ReturnType<typeof import('@/components/account/videoAccountSamples').createVideoAccountSamples> | undefined
const previewId = ref('')
let stopPreview: (() => void) | undefined
let makeSample: ((id: number) => Account) | undefined
let nextSampleId = -1000
const liveGroups = ref<AdminGroup[]>([])
const groups = computed(() => sample.value ? sampleGroups.value : liveGroups.value)
const accounts = ref<AccountListItem[]>([])
const total = ref(0)
const search = ref('')
const query = ref('')
const status = ref('')
const group = ref('')
const sort = ref<'name' | 'last_used_at' | 'created_at'>('created_at')
const page = ref(1)
const pageSize = ref(getPersistedPageSize())
const loading = ref(true)
const groupsLoading = ref(false)
const failed = ref(false)
const editing = ref(false)
const selected = ref<Account | null>(null)
const detailId = ref<number | null>(null)
const testingId = ref<number | null>(null)
const pendingDelete = ref<AccountListItem | null>(null)
const deleting = ref(false)
const filtered = computed(() => Boolean(query.value || status.value || group.value))
const locked = computed(() => switching.value || editing.value || detailId.value !== null || testingId.value !== null || deleting.value || !!pendingDelete.value)
const statuses = computed(() => ({
  active: label('available'), inactive: t('admin.accounts.status.inactive'), error: label('errorStatus'),
  rate_limited: label('limited'), temp_unschedulable: label('tempLimit'),
  unschedulable: label('unscheduled'), disabled: label('disabledStatus')
}))
const rows = computed(() => {
  const byId = new Map(groups.value.map(g => [g.id, g.name]))
  return accounts.value.map(account => channelSummary(account, byId, {
    second: label('perSecondSuffix'), request: label('perRequestSuffix')
  }))
})

let controller: AbortController | undefined
let delayedSearch: ReturnType<typeof setTimeout> | undefined
let disposed = false

function applySearch() {
  clearTimeout(delayedSearch)
  const value = search.value.trim()
  if (query.value === value) return
  page.value = 1
  query.value = value
}

watch(search, value => {
  clearTimeout(delayedSearch)
  if (!value.trim()) applySearch()
  else delayedSearch = setTimeout(applySearch, 250)
})

function clearFilters() {
  clearTimeout(delayedSearch)
  search.value = query.value = status.value = group.value = ''
  page.value = 1
}

function resizePage(size: number) {
  pageSize.value = size
  page.value = 1
}

function samplePage() {
  const match = query.value.toLowerCase()
  const list = sampleAccounts.value.filter(row =>
    row.name.toLowerCase().includes(match) &&
    (!status.value || channelStatus(row) === status.value) &&
    (!group.value || (group.value === 'ungrouped' ? !row.group_ids?.length : row.group_ids?.includes(Number(group.value))))
  )
  if (sort.value === 'name') list.sort((a, b) => a.name.localeCompare(b.name, 'zh-CN'))
  if (sort.value === 'last_used_at') list.sort((a, b) => (b.last_used_at || '').localeCompare(a.last_used_at || ''))
  if (sort.value === 'created_at') list.sort((a, b) => b.created_at.localeCompare(a.created_at))
  const offset = (page.value - 1) * pageSize.value
  return { items: list.slice(offset, offset + pageSize.value), total: list.length }
}

async function loadPage() {
  controller?.abort()
  const request = new AbortController()
  controller = request
  loading.value = true
  failed.value = false
  try {
    if (tab.value === 'tariffs') {
      if (sample.value) return
      // All public specs can have tariffs, including those on later pages or hidden by a cost filter.
      const all: AccountListItem[] = []
      for (let index = 1; ; index++) {
        const next = await adminAPI.accounts.list(index, 100, { platform: 'xiaoapi', lite: '1' }, { signal: request.signal })
        if (request.signal.aborted) return
        all.push(...next.items)
        if (all.length >= next.total || !next.items.length) break
      }
      accounts.value = all
      return
    }
    const result = sample.value ? samplePage() : await adminAPI.accounts.list(page.value, pageSize.value, {
      platform: 'xiaoapi', lite: '1',
      search: query.value || undefined, group: group.value || undefined, status: status.value || undefined,
      sort_by: sort.value, sort_order: sort.value === 'name' ? 'asc' : 'desc'
    }, { signal: request.signal })
    if (request.signal.aborted) return
    total.value = result.total
    const last = Math.max(1, Math.ceil(result.total / pageSize.value))
    if (page.value > last) {
      page.value = last
      return
    }
    accounts.value = result.items
    liveStability.value = []
    if (!sample.value && result.items.length) {
      void listVideoStability(result.items.map(a => a.id)).then(stats => {
        if (!request.signal.aborted) liveStability.value = stats
      }).catch(() => { /* The account list remains usable without metrics. */ })
    }
  } catch {
    if (request.signal.aborted) return
    failed.value = true
    accounts.value = []
    total.value = 0
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}

async function refreshGroups() {
  if (sample.value || groupsLoading.value) return
  groupsLoading.value = true
  try {
    liveGroups.value = await adminAPI.groups.getByPlatform('xiaoapi')
  } catch {
    if (!disposed && !sample.value) appStore.showError(label('loadFailed'))
  } finally {
    groupsLoading.value = false
  }
}

function refresh() {
  void refreshGroups()
  return loadPage()
}

function switchTab(id: string) {
  if (tab.value === id || !canLeave()) return
  tab.value = id
  updateLocation()
  if (id === 'purchase') void refreshGroups()
  void loadPage()
}

function updateLocation() {
  if (!router) return
  const next = { ...router.currentRoute.value.query }
  delete next.account
  if (props.accountsOnly) {
    delete next.tab
    delete next.section
  } else {
    next.tab = 'video'
    next.section = tab.value
  }
  if (localPreview) next.sample = sample.value ? '1' : '0'
  void router.replace({ query: next })
}

async function setMode(useSample: boolean, initial = false) {
  if (!import.meta.env.DEV || !localPreview || locked.value || sample.value === useSample || !canLeave()) return
  if (useSample && !makeSample) {
    switching.value = true
    try {
      const [mod, { sampleVideoGroups }] = await Promise.all([
        import('@/components/account/videoAccountSamples'), import('@/components/video/generator/sampleCatalog')
      ])
      if (disposed) return
      const fixture = mod.videoAccountSampleSession()
      sampleSession = fixture
      nextSampleId = Math.min(nextSampleId, ...fixture.accounts.map(a => a.id - 1))
      sampleAccounts.value = fixture.accounts
      sampleGroups.value = fixture.groups
      sampleTariffs.value = fixture.tariffs
      sampleStability.value = fixture.stability
      makeSample = mod.createEmptyVideoAccountSample
      if (typeof BroadcastChannel !== 'undefined') {
        previewId.value = crypto.randomUUID()
        stopPreview = shareVideoPreview(previewId.value, () => sampleVideoGroups(sampleAccounts.value, sampleGroups.value, sampleTariffs.value))
      }
    } catch {
      loading.value = false
      appStore.showError(label('loadFailed'))
      return
    } finally {
      switching.value = false
    }
  }
  controller?.abort()
  loading.value = true
  accounts.value = []
  total.value = 0
  if (!useSample && tab.value === 'routing') tab.value = 'tariffs'
  sample.value = useSample
  clearFilters()
  if (!useSample) void refreshGroups()
  if (!initial) updateLocation()
}

watch([status, group, sort], () => { page.value = 1 }, { flush: 'sync' })
watch([page, pageSize, query, status, group, sort, sample], loadPage)
watch(sampleTariffs, value => { if (sampleSession) sampleSession.tariffs = value }, { flush: 'sync' })
watch(sampleAccounts, value => { if (sampleSession) sampleSession.accounts = value }, { flush: 'sync' })

function openNew() {
  if (locked.value || loading.value) return
  selected.value = null
  editing.value = true
}

async function edit(row: Pick<AccountListItem, 'id'>) {
  if (locked.value) return
  detailId.value = row.id
  try {
    const account = sample.value ? sampleAccounts.value.find(a => a.id === row.id) : await adminAPI.accounts.getById(row.id)
    if (disposed) return
    if (!account || account.id !== row.id || account.platform !== 'xiaoapi') {
      appStore.showError(label('invalidPlatform'))
      return
    }
    selected.value = account
    editing.value = true
  } catch {
    if (!disposed) appStore.showError(label('loadFailed'))
  } finally {
    detailId.value = null
  }
}

function closeEditor() {
  editing.value = false
  selected.value = null
  if (router?.currentRoute.value.query.account) updateLocation()
}

function finishSave(created: boolean) {
  closeEditor()
  if (created && (filtered.value || page.value !== 1 || sort.value !== 'created_at')) {
    clearFilters()
    sort.value = 'created_at'
  } else {
    void loadPage()
  }
}

function saveSample(account: Account | null, changes: Partial<Account>) {
  if (!sample.value || !makeSample) return
  const current = account || makeSample(nextSampleId--)
  const next = { ...current, ...changes, updated_at: new Date().toISOString(),
    schedulable: changes.status ? changes.status === 'active' : current.schedulable,
    error_message: !changes.status || changes.status === 'error' ? current.error_message : null }
  if (account) sampleAccounts.value = sampleAccounts.value.map(a => a.id === next.id ? next : a)
  else sampleAccounts.value.unshift(next)
  appStore.showSuccess(label('sampleUpdated'))
  finishSave(!account)
}

async function testConnection(account: AccountListItem) {
  if (sample.value || account.id <= 0 || testingId.value !== null || isLegacyVideoAccount(account)) return
  testingId.value = account.id
  try {
    const result = await adminAPI.accounts.testAccount(account.id)
    if (disposed) return
    if (result.success) appStore.showSuccess(result.message || label('testSucceeded'))
    else appStore.showError(result.message || label('testFailed'))
  } catch {
    if (!disposed) appStore.showError(label('testFailed'))
  } finally {
    testingId.value = null
  }
}

async function removeAccount() {
  const account = pendingDelete.value
  if (!account || deleting.value || (!sample.value && account.id <= 0)) return
  deleting.value = true
  try {
    if (sample.value) sampleAccounts.value = sampleAccounts.value.filter(a => a.id !== account.id)
    else await adminAPI.accounts.delete(account.id)
    if (disposed) return
    pendingDelete.value = null
    appStore.showSuccess(label(sample.value ? 'sampleDeleted' : 'deleted'))
    await loadPage()
  } catch {
    if (!disposed) appStore.showError(label('deleteFailed'))
  } finally {
    deleting.value = false
  }
}

onMounted(async () => {
  const initialTab = initial(props.accountsOnly ? 'tab' : 'section')
  const direct = Number.isSafeInteger(targetId) && targetId > 0
  if (props.accountsOnly && router && (initialTab === 'tariffs' || initialTab === 'routing' || initialTab === 'purchase')) {
    await router.replace({ path: '/admin/price-center', query: { ...router.currentRoute.value.query, tab: 'video', section: initialTab } })
    return
  }
  if (!props.accountsOnly && (initialTab === 'purchase' || direct)) tab.value = 'purchase'
  if (localPreview && !direct && initial('sample') === '1') {
    await setMode(true, true)
    if (!sample.value) return
    if (!props.accountsOnly && initialTab === 'routing') tab.value = 'routing'
    initialized.value = true
    if (Number.isSafeInteger(targetId) && targetId < 0) await edit({ id: targetId })
    return
  }
  initialized.value = true
  if (direct) void edit({ id: targetId })
  if (tab.value === 'tariffs') await loadPage()
  else await refresh()
  if (props.accountsOnly && localPreview && !direct && initial('sample') == null && !initialTab && !disposed && !failed.value &&
      !total.value && !filtered.value && !search.value && !loading.value) {
    await setMode(true, true)
  }
})

onBeforeUnmount(() => {
  stopPreview?.()
  disposed = true
  controller?.abort()
  clearTimeout(delayedSearch)
})
</script>

<style scoped>
.video-accounts {
  min-width: 0;
  color: var(--adm-text);
  font-size: 13px;
  container-type: inline-size;
  --columns: minmax(0, 1.65fr) minmax(0, .85fr) minmax(0, 1.12fr) minmax(0, 1.25fr) minmax(0, 1.08fr) minmax(0, .7fr) minmax(0, .7fr) 105px;
}
.preview-switch, .example-warning, .modes, .toolbar, .main-actions, .operations, .flag, .identity, .tags, .head span, .link {
  display: flex; align-items: center; gap: 8px
}
.channel-tabs { display:flex; gap:18px; align-items:center; flex-wrap:wrap; margin-bottom:18px; border-bottom:1px solid var(--adm-line) }
.config-link { margin-left:auto; font-size:12px }
.price-jump { color:var(--adm-accent) }
.price-jump:hover { text-decoration:underline }
.channel-tabs button { color:var(--adm-muted); padding:9px 1px 11px; border-bottom:2px solid transparent; font-weight:500; white-space:nowrap }
.channel-tabs button[aria-current], .channel-tabs button:hover { color:var(--adm-accent); border-color:currentColor }
.stability { display:block; margin-top:4px; font-variant-numeric:tabular-nums; white-space:nowrap; color:var(--adm-muted) }
.preview-switch { gap: 14px; margin-bottom: 14px; flex-wrap: wrap }
.preview-link { margin-inline-start: auto; font-size: 12px }
.modes { gap: 2px; border-radius: 7px; padding: 3px; border: 1px solid var(--adm-line); background: var(--adm-surface) }
.modes button { padding: 5px 14px; border-radius: 5px; color: var(--adm-muted); font-size: 12px }
.modes button[aria-pressed=true] { background: var(--adm-selected); color: var(--adm-accent); font-weight: 600 }
.example-warning { font-size: 12px; color: var(--adm-muted); gap: 5px }
.toolbar { gap: 10px; margin-bottom: 14px; flex-wrap: wrap }
.toolbar select.input { width: 142px; text-overflow: ellipsis; padding-inline: 10px }
.toolbar select.sort { width: 120px }
.search-field { position: relative; width: clamp(208px, 24%, 350px); min-width: 0 }
.search-field svg { position: absolute; left: 11px; top: 50%; transform: translateY(-50%); color: var(--adm-muted); pointer-events: none }
.search-field .input { width: 100%; padding-left: 35px }
.main-actions { margin-left: auto }
.link { color: var(--adm-accent); font-weight: 500; white-space: nowrap; gap: 4px }
.link:hover { text-decoration: underline }
.ledger { border: 1px solid var(--adm-line); border-radius: 10px; background: var(--adm-surface); overflow: hidden }
.rows.pending { opacity: .62 }
.ledger :deep([aria-current="page"]) { background: var(--adm-selected); border-color: var(--adm-line); color: var(--adm-accent); font-weight: 600 }
.head, .item { display: grid; grid-template-columns: var(--columns); gap: 15px; align-items: center; padding: 12px 18px }
.head { font-size: 12px; color: var(--adm-muted); background: var(--adm-raised); padding-block: 10px; font-weight: 500 }
.head span { gap: 4px }
.head span:last-child { justify-content: flex-end; padding-right: 5px }
.item { border-top: 1px solid var(--adm-line); min-height: 75px }
.item:hover { background: var(--adm-hover) }
.item > *, .cell > *, .title { min-width: 0 }
.identity { text-align: left; gap: 11px }
.identity:hover strong { color: var(--adm-accent) }
.monogram { display: grid; place-items: center; width: 34px; height: 34px; border-radius: 9px; flex-shrink: 0; font-weight: 650; font-size: 15px; color: var(--adm-accent); background: var(--adm-selected) }
.color-1 { color: light-dark(#0a8274, #5ad4bf); background: #17ac981a }
.color-2 { color: light-dark(#8257bc, #bc9bf7); background: #9f76e91f }
.color-3 { color: light-dark(#b4563b, #ffa98b); background: #e476521c }
.color-4 { color: light-dark(#326a9d, #87c0fc); background: #539def1c }
.color-5 { color: light-dark(#b63c78, #f69bc3); background: #e6679f1c }
.title strong, .title small, .state small, .models > span, .tags > span {
  display: block; white-space: nowrap; text-overflow: ellipsis; overflow: hidden; max-width: 100%
}
.title strong { font-size: 14px; font-weight: 600 }
.title small, .state small { margin-top: 4px }
small, .last-cell { color: var(--adm-muted); font-size: 12px }
.state { justify-self: start; max-width: 100% }
.flag { display: inline-flex; gap: 6px; font-size: 12px; color: var(--adm-muted) }
.flag::before { content: ''; width: 7px; height: 7px; background: currentColor; border-radius: 50%; flex: none }
.flag.active { color: light-dark(#088263, #4edcb0) }
.flag.error { color: light-dark(#c6424b, #ff8188) }
.flag.temp_unschedulable, .flag.rate_limited, .flag.unschedulable { color: light-dark(#aa691d, #efb45b) }
.tags { flex-wrap: wrap; gap: 4px }
.tags span { border-radius: 4px; padding: 2px 7px; background: var(--adm-raised); border: 1px solid var(--adm-line); color: var(--adm-text); font-size: 11.5px }
.prices, .models { font-size: 12.5px; display: grid; gap: 3px; overflow-wrap: anywhere; font-variant-numeric: tabular-nums }
.prices { font-weight: 500 }
.meter { width: min(66px,100%); height: 4px; border-radius: 3px; margin-top: 5px; background: var(--adm-line); overflow: hidden }
.meter i { display: block; height: 100%; background: #658ee1; border-radius: 3px }
.operations { justify-content: flex-end; gap: 10px }
.icon-link { display: grid; place-items: center; height: 28px; width: 26px; color: var(--adm-muted); border-radius: 5px }
.icon-link:hover { background: var(--adm-selected); color: var(--adm-accent) }
.icon-link.remove:hover { background: #ee566419; color: #ee5664 }
button:disabled { cursor: default }
.caption { display: none }
.empty { display: grid; justify-items: center; align-content: center; min-height: 250px; color: var(--adm-muted); gap: 10px; text-align: center; padding: 20px }
.empty h2 { font-size: 15px; font-weight: 600; color: var(--adm-text) }
@container (min-width: 1460px) {
  .item { min-height: 70px }
  .tags { row-gap: 3px }
}
@container (max-width: 1090px) {
  .head, .item { grid-template-columns: minmax(0,1.6fr) .8fr 1fr minmax(0,1.22fr) 1fr .65fr 92px; gap: 10px; padding-inline: 14px }
  .operations { gap: 6px }
  .head span:nth-child(7), .last-cell { display: none }
  .monogram { display: none }
  .toolbar select.input { width: 116px }
}
@container (max-width: 880px) {
  .toolbar { display: grid; grid-template-columns: repeat(3,minmax(0,1fr)) auto; gap: 8px }
  .toolbar select.input, .search-field { width: 100% }
  .search-field { grid-column: 1 / 4 }
  .main-actions { grid-row: 1; grid-column: 4; margin: 0; justify-content: end }
  .head { display: none }
  .rows { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); gap: 10px }
  .ledger { background: none; border: none; overflow: visible }
  .ledger > :deep(.border-t) { margin-top: 10px; border-radius: 8px }
  .item { grid-template-columns: minmax(0,1fr) minmax(0,1fr); align-items: start; background: var(--adm-surface); border: 1px solid var(--adm-line); border-radius: 9px; gap: 12px }
  .item:hover { background: var(--adm-surface) }
  .monogram { display: grid }
  .identity { grid-column: 1 / -1; padding-right: 85px }
  .state { grid-row: 1; grid-column: 2; justify-self: end; align-self: center; max-width: 84px }
  .identity { grid-row: 1 }
  .group-cell { grid-column: 1 / -1; border-top: 1px solid var(--adm-line); padding-top: 10px }
  .group-cell .caption { display: none }
  .caption { display: block; color: var(--adm-muted); margin-bottom: 4px; font-size: 11px }
  .last-cell { display: block; color: var(--adm-text) }
  .operations { grid-column: 1 / -1; border-top: 1px solid var(--adm-line); padding-top: 7px; gap: 15px }
}
@container (max-width: 635px) {
  .channel-tabs { gap:9px }
  .price-link { grid-column:2; grid-row:1; justify-self:center }
  .rows { grid-template-columns: minmax(0,1fr) }
  .preview-switch { gap: 8px }
  .toolbar { grid-template-columns: repeat(3,minmax(0,1fr)) }
  .main-actions { display: contents }
  .main-actions .btn-icon { grid-column: 1; grid-row: 1 }
  .main-actions .btn-primary { grid-column: 3; grid-row: 1; justify-self: end }
  .toolbar .link { grid-column: 1; grid-row: 1; margin-left: 44px; justify-self: start }
  .search-field { grid-column: 1 / -1 }
  .toolbar select.input { padding-inline: 5px }
}
</style>
