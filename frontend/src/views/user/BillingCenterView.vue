<template>
  <UserWorkspaceLayout>
    <div class="ledger">
      <div class="ledger-top" :class="{ solo: !showSubscriptions }">
        <section class="funds">
          <svg viewBox="0 0 320 260" aria-hidden="true">
            <defs>
              <linearGradient id="ledger-wave" x1="0" y1="0" x2="1" y2="1">
                <stop stop-color="#65ddea" /><stop offset=".54" stop-color="#8baaff" /><stop offset="1" stop-color="#bb82ff" />
              </linearGradient>
            </defs>
            <g fill="none" stroke="url(#ledger-wave)" stroke-width=".9">
              <ellipse v-for="n in 28" :key="n" cx="192" cy="131" :rx="143 - n * 1.7" :ry="49 + n * .8"
                :transform="'rotate(' + (-52 + n * 2.9) + ' 192 131)'" />
            </g>
          </svg>
          <h2><Icon name="creditCard" size="sm" />可用余额</h2>
          <strong><small>$</small>{{ balance.toFixed(2) }}</strong>
          <p v-if="low" class="caution">余额已低于提醒阈值</p>
          <p v-else>用于按量计费的请求</p>
          <div class="links">
            <RouterLink v-if="showPayment && menu?.purchase !== false" class="fund" to="/purchase"><Icon name="plus" size="sm" />充值余额</RouterLink>
            <RouterLink to="/redeem"><Icon name="gift" size="sm" />兑换码</RouterLink>
          </div>
        </section>

        <section v-if="showSubscriptions" class="allowance">
          <header>
            <h2><Icon name="badge" size="sm" />订阅额度</h2>
            <RouterLink v-if="menu?.subscriptions !== false" to="/subscriptions">查看用量<Icon name="chevronRight" size="xs" /></RouterLink>
          </header>
          <div v-if="subscriptionError" class="placeholder">订阅读取失败 <button @click="loadSubscriptions">重试</button></div>
          <template v-else-if="active">
            <div class="plan-row">
              <select v-if="subscriptions.length > 1" v-model.number="selected" aria-label="切换订阅">
                <option v-for="sub in subscriptions" :key="sub.id" :value="sub.id">{{ nameOf(sub) }}</option>
              </select>
              <strong v-else>{{ nameOf(active) }}</strong>
              <span>{{ active.expires_at ? dateOnly(active.expires_at) + ' 到期' : '长期有效' }}</span>
            </div>
            <div v-for="quota in quotas" :key="quota.key" class="meter">
              <div><span>{{ quota.label }}已用</span><span><b>${{ quota.used.toFixed(2) }}</b> / ${{ quota.limit.toFixed(2) }}</span></div>
              <progress :aria-label="quota.label + '已用额度'" :max="quota.limit" :value="quota.used" :class="{ near: quota.percentage >= 90 }" />
            </div>
            <p v-if="!quotas.length">当前订阅未设置日、周或月额度上限。</p>
          </template>
          <div v-else-if="subscriptionStore.loading" class="placeholder">正在读取订阅…</div>
          <div v-else class="placeholder">
            暂无生效中的订阅
            <RouterLink v-if="showPayment && menu?.['subscription-plans'] !== false" to="/subscription-plans">浏览套餐<Icon name="arrowRight" size="sm" /></RouterLink>
          </div>
        </section>
      </div>

      <section v-if="showPayment" class="transactions">
        <header>
          <h2>最近订单</h2>
          <RouterLink to="/orders">全部订单<Icon name="chevronRight" size="xs" /></RouterLink>
        </header>
        <div v-if="ordersError" class="placeholder">订单读取失败 <button @click="loadOrders">重试</button></div>
        <div v-else-if="loadingOrders" class="placeholder">正在读取订单…</div>
        <div v-else-if="!orders.length" class="placeholder">还没有订单，充值或订阅后会显示在这里。</div>
        <ul v-else>
          <li v-for="order in orders" :key="order.id">
            <i :class="order.order_type"><Icon :name="order.order_type === 'subscription' ? 'badge' : order.order_type === 'shop' ? 'gift' : 'creditCard'" /></i>
            <div class="kind">
              <strong>{{ order.order_type === 'subscription' ? '套餐订阅' : order.order_type === 'shop' ? '商城订单' : '余额充值' }}</strong>
              <small>{{ order.out_trade_no || '#' + order.id }}</small>
            </div>
            <time>{{ formatDateTimeToMinute(order.created_at) }}</time>
            <span class="method">{{ t('payment.methods.' + order.payment_type, order.payment_type) }}</span>
            <strong class="amount">{{ currencySymbol(order.currency) }}{{ order.pay_amount.toFixed(2) }}</strong>
            <div class="status"><OrderStatusBadge :status="order.status" /></div>
          </li>
        </ul>
      </section>
    </div>
  </UserWorkspaceLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import UserWorkspaceLayout from '@/components/layout/UserWorkspaceLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import OrderStatusBadge from '@/components/payment/OrderStatusBadge.vue'
import { currencySymbol } from '@/components/payment/currency'
import { useAppStore, useSubscriptionStore, useAuthStore } from '@/stores'
import { paymentAPI } from '@/api/payment'
import type { PaymentOrder, SubscriptionPlan } from '@/types/payment'
import type { UserSubscription } from '@/types'
import { formatDateTimeToMinute } from '@/utils/format'
import { subscriptionQuotas } from '@/utils/subscriptionQuota'

const { t } = useI18n()
const auth = useAuthStore()
const app = useAppStore()
const subscriptionStore = useSubscriptionStore()
const balance = computed(() => Number(auth.user?.balance || 0))
const low = computed(() => {
  const threshold = app.cachedPublicSettings?.balance_low_notify_threshold ?? 0
  return threshold > 0 && balance.value <= threshold
})
const menu = computed(() => app.cachedPublicSettings?.user_menu_config?.visibility)
const showPayment = computed(() => app.cachedPublicSettings?.payment_enabled === true)
const showSubscriptions = computed(() => app.cachedPublicSettings?.subscription_enabled !== false)
const selected = ref<number>()
const subscriptions = computed(() => subscriptionStore.activeSubscriptions)
const active = computed(() => subscriptions.value.find(item => item.id === selected.value) || subscriptions.value[0])
const quotas = computed(() => active.value ? subscriptionQuotas(active.value) : [])
const plans = ref<SubscriptionPlan[]>([])
const subscriptionError = ref(false)
const orders = ref<PaymentOrder[]>([])
const loadingOrders = ref(false)
const ordersError = ref(false)

function nameOf(sub: UserSubscription) {
  const group = sub.group?.name || '订阅 #' + sub.group_id
  const plan = plans.value.find(p => p.id === sub.plan_id)
  return plan ? group.replace(/\s*订阅$/, '') + ' ' + plan.name : group
}

function dateOnly(value: string) {
  return new Date(value).toLocaleDateString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit' })
}

async function loadSubscriptions() {
  subscriptionError.value = false
  try {
    const list = await subscriptionStore.fetchActiveSubscriptions()
    selected.value = list[0]?.id
  } catch {
    subscriptionError.value = true
  }
}

async function loadOrders() {
  ordersError.value = false
  loadingOrders.value = true
  try {
    const response = await paymentAPI.getMyOrders({ page: 1, page_size: 6 })
    orders.value = response.data.items || []
  } catch {
    ordersError.value = true
  } finally {
    loadingOrders.value = false
  }
}

watch(showPayment, enabled => { if (enabled) loadOrders() }, { immediate: true })
watch([showPayment, showSubscriptions, () => subscriptions.value.length], ([pay, subs, count]) => {
  if (pay && subs && count) paymentAPI.getPlans().then(res => { plans.value = res.data }).catch(() => { plans.value = [] })
}, { immediate: true })
onMounted(() => { if (showSubscriptions.value) loadSubscriptions() })
</script>

<style scoped>
.ledger { display:grid; gap:20px; font-size:13px; color:var(--soft); font-variant-numeric:tabular-nums }
.ledger section { min-width:0; border:1px solid var(--edge); border-radius:18px; padding:clamp(18px,2vw,30px); background:var(--panel) }
.ledger-top { display:grid; grid-template-columns:1fr 1.18fr; gap:20px }
.ledger-top.solo { grid-template-columns:1fr }
.ledger header,.ledger h2,.ledger a,.links,.plan-row,.meter div,.placeholder { display:flex; align-items:center }
.ledger header,.plan-row,.meter div { justify-content:space-between; gap:12px }
.ledger h2 { font-size:16px; font-weight:600; gap:9px; color:var(--fg) }
.ledger h2 :deep(svg) { color:var(--cyan) }
.ledger a,.ledger button { color:var(--accent); gap:5px }
.ledger a:hover,.ledger button:hover { color:var(--ui-ink-light,white) }
.ledger .funds {
  display:flex; flex-direction:column; align-items:flex-start; isolation:isolate; position:relative; overflow:hidden;
  background:radial-gradient(ellipse at 95% 18%,var(--ui-wash-glow,#283255),transparent 53%),linear-gradient(115deg,var(--ui-wash,#132436),var(--ui-wash-end,#191c32));
  border-color:var(--ui-line-light,#2d3c54);
}
.funds > svg { position:absolute; right:-1%; height:110%; top:-5%; width:58%; opacity:.55; z-index:-1; pointer-events:none }
.funds strong { color:var(--fg); font-size:clamp(35px,3.1vw,54px); letter-spacing:-.04em; font-weight:600; line-height:1.25; margin:25px 0 5px; overflow-wrap:anywhere; max-width:100% }
.funds small { font-size:.65em; margin-right:5px; color:var(--cyan) }
.funds p { padding-bottom:28px }
.caution { color:var(--ui-warning,#ffbf86) }
.links { margin-top:auto; gap:10px; flex-wrap:wrap }
.links a { padding:11px 16px; border-radius:10px; border:1px solid var(--ui-line-light,#ffffff26); background:var(--ui-surface,#1c2539); color:var(--fg); font-weight:550 }
.links a.fund { background:linear-gradient(112deg,var(--ui-primary,#95e4ff),var(--ui-primary-end,#aca2ff)); color:var(--ui-on-primary,#0c172e); border:none }
.links a:hover { filter:brightness(1.1) }
.allowance { display:flex; flex-direction:column }
.plan-row { flex-wrap:wrap; margin:22px 0 4px; font-size:12px }
.plan-row strong { color:var(--fg); font-size:17px }
.plan-row select { max-width:100%; padding:6px; background:var(--tile); color:var(--fg); border-radius:7px }
.meter { margin-top:15px; font-size:12px }
.meter b { font-weight:550; color:var(--fg) }
progress { display:block; appearance:none; width:100%; height:6px; margin-top:7px; border:0; border-radius:8px; overflow:hidden; background:var(--ui-line-light,#292f40); --fill:linear-gradient(90deg,#6ee1d4,#85baff) }
progress.near { --fill:var(--ui-warning,#f6ae68) }
progress::-webkit-progress-bar { background:var(--ui-line-light,#292f40) }
progress::-webkit-progress-value { background:var(--fill); border-radius:8px }
progress::-moz-progress-bar { background:var(--fill) }
.placeholder { flex:1; min-height:130px; justify-content:center; gap:10px; flex-wrap:wrap }
.transactions header { margin-bottom:18px }
.transactions li { display:grid; align-items:center; grid-template-columns:38px 1.5fr 1fr .6fr 1fr minmax(80px,auto); gap:14px; border-top:1px solid var(--edge); padding:18px 0 }
.transactions li:last-child { padding-bottom:0 }
.transactions i { display:grid; place-items:center; height:38px; border-radius:11px; color:var(--ui-good,#70dcca); background:var(--ui-good-tint,#15302e) }
.transactions i.subscription { color:var(--ui-violet,#bbabff); background:var(--ui-violet-tint,#29233f) }
.transactions strong { color:var(--fg); font-weight:550; font-size:14px }
.kind { min-width:0 }
.kind small { display:block; margin-top:3px; overflow-wrap:anywhere; font-size:12px }
.amount,.status { text-align:right }
@media(max-width:1050px) {
  .ledger-top { grid-template-columns:minmax(0,1fr) }
  .ledger,.ledger-top { gap:14px }
  .transactions li { grid-template-columns:38px 1fr auto auto; gap:6px 12px }
  .transactions i { grid-row:1/3 }
  .transactions time { grid-column:2; grid-row:2; font-size:12px }
  .amount { grid-row:1; grid-column:4 }
  .status { grid-row:2; grid-column:4 }
  .method { grid-row:1; grid-column:3 }
}
@media(max-width:600px) {
  .method,.kind small { display:none }
  .transactions li { grid-template-columns:38px minmax(0,1fr) 0 auto; column-gap:9px }
  .transactions time { grid-column:2/4 }
  .funds > svg { opacity:.35 }
}
</style>
