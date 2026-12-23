<template>
  <UserWorkspaceLayout>
    <div class="voucher-page">
      <div class="voucher-top">
        <form class="voucher-panel voucher-form" @submit.prevent="handleRedeem">
          <h2><span class="voucher-icon"><Icon name="gift" size="md" /></span>{{ t('redeem.activate') }}</h2>
          <p>{{ t('redeem.activateDescription') }}</p>
          <div class="voucher-entry">
            <div class="voucher-field" :class="{ invalid: errorMessage }">
              <label for="code" class="sr-only">{{ t('redeem.redeemCodeLabel') }}</label>
              <input
                id="code" ref="codeInput" v-model="redeemCode" type="text"
                :placeholder="t('redeem.redeemCodePlaceholder')" :disabled="submitting"
                :aria-invalid="!!errorMessage" aria-describedby="code-help"
                autocomplete="off" autocapitalize="off" spellcheck="false" @input="clearNotice"
              />
              <button type="button" :disabled="submitting" @click="pasteCode">
                <Icon name="clipboard" size="sm" />{{ t('redeem.paste') }}
              </button>
            </div>
            <button class="voucher-submit" type="submit" :disabled="!redeemCode.trim() || submitting">
              {{ submitting ? t('redeem.redeeming') : t('redeem.apply') }}
              <Icon v-if="!submitting" name="arrowRight" size="sm" />
            </button>
          </div>
          <small id="code-help">{{ t('redeem.redeemCodeHint') }} · {{ t('redeem.codeRule1') }}</small>
          <div v-if="errorMessage" class="voucher-failure" role="alert">{{ errorMessage }}</div>
          <div v-if="redeemResult" class="voucher-success" role="status">
            <strong><Icon name="checkCircle" size="sm" />{{ t('redeem.redeemSuccess') }}</strong>
            <span>{{ redeemResult.message }}</span>
            <span v-if="redeemResult.type === 'balance'">{{ t('redeem.added') }} ${{ redeemResult.value.toFixed(2) }}</span>
            <span v-else-if="redeemResult.type === 'concurrency'">{{ t('redeem.added') }} {{ redeemResult.value }} {{ t('redeem.concurrentRequests') }}</span>
            <span v-else-if="redeemResult.type === 'subscription'">
              {{ redeemResult.group_name || t('redeem.subscriptionAssigned') }}
              <template v-if="redeemResult.validity_days">{{ t('redeem.subscriptionDays', { days: redeemResult.validity_days }) }}</template>
            </span>
            <span v-if="redeemResult.new_balance != null">{{ t('redeem.newBalance') }} ${{ redeemResult.new_balance.toFixed(2) }}</span>
            <span v-if="redeemResult.new_concurrency != null">{{ t('redeem.newConcurrency') }} {{ redeemResult.new_concurrency }}</span>
          </div>
          <small v-if="contactInfo">{{ t('redeem.codeRule3') }} · {{ contactInfo }}</small>
        </form>
        <aside class="voucher-panel voucher-balance">
          <svg aria-hidden="true" viewBox="0 0 440 210" preserveAspectRatio="xMaxYMid slice" fill="none">
            <defs>
              <linearGradient id="voucher-ink" x1="0" x2="1" y1="1" y2="0">
                <stop stop-color="#6487ff" stop-opacity="0" />
                <stop offset=".5" stop-color="#7dc8ff" />
                <stop offset="1" stop-color="#ba93ff" />
              </linearGradient>
            </defs>
            <g stroke="url(#voucher-ink)" stroke-width="0.85">
              <path v-for="n in 38" :key="n" :d="`M 36 ${194 + n * 2} C 200 ${240 - n * 5}, 256 ${-100 + n * 10}, 495 ${75 - n * 4}`" />
            </g>
          </svg>
          <div>
            <p><Icon name="creditCard" size="sm" />{{ t('redeem.currentBalance') }}</p>
            <strong>${{ user?.balance?.toFixed(2) ?? '—' }}</strong>
          </div>
          <div class="voucher-limit"><Icon name="bolt" size="sm" />{{ t('redeem.concurrencyLimit') }} <b>{{ user?.concurrency ?? '—' }}</b></div>
        </aside>
      </div>

      <section class="voucher-panel voucher-history" :aria-busy="loadingHistory">
        <header>
          <h2>{{ t('redeem.changes') }} <span v-if="historyTotal">{{ historyTotal }}</span></h2>
          <button type="button" :disabled="loadingHistory" @click="fetchHistory(historyPage)">
            <Icon name="refresh" size="sm" :class="{ 'animate-spin': loadingHistory }" />{{ t('redeem.refreshHistory') }}
          </button>
        </header>
        <p v-if="historyFailed" class="voucher-failure" role="alert">{{ t('redeem.historyLoadFailed') }}</p>
        <div v-if="history.length" class="voucher-list">
          <div class="voucher-head">
            <span>{{ t('redeem.kind') }}</span><span>{{ t('redeem.source') }}</span>
            <span>{{ t('redeem.date') }}</span><span>{{ t('redeem.change') }}</span>
          </div>
          <article v-for="item in history" :key="item.id">
            <div class="voucher-kind">
              <span class="voucher-icon" :class="{ credit: isBalanceType(item.type) }">
                <Icon :name="isBalanceType(item.type) ? 'creditCard' : isSubscriptionType(item.type) ? 'sparkles' : 'bolt'" size="sm" />
              </span>
              <div>{{ getHistoryItemTitle(item) }}<small v-if="item.notes">{{ item.notes }}</small></div>
            </div>
            <span v-if="isAdminAdjustment(item.type)">{{ t('redeem.adminAdjustment') }}</span>
            <code v-else>{{ item.code ? item.code.slice(0, 8) + '...' : '—' }}</code>
            <time :datetime="item.used_at">{{ formatDateTime(item.used_at) }}</time>
            <b :class="{ debit: item.value < 0 }">{{ formatHistoryValue(item) }}</b>
          </article>
        </div>
        <div v-else-if="!historyFailed" class="voucher-empty" role="status">
          <Icon :name="loadingHistory ? 'refresh' : 'clock'" :class="{ 'animate-spin': loadingHistory }" size="lg" />
          {{ loadingHistory ? t('common.loading') : t('redeem.historyWillAppear') }}
        </div>
        <footer v-show="historyTotal > 20 || historyPageSize !== 20">
          <label>{{ t('pagination.perPage') }}
            <select v-model.number="historyPageSize" :disabled="loadingHistory" @change="fetchHistory(1)">
              <option v-for="size in [20, 50, 100]" :key="size" :value="size">{{ size }}</option>
            </select>
          </label>
          <div>
            <button type="button" :disabled="loadingHistory || historyPage <= 1" @click="fetchHistory(historyPage - 1)">{{ t('pagination.previous') }}</button>
            {{ historyPage }} / {{ Math.max(1, Math.ceil(historyTotal / historyPageSize)) }}
            <button type="button" :disabled="loadingHistory || historyPage * historyPageSize >= historyTotal" @click="fetchHistory(historyPage + 1)">{{ t('pagination.next') }}</button>
          </div>
        </footer>
      </section>
    </div>
  </UserWorkspaceLayout>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { useSubscriptionStore } from '@/stores/subscriptions'
import { redeemAPI, authAPI, type RedeemHistoryItem } from '@/api'
import UserWorkspaceLayout from '@/components/layout/UserWorkspaceLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTime } from '@/utils/format'

const { t } = useI18n()
const authStore = useAuthStore()
const appStore = useAppStore()
const subscriptionStore = useSubscriptionStore()

const user = computed(() => authStore.user)

const redeemCode = ref('')
const submitting = ref(false)
const codeInput = ref<HTMLInputElement>()
const historyFailed = ref(false)
const redeemResult = ref<{
  message: string
  type: string
  value: number
  new_balance?: number
  new_concurrency?: number
  group_name?: string
  validity_days?: number
} | null>(null)
const errorMessage = ref('')

function clearNotice() {
  errorMessage.value = ''
  redeemResult.value = null
}

async function pasteCode() {
  const previous = redeemCode.value
  try {
    const text = await navigator.clipboard.readText()
    if (submitting.value || redeemCode.value !== previous) return
    if (!text.trim()) {
      appStore.showWarning(t('redeem.pleaseEnterCode'))
      return
    }
    redeemCode.value = text.trim()
    clearNotice()
  } catch {
    appStore.showWarning(t('redeem.pasteFailed'))
  } finally {
    codeInput.value?.focus()
  }
}

// History data
const history = ref<RedeemHistoryItem[]>([])
const loadingHistory = ref(false)
const historyPage = ref(1)
const historyPageSize = ref(20)
const historyTotal = ref(0)
let historyRequest = 0
let loadedHistoryPageSize = 20
const contactInfo = ref('')

// Helper functions for history display
const isBalanceType = (type: string) => {
  return type === 'balance' || type === 'admin_balance'
}

const isSubscriptionType = (type: string) => {
  return type === 'subscription'
}

const isAdminAdjustment = (type: string) => {
  return type === 'admin_balance' || type === 'admin_concurrency'
}

const getHistoryItemTitle = (item: RedeemHistoryItem) => {
  if (item.type === 'balance') {
    return t('redeem.balanceAddedRedeem')
  } else if (item.type === 'admin_balance') {
    return item.value >= 0 ? t('redeem.balanceAddedAdmin') : t('redeem.balanceDeductedAdmin')
  } else if (item.type === 'concurrency') {
    return t('redeem.concurrencyAddedRedeem')
  } else if (item.type === 'admin_concurrency') {
    return item.value >= 0 ? t('redeem.concurrencyAddedAdmin') : t('redeem.concurrencyReducedAdmin')
  } else if (item.type === 'subscription') {
    return t('redeem.subscriptionAssigned')
  }
  return t('common.unknown')
}

const formatHistoryValue = (item: RedeemHistoryItem) => {
  if (isBalanceType(item.type)) {
    const sign = item.value >= 0 ? '+' : ''
    return `${sign}$${item.value.toFixed(2)}`
  } else if (isSubscriptionType(item.type)) {
    // 订阅类型显示有效天数和分组名称
    const days = item.validity_days || Math.round(item.value)
    const groupName = item.group?.name || ''
    return groupName ? `${days}${t('redeem.days')} - ${groupName}` : `${days}${t('redeem.days')}`
  } else {
    const sign = item.value >= 0 ? '+' : ''
    return `${sign}${item.value} ${t('redeem.requests')}`
  }
}

const fetchHistory = async (page = 1) => {
  const request = ++historyRequest
  const pageSize = historyPageSize.value
  loadingHistory.value = true
  historyFailed.value = false
  try {
    const result = await redeemAPI.getHistory(page, pageSize)
    if (request !== historyRequest) return
    history.value = result.items
    historyTotal.value = result.total
    historyPage.value = page
    historyPageSize.value = pageSize
    loadedHistoryPageSize = pageSize
  } catch (error) {
    if (request !== historyRequest) return
    historyFailed.value = true
    historyPageSize.value = loadedHistoryPageSize
    appStore.showError(t('redeem.historyLoadFailed'))
    console.error('Failed to fetch history:', error)
  } finally {
    if (request === historyRequest) loadingHistory.value = false
  }
}

const handleRedeem = async () => {
  if (submitting.value) return
  if (!redeemCode.value.trim()) {
    appStore.showError(t('redeem.pleaseEnterCode'))
    return
  }

  submitting.value = true
  errorMessage.value = ''
  redeemResult.value = null

  try {
    const result = await redeemAPI.redeem(redeemCode.value.trim())

    redeemResult.value = result

    // Refresh user data to get updated balance/concurrency
    try {
      await authStore.refreshUser()
    } catch (error) {
      console.error('Failed to refresh user after redeem:', error)
      appStore.showWarning(t('redeem.userRefreshFailed'))
    }

    // If subscription type, immediately refresh subscription status
    if (result.type === 'subscription') {
      try {
        await subscriptionStore.fetchActiveSubscriptions(true) // force refresh
      } catch (error) {
        console.error('Failed to refresh subscriptions after redeem:', error)
        appStore.showWarning(t('redeem.subscriptionRefreshFailed'))
      }
    }

    // Clear the input
    redeemCode.value = ''

    // Refresh history
    await fetchHistory()

    // Show success toast
    appStore.showSuccess(t('redeem.codeRedeemSuccess'))
  } catch (error) {
    const { response, message } = (error ?? {}) as { response?: { data?: { detail?: string } }, message?: string }
    errorMessage.value = response?.data?.detail || message || t('redeem.failedToRedeem')

    appStore.showError(t('redeem.redeemFailed'))
  } finally {
    submitting.value = false
  }
}

onMounted(async () => {
  fetchHistory()
  try {
    const settings = await authAPI.getPublicSettings()
    contactInfo.value = settings.contact_info || ''
  } catch (error) {
    console.error('Failed to load contact info:', error)
  }
})
</script>

<style scoped>
.voucher-page { display:grid; gap:20px; color:var(--fg); font-size:14px; font-variant-numeric:tabular-nums }
.voucher-top { display:grid; grid-template-columns:minmax(0,1.7fr) minmax(280px,1fr); gap:20px }
.voucher-panel { border:1px solid var(--edge); background:var(--panel); border-radius:18px; min-width:0 }
.voucher-form,.voucher-balance { padding:clamp(22px,2vw,34px) }
.voucher-page :is(h2,button,header,footer,footer>div,.voucher-icon,.voucher-limit,.voucher-kind,.voucher-balance p,.voucher-success strong) {
  display:flex; align-items:center; gap:9px
}
.voucher-page h2 { margin:0; color:var(--fg); font-size:18px; font-weight:650 }
.voucher-form h2 { font-size:21px; gap:12px }
.voucher-icon { border-radius:11px; background:var(--ui-selection,#202d4a); color:var(--ui-link,#9fc8ff); justify-content:center; width:36px; height:36px; flex-shrink:0 }
.voucher-form p { margin:12px 0 24px; color:var(--soft); line-height:1.7 }
.voucher-page small { display:block; color:var(--soft); margin-top:12px; font-size:12px; overflow-wrap:anywhere }
.voucher-entry { display:flex; gap:12px }
.voucher-field { display:flex; min-width:0; flex:1; border:1px solid var(--ui-line-light,#374055); background:var(--ui-subtle,#0e1119); border-radius:12px; padding:0 14px; align-items:center }
.voucher-field:focus-within { border-color:var(--ui-focus,#82b5ff); box-shadow:0 0 0 3px #80b3ff16 }
.voucher-field.invalid { border-color:var(--ui-danger,#d07878) }
.voucher-field input { flex:1; min-width:0; height:49px; border:none; color:var(--fg); padding:0; font-size:15px; background:transparent; outline:none; box-shadow:none }
.voucher-field input::placeholder { color:var(--ui-quiet,#858fa6) }
.voucher-page button { font-size:13px; color:var(--soft); justify-content:center; gap:6px; transition:background-color .18s,color .18s }
.voucher-page button:disabled { opacity:.55; cursor:not-allowed }
.voucher-page button:hover:enabled { color:var(--ui-ink-light,#fff) }
.voucher-field button { border-left:1px solid var(--edge); padding-left:14px; color:var(--accent) }
.voucher-page .voucher-submit { border-radius:12px; padding:0 24px; min-height:48px; color:var(--ui-on-primary,#11182b); font-size:15px; font-weight:650; background:linear-gradient(110deg,var(--ui-primary,#8cdfff),var(--ui-primary-end,#afa7ff)) }
.voucher-page .voucher-submit:hover:enabled { color:var(--ui-on-primary,#0b1120); filter:brightness(1.08) }
.voucher-balance { position:relative; display:flex; flex-direction:column; justify-content:space-between; gap:32px; overflow:hidden; isolation:isolate; border-color:var(--ui-line-light,#354364); background:radial-gradient(ellipse at 80% 110%, var(--ui-wash-glow,#41397488),transparent 70%), linear-gradient(115deg,var(--ui-wash,#15223e),var(--ui-wash,#182a44) 50%,var(--ui-wash-end,#24234c)) }
.voucher-balance > svg { position:absolute; z-index:-1; inset:0; height:100%; width:100%; opacity:.48; mask-image:linear-gradient(90deg,transparent,#000 80%) }
.voucher-balance p,.voucher-limit { color:var(--ui-secondary,#c2d5f9); margin:0 }
.voucher-balance strong { display:block; margin-top:8px; font-size:clamp(28px,2.5vw,42px); font-weight:630; letter-spacing:-.035em; overflow-wrap:anywhere }
.voucher-limit { font-size:13px; border-top:1px solid var(--ui-line-light,#ccd9ff26); padding-top:16px }
.voucher-limit b { color:var(--ui-ink-light,white); margin-left:auto; font-size:16px }
.voucher-failure,.voucher-success { padding:13px 15px; margin-top:16px; font-size:13px; border-radius:10px; overflow-wrap:anywhere }
.voucher-failure { color:var(--ui-danger,#ffa6aa); background:#eb667313 }
.voucher-success { color:var(--ui-good,#70e6c3); background:#37dba512; display:flex; flex-wrap:wrap; gap:10px }
.voucher-history { overflow:hidden }
.voucher-history header,.voucher-history footer { justify-content:space-between; flex-wrap:wrap; padding:20px 24px }
.voucher-history header span { font-size:12px; color:var(--soft); background:var(--tile); padding:3px 9px; border-radius:9px }
.voucher-history :is(button,select) { border:1px solid var(--edge); background:var(--tile); padding:7px 12px; border-radius:9px; font-size:12px }
.voucher-history button:hover:enabled { background:var(--ui-hover,#28324a) }
.voucher-history .voucher-failure { margin:0 20px 16px }
.voucher-list article,.voucher-head { display:grid; grid-template-columns:1.2fr .88fr 1fr 1fr; align-items:center; gap:12px; padding:16px 24px; border-top:1px solid var(--edge); color:var(--soft); font-size:13px; overflow-wrap:anywhere }
.voucher-head { background:var(--ui-subtle,#ffffff03); padding-block:11px; font-size:12px }
.voucher-kind { color:var(--fg); font-size:14px; gap:12px }
.voucher-kind small { margin-top:4px }
.voucher-kind .credit { color:var(--ui-good,#6ee7cf); background:var(--ui-good-tint,#173334) }
.voucher-list b,.voucher-head span:last-child { text-align:right }
.voucher-list b { color:var(--ui-good,#68e1c1); font-size:15px; font-weight:600 }
.voucher-list .debit { color:var(--ui-danger,#ffa6aa) }
.voucher-empty { display:grid; gap:12px; justify-items:center; padding:58px 15px; color:var(--soft); border-top:1px solid var(--edge) }
.voucher-history footer { border-top:1px solid var(--edge); font-size:13px; color:var(--soft) }
@media (max-width:1050px) {
  .voucher-top { grid-template-columns:minmax(0,1fr) }
  .voucher-balance { flex-direction:row; align-items:center; gap:12px }
  .voucher-limit { padding:0; border:0; flex-wrap:wrap }
}
@media (max-width:820px) {
  .voucher-head { display:none }
  .voucher-list article { grid-template-columns:1fr auto; font-size:12px; gap:9px }
  .voucher-list b { grid-column:2; grid-row:1; max-width:35vw; font-size:14px }
  .voucher-kind { font-size:13px }
  .voucher-list time { text-align:right }
  .voucher-history header,.voucher-history footer,.voucher-list article { padding:16px }
}
@media (max-width:600px) {
  .voucher-top,.voucher-page { gap:14px }
  .voucher-form,.voucher-balance { padding:18px }
  .voucher-balance strong { font-size:24px }
  .voucher-history h2 { font-size:15px }
  .voucher-history header button { font-size:12px; padding:6px 9px }
  .voucher-entry { flex-direction:column }
  .voucher-form p { font-size:13px; margin:12px 0 18px }
  .voucher-kind .voucher-icon { display:none }
}
</style>
