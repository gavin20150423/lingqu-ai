<template>
  <UserWorkspaceLayout>
    <div class="lingqu-console-page lingqu-console-page--purchase lingqu-billing-page">
      <div v-if="loading" class="recharge-loading" role="status">
        <span class="recharge-spinner" aria-hidden="true"></span>
        {{ t('common.loading') }}
      </div>
      <template v-else>
        <header
          v-if="activeTab === 'recharge' && paymentPhase === 'select' && !checkout.balance_disabled"
          class="recharge-header"
        >
          <p><Icon name="user" size="sm" />{{ t('payment.rechargeAccount') }} <b>{{ user?.username || user?.email || '—' }}</b></p>
          <nav v-if="paymentEnabled && (showBillingLinks || showPlanLink)" class="recharge-actions" aria-label="充值快捷操作">
            <RouterLink v-if="showBillingLinks && availableBalanceMethods.length" to="/redeem"><Icon name="gift" size="sm" />兑换码</RouterLink>
            <RouterLink v-if="showBillingLinks" to="/orders"><Icon name="document" size="sm" />订单记录</RouterLink>
            <RouterLink v-if="showPlanLink" to="/subscription-plans"><Icon name="badge" size="sm" />订阅套餐</RouterLink>
          </nav>
        </header>

        <section v-if="!paymentEnabled" class="payment-closed recharge-panel">
          <Icon name="creditCard" size="xl" class="recharge-icon" />
          <div role="status">
            <h2>{{ subscriptionOnly ? '订阅套餐暂未开放' : '充值暂未开放' }}</h2>
            <p>本站尚未开启自助支付，你可以先查看账户信息<span v-if="menu?.keys !== false">或创建 API 密钥</span>。</p>
          </div>
          <nav class="recharge-actions">
            <RouterLink v-if="menu?.keys !== false" to="/keys?create=1"><Icon name="key" size="sm" /> 创建 Key</RouterLink>
            <RouterLink to="/profile"><Icon name="user" size="sm" /> 查看账户</RouterLink>
          </nav>
        </section>
        <section v-else-if="checkout.balance_disabled && !subscriptionEnabled && paymentPhase === 'select'" class="payment-closed recharge-panel" role="status">
          <Icon name="infoCircle" size="lg" class="recharge-icon" />
          <p>{{ t('payment.billingUnavailable') }}</p>
        </section>
        <template v-else>
          <!-- Payment in progress (shared by recharge and subscription) -->
          <template v-if="paymentPhase === 'paying'">
            <PaymentStatusPanel
              :order-id="paymentState.orderId"
              :amount="paymentState.amount"
              :pay-amount="paymentState.payAmount"
              :qr-code="paymentState.qrCode"
              :expires-at="paymentState.expiresAt"
              :payment-type="paymentState.paymentType"
              :pay-url="paymentState.payUrl"
              :order-type="paymentState.orderType"
              :currency="paymentState.currency || selectedCurrency"
              :out-trade-no="paymentState.outTradeNo"
              :mobile-alipay-deep-link="paymentState.alipayMobilePrecreateDeepLink"
              @done="onPaymentDone"
              @success="onPaymentSuccess"
              @settled="onPaymentSettled"
            />
          </template>
          <!-- Tab content (select phase) -->
          <template v-else>
            <!-- Top-up Tab -->
            <template v-if="activeTab === 'recharge'">
              <div v-if="!availableBalanceMethods.length" class="recharge-layout">
                <section class="recharge-panel recharge-unavailable">
                  <Icon name="creditCard" size="lg" class="recharge-icon" />
                  <div role="status">
                    <h2>{{ checkoutFailed ? '支付方式加载失败' : '暂无可用的支付方式' }}</h2>
                    <p v-if="checkoutFailed">请检查网络连接，然后重新加载支付方式。</p>
                    <p v-else>在线充值暂时不可用，你可以稍后再试<span v-if="showBillingLinks">，或使用兑换码</span>。</p>
                  </div>
                  <button class="recharge-retry" type="button" @click="retryCheckoutInfo">
                    <Icon name="refresh" size="sm" /> 重新加载
                  </button>
                </section>
                <aside v-if="showBillingLinks || menu?.usage !== false" class="recharge-panel recharge-alternatives">
                  <div v-if="showBillingLinks">
                    <span class="recharge-gift"><Icon name="gift" size="lg" /></span>
                    <h2>兑换码充值</h2>
                    <p>已有兑换码？兑换成功后，余额或权益将添加到当前账户。</p>
                    <RouterLink class="recharge-primary" to="/redeem">
                      使用兑换码 <Icon name="arrowRight" size="sm" />
                    </RouterLink>
                  </div>
                  <nav>
                    <RouterLink v-if="showBillingLinks" to="/billing"><Icon name="creditCard" size="sm" /> 账单概览 <Icon name="chevronRight" size="sm" /></RouterLink>
                    <RouterLink v-if="menu?.usage !== false" to="/usage"><Icon name="chart" size="sm" /> 使用记录 <Icon name="chevronRight" size="sm" /></RouterLink>
                  </nav>
                </aside>
              </div>

              <div v-else class="recharge-layout recharge-live">
                <section class="recharge-panel recharge-form">
                  <header class="recharge-heading">
                    <h2>选择充值金额</h2>
                    <span>{{ selectedCurrency }}</span>
                  </header>
                  <div
                    v-if="renderedBonusNotice"
                    class="recharge-notice"
                    data-testid="recharge-bonus-notice"
                    v-html="renderedBonusNotice"
                  ></div>
                  <AmountInput
                    v-model="amount"
                    :amounts="rechargePresetAmounts"
                    :min="globalMinAmount"
                    :max="globalMaxAmount"
                    :bonus-tiers="rechargeBonusTiers"
                    :bonus-mode="rechargeBonusMode"
                    :multiplier="balanceRechargeMultiplier"
                    :currency="selectedCurrency"
                    :error="amountError"
                  />
                  <PaymentMethodSelector
                    class="recharge-methods"
                    :methods="methodOptions"
                    :selected="selectedMethod"
                    @select="selectedMethod = $event"
                  />
                </section>
                <aside class="recharge-panel recharge-summary">
                  <header class="recharge-heading">
                    <h2>订单明细</h2>
                  </header>
                  <dl>
                    <div>
                      <dt>{{ t('payment.paymentMethod') }}</dt>
                      <dd>{{ selectedLimit?.display_name || t(`payment.methods.${selectedMethod}`, selectedMethod) }}</dd>
                    </div>
                    <div>
                      <dt>{{ t('payment.amountLabel') }}</dt>
                      <dd :class="{ 'line-through': discountAmount > 0 }">{{ validAmount ? formatSelectedPaymentAmount(validAmount) : '—' }}</dd>
                    </div>
                    <div v-if="discountAmount > 0" data-testid="recharge-discount-row">
                      <dt>{{ t('payment.rechargeBonus.discountLabelWithPercent', { percent: formatRechargeBonusNumber(bonusQuote.percent) }) }}</dt>
                      <dd class="recharge-credit">−{{ formatSelectedPaymentAmount(discountAmount) }}</dd>
                    </div>
                    <div v-if="feeRate > 0">
                      <dt>{{ t('payment.fee') }} ({{ feeRate }}%)</dt>
                      <dd>{{ validAmount ? formatSelectedPaymentAmount(feeAmount) : '—' }}</dd>
                    </div>
                    <div v-if="showBonusRow" data-testid="recharge-bonus-row">
                      <dt>{{ t('payment.rechargeBonus.amountLabelWithPercent', { percent: formatRechargeBonusNumber(bonusQuote.percent) }) }}</dt>
                      <dd class="recharge-credit">+${{ bonusQuote.bonus.toFixed(2) }}</dd>
                    </div>
                    <div class="balance-current">
                      <dt>{{ t('payment.currentBalance') }}</dt>
                      <dd>{{ user?.balance != null ? '$' + user.balance.toFixed(2) : '—' }}</dd>
                    </div>
                    <div data-testid="recharge-credited-row">
                      <dt>{{ t('payment.creditedBalance') }}</dt>
                      <dd class="recharge-credit">{{ validAmount ? '$' + creditedAmount.toFixed(2) : '—' }}</dd>
                    </div>
                    <div>
                      <dt>充值后预计余额</dt>
                      <dd>{{ canSubmit && user?.balance != null ? '$' + (user.balance + creditedAmount).toFixed(2) : '—' }}</dd>
                    </div>
                  </dl>
                  <p v-if="balanceRechargeMultiplier !== 1" class="recharge-rate">
                    {{ t('payment.rechargeRatePreview', { currency: selectedCurrency, usd: formatBalanceRechargeMultiplier(balanceRechargeMultiplier) }) }}
                  </p>
                  <div class="recharge-total" aria-live="polite" aria-atomic="true">
                    {{ t('payment.actualPay') }}
                    <strong>{{ validAmount ? formatSelectedPaymentAmount(totalAmount) : '—' }}</strong>
                  </div>
                  <button class="recharge-primary" type="button" :disabled="!canSubmit || submitting" @click="handleSubmitRecharge">
                    <template v-if="submitting">
                      <span class="recharge-spinner" aria-hidden="true"></span> {{ t('common.processing') }}
                    </template>
                    <template v-else>
                      {{ t('payment.createOrder') }}
                      <Icon name="arrowRight" size="sm" />
                    </template>
                  </button>
                </aside>
              </div>
            </template>
          <!-- Subscribe Tab -->
            <template v-else-if="activeTab === 'subscription'">
              <div v-if="selectedPlan" class="plan-checkout">
                <button ref="planBack" type="button" class="plan-back" :disabled="submitting" @click="returnToPlans">
                  <Icon name="arrowLeft" size="sm" /> 返回选择套餐
                </button>
                <div class="plan-payment-grid">
                  <section class="plan-review">
                    <div class="plan-product">
                      <ModelIcon :model="productIcon(productLabel(selectedPlan))" size="20px" aria-hidden="true" />
                      <div>
                        <span>{{ productLabel(selectedPlan) }}</span>
                        <h2>{{ selectedPlan.name }}</h2>
                      </div>
                    </div>
                    <p v-if="selectedPlan.description">{{ selectedPlan.description }}</p>
                    <div class="plan-duration">
                      <strong>{{ formatSelectedSubscriptionPaymentAmount(selectedPlan.price) }}</strong>
                      <span>/ {{ planValiditySuffix }}</span>
                      <s v-if="selectedPlan.original_price && selectedPlan.original_price > selectedPlan.price">
                        {{ formatSelectedSubscriptionPaymentAmount(selectedPlan.original_price) }}
                      </s>
                    </div>
                    <PlanQuotas :plan="selectedPlan" />
                    <div class="plan-fact"><span>{{ t('payment.planCard.rate') }}</span><b>×{{ selectedPlan.rate_multiplier ?? 1 }}</b></div>
                    <div v-if="planHasPeakRate(selectedPlan)" class="plan-fact">
                      <span>{{ t('payment.planCard.peakRate') }}</span><b>{{ planPeakRateLabel(selectedPlan) }}</b>
                    </div>
                  </section>
                  <section class="plan-settlement">
                    <h2>确认订阅</h2>
                    <PaymentMethodSelector
                      v-if="enabledMethods.length"
                      :methods="subMethodOptions"
                      :selected="selectedMethod"
                      @select="selectedMethod = $event"
                    />
                    <p v-if="!canSubmitSubscription" class="plan-method-error" role="status">
                      当前没有适用的支付方式，请稍后重试或选择其他套餐。
                    </p>
                    <label for="plan-promo">优惠码 <span>（选填）</span></label>
                    <input id="plan-promo" v-model="subscriptionPromoCode" type="text" maxlength="32" placeholder="输入订阅优惠码" autocomplete="off" />
                    <div class="plan-fact"><span>套餐金额</span><b>{{ formatSelectedPaymentAmount(subPaymentAmount) }}</b></div>
                    <div v-if="feeRate > 0 && selectedPlan.price > 0" class="plan-fact">
                      <span>{{ t('payment.fee') }} ({{ feeRate }}%)</span>
                      <b>{{ formatSelectedPaymentAmount(subFeeAmount) }}</b>
                    </div>
                    <div class="plan-fact plan-total">
                      <span>{{ subscriptionPromoCode.trim() ? '优惠前合计' : t('payment.actualPay') }}</span>
                      <b>{{ formatSelectedPaymentAmount(subTotalAmount) }}</b>
                    </div>
                    <small v-if="subscriptionPromoCode.trim()">优惠码会在下单时验证，最终金额以订单为准。</small>
                    <button type="button" class="plan-submit" :disabled="!canSubmitSubscription || submitting" @click="confirmSubscribe">
                      <template v-if="submitting">{{ t('common.processing') }}</template>
                      <template v-else-if="subscriptionPromoCode.trim()">提交订单并核验优惠码</template>
                      <template v-else>{{ t('payment.createOrder') }} {{ formatSelectedPaymentAmount(subTotalAmount) }}</template>
                    </button>
                  </section>
                </div>
              </div>
              <div v-else-if="checkoutFailed || !checkout.plans.length" class="plan-empty" role="status">
                <Icon name="badge" size="xl" />
                <p>{{ checkoutFailed ? '暂时无法加载套餐' : t('payment.noPlans') }}</p>
                <button v-if="checkoutFailed" type="button" @click="retryCheckoutInfo">重新加载</button>
                <RouterLink v-if="menu?.subscriptions !== false" to="/subscriptions">我的订阅</RouterLink>
              </div>
              <section v-else class="plan-browser">
                <header class="plan-picker">
                  <div class="plan-heading">
                    <h2>模型系列</h2>
                    <RouterLink v-if="!checkout.balance_disabled && menu?.purchase !== false" to="/purchase">按量充值</RouterLink>
                    <RouterLink v-if="menu?.subscriptions !== false" to="/subscriptions">
                      我的订阅
                      <span v-if="activeSubscriptions.length">{{ activeSubscriptions.length }}</span>
                      <Icon name="chevronRight" size="xs" />
                    </RouterLink>
                  </div>
                  <div class="plan-options" role="group" aria-label="模型系列">
                    <button
                      v-for="group in subscriptionGroups" :key="group.id"
                      type="button" :aria-pressed="selectedSubscriptionGroup?.id === group.id"
                      @click="selectedSubscriptionGroupId = group.id"
                    >
                      <ModelIcon :model="group.icon" size="15px" aria-hidden="true" />
                      {{ group.label }}
                      <span v-if="activeSubscriptions.some(sub => sub.group_id === group.id)" class="plan-owned" aria-label="已订阅" title="已订阅">
                        <Icon name="check" size="xs" />
                      </span>
                    </button>
                  </div>
                </header>
                <div
                  v-if="selectedSubscriptionGroup" ref="planGrid" class="subscription-plan-grid"
                  :style="{ '--tiers': selectedSubscriptionGroup.plans.length > 5 ? 3 : selectedSubscriptionGroup.plans.length }"
                >
                  <SubscriptionPlanCard
                    v-for="plan in selectedSubscriptionGroup.plans"
                    :key="plan.id" :plan="plan"
                    :data-tier-id="plan.id"
                    :featured="plan.id === highestDiscountId"
                    :active-subscriptions="activeSubscriptions"
                    @select="selectPlan"
                  />
                </div>
              </section>
            </template>
          </template>
          <div v-if="(checkout.help_text || checkout.help_image_url) && paymentPhase === 'select' && !selectedPlan" class="card p-4">
            <div class="flex flex-col items-center gap-3">
              <img v-if="checkout.help_image_url" :src="checkout.help_image_url" alt=""
                class="h-40 max-w-full cursor-pointer rounded-lg object-contain transition-opacity hover:opacity-80"
                @click="previewImage = checkout.help_image_url" />
              <div v-if="checkout.help_text" v-html="renderedHelpText" class="announcement-markdown markdown-body text-sm text-gray-500 dark:text-gray-400"></div>
            </div>
          </div>
        </template>
      </template>
    </div>
    <!-- Image Preview Overlay -->
    <Teleport to="body">
      <Transition name="modal">
        <div v-if="previewImage" class="fixed inset-0 z-[60] flex items-center justify-center bg-black/70 backdrop-blur-sm" @click="previewImage = ''">
          <img :src="previewImage" alt="" class="max-h-[85vh] max-w-[90vw] rounded-xl object-contain shadow-2xl" />
        </div>
      </Transition>
    </Teleport>
  </UserWorkspaceLayout>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, watch, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { usePaymentStore } from '@/stores/payment'
import { useSubscriptionStore } from '@/stores/subscriptions'
import { useAppStore } from '@/stores'
import { paymentAPI } from '@/api/payment'
import { extractApiErrorMessage, extractI18nErrorMessage } from '@/utils/apiError'
import { isMobileDevice } from '@/utils/device'
import { hasPeakRate, formatPeakRateWindow, serverTimezoneLabel } from '@/utils/peak-rate'
import type { SubscriptionPlan, CheckoutInfoResponse, CreateOrderResult, OrderType } from '@/types/payment'
import UserWorkspaceLayout from '@/components/layout/UserWorkspaceLayout.vue'
import { DEFAULT_RECHARGE_AMOUNTS, formatBalanceRechargeMultiplier, formatRechargeBonusNumber, normalizeRechargeBonusMode, normalizeRechargeBonusTiers, quoteRechargeBonus } from '@/utils/rechargeBonus'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import '@/styles/announcement-markdown.css'
import AmountInput from '@/components/payment/AmountInput.vue'
import PaymentMethodSelector from '@/components/payment/PaymentMethodSelector.vue'
import { METHOD_ORDER, getPaymentPopupFeatures } from '@/components/payment/providerConfig'
import {
  PAYMENT_RECOVERY_STORAGE_KEY,
  buildCreateOrderPayload,
  clearPaymentRecoverySnapshot,
  decidePaymentLaunch,
  getVisibleMethods,
  normalizeVisibleMethod,
  readPaymentRecoverySnapshot,
  type PaymentRecoverySnapshot,
  writePaymentRecoverySnapshot,
} from '@/components/payment/paymentFlow'
import { platformLabel } from '@/utils/platformColors'
import PlanQuotas from '@/components/payment/PlanQuotas.vue'
import ModelIcon from '@/components/common/ModelIcon.vue'
import SubscriptionPlanCard from '@/components/payment/SubscriptionPlanCard.vue'
import PaymentStatusPanel from '@/components/payment/PaymentStatusPanel.vue'
import Icon from '@/components/icons/Icon.vue'
import { DEFAULT_PAYMENT_CURRENCY, formatPaymentAmount, normalizePaymentCurrency } from '@/components/payment/currency'
import { planValiditySuffix as validitySuffixOf } from '@/components/payment/validity'
import type { PaymentMethodOption } from '@/components/payment/PaymentMethodSelector.vue'
import { buildPaymentErrorToastMessage, describePaymentScenarioError } from './paymentUx'
import { hasWechatResumeQuery, parseWechatResumeRoute, stripWechatResumeQuery } from './paymentWechatResume'

const i18n = useI18n()
const { t } = i18n
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()
const paymentStore = usePaymentStore()
const subscriptionStore = useSubscriptionStore()
const appStore = useAppStore()

const user = computed(() => authStore.user)
const activeSubscriptions = computed(() => subscriptionStore.activeSubscriptions)
const paymentEnabled = computed(() => appStore.cachedPublicSettings?.payment_enabled === true)
const subscriptionEnabled = computed(() => appStore.cachedPublicSettings?.subscription_enabled !== false)
const menu = computed(() => appStore.cachedPublicSettings?.user_menu_config?.visibility)
const showBillingLinks = computed(() => menu.value?.billing !== false)
const showPlanLink = computed(() => subscriptionEnabled.value && menu.value?.['subscription-plans'] !== false)

const loading = ref(true)
const checkoutFailed = ref(false)
const submitting = ref(false)
const errorMessage = ref('')
const errorHintMessage = ref('')
const activeTab = ref<'recharge' | 'subscription'>('recharge')
const amount = ref<number | null>(null)
const selectedMethod = ref('')
const selectedPlan = ref<SubscriptionPlan | null>(null)
const subscriptionPromoCode = ref('')
const previewImage = ref('')

function isSubscriptionPlansPath(path: string): boolean {
  return path.replace(/\/+$/, '') === '/subscription-plans'
}

const subscriptionOnly = computed(() => isSubscriptionPlansPath(route.path))

const paymentPhase = ref<'select' | 'paying'>('select')

function syncPaymentTabFromRoute() {
  // Recharge has its own route. Ignore the legacy query switch so the two
  // customer-facing purchase flows cannot be mixed on one page.
  const isSubscriptionRoute = subscriptionEnabled.value && (subscriptionOnly.value || checkout.value.balance_disabled)
  activeTab.value = isSubscriptionRoute ? 'subscription' : 'recharge'
  selectedPlan.value = null
  paymentPhase.value = 'select'
  errorMessage.value = ''
  errorHintMessage.value = ''
}

interface CreateOrderOptions {
  openid?: string
  wechatResumeToken?: string
  paymentType?: string
  isResume?: boolean
  mobileQrFallbackAttempted?: boolean
}

interface WeixinJSBridgeLike {
  invoke(
    action: string,
    payload: Record<string, unknown>,
    callback: (result: Record<string, unknown>) => void,
  ): void
}

function emptyPaymentState(): PaymentRecoverySnapshot {
  return {
    orderId: 0,
    amount: 0,
    qrCode: '',
    expiresAt: '',
    paymentType: '',
    payUrl: '',
    outTradeNo: '',
    clientSecret: '',
    intentId: '',
    currency: '',
    countryCode: '',
    paymentEnv: '',
    payAmount: 0,
    orderType: '',
    paymentMode: '',
    resumeToken: '',
    alipayMobilePrecreateDeepLink: false,
    createdAt: 0,
  }
}

function getWeixinJSBridge(): WeixinJSBridgeLike | undefined {
  return (window as Window & { WeixinJSBridge?: WeixinJSBridgeLike }).WeixinJSBridge
}

function waitForWeixinJSBridge(timeoutMs = 4000): Promise<WeixinJSBridgeLike | null> {
  const existing = getWeixinJSBridge()
  if (existing) return Promise.resolve(existing)

  return new Promise((resolve) => {
    let settled = false
    const finish = (bridge: WeixinJSBridgeLike | null) => {
      if (settled) return
      settled = true
      document.removeEventListener('WeixinJSBridgeReady', handleReady)
      document.removeEventListener('onWeixinJSBridgeReady', handleReady)
      window.clearTimeout(timer)
      resolve(bridge)
    }
    const handleReady = () => finish(getWeixinJSBridge() ?? null)
    const timer = window.setTimeout(() => finish(getWeixinJSBridge() ?? null), timeoutMs)
    document.addEventListener('WeixinJSBridgeReady', handleReady, false)
    document.addEventListener('onWeixinJSBridgeReady', handleReady, false)
  })
}

async function invokeWechatJsapiPayment(payload: Record<string, unknown>): Promise<Record<string, unknown>> {
  const bridge = await waitForWeixinJSBridge()
  if (!bridge) {
    throw new Error('WECHAT_JSAPI_UNAVAILABLE')
  }
  return new Promise((resolve) => {
    bridge.invoke('getBrandWCPayRequest', payload, (result) => resolve(result || {}))
  })
}

const paymentState = ref<PaymentRecoverySnapshot>(emptyPaymentState())

function persistRecoverySnapshot(snapshot: PaymentRecoverySnapshot) {
  if (typeof window === 'undefined' || !snapshot.orderId) return
  writePaymentRecoverySnapshot(window.localStorage, snapshot, PAYMENT_RECOVERY_STORAGE_KEY)
}

function removeRecoverySnapshot() {
  if (typeof window === 'undefined') return
  clearPaymentRecoverySnapshot(window.localStorage, PAYMENT_RECOVERY_STORAGE_KEY)
}

function resetPayment() {
  paymentPhase.value = 'select'
  paymentState.value = emptyPaymentState()
  removeRecoverySnapshot()
}

async function redirectToPaymentResult(state: PaymentRecoverySnapshot): Promise<void> {
  const query: Record<string, string | undefined> = {}
  if (state.orderId > 0) {
    query.order_id = String(state.orderId)
  }
  if (state.outTradeNo) {
    query.out_trade_no = state.outTradeNo
  }
  if (state.resumeToken) {
    query.resume_token = state.resumeToken
  }
  if (state.orderType) {
    query.order_type = state.orderType
  }
  await router.push({
    path: '/payment/result',
    query,
  })
}

function buildWechatOAuthAuthorizeUrl(
  authorizeUrl: string,
  context: { paymentType: string; orderType: OrderType; planId?: number; orderAmount: number },
): string {
  const normalizedUrl = authorizeUrl.trim()
  if (!normalizedUrl || typeof window === 'undefined') {
    return normalizedUrl
  }

  try {
    const targetUrl = new URL(normalizedUrl, window.location.origin)
    const defaultRedirectPath = context.orderType === 'subscription' ? '/subscription-plans' : '/purchase'
    const redirectPath = targetUrl.searchParams.get('redirect') || defaultRedirectPath
    const redirectUrl = new URL(redirectPath, window.location.origin)
    // Older payment providers return /purchase (or /payment) for every order.
    // Keep subscription callbacks on the subscription page so the two flows stay isolated.
    if (context.orderType === 'subscription' && (redirectUrl.pathname === '/purchase' || redirectUrl.pathname === '/payment')) {
      redirectUrl.pathname = '/subscription-plans'
    }
    if (context.orderType === 'balance' && (redirectUrl.pathname === '/subscription-plans' || redirectUrl.pathname === '/payment')) {
      redirectUrl.pathname = '/purchase'
    }
    const paymentType = normalizeVisibleMethod(context.paymentType) || context.paymentType.trim() || 'wxpay'

    redirectUrl.searchParams.set('payment_type', paymentType)
    redirectUrl.searchParams.set('order_type', context.orderType)

    if (context.planId) {
      redirectUrl.searchParams.set('plan_id', String(context.planId))
    } else {
      redirectUrl.searchParams.delete('plan_id')
    }

    if (context.orderAmount > 0) {
      redirectUrl.searchParams.set('amount', String(context.orderAmount))
    } else {
      redirectUrl.searchParams.delete('amount')
    }

    targetUrl.searchParams.set('redirect', `${redirectUrl.pathname}${redirectUrl.search}`)
    return targetUrl.toString()
  } catch {
    return normalizedUrl
  }
}

function onPaymentDone() {
  const wasSubscription = paymentState.value.orderType === 'subscription'
  resetPayment()
  selectedPlan.value = null
  if (wasSubscription) {
    subscriptionStore.fetchActiveSubscriptions(true).catch(() => {})
  }
}

async function onPaymentSuccess() {
  const completedPayment = { ...paymentState.value }
  removeRecoverySnapshot()
  authStore.refreshUser()
  if (paymentState.value.orderType === 'subscription') {
    subscriptionStore.fetchActiveSubscriptions(true).catch(() => {})
  }
  await redirectToPaymentResult(completedPayment)
}

function onPaymentSettled() {
  removeRecoverySnapshot()
}

// All checkout data from single API call
const checkout = ref<CheckoutInfoResponse>({
  methods: {}, global_min: 0, global_max: 0,
  plans: [], balance_disabled: false, balance_recharge_multiplier: 1, subscription_usd_to_cny_rate: 0, recharge_fee_rate: 0, help_text: '', help_image_url: '', stripe_publishable_key: '',
  recharge_bonus_tiers: [], recharge_bonus_mode: 'bonus', recharge_bonus_notice: '',
})

const renderedHelpText = computed(() => DOMPurify.sanitize(
  marked.parse(checkout.value.help_text || '', { async: false, gfm: true, breaks: false }),
))

// 充值赠送活动文案：后台 Markdown 配置，空字符串时金额卡顶部不渲染
const renderedBonusNotice = computed(() => {
  const raw = (checkout.value.recharge_bonus_notice || '').trim()
  if (!raw) return ''
  return DOMPurify.sanitize(marked.parse(raw, { async: false, gfm: true, breaks: true }))
})
const visibleMethods = computed(() => getVisibleMethods(checkout.value.methods))
const enabledMethods = computed(() => Object.keys(visibleMethods.value))
// An unavailable method may still be listed by the gateway (e.g. a daily cap).
const availableBalanceMethods = computed(() => enabledMethods.value.filter(
  type => visibleMethods.value[type]?.available !== false,
))
const validAmount = computed(() => amount.value ?? 0)
const balanceRechargeMultiplier = computed(() => {
  const multiplier = checkout.value.balance_recharge_multiplier
  return Number.isFinite(multiplier) && multiplier > 0 ? multiplier : 1
})
// 订阅 CNY 换算汇率（1 USD = X CNY）。0 = 未配置，订阅保持 price 直付（与后端 opt-in 条件严格镜像）。
const subscriptionUsdToCnyRate = computed(() => {
  const rate = checkout.value.subscription_usd_to_cny_rate
  return Number.isFinite(rate) && rate > 0 ? rate : 0
})
const rechargeBonusTiers = computed(() => normalizeRechargeBonusTiers(checkout.value.recharge_bonus_tiers))
const rechargeBonusMode = computed(() => normalizeRechargeBonusMode(checkout.value.recharge_bonus_mode))

interface SubscriptionPlanGroup {
  id: number
  label: string
  icon: string
  plans: SubscriptionPlan[]
}

const selectedSubscriptionGroupId = ref<number | null>(null)

function productLabel(plan: SubscriptionPlan) {
  const name = plan.group_name?.replace(/^【[^】]+】\s*/, '').replace(/\s*订阅\s*$/, '').trim()
  return name || platformLabel(plan.group_platform || '')
}

function productIcon(label: string) {
  if (/ccmax|claude/i.test(label)) return 'claude'
  if (/banana|香蕉/i.test(label)) return 'gemini'
  return label
}

const subscriptionGroups = computed<SubscriptionPlanGroup[]>(() => {
  const grouped = new Map<number, SubscriptionPlanGroup>()
  for (const plan of checkout.value.plans) {
    const existing = grouped.get(plan.group_id)
    if (existing) {
      existing.plans.push(plan)
      continue
    }
    const label = productLabel(plan)
    grouped.set(plan.group_id, {
      id: plan.group_id,
      label,
      icon: productIcon(label),
      plans: [plan],
    })
  }
  return [...grouped.values()].map(group => ({
    ...group,
    plans: [...group.plans].sort((a, b) => a.sort_order - b.sort_order || a.price - b.price),
  }))
})

const selectedSubscriptionGroup = computed(() => {
  if (subscriptionGroups.value.length === 0) return null
  return subscriptionGroups.value.find(group => group.id === selectedSubscriptionGroupId.value)
    || subscriptionGroups.value[0]
})

// Highlight only an unambiguous saving within the current family.
const highestDiscountId = computed(() => {
  const plans = selectedSubscriptionGroup.value?.plans.filter(plan => plan.for_sale !== false) ?? []
  if (plans.length < 2) return null
  const discounts = plans.map(plan => plan.original_price && plan.original_price > plan.price
    ? Math.round((1 - plan.price / plan.original_price) * 100) : 0)
  const best = Math.max(...discounts)
  return best && discounts.indexOf(best) === discounts.lastIndexOf(best) ? plans[discounts.indexOf(best)].id : null
})

watch(subscriptionGroups, (groups) => {
  if (groups.length > 0 && !groups.some(group => group.id === selectedSubscriptionGroupId.value)) {
    selectedSubscriptionGroupId.value = groups[0].id
  }
}, { immediate: true })

watch(
  () => [route.path, route.query.group] as const,
  () => {
    syncPaymentTabFromRoute()
    const groupId = Number(route.query.group)
    if (activeTab.value === 'subscription' && Number.isFinite(groupId) && groupId > 0) {
      selectedSubscriptionGroupId.value = groupId
    }
  },
  { immediate: true },
)

watch([subscriptionEnabled, () => checkout.value.balance_disabled], () => {
  if (paymentPhase.value === 'select') syncPaymentTabFromRoute()
}, { flush: 'sync' })

// Check if an amount fits a method's [min, max]. 0 = no limit.
function amountFitsMethod(amt: number, methodType: string): boolean {
  if (amt <= 0) return true
  const ml = visibleMethods.value[methodType]
  if (!ml) return false
  if (ml.single_min > 0 && amt < ml.single_min) return false
  if (ml.single_max > 0 && amt > ml.single_max) return false
  return true
}

// Skip unavailable channels when showing the range of accepted top-up amounts.
const globalMinAmount = computed(() =>
  availableBalanceMethods.value.length ? Math.min(...availableBalanceMethods.value.map(m => visibleMethods.value[m].single_min)) : 0
)
const globalMaxAmount = computed(() => {
  const limits = availableBalanceMethods.value.map(m => visibleMethods.value[m].single_max)
  return limits.some(max => max <= 0) ? 0 : Math.max(0, ...limits)
})
// Selected method's limits (for validation and error messages)
const selectedLimit = computed(() => visibleMethods.value[selectedMethod.value])
const selectedCurrency = computed(() => normalizePaymentCurrency(selectedLimit.value?.currency))
const localeCode = computed(() => {
  const raw = i18n.locale as unknown
  if (typeof raw === 'string') return raw
  if (raw && typeof raw === 'object' && 'value' in raw) {
    return String((raw as { value?: string }).value || '')
  }
  return undefined
})

function currencyFractionDigits(currency: string): number {
  try {
    return new Intl.NumberFormat(undefined, {
      style: 'currency',
      currency,
    }).resolvedOptions().maximumFractionDigits ?? 2
  } catch {
    return 2
  }
}

function roundPaymentAmount(value: number, currency: string): number {
  if (!Number.isFinite(value)) return 0
  const factor = 10 ** currencyFractionDigits(currency)
  return Math.round(value * factor) / factor
}

function ceilPaymentAmount(value: number, currency: string): number {
  if (!Number.isFinite(value)) return 0
  const factor = 10 ** currencyFractionDigits(currency)
  return Math.ceil(value * factor) / factor
}

function subscriptionPaymentAmountForCurrency(value: number, currency: string): number {
  const rate = subscriptionUsdToCnyRate.value
  if (rate <= 0 || currency !== DEFAULT_PAYMENT_CURRENCY) return roundPaymentAmount(value, currency)
  return roundPaymentAmount(value * rate, currency)
}

function formatSelectedPaymentAmount(value: number): string {
  return formatPaymentAmount(value, selectedCurrency.value, localeCode.value)
}

function formatSelectedSubscriptionPaymentAmount(value: number): string {
  return formatSelectedPaymentAmount(subscriptionPaymentAmountForCurrency(value, selectedCurrency.value))
}

// 充值优惠：阈值按输入金额命中；赠金模式按到账基数（输入 × 倍率）加赠送，折扣模式按百分比减实付。
// 与后端 quoteRechargeBonus 一致；渠道限额、手续费、实付都按折后基数（payBaseAmount）计算，提交仍发送输入金额。
const methodCurrencyDigits = computed(() => Object.fromEntries(enabledMethods.value.map(type => [
  type, currencyFractionDigits(normalizePaymentCurrency(visibleMethods.value[type].currency)),
] as const)))

function rechargeQuoteFor(value: number, method: string) {
  return quoteRechargeBonus(rechargeBonusTiers.value, value, {
    multiplier: balanceRechargeMultiplier.value,
    mode: rechargeBonusMode.value,
    currencyDigits: methodCurrencyDigits.value[method],
  })
}

// Test each method separately. Global min/max cannot express gaps between providers.
function rechargeFitsMethod(value: number, method: string) {
  return amountFitsMethod(rechargeQuoteFor(value, method).payBase, method)
}

const rechargePresetAmounts = computed(() => DEFAULT_RECHARGE_AMOUNTS.filter(value =>
  availableBalanceMethods.value.some(method => rechargeFitsMethod(value, method)),
))

// Wait for checkout and callback recovery. Clearing the field later is intentional.
watch(() => {
  if (loading.value || !paymentEnabled.value || checkout.value.balance_disabled ||
      activeTab.value !== 'recharge' || paymentPhase.value !== 'select') return
  return rechargePresetAmounts.value[0]
}, first => {
  if (amount.value === null && first !== undefined) amount.value = first
}, { once: true })

const bonusQuote = computed(() => rechargeQuoteFor(validAmount.value, selectedMethod.value))
const payBaseAmount = computed(() => bonusQuote.value.payBase)
const discountAmount = computed(() => roundPaymentAmount(validAmount.value - payBaseAmount.value, selectedCurrency.value))
const creditedAmount = computed(() => bonusQuote.value.credited)
const showBonusRow = computed(() => bonusQuote.value.mode !== 'discount' && bonusQuote.value.bonus > 0)

const methodOptions = computed<PaymentMethodOption[]>(() =>
  enabledMethods.value.map((type) => {
    const ml = visibleMethods.value[type]
    return {
      type,
      display_name: ml?.display_name,
      fee_rate: ml?.fee_rate ?? 0,
      available: ml?.available !== false && rechargeFitsMethod(validAmount.value, type),
    }
  })
)

const feeRate = computed(() => checkout.value?.recharge_fee_rate ?? 0)
const feeAmount = computed(() =>
  feeRate.value > 0 && payBaseAmount.value > 0
    ? Math.ceil(((payBaseAmount.value * feeRate.value) / 100) * 100) / 100
    : 0
)
const totalAmount = computed(() =>
  feeRate.value > 0 && payBaseAmount.value > 0
    ? Math.round((payBaseAmount.value + feeAmount.value) * 100) / 100
    : payBaseAmount.value
)

const amountError = computed(() => {
  if (validAmount.value <= 0) return ''
  // No method can handle this amount
  if (!methodOptions.value.some(option => option.available)) {
    return t('payment.amountNoMethod')
  }
  // Selected method can't handle this amount (but others can)
  const ml = selectedLimit.value
  if (ml) {
    if (ml.single_min > 0 && payBaseAmount.value < ml.single_min) return t('payment.amountTooLow', { min: formatSelectedPaymentAmount(ml.single_min) })
    if (ml.single_max > 0 && payBaseAmount.value > ml.single_max) return t('payment.amountTooHigh', { max: formatSelectedPaymentAmount(ml.single_max) })
  }
  return ''
})

const canSubmit = computed(() =>
  validAmount.value > 0
    && amountFitsMethod(payBaseAmount.value, selectedMethod.value)
    && selectedLimit.value?.available !== false
)

const subPaymentAmount = computed(() => {
  const price = selectedPlan.value?.price ?? 0
  return subscriptionPaymentAmountForCurrency(price, selectedCurrency.value)
})

const subFeeAmount = computed(() => {
  if (feeRate.value <= 0 || subPaymentAmount.value <= 0) return 0
  return ceilPaymentAmount((subPaymentAmount.value * feeRate.value) / 100, selectedCurrency.value)
})

const subTotalAmount = computed(() => {
  if (feeRate.value <= 0 || subPaymentAmount.value <= 0) return subPaymentAmount.value
  return roundPaymentAmount(subPaymentAmount.value + subFeeAmount.value, selectedCurrency.value)
})

function subscriptionTotalAmountForCurrency(value: number, currency: string): number {
  const paymentAmount = subscriptionPaymentAmountForCurrency(value, currency)
  if (feeRate.value <= 0 || paymentAmount <= 0) return paymentAmount
  const fee = ceilPaymentAmount((paymentAmount * feeRate.value) / 100, currency)
  return roundPaymentAmount(paymentAmount + fee, currency)
}

// Subscription-specific: method options based on gateway pay amount
const subMethodOptions = computed<PaymentMethodOption[]>(() => {
  const price = selectedPlan.value?.price ?? 0
  return enabledMethods.value.map((type) => {
    const ml = visibleMethods.value[type]
    const currency = normalizePaymentCurrency(ml?.currency)
    return {
      type,
      display_name: ml?.display_name,
      fee_rate: ml?.fee_rate ?? 0,
      available: ml?.available !== false && amountFitsMethod(subscriptionTotalAmountForCurrency(price, currency), type),
    }
  })
})

const canSubmitSubscription = computed(() => selectedPlan.value !== null
  && selectedPlan.value.for_sale !== false
  && subMethodOptions.value.some(method => method.type === selectedMethod.value && method.available)
)

watch(subMethodOptions, methods => {
  if (!selectedPlan.value || paymentPhase.value !== 'select' || submitting.value) return
  if (methods.some(method => method.type === selectedMethod.value && method.available)) return
  const first = methods.find(method => method.available)
  if (first) selectedMethod.value = first.type
})

// Auto-switch to first available method when current selection can't handle the amount
watch([methodOptions, selectedMethod, activeTab, paymentPhase], ([options, method, tab, phase]) => {
  if (tab !== 'recharge' || phase !== 'select') return
  if (options.some(option => option.type === method && option.available)) return
  const available = options.find(option => option.available)
  if (available) selectedMethod.value = available.type
})
// Subscription duration follows the sale unit configured on the plan.
const planValiditySuffix = computed(() => {
  if (!selectedPlan.value) return ''
  return validitySuffixOf(selectedPlan.value, t)
})

function planHasPeakRate(plan: SubscriptionPlan): boolean {
  return hasPeakRate(plan)
}

function planPeakRateLabel(plan: SubscriptionPlan): string {
  return formatPeakRateWindow(plan, serverTimezoneLabel(appStore.cachedPublicSettings?.server_utc_offset))
}

const planBack = ref<HTMLButtonElement>()
const planGrid = ref<HTMLElement>()

async function selectPlan(plan: SubscriptionPlan) {
  selectedPlan.value = plan
  errorMessage.value = ''
  await nextTick()
  planBack.value?.focus({ preventScroll: true })
  planBack.value?.scrollIntoView?.({ block: 'start', behavior: 'instant' })
}

async function returnToPlans() {
  const id = selectedPlan.value?.id
  selectedPlan.value = null
  await nextTick()
  const card = planGrid.value?.querySelector<HTMLElement>(`[data-tier-id="${id}"]`)
  card?.querySelector('button')?.focus({ preventScroll: true })
  card?.scrollIntoView?.({ block: 'nearest', behavior: 'instant' })
}

async function handleSubmitRecharge() {
  if (!canSubmit.value || submitting.value) return
  await createOrder(validAmount.value, 'balance')
}

async function confirmSubscribe() {
  if (!selectedPlan.value || !canSubmitSubscription.value || submitting.value) return
  await createOrder(selectedPlan.value.price, 'subscription', selectedPlan.value.id)
}

async function createOrder(orderAmount: number, orderType: OrderType, planId?: number, options: CreateOrderOptions = {}) {
  submitting.value = true
  errorMessage.value = ''
  errorHintMessage.value = ''
  const requestType = normalizeVisibleMethod(options.paymentType || selectedMethod.value) || options.paymentType || selectedMethod.value
  try {
    const payload = buildCreateOrderPayload({
      amount: orderAmount,
      paymentType: requestType,
      orderType,
      planId,
      origin: typeof window !== 'undefined' ? window.location.origin : '',
      isMobile: isMobileDevice(),
      isWechatBrowser: typeof window !== 'undefined' && /MicroMessenger/i.test(window.navigator.userAgent),
      forceQRCode: !!(checkout.value.alipay_force_qrcode && normalizeVisibleMethod(requestType) === 'alipay'),
      mobilePrecreateDeepLink: checkout.value.alipay_mobile_precreate_deep_link === true,
      promoCode: orderType === 'subscription' ? subscriptionPromoCode.value : undefined,
    })
    if (options.openid) {
      payload.openid = options.openid
    }
    if (options.wechatResumeToken) {
      payload.wechat_resume_token = options.wechatResumeToken
    }

    const result = await paymentStore.createOrder(payload) as CreateOrderResult & { resume_token?: string }
    const openWindow = (url: string) => {
      const win = window.open(url, 'paymentPopup', getPaymentPopupFeatures())
      if (!win || win.closed) {
        window.location.href = url
      }
    }
    const visibleMethod = normalizeVisibleMethod(requestType) || requestType
    // When user clicks the dedicated Stripe button, leave method blank so the
    // landing page renders Stripe's full Payment Element (card/link/alipay/wxpay).
    const stripeMethod = visibleMethod === 'stripe'
      ? ''
      : visibleMethod === 'wxpay' ? 'wechat_pay' : 'alipay'
    const stripeRouteUrl = result.client_secret && visibleMethod !== 'airwallex'
      ? router.resolve({
        path: '/payment/stripe',
        query: {
          order_id: String(result.order_id),
          method: stripeMethod || undefined,
          resume_token: result.resume_token || undefined,
          order_type: orderType,
        },
      }).href
      : ''
    const airwallexRouteUrl = result.client_secret && result.intent_id
      ? router.resolve({
        path: '/payment/airwallex',
        query: {
          order_id: String(result.order_id),
          out_trade_no: result.out_trade_no || undefined,
          resume_token: result.resume_token || undefined,
          order_type: orderType,
        },
      }).href
      : ''
    const decision = decidePaymentLaunch(result, {
      visibleMethod,
      orderType,
      isMobile: isMobileDevice(),
      isWechatBrowser: typeof window !== 'undefined' && /MicroMessenger/i.test(window.navigator.userAgent),
      forceQRCode: !!(checkout.value.alipay_force_qrcode && visibleMethod === 'alipay'),
      mobilePrecreateDeepLink: checkout.value.alipay_mobile_precreate_deep_link === true,
      stripePopupUrl: stripeRouteUrl,
      stripeRouteUrl,
      airwallexRouteUrl,
    })

    if (decision.kind === 'wechat_oauth' && decision.oauth?.authorize_url) {
      window.location.href = buildWechatOAuthAuthorizeUrl(decision.oauth.authorize_url, {
        paymentType: visibleMethod,
        orderType,
        planId,
        orderAmount,
      })
      return
    }

    if (decision.kind === 'unhandled') {
      applyScenarioError({ reason: 'UNHANDLED_PAYMENT_SCENARIO' }, visibleMethod)
      return
    }

    paymentState.value = decision.paymentState
    paymentPhase.value = 'paying'
    persistRecoverySnapshot(decision.recovery)

    if (decision.kind === 'stripe_popup') {
      openWindow(decision.paymentState.payUrl)
      return
    }
    if (decision.kind === 'stripe_route') {
      window.location.href = decision.paymentState.payUrl
      return
    }
    if (decision.kind === 'airwallex_route') {
      window.location.href = decision.paymentState.payUrl
      return
    }
    if (decision.kind === 'wechat_jsapi' && decision.jsapi) {
      try {
        const jsapiResult = await invokeWechatJsapiPayment(decision.jsapi as Record<string, unknown>)
        const errMsg = String(jsapiResult.err_msg || '').toLowerCase()
        if (errMsg.includes('cancel')) {
          appStore.showInfo(t('payment.qr.cancelled'))
          resetPayment()
        } else if (errMsg && !errMsg.includes('ok')) {
          resetPayment()
          const fallbackApplied = await attemptMobileQrFallback(
            { reason: 'WECHAT_JSAPI_FAILED', message: errMsg },
            {
              orderAmount,
              orderType,
              planId,
              paymentType: visibleMethod,
              attempted: options.mobileQrFallbackAttempted === true,
            },
          )
          if (!fallbackApplied) {
            applyScenarioError({ reason: 'WECHAT_JSAPI_FAILED', message: errMsg }, visibleMethod)
          }
        } else {
          const resultState = { ...decision.paymentState }
          resetPayment()
          await redirectToPaymentResult(resultState)
        }
      } catch (err: unknown) {
        resetPayment()
        const fallbackApplied = await attemptMobileQrFallback(err, {
          orderAmount,
          orderType,
          planId,
          paymentType: visibleMethod,
          attempted: options.mobileQrFallbackAttempted === true,
        })
        if (!fallbackApplied) {
          throw err
        }
      }
      return
    }
    if (decision.kind === 'redirect_waiting' && decision.paymentState.payUrl) {
      if (isMobileDevice()) {
        window.location.href = decision.paymentState.payUrl
        return
      }
      openWindow(decision.paymentState.payUrl)
    }
  } catch (err: unknown) {
    const apiErr = err as Record<string, unknown>
    if (apiErr.reason === 'TOO_MANY_PENDING') {
      const metadata = apiErr.metadata as Record<string, unknown> | undefined
      errorMessage.value = t('payment.errors.tooManyPending', { max: metadata?.max || '' })
      errorHintMessage.value = ''
    } else if (apiErr.reason === 'CANCEL_RATE_LIMITED') {
      errorMessage.value = t('payment.errors.cancelRateLimited')
      errorHintMessage.value = ''
    } else if (await attemptMobileQrFallback(err, {
      orderAmount,
      orderType,
      planId,
      paymentType: requestType,
      attempted: options.mobileQrFallbackAttempted === true,
    })) {
      return
    } else {
      const handled = applyScenarioError(
        err,
        normalizeVisibleMethod(options.paymentType || selectedMethod.value) || selectedMethod.value,
      )
      if (!handled) {
        errorMessage.value = extractI18nErrorMessage(err, t, 'payment.errors', extractApiErrorMessage(err, t('payment.result.failed')))
        errorHintMessage.value = ''
      }
      if (handled) {
        return
      }
    }
    appStore.showError(buildPaymentErrorToastMessage(errorMessage.value, errorHintMessage.value))
  } finally {
    submitting.value = false
  }
}

interface MobileQrFallbackContext {
  orderAmount: number
  orderType: OrderType
  planId?: number
  paymentType: string
  attempted: boolean
}

function shouldFallbackToDesktopQr(err: unknown, paymentMethod: string, attempted: boolean): boolean {
  if (attempted || !isMobileDevice()) {
    return false
  }

  const normalizedMethod = normalizeVisibleMethod(paymentMethod) || paymentMethod
  const reason = typeof err === 'object' && err && 'reason' in err && typeof err.reason === 'string'
    ? err.reason
    : ''
  const message = err instanceof Error
    ? err.message
    : (typeof err === 'object' && err && 'message' in err && typeof err.message === 'string'
      ? err.message
      : '')
  const normalizedMessage = message.toLowerCase()

  if (normalizedMethod === 'wxpay') {
    return reason === 'WECHAT_H5_NOT_AUTHORIZED'
      || reason === 'WECHAT_PAYMENT_MP_NOT_CONFIGURED'
      || reason === 'WECHAT_JSAPI_FAILED'
      || reason === 'PAYMENT_GATEWAY_ERROR'
      || reason === 'UNHANDLED_PAYMENT_SCENARIO'
      || normalizedMessage.includes('weixinjsbridge is unavailable')
      || normalizedMessage.includes('wechat_jsapi_unavailable')
  }

  if (normalizedMethod === 'alipay') {
    return reason === 'PAYMENT_GATEWAY_ERROR' || reason === 'UNHANDLED_PAYMENT_SCENARIO'
  }

  return false
}

async function attemptMobileQrFallback(err: unknown, context: MobileQrFallbackContext): Promise<boolean> {
  if (!shouldFallbackToDesktopQr(err, context.paymentType, context.attempted)) {
    return false
  }

  try {
    const visibleMethod = normalizeVisibleMethod(context.paymentType) || context.paymentType
    const payload = buildCreateOrderPayload({
      amount: context.orderAmount,
      paymentType: visibleMethod,
      orderType: context.orderType,
      planId: context.planId,
      origin: typeof window !== 'undefined' ? window.location.origin : '',
      isMobile: false,
      isWechatBrowser: false,
      promoCode: context.orderType === 'subscription' ? subscriptionPromoCode.value : undefined,
    })
    const result = await paymentStore.createOrder(payload) as CreateOrderResult & { resume_token?: string }
    const stripeMethod = visibleMethod === 'wxpay' ? 'wechat_pay' : 'alipay'
    const stripeRouteUrl = result.client_secret
      ? router.resolve({
        path: '/payment/stripe',
        query: {
          order_id: String(result.order_id),
          method: stripeMethod,
          resume_token: result.resume_token || undefined,
          order_type: context.orderType,
        },
      }).href
      : ''
    const decision = decidePaymentLaunch(result, {
      visibleMethod,
      orderType: context.orderType,
      isMobile: false,
      isWechatBrowser: false,
      stripePopupUrl: stripeRouteUrl,
      stripeRouteUrl,
    })

    if (decision.kind !== 'qr_waiting' || !decision.paymentState.qrCode) {
      return false
    }

    errorMessage.value = ''
    errorHintMessage.value = ''
    paymentState.value = decision.paymentState
    paymentPhase.value = 'paying'
    persistRecoverySnapshot(decision.recovery)
    appStore.showWarning(t('payment.errors.mobilePaymentFallbackToQr'))
    return true
  } catch {
    return false
  }
}

function applyScenarioError(err: unknown, paymentMethod: string): boolean {
  const descriptor = describePaymentScenarioError(err, {
    paymentMethod,
    isMobile: isMobileDevice(),
    isWechatBrowser: typeof window !== 'undefined' && /MicroMessenger/i.test(window.navigator.userAgent),
  })
  if (!descriptor) {
    errorMessage.value = ''
    errorHintMessage.value = ''
    return false
  }
  errorMessage.value = t(descriptor.messageKey)
  errorHintMessage.value = descriptor.hintKey ? t(descriptor.hintKey) : ''
  appStore.showError(buildPaymentErrorToastMessage(errorMessage.value, errorHintMessage.value))
  return true
}

async function resumeWechatPaymentFromQuery() {
  const resume = parseWechatResumeRoute(route.query, checkout.value.plans, validAmount.value)
  if (!resume) {
    return
  }

  const targetPath = resume.orderType === 'subscription' ? '/subscription-plans' : '/purchase'
  activeTab.value = resume.orderType === 'subscription' ? 'subscription' : 'recharge'
  selectedMethod.value = resume.paymentType
  if (resume.orderType === 'balance' && resume.orderAmount > 0) {
    amount.value = resume.orderAmount
  }
  if (resume.orderType === 'subscription' && resume.planId) {
    selectedPlan.value = checkout.value.plans.find(plan => plan.id === resume.planId) ?? null
  }

  await router.replace({ path: targetPath, query: stripWechatResumeQuery(route.query) })

  if (resume.wechatResumeToken) {
    await createOrder(0, resume.orderType, resume.planId, {
      wechatResumeToken: resume.wechatResumeToken,
      paymentType: resume.paymentType,
      isResume: true,
    })
    return
  }

  if (resume.orderAmount > 0 && resume.openid) {
    await createOrder(resume.orderAmount, resume.orderType, resume.planId, {
      openid: resume.openid,
      paymentType: resume.paymentType,
      isResume: true,
    })
  }
}

async function loadCheckoutInfo() {
  checkoutFailed.value = false
  try {
    const res = await paymentAPI.getCheckoutInfo()
    checkout.value = res.data
    const methods = activeTab.value === 'recharge' ? availableBalanceMethods.value : enabledMethods.value
    selectedMethod.value = METHOD_ORDER.find(type => methods.includes(type)) || methods[0] || ''
    return true
  } catch (err: unknown) {
    checkoutFailed.value = true
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
    return false
  }
}

// A manual retry refreshes the payment choices only. Never replay an OAuth callback here.
async function retryCheckoutInfo() {
  if (loading.value) return
  loading.value = true
  try {
    await loadCheckoutInfo()
  } finally {
    loading.value = false
  }
}

onMounted(async () => {
  try {
    if (!await loadCheckoutInfo()) return
    if (typeof window !== 'undefined') {
      if (hasWechatResumeQuery(route.query)) {
        removeRecoverySnapshot()
      }
      const routeResumeToken = typeof route.query.resume_token === 'string'
        ? route.query.resume_token
        : typeof route.query.wechat_resume_token === 'string'
          ? route.query.wechat_resume_token
          : undefined
      const restored = readPaymentRecoverySnapshot(
        window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY),
        { resumeToken: routeResumeToken },
      )
      if (restored) {
        paymentState.value = restored
        paymentPhase.value = 'paying'
        const restoredMethod = normalizeVisibleMethod(restored.paymentType)
          || (visibleMethods.value[restored.paymentType] ? restored.paymentType : '')
        if (restoredMethod) {
          selectedMethod.value = restoredMethod
        }
      } else {
        removeRecoverySnapshot()
      }
    }
    await resumeWechatPaymentFromQuery()
    // Handle renewal navigation: /subscription-plans?group=123
    if (subscriptionEnabled.value && isSubscriptionPlansPath(route.path)) {
      activeTab.value = 'subscription'
      if (route.query.group) {
        const groupId = Number(route.query.group)
        const groupPlans = checkout.value.plans.filter(p => p.group_id === groupId)
        if (groupPlans.length === 1) {
          selectedSubscriptionGroupId.value = groupId
          selectedPlan.value = groupPlans[0]
        } else if (groupPlans.length > 1) {
          selectedSubscriptionGroupId.value = groupId
        }
      }
    }
  } catch (err: unknown) { appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error'))) }
  finally {
    loading.value = false
    subscriptionStore.fetchActiveSubscriptions().catch(() => {})
  }
})
</script>

<style scoped>
.lingqu-console-page--purchase:has(.recharge-header) {
  container: recharge / inline-size;
  grid-template-columns: minmax(0, 1fr);
  width: 100%;
  gap: 12px;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}
.recharge-header, .recharge-header p, .recharge-loading, .payment-closed,
.recharge-actions, .recharge-actions a, .recharge-retry, .recharge-primary,
.recharge-heading, .recharge-summary dl > div, .recharge-total, .recharge-alternatives nav a {
  display: flex;
  align-items: center;
  gap: 8px;
}
.recharge-header, .recharge-heading, .recharge-summary dl > div, .recharge-total { justify-content: space-between }
.recharge-header { flex-wrap: wrap; gap: 4px 14px }
.recharge-header p { color: var(--soft); margin: 0; min-width: 0 }
.recharge-header p svg { flex: none }
.recharge-header b { color: var(--fg); font-weight: 500; overflow-wrap: anywhere }
.recharge-actions { flex-wrap: wrap; gap: 16px }
.recharge-actions a { min-height: 32px; gap: 6px; color: var(--ui-secondary,#b5c4df); font-size: 13px }
.recharge-actions a:hover { color: var(--ui-link,#93b6ff) }
.recharge-icon { color: var(--ui-link,#93b6ff) }
.recharge-loading { justify-content: center; padding: 80px 16px; color: var(--soft) }
.recharge-spinner {
  width: 16px;
  height: 16px;
  border: 2px solid currentColor;
  border-top-color: transparent;
  border-radius: 50%;
  animation: recharge-spin .8s linear infinite;
}
@keyframes recharge-spin { to { transform: rotate(1turn) } }
.recharge-layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr) clamp(288px, 33%, 485px);
  gap: 14px;
}
.recharge-panel {
  background: var(--ui-surface,#11151e);
  border: 1px solid var(--ui-line-light,#262d3b);
  border-radius: 10px;
  color: var(--fg);
  padding: 20px;
  overflow-wrap: anywhere;
}
.recharge-panel h2, .recharge-form .recharge-methods :deep(label) {
  font-size: 14px;
  font-weight: 600;
  line-height: 21px;
  color: var(--fg);
}
.recharge-heading, .recharge-form .recharge-methods :deep(label) { margin-bottom: 12px }
.recharge-heading > span { font-size: 12px; color: var(--soft) }
.recharge-notice {
  border: 1px solid var(--ui-good-line,#2a454a);
  background: var(--ui-good-tint,#13282d);
  border-radius: 6px;
  color: var(--ui-good,#b3e3e5);
  margin-bottom: 12px;
  padding: 8px 12px;
  font-size: 13px;
}
.recharge-notice :deep(a) { color: var(--cyan); text-decoration: underline }
.recharge-notice :deep(:is(h1,h2,h3,strong)) { font-weight: 650 }
.recharge-notice :deep(ul) { list-style: disc }
.recharge-notice :deep(ol) { list-style: decimal }
.recharge-notice :deep(:is(ul,ol)) { margin-left: 1.25em }
.recharge-notice :deep(pre) { white-space: pre-wrap }
.recharge-methods { padding-top: 16px; margin-top: 18px; border-top: 1px solid var(--ui-line-light,#262d3b) }
.recharge-methods :deep([data-testid=payment-method-grid]) {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(145px, 100%), 1fr));
  gap: 8px;
}
.recharge-form .recharge-methods :deep(button[aria-pressed]) {
  background: var(--ui-surface,#151b26);
  border: 1px solid var(--ui-line-light,#2b3443);
  border-radius: 7px;
  padding: 6px 12px;
  height: auto;
  min-height: 40px;
  box-shadow: none;
  color: var(--ui-ink-light,#e3e9f5);
}
.recharge-form .recharge-methods :deep(button[aria-pressed] > span) { justify-content: start; gap: 8px }
.recharge-form .recharge-methods :deep(button[aria-pressed] > span::after) {
  content: '';
  width: 14px;
  height: 14px;
  flex: none;
  margin-left: auto;
  border: 1px solid var(--ui-stroke,#54617a);
  border-radius: 50%;
}
.recharge-form .recharge-methods :deep(button[aria-pressed=true]:enabled > span::after) {
  border-color: var(--ui-primary,#739eff);
  background: var(--ui-primary,#87aeff);
  box-shadow: inset 0 0 0 3px var(--ui-selection,#192740);
}
.recharge-form .recharge-methods :deep(button[aria-pressed=true]:enabled) { border-color: var(--ui-primary,#739eff); background: var(--ui-selection,#192740) }
.recharge-form .recharge-methods :deep(button[aria-pressed=false]:enabled:hover) { border-color: var(--ui-stroke,#516481) }
.recharge-methods :deep([data-testid=payment-method-label]) { font-size: 13px; color: inherit; font-weight: 500; line-height: 17px; text-align: start }
.recharge-methods :deep(img) { width: 18px; height: 18px }
.recharge-summary { min-width: 0; display: flex; flex-direction: column }
.recharge-summary dl { margin: 0 0 auto; display: grid; gap: 8px; color: var(--soft); line-height: 20px }
.recharge-summary dd { margin: 0; color: var(--ui-ink-light,#e4eaf5); text-align: right; font-weight: 500 }
.recharge-summary dd.recharge-credit { color: var(--ui-good,#71dcc2) }
.recharge-summary .balance-current { padding-top: 12px; margin-top: 4px; border-top: 1px solid var(--ui-line-light,#262d3b) }
.recharge-rate { font-size: 12px; color: var(--soft); margin-top: 10px }
.recharge-total { margin-top: 15px; padding-top: 14px; border-top: 1px solid var(--ui-line-light,#262d3b); font-weight: 500 }
.recharge-total strong { text-align: right; font-size: 20px; font-weight: 600; line-height: 26px }
.recharge-primary {
  justify-content: center;
  width: 100%;
  min-height: 46px;
  margin-top: 20px;
  padding: 10px 15px;
  background: linear-gradient(112deg, var(--ui-primary,#91dff9), var(--ui-primary-end,#a4aeff));
  color: var(--ui-on-primary,#10182a);
  border-radius: 11px;
  font-weight: 650;
  text-align: center;
}
.recharge-primary:hover:not(:disabled) { filter: brightness(1.08) }
.recharge-layout .recharge-primary {
  margin-top: 14px;
  min-height: 36px;
  padding: 7px 12px;
  border-radius: 7px;
  background: var(--ui-primary,#739eff);
  color: var(--ui-on-primary,#07152f);
  font-size: 13px;
  font-weight: 600;
}
.recharge-summary .recharge-primary:disabled { background: var(--ui-muted-control,#263149); color: var(--ui-disabled-ink,#a6b5ce); opacity: 1; cursor: not-allowed }
.payment-closed { flex-wrap: wrap; gap: 14px }
.payment-closed .recharge-actions { margin-left: auto }
.payment-closed p, .recharge-unavailable p, .recharge-alternatives p {
  color: var(--soft);
  font-size: 13px;
  line-height: 1.6;
  margin-top: 4px;
}
.recharge-unavailable, .recharge-alternatives { display: flex; flex-direction: column; gap: 14px }
.recharge-unavailable { align-items: center; justify-content: center; text-align: center }
.recharge-retry { min-height: 34px; color: var(--ui-secondary,#c9d7f1); padding: 6px 12px; border: 1px solid var(--ui-line-light,#2b3443); background: var(--ui-surface,#151b26); border-radius: 7px }
.recharge-retry:hover { border-color: var(--ui-stroke,#516481) }
.recharge-gift { float: left; color: var(--ui-link,#93b6ff); margin-right: 8px }
.recharge-gift svg { width: 19px; height: 21px }
.recharge-alternatives p { clear: both }
.recharge-unavailable:only-child { grid-column: 1 / -1 }
.recharge-alternatives div + nav { border-top: 1px solid var(--ui-line-light,#262d3b); padding-top: 8px }
.recharge-alternatives nav a { min-height: 33px; color: var(--soft) }
.recharge-alternatives nav a:hover { color: var(--fg) }
.recharge-alternatives nav a svg:last-child { margin-left: auto }
@container recharge (max-width: 730px) {
  .recharge-layout { grid-template-columns: minmax(0, 1fr); gap: 12px }
  .payment-closed .recharge-actions { margin-left: 0 }
}
@container recharge (max-width: 530px) {
  .recharge-panel { padding: 14px }
  .recharge-actions { gap: 12px }
  .recharge-actions a { font-size: 12px; gap: 4px }
  .recharge-methods :deep([data-testid=payment-method-grid]) { grid-template-columns: repeat(auto-fit, minmax(min(125px, 100%), 1fr)) }
  .recharge-form .recharge-methods :deep(button[aria-pressed]) { padding-inline: 8px }
  .recharge-form .recharge-methods :deep(button[aria-pressed] > span) { gap: 5px }
  .recharge-summary dl { gap: 6px }
}
@container recharge (max-width: 300px) {
  .recharge-actions svg { display: none }
}

.plan-browser,.plan-checkout,.plan-empty {
  width:min(100%,1120px); margin-inline:auto; min-width:0;
  font-size:13px; color:var(--fg); font-variant-numeric:tabular-nums
}
.plan-browser,.plan-checkout { container:plans / inline-size }
.plan-heading,.plan-heading a,.plan-options,.plan-options button,.plan-owned,
.plan-product,.plan-fact,.plan-back,.plan-duration,.plan-empty { display:flex; align-items:center; gap:6px }
.plan-heading { flex-wrap:wrap; gap:8px 15px; margin-bottom:12px }
.plan-heading h2,.plan-checkout h2 { margin:0; color:var(--fg); font-size:15px; font-weight:600; line-height:22px }
.plan-heading h2 { margin-right:auto }
.plan-heading a,.plan-back,.plan-empty a,.plan-empty button { font-size:13px; color:var(--accent) }
.plan-heading a:hover,.plan-back:hover,.plan-empty a:hover { color:var(--fg) }
.plan-heading a + a { border-left:1px solid var(--ui-line-light,#30384a); padding-left:15px }
.plan-heading a span { color:var(--soft); font-variant-numeric:tabular-nums }
.plan-options { flex-wrap:wrap; gap:5px 4px; border-bottom:1px solid var(--ui-line-light,#262d3b); padding-bottom:13px; margin-bottom:16px }
.plan-options button {
  padding:6px 9px; min-height:33px; border:1px solid transparent; border-radius:6px;
  line-height:19px; font-weight:500; color:var(--ui-secondary,#bdc6d8); overflow-wrap:anywhere; transition:background .15s,color .15s
}
.plan-options button:hover { background:var(--ui-hover,#161d2a); color:var(--fg) }
.plan-options button[aria-pressed=true] { color:var(--ui-link,#e5edff); background:var(--ui-selection,#1b2b48); border-color:var(--ui-stroke,#395586) }
.plan-options :deep(.model-icon path[fill="#000000"]),.plan-product :deep(.model-icon path[fill="#000000"]) { fill:var(--ui-ink-light,#dde7ff) }
.plan-owned { color:var(--ui-good,#6dd5bc) }
.subscription-plan-grid {
  --cols:var(--tiers);
  display:grid; grid-template-columns:repeat(var(--cols),minmax(0,1fr)); gap:12px;
  max-width:calc(var(--cols) * 288px - 12px); margin-inline:auto
}
.subscription-plan-grid > * { scroll-margin-block:82px 20px }
.plan-empty {
  flex-direction:column; gap:12px; padding:40px 16px; color:var(--soft);
  border:1px solid var(--ui-line-light,#262d3b); border-radius:9px; background:var(--ui-surface,#11151e)
}
.plan-checkout { max-width:820px }
.plan-back { padding:4px 0; margin-bottom:12px; scroll-margin-top:86px }
.plan-payment-grid {
  display:grid; grid-template-columns:minmax(0,1fr) minmax(0,1.15fr);
  border:1px solid var(--ui-line-light,#262d3b); border-radius:9px; background:var(--ui-surface,#11151e)
}
.plan-review,.plan-settlement { padding:20px; color:var(--soft); min-width:0; overflow-wrap:anywhere }
.plan-review { background:var(--ui-subtle,#0e121b); border-radius:9px 0 0 9px; border-right:1px solid var(--ui-line-light,#262d3b) }
.plan-product { gap:10px; font-size:12px }
.plan-product h2 { font-size:16px }
.plan-review p { margin:10px 0 0; font-size:13px; line-height:1.6 }
.plan-duration { align-items:baseline; flex-wrap:wrap; padding:14px 0; border-bottom:1px solid var(--ui-line-light,#262d3b); margin-bottom:12px }
.plan-duration strong { font-size:23px; color:var(--fg); letter-spacing:-.025em; font-weight:600; line-height:28px }
.plan-duration s { margin-left:4px; font-size:12px }
.plan-fact { margin-top:6px; justify-content:space-between; line-height:18px }
.plan-review .plan-fact { font-size:12px }
.plan-fact b { color:var(--fg); font-size:13px; font-weight:600; text-align:right }
.plan-settlement h2 { margin-bottom:14px }
.plan-settlement label,.plan-settlement :deep(label) { display:block; margin:14px 0 7px; font-size:13px; color:var(--fg); font-weight:500 }
.plan-settlement label span,.plan-settlement small { color:var(--soft); font-size:12px }
.plan-settlement input {
  padding:7px 10px; width:100%; min-height:36px; border-radius:6px; margin-bottom:8px; color:var(--fg);
  background:var(--ui-subtle,#0d111a); border:1px solid var(--ui-line-light,#30384a); outline:0; font-size:13px
}
.plan-settlement input:focus { border-color:var(--ui-primary,#739eff); box-shadow:0 0 0 3px #739eff18 }
.plan-settlement :deep([data-testid=payment-method-grid]) { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:8px }
.plan-settlement :deep([data-testid=payment-method-grid] button) {
  background:var(--ui-surface,#161d29); border:1px solid var(--ui-line-light,#30384a); border-radius:6px; color:var(--fg);
  min-height:40px; height:auto; padding:6px 8px
}
.plan-settlement :deep([data-testid=payment-method-grid] button[aria-pressed=true]:enabled) { background:var(--ui-selection,#1c2c48); border-color:var(--ui-primary,#739eff) }
.plan-settlement :deep([data-testid=payment-method-grid] img) { width:20px; height:20px }
.plan-settlement :deep([data-testid=payment-method-label]) { font-size:13px; font-weight:500 }
.plan-total { border-top:1px solid var(--ui-line-light,#262d3b); margin:12px 0 4px; padding-top:12px; line-height:24px; color:var(--fg) }
.plan-total b { font-size:20px; letter-spacing:-.02em }
.plan-method-error { margin-top:10px; color:var(--ui-warning,#f6bd86); font-size:13px }
.plan-submit {
  width:100%; min-height:36px; margin-top:14px; padding:7px 10px; border-radius:6px;
  font-size:13px; color:var(--ui-on-primary,#0d1930); font-weight:600; background:var(--ui-primary,#739eff); transition:background .15s
}
.plan-submit:hover:enabled { background:var(--ui-primary-active,#8aafff) }
.plan-submit:disabled { background:var(--ui-muted-control,#27334a); color:var(--ui-disabled-ink,#afbdd7); cursor:not-allowed }
@container plans (max-width:979px) {
  .subscription-plan-grid:has(> :nth-child(5)) { --cols:3 }
}
@container plans (max-width:779px) {
  .subscription-plan-grid:not(:has(> :nth-child(5))) { --cols:min(var(--tiers),2) }
}
@container plans (max-width:655px) {
  .plan-payment-grid { grid-template-columns:minmax(0,1fr) }
  .plan-review,.plan-settlement { padding:15px }
  .plan-review { border-right:0; border-bottom:1px solid var(--ui-line-light,#262d3b); border-radius:9px 9px 0 0 }
}
@container plans (max-width:579px) {
  .subscription-plan-grid:has(> :nth-child(5)) { --cols:2 }
  .plan-heading { gap:5px 9px; margin-bottom:9px }
  .plan-heading a + a { padding-left:9px }
  .plan-options { gap:4px; padding-bottom:11px; margin-bottom:12px }
  .plan-options button { padding:5px 7px; font-size:12px; gap:5px }
  .plan-owned { flex:none }
}
@container plans (max-width:389px) {
  .plan-browser .subscription-plan-grid { grid-template-columns:minmax(0,1fr); max-width:100% }
  .plan-settlement :deep([data-testid=payment-method-grid] button) { padding-inline:5px }
}

</style>
