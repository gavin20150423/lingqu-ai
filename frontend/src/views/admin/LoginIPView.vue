<template>
  <AppLayout>
    <TablePageLayout class="login-ips">
      <template #filters>
        <div class="rule-line">
          <Icon name="shield" size="md" />
          <div>
            <strong>{{ tr('登录保护', 'Login protection') }}</strong>
            <span v-if="result">
              {{ tr(
                '同一公网 IP 在 ' + result.window_minutes + ' 分钟内密码或二步验证码累计失败 ' + result.threshold + ' 次，自动永久封禁登录。',
                result.threshold + ' failed password or two-factor checks from one public IP in ' + result.window_minutes + ' minutes permanently block login.'
              ) }}
            </span>
            {{ tr('封禁限制登录和注册，白名单仍受登录限频保护。', 'Blocks apply to login and registration. Rate limits still apply to the allowlist.') }}
          </div>
          <div v-if="result" class="client-ip">
            {{ tr('当前 IP', 'Your IP') }}
            <code>{{ result.client_ip || tr('未识别', 'Unknown') }}</code>
          </div>
        </div>
        <p v-if="result && !result.auto_protected" class="ip-notice">
          <Icon name="infoCircle" size="sm" />
          {{ tr('当前 IP 不参与自动封禁。请核实白名单和可信代理配置，确保后端能识别真实公网 IP。', 'Your IP is exempt from automatic blocking. Verify the allowlist and trusted proxy settings so public client addresses are identified correctly.') }}
        </p>

        <div class="ip-tools">
          <div class="ip-tabs" role="group" :aria-label="tr('IP 状态', 'IP status')">
            <button v-for="entry in tabs" :key="entry.status" type="button"
              :aria-pressed="status === entry.status"
              :data-status="entry.status" @click="switchTab(entry.status)">
              {{ entry.label }}
              <span v-if="result">{{ result.counts[entry.status].toLocaleString() }}</span>
            </button>
          </div>
          <form class="ip-search" role="search" @submit.prevent="applySearch">
            <input v-model.trim="query" type="search" class="input" maxlength="45"
              :placeholder="tr('搜索 IP 地址', 'Search IP address')" :aria-label="tr('搜索 IP 地址', 'Search IP address')"
              @input="onInput" />
            <button type="submit" :aria-label="t('common.search')"><Icon name="search" size="sm" /></button>
          </form>
          <div class="ip-tools-end">
            <button class="btn btn-secondary" type="button" :title="t('common.refresh')"
              :aria-label="t('common.refresh')" :disabled="loading" @click="reload">
              <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
            </button>
            <button class="btn btn-secondary" type="button" data-add="allow" @click="openAction('allow')">
              <Icon name="plus" size="sm" />{{ tr('添加白名单', 'Allow IP') }}
            </button>
            <button class="btn btn-primary" type="button" data-add="block" @click="openAction('block')">
              <Icon name="ban" size="sm" />{{ tr('手动封禁', 'Block IP') }}
            </button>
          </div>
        </div>
      </template>

      <template #table>
        <div v-if="loadError" class="ip-empty" role="alert">
          <Icon name="exclamationTriangle" size="lg" />
          <strong>{{ loadError }}</strong>
          <button type="button" class="btn btn-secondary" @click="reload">{{ t('common.refresh') }}</button>
        </div>
        <DataTable v-else :key="status" :columns="columns" :data="loading ? [] : result?.items || []"
          :loading="loading" row-key="ip">
          <template #cell-ip="{ row }">
            <code class="ip-address">{{ row.ip }}</code>
            <small v-if="row.ip === result?.client_ip">{{ tr('当前 IP', 'Your IP') }}</small>
          </template>
          <template #cell-source="{ row }">
            <span v-if="row.blocked_at" class="ip-origin" :class="{ automated: row.source === 'automatic' }">
              {{ row.source === 'automatic' ? tr('自动封禁', 'Automatic') : tr('手动封禁', 'Manual') }}
            </span>
            <span v-else>—</span>
          </template>
          <template #cell-reason="{ row }">
            <div class="ip-reason">
              <div v-if="row.reason">{{ row.reason }}</div>
              <div v-if="row.note && row.note !== row.reason" :class="{ 'ip-sub': row.reason }">{{ row.note }}</div>
              <span v-if="!row.reason && !row.note">—</span>
            </div>
          </template>
          <template #cell-failures="{ row }">
            <span>{{ row.blocked_at && row.source === 'automatic' ? row.failures : '—' }}</span>
          </template>
          <template #cell-blocked_at="{ row }">
            <time v-if="row.blocked_at" :datetime="row.blocked_at">{{ formatDateTime(row.blocked_at) }}</time>
            <span v-else>—</span>
          </template>
          <template #cell-updated_at="{ row }">
            <time :datetime="row.updated_at">{{ formatDateTime(row.updated_at) }}</time>
            <small v-if="row.operator_id">{{ tr('管理员', 'Admin') }} #{{ row.operator_id }}</small>
          </template>
          <template #cell-actions="{ row }">
            <div class="ip-actions">
              <button v-for="action in availableActions[status]" :key="action" :data-action="action"
                :disabled="action === 'block' && row.ip === result?.client_ip"
                :title="action === 'block' && row.ip === result?.client_ip ? ownIPWarning : undefined"
                type="button" @click="openAction(action, row)">
                {{ action === 'allow' && status === 'blocked' ? tr('移至白名单', 'Move to allowlist') : actionLabel[action] }}
              </button>
            </div>
          </template>
          <template #empty>
            <div class="ip-empty">
              <Icon :name="search ? 'search' : 'shield'" size="lg" />
              <strong>{{ search ? tr('没有匹配的 IP', 'No matching IPs') : activeTab.empty }}</strong>
              <button v-if="search" type="button" class="btn btn-secondary" @click="clearSearch">
                {{ tr('清除搜索', 'Clear search') }}
              </button>
            </div>
          </template>
        </DataTable>
      </template>

      <template #pagination>
        <Pagination v-if="result?.total && !loadError && !loading" :total="result.total" :page="page"
          :page-size="pageSize" @update:page="page = $event" @update:page-size="resizePage" />
      </template>
    </TablePageLayout>

    <BaseDialog :show="!!action && !stepUp.visible.value" width="narrow" :title="dialogTitle" :show-close-button="!saving"
      :close-on-escape="!saving" @close="closeAction">
      <form v-if="action" id="ip-change-form" class="ip-form" @submit.prevent="submit">
        <label>
          {{ tr('IP 地址', 'IP address') }}
          <input v-model.trim="address" class="input" name="ip" autocomplete="off" spellcheck="false"
            maxlength="45" placeholder="IPv4 / IPv6" required :readonly="fromRow || reviewing" />
        </label>
        <p v-if="ipError" class="ip-error" role="alert">{{ ipError }}</p>
        <label>
          {{ action === 'block' ? tr('封禁原因（必填）', 'Reason (required)') : tr('操作备注（选填）', 'Note (optional)') }}
          <textarea v-model.trim="note" class="input" name="note" maxlength="200" rows="2"
            :required="action === 'block'" :readonly="reviewing" />
        </label>
        <p class="ip-explain" :class="{ serious: action === 'block' }">{{ consequences[action] }}</p>
        <p v-if="saveError" role="alert" class="ip-error">{{ saveError }}</p>
      </form>
      <template #footer>
        <div class="ip-dialog-actions">
          <button type="button" class="btn btn-secondary" :disabled="saving" @click="closeAction">{{ t('common.cancel') }}</button>
          <button v-if="reviewing && !fromRow" type="button" class="btn btn-secondary" :disabled="saving" @click="reviewing = false">
            {{ tr('返回修改', 'Edit') }}
          </button>
          <button type="submit" form="ip-change-form" class="btn" :class="action === 'block' && reviewing ? 'btn-danger' : 'btn-primary'"
            :disabled="!valid || saving" data-submit>
            <Icon v-if="saving" name="refresh" size="sm" class="animate-spin" />
            {{ needsReview ? tr('检查信息', 'Review') : dialogTitle }}
          </button>
        </div>
      </template>
    </BaseDialog>
    <TotpStepUpDialog :controller="stepUp" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { changeLoginIP, listLoginIPs, type IPEntry, type LoginIPAction, type LoginIPPage, type LoginIPStatus } from '@/api/admin/loginIPs'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { useStepUp, isStepUpBlocked, isStepUpCancelled, stepUpBlockReason } from '@/composables/useStepUp'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { formatDateTime } from '@/utils/format'
import { extractApiErrorMessage } from '@/utils/apiError'

const { t, locale } = useI18n()
const app = useAppStore()
const stepUp = useStepUp()
const tr = (zh: string, en: string) => locale.value.startsWith('en') ? en : zh

const status = ref<LoginIPStatus>('blocked')
const page = ref(1)
const maxPageSize = 200
const pageSize = ref(Math.min(getPersistedPageSize(), maxPageSize))
const query = ref('')
const search = ref('')
const loading = ref(true)
const result = ref<LoginIPPage>()
const loadError = ref('')
let request: AbortController | undefined
let searchTimer: ReturnType<typeof setTimeout> | undefined
let disposed = false

const tabs = computed(() => [
  { status: 'blocked', label: tr('封禁中', 'Blocked'), empty: tr('目前没有被封禁的 IP', 'No blocked IPs') },
  { status: 'allowed', label: tr('白名单', 'Allowlist'), empty: tr('尚未添加白名单 IP', 'No allowlisted IPs') },
  { status: 'released', label: tr('已解除', 'Released'), empty: tr('暂无解除记录', 'No releases yet') }
] as const)
const activeTab = computed(() => tabs.value.find(tab => tab.status === status.value)!)
const columns = computed(() => [
  { key: 'ip', label: tr('IP 地址', 'IP address') },
  { key: 'source', label: tr('封禁来源', 'Block source') },
  { key: 'reason', label: tr('封禁原因 / 备注', 'Reason / note') },
  { key: 'failures', label: tr('失败次数', 'Failures') },
  { key: 'blocked_at', label: tr('封禁时间', 'Blocked at') },
  ...(status.value === 'blocked' ? [] : [{
    key: 'updated_at',
    label: status.value === 'allowed' ? tr('加入时间', 'Added at') : tr('解除时间', 'Released at')
  }]),
  { key: 'actions', label: t('common.actions') }
])

function applySearch() {
  clearTimeout(searchTimer)
  search.value = query.value.trim()
  page.value = 1
}
function onInput() {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(applySearch, 280)
}
function clearSearch() {
  query.value = ''
  applySearch()
}
function switchTab(next: LoginIPStatus) {
  status.value = next
  applySearch()
}
function resizePage(size: number) {
  pageSize.value = Math.min(size, maxPageSize)
  page.value = 1
}

async function reload() {
  request?.abort()
  const current = new AbortController()
  request = current
  loading.value = true
  loadError.value = ''
  try {
    const data = await listLoginIPs({
      status: status.value, search: search.value, page: page.value, page_size: pageSize.value
    }, current.signal)
    if (current.signal.aborted) return
    if (!data?.counts || !Array.isArray(data.items)) {
      throw new Error(tr('登录保护接口暂不可用。', 'Login protection is unavailable.'))
    }
    const lastPage = Math.max(1, Math.ceil(data.total / pageSize.value))
    if (page.value > lastPage) {
      page.value = lastPage
      return
    }
    result.value = data
  } catch (error) {
    if (current.signal.aborted) return
    result.value = undefined
    loadError.value = extractApiErrorMessage(error, tr('加载失败，请重试。', 'Could not load IPs. Please retry.'))
  } finally {
    if (!current.signal.aborted) loading.value = false
  }
}
watch([status, page, pageSize, search], reload, { immediate: true })
onBeforeUnmount(() => {
  disposed = true
  stepUp.onCancel()
  clearTimeout(searchTimer)
  request?.abort()
})

const availableActions: Record<LoginIPStatus, LoginIPAction[]> = {
  blocked: ['unblock', 'allow'],
  allowed: ['remove_allow'],
  released: ['block', 'allow']
}
const actionLabel = computed(() => ({
  block: tr('封禁 IP', 'Block IP'),
  allow: tr('加入白名单', 'Allow IP'),
  unblock: tr('解除封禁', 'Unblock'),
  remove_allow: tr('移出白名单', 'Remove from allowlist')
}))
const consequences = computed(() => ({
  block: tr('将永久禁止此 IP 登录和注册。同一公网 IP 下的其他用户也会受到影响，只有管理员可以解除。', 'Everyone using this IP will be unable to log in or register until an administrator unblocks it.'),
  allow: tr('将解除此 IP 的已有封禁，并豁免自动封禁。登录验证和限频仍然生效。', 'This lifts any existing block and exempts the IP from automatic blocking. Authentication and rate limits still apply.'),
  unblock: tr('恢复此 IP 登录。此后再次达到失败阈值，仍会自动封禁。', 'Login will be restored. Future failed attempts can trigger another block.'),
  remove_allow: tr('取消自动封禁豁免，之前的封禁不会自动恢复。', 'The IP will no longer be exempt. Previous blocks will not be reinstated.')
}))
const action = ref<LoginIPAction>()
const address = ref('')
const note = ref('')
const fromRow = ref(false)
const reviewing = ref(false)
const saving = ref(false)
const saveError = ref('')
const needsReview = computed(() => !fromRow.value && !reviewing.value)
const dialogTitle = computed(() => {
  if (!action.value) return ''
  const label = actionLabel.value[action.value]
  return needsReview.value ? label : tr('确认' + label, 'Confirm ' + label.toLowerCase())
})
const ownIPWarning = computed(() => tr('不能封禁当前登录使用的 IP。', 'You cannot block your current IP.'))

// Use the browser parser for IPv6. Reject hostnames, ports, CIDR and shorthand IPv4.
function normalizedIP(input: string) {
  if (input.includes(':') && /^[0-9a-f:.]+$/i.test(input)) {
    try {
      const ipv6 = new URL('https://[' + input + ']').hostname.slice(1, -1)
      if (/^::ffff:[0-9a-f]{1,4}:[0-9a-f]{1,4}$/.test(ipv6)) {
        const [a, b] = ipv6.slice(7).split(':').map(value => parseInt(value, 16))
        return [a >> 8, a & 255, b >> 8, b & 255].join('.')
      }
      return ipv6
    } catch { return '' }
  }
  const parts = input.split('.')
  return parts.length === 4 && parts.every(p => /^(0|[1-9]\d{0,2})$/.test(p) && Number(p) <= 255) ? input : ''
}
const ip = computed(() => normalizedIP(address.value.trim()))
const ipError = computed(() => {
  if (!address.value) return ''
  if (!ip.value) return tr('请输入单个 IPv4 或 IPv6 地址。', 'Enter a single IPv4 or IPv6 address.')
  if (action.value === 'block' && (!result.value?.client_ip || ip.value === '::1' || ip.value.startsWith('127.'))) {
    return tr('无法识别当前 IP 或目标为回环地址，不能封禁。', 'Blocking is disabled for loopback targets or an unidentified current IP.')
  }
  if (action.value === 'block' && ip.value === normalizedIP(result.value?.client_ip || '')) return ownIPWarning.value
  return ''
})
const valid = computed(() => !!ip.value && !ipError.value && note.value.length <= 200 && (action.value !== 'block' || !!note.value.trim()))

function openAction(next: LoginIPAction, row?: IPEntry) {
  if (saving.value) return
  address.value = row?.ip || ''
  note.value = ''
  saveError.value = ''
  fromRow.value = !!row
  reviewing.value = false
  action.value = next
}
function closeAction() {
  if (!saving.value) action.value = undefined
}

async function submit() {
  if (saving.value || !valid.value || !action.value) return
  if (needsReview.value) {
    address.value = ip.value
    reviewing.value = true
    return
  }
  saving.value = true
  saveError.value = ''
  try {
    const payload = { ip: ip.value, action: action.value, note: note.value.trim() || undefined }
    const change = await stepUp.run(() => changeLoginIP(payload))
    if (disposed) return
    if (!change?.ip || !change.status) throw new Error(tr('未收到有效的操作结果，请刷新核实。', 'Invalid response. Refresh to verify the change.'))
    app.showSuccess(change.ip + ' · ' + tr('已更新', 'Updated'))
    action.value = undefined
    if (!fromRow.value && (change.status !== status.value || search.value || page.value !== 1)) {
      status.value = change.status
      clearSearch()
    } else {
      await reload()
    }
  } catch (error) {
    if (isStepUpCancelled(error)) return
    saveError.value = isStepUpBlocked(error)
      ? t(stepUpBlockReason(error) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled')
      : extractApiErrorMessage(error, tr('操作失败，请检查 IP 状态。', 'Could not make the change. Verify the IP status.'))
    reviewing.value = false
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.rule-line, .ip-notice, .ip-tools, .ip-tools-end, .ip-tabs, .ip-tabs button, .ip-actions, .ip-dialog-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.rule-line {
  padding: 11px 14px;
  background: var(--adm-surface);
  border: 1px solid var(--adm-line);
  border-radius: 9px;
  color: var(--adm-muted);
  line-height: 1.75;
  font-size: 13px;
}
.rule-line svg, .ip-notice svg { flex: none; color: var(--adm-accent) }
.rule-line strong { color: var(--adm-text); margin-right: 6px; font-weight: 600 }
.client-ip { margin-left: auto; font-size: 12px; flex: none; max-width: 26%; text-align: right }
.client-ip code { margin-left: 3px; color: var(--adm-text); overflow-wrap: anywhere }
.ip-notice { font-size: 12px; color: var(--adm-muted); margin: 9px 2px 0 }
.ip-tools { flex-wrap: wrap; margin-top: 14px; gap: 10px 14px }
.ip-tabs { gap: 16px; border-bottom: 1px solid var(--adm-line) }
.ip-tabs button {
  gap: 6px;
  min-height: 34px;
  font-size: 13px;
  margin-bottom: -1px;
  border-bottom: 2px solid transparent;
  color: var(--adm-muted);
}
.ip-tabs button[aria-pressed=true] {
  color: var(--adm-text);
  border-bottom-color: var(--adm-accent);
  font-weight: 600;
}
.ip-tabs span {
  color: var(--adm-muted);
  background: var(--adm-raised);
  padding: 0 6px;
  font-weight: 500;
  font-size: 11px;
  line-height: 18px;
  border-radius: 5px;
}
.ip-tabs button[aria-pressed=true] span { color: var(--adm-accent); background: var(--adm-selected) }
.ip-search { position: relative; min-width: 160px; flex: 1 0 176px; max-width: 300px }
.ip-search button { display: grid; place-items: center; position: absolute; inset: 0 0 0 auto; width: 34px; color: var(--adm-muted) }
.ip-search .input { width: 100%; padding-right: 36px }
.ip-tools-end { margin-left: auto; flex-wrap: wrap }
.ip-address { display: block; color: var(--adm-text); font-size: 13px; max-width: 23ch; overflow-wrap: anywhere; white-space: normal }
.ip-reason { white-space: pre-wrap; overflow-wrap: anywhere; min-width: 14ch; max-width: 48ch; line-height: 1.6 }
.login-ips :deep(.table-scroll-container) { container: ip-grid / inline-size }
@container ip-grid (max-width: 1160px) {
  .login-ips :deep(.table-wrapper .ip-reason) { max-width: 32ch }
  .login-ips :deep(.table-wrapper .ip-address) { max-width: 18ch }
  .login-ips :deep(.table-wrapper time) { display: block; max-width: 83px; white-space: normal }
}
@container ip-grid (max-width: 910px) {
  .login-ips :deep(.table-wrapper :is(th,td):not([colspan])) { padding-inline: 6px }
  .login-ips :deep(.table-wrapper .ip-actions) { flex-direction: column; gap: 0; align-items: flex-start }
  .login-ips :deep(.table-wrapper .ip-reason) { max-width: 23ch }
}
time { font-size: 12px; font-variant-numeric: tabular-nums }
.ip-sub, small { display: block; font-size: 12px; color: var(--adm-muted) }
.ip-origin { padding: 3px 7px; font-size: 12px; color: var(--adm-accent); background: var(--adm-selected); border-radius: 5px }
.ip-origin.automated { background: #d684131c; color: #995400 }
:global(.dark .login-ips .ip-origin.automated) { color: #f5be70 }
.ip-actions { gap: 3px; flex-wrap: wrap }
.ip-actions button { color: var(--adm-accent); padding: 5px 7px; font-size: 12px; border-radius: 5px }
.ip-actions button:enabled:hover { background: var(--adm-selected) }
.ip-actions button:disabled { opacity: .5; cursor: not-allowed }
.ip-tabs button:hover, .ip-search button:hover { color: var(--adm-text) }
.ip-empty {
  display: grid;
  place-items: center;
  gap: 12px;
  padding-block: clamp(18px, 8vh, 88px);
  text-align: center;
  color: var(--adm-muted);
  font-size: 14px;
  white-space: normal;
  overflow-wrap: anywhere;
}
.ip-empty svg { width: 28px; height: 28px }
.ip-empty strong { font-weight: 500; max-width: 42ch }
.ip-form { display: grid; gap: 14px; color: var(--adm-text); font-size: 13px }
.ip-form .input { display: block; width: 100%; margin-top: 6px }
.ip-form input { font-family: ui-monospace, monospace }
.ip-form .input:read-only { background: var(--adm-raised) }
.ip-explain, .ip-error { line-height: 1.65; font-size: 13px }
.ip-explain { color: var(--adm-muted) }
.ip-explain.serious, .ip-error { color: #b12840 }
:global(.dark .ip-explain.serious), :global(.dark .ip-error) { color: #ff93a4 }
.ip-dialog-actions { justify-content: flex-end; flex-wrap: wrap }
@media (max-width: 760px) {
  .rule-line { flex-wrap: wrap; gap: 4px; padding: 9px 12px; font-size: 12px }
  .rule-line svg { display: none }
  .client-ip { max-width: 100%; margin-left: 0; text-align: left }
  .ip-search { flex-basis: 100%; max-width: 100% }
  .ip-tabs { flex-wrap: wrap; gap: 0 12px }
  .ip-tabs button { font-size: 12px }
  .ip-tools { gap: 9px }
  .ip-tools-end { margin-left: 0; width: 100%; gap: 6px }
  .ip-tools-end .btn { padding-inline: 8px; font-size: 12px }
  .ip-address { max-width: none }
  .ip-actions { justify-content: flex-end }
  .ip-actions button { min-height: 34px; padding-inline: 10px; font-size: 13px }
}
</style>
