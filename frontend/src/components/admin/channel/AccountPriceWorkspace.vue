<template>
  <section class="account-prices" aria-label="账号成本倍率">
    <div class="line">
      <strong>账号成本倍率</strong>
      <span class="muted">成本倍率仅影响账号成本核算，不改变用户单价。1× 按原价计算，0× 不计账号成本。</span>
      <RouterLink class="link push" to="/admin/accounts">账号管理 →</RouterLink>
    </div>
    <form class="line" @submit.prevent="search">
      <input v-model="keyword" class="input" type="search" placeholder="搜索账号名称" aria-label="搜索账号" />
      <select v-model="platform" class="input" aria-label="平台" @change="search">
        <option value="">全部平台</option>
        <option v-for="item in platforms" :key="item" :value="item">{{ platformDisplayName(item) }}</option>
      </select>
      <button type="submit" class="btn btn-secondary btn-sm" :disabled="loading">查询</button>
      <button type="button" class="link" :disabled="loading" @click="reset">重置</button>
      <button v-if="selected.size" type="button" class="link push" @click="selected.clear()">取消选择</button>
      <button type="button" class="btn btn-primary btn-sm" :class="{push: !selected.size}" data-testid="account-bulk-open"
        :disabled="!selected.size || opening || saving" @click="beginBatch([...selected.keys()], allOpenAI)">批量调整（{{ selected.size }}）</button>
    </form>
    <p v-if="opening" class="muted" role="status">正在核对目标账号…</p>
    <p v-if="listFailed" role="alert">账号列表读取失败。<button class="link" @click="load">重试</button></p>
    <div v-else class="scroll" :aria-busy="loading">
      <table>
        <thead>
          <tr>
            <th><input type="checkbox" aria-label="选择本页账号" :disabled="!rows.length || loading"
              :checked="allChecked" :indeterminate="someChecked" @change="togglePage" /></th>
            <th>账号</th><th>平台</th><th>凭证类型</th><th>成本倍率</th><th>倍率来源</th><th>长上下文计费</th><th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="!rows.length"><td colspan="8" class="empty">{{ loading ? '正在读取账号…' : '暂无符合条件的账号' }}</td></tr>
          <tr v-for="row in rows" :key="row.id">
            <td><input type="checkbox" :aria-label="'选择 ' + row.name" :checked="selected.has(row.id)" :disabled="loading"
              @change="selectRow(row, !selected.has(row.id))" /></td>
            <td><b>{{ row.name }}</b> <span class="muted">#{{ row.id }}</span></td>
            <td>{{ platformDisplayName(row.platform) }}</td>
            <td>{{ row.type }}</td>
            <td class="number">{{ row.rate_multiplier ?? 1 }}×</td>
            <td><span :class="synced(row) ? 'synced' : 'muted'">{{ synced(row) ? '上游同步' : '手动设置' }}</span></td>
            <td>
              <span v-if="!supportsLongContext(row)" class="muted">—</span>
              <span v-else-if="row.parent_account_id != null" class="muted">跟随母账号</span>
              <button v-else class="link" :disabled="opening || saving || loading" @click="open(row.id, true)">
                {{ enabled(row) ? '已开启' : '已关闭' }}
              </button>
            </td>
            <td><button class="link" :disabled="opening || saving || loading" :data-testid="'account-rate-' + row.id" @click="open(row.id)">调整</button></td>
          </tr>
        </tbody>
      </table>
    </div>
    <Pagination v-if="total && !listFailed" :total="total" :page="page" :page-size="pageSize"
      @update:page="changePage" @update:page-size="changeSize" />
    <BaseDialog v-if="editing" :show="true" :title="account ? '调整账号计费' : '批量调整账号计费'" width="narrow" @close="close">
      <form id="account-price-form" @submit.prevent="save">
        <fieldset :disabled="saving" class="fields">
          <div v-if="hasLongContext" class="line">
            <button type="button" class="btn btn-sm" :class="longMode ? 'btn-secondary' : 'btn-primary'" @click="switchMode(false)">成本倍率</button>
            <button type="button" class="btn btn-sm" :class="longMode ? 'btn-primary' : 'btn-secondary'"
              data-testid="account-context-tab" @click="switchMode(true)">长上下文计费</button>
          </div>
          <template v-if="account">
            <strong>{{ account.name }} · #{{ account.id }}</strong>
            <p class="muted">{{ platformDisplayName(account.platform) }} · 当前成本倍率 {{ account.rate_multiplier ?? 1 }}×</p>
          </template>
          <template v-else>
            <strong>将统一调整 {{ targets.length }} 个账号</strong>
            <details><summary>核对账号 ID</summary><p class="ids">{{ targets.join('、') }}</p></details>
          </template>
          <template v-if="longMode">
            <p v-if="groupOverride" class="muted">所有已绑定分组均已启用长上下文定价。此账号沿用分组设置。</p>
            <template v-else>
              <label class="line">
                {{ t('admin.accounts.openai.longContextBilling') }}
                <Toggle v-if="account" v-model="longEnabled" class="push" data-testid="openai-long-context-billing-toggle"
                  :aria-label="t('admin.accounts.openai.longContextBilling')" />
                <select v-else v-model="bulkContext" class="input push" data-testid="bulk-context">
                  <option disabled value="">请选择</option><option value="enable">开启</option><option value="disable">关闭</option>
                </select>
              </label>
              <p>{{ t('admin.accounts.openai.longContextBillingDesc') }}</p>
              <p class="muted">开启后，命中模型阈值的请求可能按长上下文费率计费。关闭账号开关不会停用分组已开启的阶梯价。</p>
              <p v-if="!account" class="muted">{{ t('admin.accounts.bulkEdit.longContextShadowHint') }}</p>
            </template>
          </template>
          <template v-else>
            <label v-if="account?.type === 'apikey'" class="line">
              自动同步上游基准倍率
              <Toggle v-model="auto" class="push" aria-label="自动同步上游基准倍率" data-testid="upstream-billing-rate-sync" />
            </label>
            <p v-if="auto" class="muted">{{ t('admin.accounts.upstreamBilling.syncRateHint') }}</p>
            <p v-else-if="account && synced(account)" class="muted">保存后停止倍率同步，保留上游探测。</p>
            <p v-if="!account" class="muted">开启上游同步的账号无法批量修改倍率，请先单独关闭同步。</p>
            <label v-if="!auto">成本倍率
              <input v-model="rate" required class="input mt-2" type="number" min="0" step="any"
                inputmode="decimal" placeholder="请输入倍率" data-testid="account-rate-multiplier" />
            </label>
            <p v-if="!auto && valid" class="muted">按 $1 基准成本计算，调整后记为 ${{ Number(rate) }}，用户单价不变。</p>
          </template>
          <p v-if="error" class="text-red-500" role="alert">{{ error }}</p>
        </fieldset>
      </form>
      <template #footer>
        <div class="line">
          <button type="button" class="btn btn-secondary push" :disabled="saving" @click="close">取消</button>
          <button type="submit" class="btn btn-primary" form="account-price-form"
            :disabled="!canSave">{{ saving ? '保存中…' : '确认保存' }}</button>
        </div>
      </template>
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { adminAPI } from '@/api/admin'
import { allSelectedGroupsEnableLongContextPricing } from '@/components/account/longContextBilling'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import Toggle from '@/components/common/Toggle.vue'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { listPlatformIds, platformDisplayName } from '@/constants/platformCatalog'
import { useAppStore } from '@/stores/app'
import type { Account, AccountListItem, UpdateAccountRequest } from '@/types'
import { fetchAllAccountIds } from '@/utils/accountSelection'

const route = useRoute()
const router = useRouter()
const app = useAppStore()
const { t } = useI18n()
const platforms = listPlatformIds()
const keyword = ref('')
const platform = ref('')
const filters = ref({ search: '', platform: '' })
const rows = ref<AccountListItem[]>([])
const selected = ref(new Map<number, boolean>())
const allOpenAI = computed(() => selected.value.size > 0 && [...selected.value.values()].every(Boolean))
const total = ref(0)
const page = ref(1)
const pageSize = ref(getPersistedPageSize())
const loading = ref(false)
const listFailed = ref(false)
const opening = ref(false)
const saving = ref(false)
const error = ref('')
const account = ref<Account | null>(null)
const targets = ref<number[]>([])
const auto = ref(false)
const rate = ref<string | number>('')
const hasLongContext = ref(false)
const longMode = ref(false)
const longEnabled = ref(false)
const groupOverride = ref(false)
const bulkContext = ref<'' | 'enable' | 'disable'>('')
function supportsLongContext(row: AccountListItem) {
  return row.platform === 'openai' && ['apikey', 'oauth', 'setup-token'].includes(row.type)
}
const enabled = (row: AccountListItem) => row.extra?.openai_long_context_billing_enabled === true
const valid = computed(() => rate.value !== '' && Number.isFinite(Number(rate.value)) && Number(rate.value) >= 0)
const editing = computed(() => !!account.value || !!targets.value.length)
const dirty = computed(() => {
  if (longMode.value) return account.value ? longEnabled.value !== enabled(account.value) : !!bulkContext.value
  if (!account.value) return rate.value !== ''
  return auto.value !== synced(account.value) || (!auto.value && rate.value !== (account.value.rate_multiplier ?? 1))
})
const synced = (row: AccountListItem) => row.extra?.upstream_billing_rate_sync_enabled === true
const canSave = computed(() => !saving.value && editing.value && dirty.value &&
  (longMode.value ? hasLongContext.value && !groupOverride.value : auto.value || valid.value))
const allChecked = computed(() => !!rows.value.length && rows.value.every(row => selected.value.has(row.id)))
const someChecked = computed(() => !allChecked.value && rows.value.some(row => selected.value.has(row.id)))
let request: AbortController | undefined
const lifetime = new AbortController()
onBeforeUnmount(() => { request?.abort(); lifetime.abort() })

function selectRow(row: AccountListItem, checked: boolean) {
  if (checked) selected.value.set(row.id, supportsLongContext(row))
  else selected.value.delete(row.id)
}
function togglePage() {
  const checked = !allChecked.value
  for (const row of rows.value) selectRow(row, checked)
}

function search() {
  if (filters.value.search !== keyword.value.trim() || filters.value.platform !== platform.value) selected.value.clear()
  filters.value = { search: keyword.value.trim(), platform: platform.value }
  changePage(1)
}
function reset() {
  keyword.value = ''
  platform.value = ''
  selected.value.clear()
  search()
}
function changePage(value: number) {
  page.value = value
  void load()
}
function changeSize(value: number) {
  pageSize.value = value
  changePage(1)
}
async function load() {
  request?.abort()
  request = new AbortController()
  const { signal } = request
  loading.value = true
  listFailed.value = false
  try {
    const result = await adminAPI.accounts.list(page.value, pageSize.value, {
      ...filters.value, lite: '1', include_scheduler_score: '0'
    }, { signal })
    if (signal.aborted) return
    total.value = result.total
    rows.value = result.items
    for (const row of rows.value) if (selected.value.has(row.id)) selectRow(row, true)
  } catch {
    if (!signal.aborted) listFailed.value = true
  } finally {
    if (!signal.aborted) loading.value = false
  }
}

async function open(id: number, context = false) {
  opening.value = true
  try {
    const result = await adminAPI.accounts.getById(id)
    if (lifetime.signal.aborted) return
    if (!result || result.id !== id) throw new Error()
    hasLongContext.value = supportsLongContext(result) && result.parent_account_id == null
    const ids = result.group_ids ?? []
    let groups = result.groups ?? []
    if (hasLongContext.value && ids.some(group => !groups.some(g => g.id === group))) {
      try {
        groups = await adminAPI.groups.getAllIncludingInactive()
      } catch {
        hasLongContext.value = false
        app.showError('无法核实分组定价，长上下文计费暂不可编辑。')
      }
      if (lifetime.signal.aborted) return
    }
    groupOverride.value = allSelectedGroupsEnableLongContextPricing(ids, groups)
    account.value = result
    resetDraft(context)
  } catch {
    if (!lifetime.signal.aborted) app.showError('未能读取指定账号，请刷新后重试。')
  } finally {
    opening.value = false
  }
}
function resetDraft(context: boolean) {
  longMode.value = context && hasLongContext.value
  longEnabled.value = !!account.value && enabled(account.value)
  bulkContext.value = ''
  auto.value = !!account.value && synced(account.value)
  rate.value = account.value ? account.value.rate_multiplier ?? 1 : ''
  error.value = ''
}
function switchMode(context: boolean) {
  if (context !== longMode.value && canLeave()) resetDraft(context)
}
function beginBatch(ids: number[], contextAllowed: boolean) {
  if (!ids.length || !ids.every(id => Number.isSafeInteger(id) && id > 0)) {
    app.showError('未找到可调整的账号，请重新选择。')
    return
  }
  targets.value = [...new Set(ids)]
  hasLongContext.value = contextAllowed
  groupOverride.value = false
  resetDraft(false)
}

// Resolve filters to concrete IDs once. Newly created accounts must not join after review.
async function importSelection() {
  opening.value = true
  try {
    const { accountPriceIds, accountPriceFilters, accountPriceLongContext } = window.history.state || {}
    if (Array.isArray(accountPriceIds)) return beginBatch(accountPriceIds, accountPriceLongContext === true)
    const allowed = ['platform', 'type', 'status', 'group', 'search', 'privacy_mode']
    if (!allowed.every(key => typeof accountPriceFilters?.[key] === 'string')) throw new Error()
    const snapshot = Object.fromEntries(allowed.map(key => [key, accountPriceFilters[key]]))
    let eligible = true
    const ids = await fetchAllAccountIds(async (p, size, query) => {
      const result = await adminAPI.accounts.list(p, size, query, { signal: lifetime.signal })
      eligible &&= result.items.every(supportsLongContext)
      return result
    }, snapshot)
    if (!lifetime.signal.aborted) beginBatch(ids, eligible)
  } catch {
    if (!lifetime.signal.aborted) app.showError('未能核对所选账号，请重新选择。')
  } finally {
    opening.value = false
  }
}

function canLeave() {
  return !saving.value && (!editing.value || !dirty.value || window.confirm('放弃未保存的账号计费修改？'))
}
defineExpose({ canLeave })
function close() {
  if (canLeave()) finish()
}
function finish() {
  targets.value = []
  account.value = null
  if (route.query.account || route.query.bulk) void router.replace({ query: { tab: 'accounts' } })
}

async function save() {
  if (!canSave.value) return
  saving.value = true
  error.value = ''
  try {
    const row = account.value
    if (row && !longMode.value) {
      const changes: UpdateAccountRequest = {}
      if (auto.value !== synced(row)) {
        changes.upstream_billing_rate_sync_enabled = auto.value
        if (auto.value) changes.upstream_billing_probe_enabled = true
      }
      if (!auto.value && Number(rate.value) !== (row.rate_multiplier ?? 1)) changes.rate_multiplier = Number(rate.value)
      await adminAPI.accounts.update(row.id, changes)
      app.showSuccess('账号倍率已保存')
    } else {
      // The normal PUT replaces extra. The bulk endpoint patches just one key, also for a single account.
      const patch = longMode.value
        ? { extra: { openai_long_context_billing_enabled: row ? longEnabled.value : bulkContext.value === 'enable' } }
        : { rate_multiplier: Number(rate.value) }
      const result = await adminAPI.accounts.bulkUpdate(row ? [row.id] : targets.value, patch)
      if (!result.success) {
        error.value = t('admin.accounts.bulkEdit.failed')
        return
      }
      const inherited = result.long_context_inherited_count ?? 0
      if (result.failed) {
        const key = inherited ? 'partialSuccessWithInherited' : 'partialSuccess'
        app.showError(t('admin.accounts.bulkEdit.' + key, { success: result.success, failed: result.failed, inherited }))
      } else {
        const key = inherited ? 'successWithInherited' : 'success'
        app.showSuccess(t('admin.accounts.bulkEdit.' + key, { count: result.success, inherited }))
      }
      if (!row) selected.value = new Map((result.failed_ids ?? []).map(id => [id, hasLongContext.value]))
    }
    finish()
    void load()
  } catch (e) {
    const failure = e as { reason?: string, metadata?: {count?: number}, message?: string }
    error.value = failure?.reason === 'UPSTREAM_BILLING_RATE_SYNC_BULK_CONFLICT'
      ? t('admin.accounts.bulkEdit.rateSyncConflict', { count: failure.metadata?.count ?? 1 })
      : failure?.reason === 'OPENAI_LONG_CONTEXT_PARENT_REQUIRED' ? t('admin.accounts.bulkEdit.longContextParentRequired')
      : failure?.message || '账号计费保存失败，请刷新后重试。'
  } finally {
    saving.value = false
  }
}

onMounted(() => {
  void load()
  const id = Number(route.query.account)
  if (Number.isSafeInteger(id) && id > 0) void open(id)
  else if (route.query.bulk === '1') void importSelection()
})
</script>

<style scoped>
.account-prices { color:var(--adm-text); font-size:13px }
.line { display:flex; align-items:center; flex-wrap:wrap; gap:10px }
.account-prices > .line { margin-bottom:14px }
.push { margin-left:auto }
.muted, .empty { color:var(--adm-muted); font-size:12px }
.link, .synced { color:var(--adm-accent) }
.link:hover { text-decoration:underline }
.line .input { width:auto; max-width:100%; height:34px; padding-block:0; font-size:13px }
.scroll { overflow-x:auto; border:1px solid var(--adm-line); border-radius:10px }
table { width:100%; text-align:left; white-space:nowrap }
th, td { padding:10px 14px }
th { background:var(--adm-hover); font-size:12px; font-weight:500; color:var(--adm-muted) }
td { border-top:1px solid var(--adm-line) }
td:first-child { width:36px }
td:nth-child(2) { max-width:360px; overflow:hidden; text-overflow:ellipsis }
th:last-child, td:last-child { text-align:right }
tbody tr:hover { background:var(--adm-hover) }
.number { font-variant-numeric:tabular-nums; font-weight:600 }
.fields { display:grid; gap:14px; font-size:13px; min-width:0; overflow-wrap:anywhere }
.ids { max-height:140px; overflow:auto; margin-top:6px }
.empty { padding:36px; text-align:center }
</style>
