<template>
  <UserWorkspaceLayout>
    <div class="store-page w-full min-w-0">
      <header class="catalog-head">
        <div>
          <div class="catalog-title">
            <h1>{{ activeStoreTab === 'products' ? t('store.title') : t('store.history') }}</h1>
            <span v-if="preview" class="catalog-demo">{{ preview.badge }}</span>
          </div>
          <div v-if="activeStoreTab === 'products'" class="catalog-meta">
            <template v-if="!loading">
              <span>{{ t('store.summary', { count: enabledProducts.length }) }}</span>
              <span>{{ t('store.stockSummary', { count: totalStock }) }}</span>
            </template>
            <span v-if="enabledProducts.length && enabledProducts.every(p => p.auto_delivery)">
              <Icon name="checkCircle" size="sm" />{{ t('store.autoclaim') }}
            </span>
          </div>
          <p v-else class="catalog-meta">{{ preview?.historyHint || t('store.historyHint') }}</p>
        </div>
        <button v-if="!loading && (authStore.isAuthenticated || preview) && paymentPhase === 'select'" type="button"
          class="catalog-switch" @click="activeStoreTab === 'products' ? openOrderHistory() : activeStoreTab = 'products'">
          <template v-if="activeStoreTab === 'products'">
            <Icon name="clock" size="sm" />{{ t('store.history') }}
            <span>{{ orderTotal }}</span>
          </template>
          <template v-else><Icon name="arrowLeft" size="sm" />{{ t('store.back') }}</template>
        </button>
      </header>

      <div v-if="loading" class="flex justify-center py-16" role="status" :aria-label="t('common.loading')">
        <div class="h-8 w-8 animate-spin rounded-full border-4 border-primary-500 border-t-transparent"></div>
      </div>

      <PaymentStatusPanel
        v-else-if="paymentPhase === 'paying'"
        :order-id="paymentState.orderId"
        :qr-code="paymentState.qrCode"
        :expires-at="paymentState.expiresAt"
        :payment-type="paymentState.paymentType"
        :pay-url="paymentState.payUrl"
        :order-type="paymentState.orderType"
        :payment-mode="paymentState.paymentMode"
        @done="resetPayment"
        @success="handlePaymentSuccess"
        @settled="handlePaymentSettled"
      />

      <template v-else-if="activeStoreTab === 'products'">
        <div class="catalog-toolbar">
          <div class="catalog-filters">
            <button type="button" class="store-filter" :aria-pressed="selectedCategoryId === 0" @click="selectedCategoryId = 0">
              <Icon name="grid" size="sm" />{{ t('store.browse') }}
            </button>
            <button v-for="category in activeCategories" :key="category.id" type="button"
              class="store-filter" :aria-pressed="selectedCategoryId === category.id" @click="selectedCategoryId = category.id">
              {{ category.name }}
            </button>
          </div>
          <div class="catalog-tools">
            <label class="catalog-search">
              <Icon name="search" size="sm" />
              <input v-model="query" type="search" :aria-label="t('store.search')" :placeholder="t('store.search')" />
            </label>
            <label class="catalog-sort">
              <select v-model="sort" :aria-label="t('store.sort')">
                <option value="default">{{ t('store.defaultSort') }}</option>
                <option value="asc">{{ t('store.priceAsc') }}</option>
                <option value="desc">{{ t('store.priceDesc') }}</option>
              </select>
              <Icon name="chevronDown" size="sm" />
            </label>
          </div>
        </div>

        <div v-if="!filteredProducts.length" role="status" class="catalog-empty">
          <Icon name="inbox" size="xl" />
          <p>{{ enabledProducts.length ? t('store.noResults') : t('store.empty') }}</p>
          <button v-if="query || selectedCategoryId" type="button" @click="resetFilters">{{ t('store.resetFilters') }}</button>
        </div>
        <div v-else class="catalog-grid">
          <article v-for="product in filteredProducts" :key="product.id" class="store-product-card"
            :class="{ unavailable: !isProductPurchasable(product) }">
            <StoreCover :product="product" :category="product.category?.name || categoryName(product.category_id)"
              :caption="preview?.caption(product.id)" />
            <div class="catalog-body">
              <div class="catalog-heading">
                <h2>
                  <button type="button" class="catalog-details" aria-haspopup="dialog"
                    :title="productDescriptionPreview(product)" @click="startCheckout(product)">
                    {{ product.name }}
                  </button>
                </h2>
                <span class="catalog-stock">{{ stockBadgeText(product) }}</span>
              </div>
              <p class="catalog-description">{{ productDescriptionPreview(product) }}</p>
              <div v-if="isDrawProduct(product)" class="catalog-reward">
                <span>{{ t('store.drawProgress') }}</span>
                <strong>{{ drawProgressText(product) }}</strong>
              </div>
              <div v-else-if="isLoadFactorCreditsProduct(product)" class="catalog-reward">
                <span>{{ t('store.loadFactorCreditsPerUnit') }}</span>
                <strong>+{{ product.load_factor_credits_per_unit }}</strong>
              </div>
              <footer>
                <div class="catalog-price">
                  <strong><small>¥</small>{{ product.price.toFixed(2) }}</strong>
                  <del v-if="product.original_price">¥{{ product.original_price.toFixed(2) }}</del>
                </div>
                <button class="catalog-buy" type="button" aria-haspopup="dialog" :disabled="!isProductPurchasable(product)" @click="startCheckout(product)">
                  {{ isProductPurchasable(product) ? t('store.buyNow') : t('store.soldOut') }}
                  <Icon v-if="isProductPurchasable(product)" name="arrowRight" size="sm" />
                </button>
              </footer>
            </div>
          </article>
        </div>
      </template>

      <section v-else class="catalog-history">
        <div class="flex items-center justify-between gap-4 border-b border-gray-100 px-5 py-4 dark:border-dark-700">
          <span>{{ t('store.history') }} · {{ orderTotal }}</span>
          <button v-if="!preview" type="button" class="btn btn-secondary btn-sm" :disabled="ordersLoading" @click="loadOrders">
            <Icon name="refresh" size="sm" />{{ ordersLoading ? t('common.loading') : t('common.refresh') }}
          </button>
        </div>
        <div v-if="ordersLoading" class="flex justify-center py-14">
          <div class="h-7 w-7 animate-spin rounded-full border-4 border-primary-500 border-t-transparent"></div>
        </div>
        <div v-else-if="orders.length === 0" class="px-5 py-14 text-center text-sm text-gray-500 dark:text-dark-400">
          暂无购买记录
        </div>
        <div v-else class="divide-y divide-gray-100 dark:divide-dark-700">
          <article v-for="order in orders" :key="order.id" class="p-5">
            <div class="flex flex-wrap items-start justify-between gap-4">
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                  <h3 class="font-semibold text-gray-900 dark:text-white">{{ order.product_name }}</h3>
                  <span class="store-order-status" :class="'store-order-status--' + order.status">
                    {{ orderStatusText(order.status) }}
                  </span>
                </div>
                <p class="mt-1 text-xs text-gray-500 dark:text-dark-400">
                  订单号 {{ order.order_no }} · {{ formatOrderTime(order.created_at) }}
                </p>
              </div>
              <div class="text-right">
                <p class="font-semibold text-gray-900 dark:text-white">¥{{ order.total_amount.toFixed(2) }}</p>
                <p class="mt-1 text-xs text-gray-500 dark:text-dark-400">数量 {{ order.quantity }}</p>
              </div>
            </div>

            <div v-if="order.delivered_cards.length > 0" class="mt-4 rounded-lg border border-emerald-200 bg-emerald-50/70 p-3 dark:border-emerald-800 dark:bg-emerald-900/20">
              <div class="mb-2 flex items-center justify-between gap-3">
                <div>
                  <p class="text-sm font-medium text-emerald-900 dark:text-emerald-200">已交付兑换码</p>
                  <p class="text-xs text-emerald-700 dark:text-emerald-300">兑换码使用状态以目标平台查询结果为准。</p>
                </div>
                <button type="button" class="btn btn-secondary btn-sm" @click="copyOrderCards(order)">复制全部</button>
              </div>
              <div class="grid gap-2 md:grid-cols-2">
                <code v-for="(card, index) in order.delivered_cards" :key="order.id + '-' + index" class="break-all rounded-md bg-white px-3 py-2 font-mono text-xs text-gray-900 ring-1 ring-emerald-200 dark:bg-dark-900 dark:text-dark-100 dark:ring-emerald-800">
                  {{ card }}
                </code>
              </div>
            </div>

            <DeliveredFilesList
              v-if="!preview && order.delivered_files.length > 0"
              class="mt-4"
              :order-id="order.id"
              :files="order.delivered_files"
            />

            <p v-if="order.status === 'completed' && order.delivered_cards.length === 0 && order.delivered_files.length === 0" class="mt-4 rounded-lg bg-gray-50 px-3 py-2 text-sm text-gray-600 dark:bg-dark-800 dark:text-dark-300">
              {{ completedOrderSummary(order) }}
            </p>
            <p v-if="order.failed_reason" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ order.failed_reason }}</p>
          </article>
        </div>
      </section>
    </div>

    <BaseDialog :show="!!checkoutProduct" :title="t('store.details')" close-on-click-outside @close="closeCheckout">
      <div v-if="checkoutProduct" class="catalog-dialog">
        <StoreCover :product="checkoutProduct" :category="checkoutProduct.category?.name || categoryName(checkoutProduct.category_id)"
          :caption="preview?.caption(checkoutProduct.id)" />
        <div>
          <div class="catalog-heading">
            <h2>{{ checkoutProduct.name }}</h2>
            <span class="catalog-stock">{{ stockBadgeText(checkoutProduct) }}</span>
          </div>
          <p class="catalog-full-description">{{ productDescriptionPreview(checkoutProduct) }}</p>
        </div>
        <div v-if="preview" class="catalog-demo"><Icon name="infoCircle" size="sm" />{{ preview.notice }}</div>
        <div v-if="isProductPurchasable(checkoutProduct)" class="catalog-quantity">
          <div>
            <label for="store-quantity">{{ t('store.quantity') }}</label>
            <p v-if="checkoutMinQuantity !== checkoutMaxQuantity">
              {{ t('store.quantities', { min: checkoutMinQuantity, max: checkoutMaxQuantity }) }}
            </p>
          </div>
          <div class="catalog-stepper">
            <button type="button" :aria-label="t('store.decrease')" :disabled="quantity <= checkoutMinQuantity" @click="quantity--">−</button>
            <input id="store-quantity" v-model.number="quantity" type="number" inputmode="numeric" :min="checkoutMinQuantity" :max="checkoutMaxQuantity" />
            <button type="button" :aria-label="t('store.increase')" :disabled="quantity >= checkoutMaxQuantity" @click="quantity++">+</button>
          </div>
        </div>

        <div class="rounded-lg bg-gray-50 p-4 text-sm dark:bg-dark-800">
          <div class="flex justify-between">
            <span class="text-gray-500 dark:text-dark-400">{{ t('store.unitPrice') }}</span>
            <span class="font-medium text-gray-900 dark:text-white">¥{{ checkoutProduct.price.toFixed(2) }}</span>
          </div>
          <div class="mt-2 flex justify-between">
            <span class="text-gray-500 dark:text-dark-400">{{ t('store.totalAmount') }}</span>
            <span class="text-lg font-bold text-primary-600 dark:text-primary-400">¥{{ checkoutAmount.toFixed(2) }}</span>
          </div>
          <div v-if="isCheckoutDrawProduct" class="mt-2 flex justify-between gap-3">
            <span class="text-gray-500 dark:text-dark-400">{{ t('store.drawRewardRange') }}</span>
            <span class="text-right font-medium text-gray-900 dark:text-white">
              {{ drawRewardRangeText }}
            </span>
          </div>
          <div v-if="isCheckoutLoadFactorCreditsProduct" class="mt-2 flex justify-between gap-3">
            <span class="text-gray-500 dark:text-dark-400">{{ t('store.loadFactorCreditsAwarded') }}</span>
            <span class="text-right font-medium text-emerald-600 dark:text-emerald-300">
              +{{ checkoutLoadFactorCreditsAmount }}
            </span>
          </div>
          <div v-if="isCheckoutDrawProduct" class="mt-2 flex justify-between gap-3">
            <span class="text-gray-500 dark:text-dark-400">{{ t('store.drawProgress') }}</span>
            <span class="text-right font-medium text-gray-900 dark:text-white">
              {{ drawProgressText(checkoutProduct) }}
            </span>
          </div>
          <div v-if="!preview && authStore.isAuthenticated && checkoutProduct.allow_balance_payment !== false" class="mt-2 flex justify-between">
            <span class="text-gray-500 dark:text-dark-400">{{ t('payment.currentBalance') }}</span>
            <span class="font-medium text-gray-900 dark:text-white">${{ currentBalance.toFixed(2) }}</span>
          </div>
          <div v-if="!preview && authStore.isAuthenticated && checkoutProduct.allow_points_payment" class="mt-2 flex justify-between">
            <span class="text-gray-500 dark:text-dark-400">{{ t('store.currentPoints') }}</span>
            <span class="font-medium text-gray-900 dark:text-white">{{ currentPoints.toFixed(10).replace(/\.?0+$/, '') || '0' }}</span>
          </div>
        </div>

        <template v-if="!preview && isProductPurchasable(checkoutProduct)">
          <div>
            <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t('store.payMethod') }}
            </label>
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <button
                v-if="isBalancePaymentAllowed"
                type="button"
                class="catalog-pay"
                :class="{ 'catalog-pay-active': payMethod === 'balance' }"
                :disabled="!canPayByBalance"
                @click="payMethod = 'balance'"
              >
                <span class="font-semibold">{{ t('store.balancePay') }}</span>
                <span class="text-xs text-gray-500 dark:text-dark-400">{{ balancePayHint }}</span>
              </button>
              <button
                v-if="isPointsPaymentAllowed"
                type="button"
                class="catalog-pay"
                :class="{ 'catalog-pay-active': payMethod === 'points' }"
                :disabled="!canPayByPoints"
                @click="payMethod = 'points'"
              >
                <span class="font-semibold">{{ t('store.pointsPay') }}</span>
                <span class="text-xs text-gray-500 dark:text-dark-400">{{ pointsPayHint }}</span>
              </button>
              <button
                v-if="isPlatformPaymentAllowed"
                type="button"
                class="catalog-pay"
                :class="{ 'catalog-pay-active': payMethod === 'payment' }"
                :disabled="methodOptions.length === 0"
                @click="payMethod = 'payment'"
              >
                <span class="font-semibold">{{ t('store.gatewayPay') }}</span>
                <span class="text-xs text-gray-500 dark:text-dark-400">{{ t('store.gatewayPayHint') }}</span>
              </button>
            </div>
          </div>

          <PaymentMethodSelector
            v-if="payMethod === 'payment' && methodOptions.length > 0"
            :methods="methodOptions"
            :selected="selectedMethod"
            @select="selectedMethod = $event"
          />
        </template>
      </div>
      <template #footer>
        <button type="button" class="catalog-submit btn btn-primary w-full min-h-[44px]" :disabled="!canSubmitCheckout || submitting" @click="submitCheckout">
          <template v-if="checkoutProduct && !isProductPurchasable(checkoutProduct)">{{ t('store.soldOut') }}</template>
          <template v-else>{{ submitting ? t('common.processing') : preview?.buy || t('store.confirmBuy') }} · ¥{{ checkoutAmount.toFixed(2) }}</template>
        </button>
      </template>
    </BaseDialog>

    <BaseDialog :show="!!completedOrder" :title="preview?.success || t('store.purchaseSuccess')" close-on-click-outside @close="closeCompletedOrder">
      <div v-if="completedOrder" class="catalog-dialog">
        <p v-if="preview" class="catalog-demo"><Icon name="infoCircle" size="sm" />{{ preview.delivered }}</p>
        <p class="text-sm text-gray-500 dark:text-dark-400">
          {{ t('store.deliveryReady', { orderNo: completedOrder.order_no }) }}
        </p>
        <div class="rounded-lg bg-gray-50 p-4 text-sm dark:bg-dark-800">
          <div class="flex justify-between gap-3">
            <span class="text-gray-500 dark:text-dark-400">{{ t('store.product') }}</span>
            <span class="text-right font-medium text-gray-900 dark:text-white">{{ completedOrder.product_name }}</span>
          </div>
          <div class="mt-2 flex justify-between gap-3">
            <span class="text-gray-500 dark:text-dark-400">{{ t('store.quantity') }}</span>
            <span class="font-medium text-gray-900 dark:text-white">{{ completedOrder.quantity }}</span>
          </div>
          <div v-if="completedOrder.draw_reward_amount !== null && completedOrder.draw_reward_amount !== undefined" class="mt-2 flex justify-between gap-3">
            <span class="text-gray-500 dark:text-dark-400">{{ t('store.drawReward') }}</span>
            <span class="font-medium text-emerald-600 dark:text-emerald-300">
              {{ formatDrawReward(completedOrder) }}
            </span>
          </div>
          <div v-if="completedOrder.load_factor_credits_awarded > 0" class="mt-2 flex justify-between gap-3">
            <span class="text-gray-500 dark:text-dark-400">{{ t('store.loadFactorCreditsAwarded') }}</span>
            <span class="font-medium text-emerald-600 dark:text-emerald-300">
              +{{ completedOrder.load_factor_credits_awarded }}
            </span>
          </div>
        </div>

        <div v-if="shouldShowDeliveredCards(completedOrder)">
          <div class="mb-2 flex items-center justify-between gap-3">
            <label class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('store.deliveredCards') }}</label>
            <button
              v-if="completedOrder.delivered_cards.length > 0"
              type="button"
              class="btn btn-secondary btn-sm"
              @click="copyDeliveredCards"
            >
              {{ t('common.copy') }}
            </button>
          </div>
          <div v-if="completedOrder.delivered_cards.length > 0" class="max-h-72 space-y-2 overflow-y-auto rounded-lg border border-gray-200 bg-gray-50 p-3 dark:border-dark-700 dark:bg-dark-800">
            <code
              v-for="(card, index) in completedOrder.delivered_cards"
              :key="index"
              class="block break-all rounded-md bg-white px-3 py-2 font-mono text-xs text-gray-900 dark:bg-dark-900 dark:text-dark-100"
            >
              {{ card }}
            </code>
          </div>
          <p v-else class="rounded-lg bg-gray-50 p-4 text-sm text-gray-500 dark:bg-dark-800 dark:text-dark-400">
            {{ t('store.deliveryPending') }}
          </p>
        </div>

        <DeliveredFilesList
          v-if="!preview && completedOrder.delivered_files.length > 0"
          :order-id="completedOrder.id"
          :files="completedOrder.delivered_files"
        />
      </div>
      <template #footer>
        <button type="button" class="btn btn-primary w-full min-h-[44px]" @click="closeCompletedOrder">
          {{ t('common.confirm') }}
        </button>
      </template>
    </BaseDialog>
  </UserWorkspaceLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { paymentAPI } from '@/api/payment'
import { storeAPI } from '@/api/store'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { useClipboard } from '@/composables/useClipboard'
import { isMobileDevice } from '@/utils/device'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import StoreCover from '@/components/store/StoreCover.vue'
import { localPreview } from '@/components/studio/preview'
import type { createStorePreview } from '@/components/store/storePreview'
import UserWorkspaceLayout from '@/components/layout/UserWorkspaceLayout.vue'
import DeliveredFilesList from '@/components/store/DeliveredFilesList.vue'
import PaymentMethodSelector from '@/components/payment/PaymentMethodSelector.vue'
import PaymentStatusPanel from '@/components/payment/PaymentStatusPanel.vue'
import { METHOD_ORDER, getPaymentPopupFeatures } from '@/components/payment/providerConfig'
import { decidePaymentLaunch, getVisibleMethods, normalizeVisibleMethod, type PaymentRecoverySnapshot } from '@/components/payment/paymentFlow'
import type { CheckoutInfoResponse, CreateOrderResult } from '@/types/payment'
import type { PaymentMethodOption } from '@/components/payment/PaymentMethodSelector.vue'
import { formatStoreDrawReward } from '@/utils/storeRewards'
import type { StoreCategory, StoreDrawConfig, StoreOrder, StorePayMethod, StoreProduct } from '@/types/store'

const { t } = useI18n()
const router = useRouter()
const authStore = useAuthStore()
const appStore = useAppStore()
const { copyToClipboard } = useClipboard()

const preview = shallowRef<ReturnType<typeof createStorePreview> | null>(null)
const query = ref('')
const sort = ref<'default' | 'asc' | 'desc'>('default')
const loading = ref(true)
const submitting = ref(false)
const categories = ref<StoreCategory[]>([])
const products = ref<StoreProduct[]>([])
const orders = ref<StoreOrder[]>([])
const orderTotal = ref(0)
const ordersLoading = ref(false)
const activeStoreTab = ref<'products' | 'orders'>('products')
const checkout = ref<CheckoutInfoResponse | null>(null)
const selectedCategoryId = ref(0)
const checkoutProduct = ref<StoreProduct | null>(null)
const completedOrder = ref<StoreOrder | null>(null)
const quantity = ref(1)
const payMethod = ref<StorePayMethod>('balance')
const selectedMethod = ref('')
const paymentPhase = ref<'select' | 'paying'>('select')
const paymentState = ref<PaymentRecoverySnapshot>(emptyPaymentState())
const activeShopOrderId = ref(0)
const checkoutIdempotencyKey = ref('')

const activeCategories = computed(() => categories.value.filter(category => category.enabled))
const enabledProducts = computed(() => products.value.filter(product => product.enabled))
const filteredProducts = computed(() => {
  const search = query.value.trim().toLowerCase()
  const matches = enabledProducts.value.filter(product =>
    (!selectedCategoryId.value || product.category_id === selectedCategoryId.value)
    && (!search || [product.name, product.description, product.category?.name || categoryName(product.category_id)]
      .some(field => field?.toLowerCase().includes(search))),
  )
  if (sort.value === 'asc') matches.sort((a, b) => a.price - b.price)
  if (sort.value === 'desc') matches.sort((a, b) => b.price - a.price)
  return matches
})

function resetFilters() {
  query.value = ''
  selectedCategoryId.value = 0
}

const totalStock = computed(() => enabledProducts.value.reduce((sum, product) => sum + (product.stock_unlimited ? 0 : Math.max(0, product.stock)), 0))
const currentBalance = computed(() => Number(authStore.user?.balance || 0))
const currentPoints = computed(() => Number(authStore.user?.points_balance || 0))
const checkoutMinQuantity = computed(() => Math.max(1, checkoutProduct.value?.min_purchase || 1))
const checkoutMaxQuantity = computed(() => {
  const product = checkoutProduct.value
  if (!product) return 1
  if (isDrawProduct(product)) return 1
  const maxPurchase = product.max_purchase > 0 ? product.max_purchase : product.stock
  if (product.stock_unlimited) return Math.max(checkoutMinQuantity.value, maxPurchase || checkoutMinQuantity.value)
  return Math.max(checkoutMinQuantity.value, Math.min(product.stock, maxPurchase))
})
const checkoutAmount = computed(() => {
  const product = checkoutProduct.value
  if (!product) return 0
  return Math.round(product.price * Math.max(checkoutMinQuantity.value, quantity.value || checkoutMinQuantity.value) * 100) / 100
})
const visibleMethods = computed(() => getVisibleMethods(checkout.value?.methods || {}))
const isCheckoutDrawProduct = computed(() => isDrawProduct(checkoutProduct.value || null))
const isCheckoutLoadFactorCreditsProduct = computed(() => isLoadFactorCreditsProduct(checkoutProduct.value || null))
const checkoutLoadFactorCreditsAmount = computed(() => {
  const product = checkoutProduct.value
  if (!product || !isLoadFactorCreditsProduct(product)) return 0
  return Math.max(0, Number(product.load_factor_credits_per_unit || 0)) * Math.max(checkoutMinQuantity.value, quantity.value || checkoutMinQuantity.value)
})
const drawRewardRangeText = computed(() => {
  const config = checkoutProduct.value?.draw_config
  if (!config) return ''
  return formatDrawRewardRange(checkoutProduct.value, config)
})
const enabledMethods = computed(() => Object.keys(visibleMethods.value).sort((a, b) => {
  const ai = METHOD_ORDER.indexOf(a as typeof METHOD_ORDER[number])
  const bi = METHOD_ORDER.indexOf(b as typeof METHOD_ORDER[number])
  return (ai === -1 ? 999 : ai) - (bi === -1 ? 999 : bi)
}))
const methodOptions = computed<PaymentMethodOption[]>(() => enabledMethods.value.map((type) => ({
  type,
  fee_rate: visibleMethods.value[type]?.fee_rate ?? 0,
  available: visibleMethods.value[type]?.available !== false && amountFitsMethod(checkoutAmount.value, type),
})))
const isBalancePaymentAllowed = computed(() => checkoutProduct.value?.allow_balance_payment !== false)
const isPointsPaymentAllowed = computed(() => checkoutProduct.value?.allow_points_payment === true)
const isPlatformPaymentAllowed = computed(() => checkoutProduct.value?.allow_platform_payment !== false)
const canPayByBalance = computed(() => isBalancePaymentAllowed.value && currentBalance.value >= checkoutAmount.value && checkoutAmount.value > 0)
const canPayByPoints = computed(() => isPointsPaymentAllowed.value && currentPoints.value >= checkoutAmount.value && checkoutAmount.value > 0)
const balancePayHint = computed(() => {
  if (!isBalancePaymentAllowed.value) return t('store.paymentMethodUnavailable')
  return canPayByBalance.value ? t('store.balanceEnough') : t('store.balanceNotEnough')
})
const pointsPayHint = computed(() => canPayByPoints.value ? t('store.pointsEnough') : t('store.pointsNotEnough'))
const canSubmitCheckout = computed(() => {
  if (!checkoutProduct.value || !isProductPurchasable(checkoutProduct.value)) return false
  if (!Number.isInteger(quantity.value) || quantity.value < checkoutMinQuantity.value || quantity.value > checkoutMaxQuantity.value) return false
  if (preview.value) return true
  if (payMethod.value === 'balance') return canPayByBalance.value
  if (payMethod.value === 'points') return canPayByPoints.value
  return isPlatformPaymentAllowed.value && !!selectedMethod.value && amountFitsMethod(checkoutAmount.value, selectedMethod.value)
})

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
    createdAt: 0,
  }
}

interface WeixinJSBridgeLike {
  invoke(
    action: string,
    payload: Record<string, unknown>,
    callback: (result: Record<string, unknown>) => void,
  ): void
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
  if (!bridge) throw new Error('WECHAT_JSAPI_UNAVAILABLE')
  return new Promise((resolve) => {
    bridge.invoke('getBrandWCPayRequest', payload, (result) => resolve(result || {}))
  })
}

function categoryName(id?: number | null): string {
  if (!id) return t('store.uncategorized')
  return categories.value.find(category => category.id === id)?.name || t('store.uncategorized')
}

function amountFitsMethod(amount: number, method: string): boolean {
  const limit = visibleMethods.value[method]
  if (!limit || limit.available === false || amount <= 0) return false
  if (limit.single_min > 0 && amount < limit.single_min) return false
  if (limit.single_max > 0 && amount > limit.single_max) return false
  return true
}

function isProductPurchasable(product: StoreProduct): boolean {
  return isDrawProduct(product) || isLoadFactorCreditsProduct(product) || product.stock > 0
}

function stockBadgeText(product: StoreProduct): string {
  if (isLoadFactorCreditsProduct(product)) return t('store.loadFactorCreditsProductBadge')
  if (product.product_type === 'points_draw') return t('store.pointsDrawBadge')
  if (isDrawProduct(product)) return t('store.drawProductBadge')
  return t('store.stock', { count: product.stock })
}

function productDescription(product: StoreProduct): string {
  return product.description?.trim() || ''
}

function productDescriptionPreview(product: StoreProduct): string {
  return productDescription(product) || t('store.noDescription')
}

function isDrawProduct(product: StoreProduct | null): boolean {
  return product?.product_type === 'balance_draw' || product?.product_type === 'points_draw'
}

function isLoadFactorCreditsProduct(product: StoreProduct | null): boolean {
  return product?.product_type === 'load_factor_credits'
}

function shouldShowDeliveredCards(order: StoreOrder): boolean {
  return order.load_factor_credits_awarded <= 0 && (order.draw_reward_amount === null || order.draw_reward_amount === undefined)
}

function drawRewardUnit(productType?: string | null): string {
  return productType === 'points_draw' ? '' : '$'
}

function formatDrawReward(order: StoreOrder): string {
  return formatStoreDrawReward(order)
}

function formatDrawRewardRange(product: StoreProduct | null, config: StoreDrawConfig): string {
  if (product?.product_type === 'points_draw') {
    const min = config.min_amount.toFixed(10).replace(/\.?0+$/, '') || '0'
    const max = config.max_amount.toFixed(10).replace(/\.?0+$/, '') || '0'
    return `${min} - ${max}`
  }
  return `${drawRewardUnit(product?.product_type)}${config.min_amount.toFixed(2)} - ${drawRewardUnit(product?.product_type)}${config.max_amount.toFixed(2)}`
}

function drawProgressText(product: StoreProduct | null): string {
  if (!product?.draw_config) return '0/0'
  const progress = product.draw_progress
  const drawn = Math.max(0, progress?.drawn_count ?? 0)
  const total = Math.max(0, progress?.guarantee_count ?? product.draw_config.guarantee_count)
  return `${drawn}/${total}`
}

function createCheckoutIdempotencyKey(): string {
  const crypto = globalThis.crypto
  if (crypto?.randomUUID) {
    return crypto.randomUUID()
  }
  if (!crypto?.getRandomValues) {
    throw new Error('crypto.getRandomValues is required to create store orders')
  }

  const bytes = new Uint8Array(16)
  crypto.getRandomValues(bytes)
  bytes[6] = (bytes[6] & 0x0f) | 0x40
  bytes[8] = (bytes[8] & 0x3f) | 0x80
  const hex = Array.from(bytes, byte => byte.toString(16).padStart(2, '0'))
  return [
    hex.slice(0, 4).join(''),
    hex.slice(4, 6).join(''),
    hex.slice(6, 8).join(''),
    hex.slice(8, 10).join(''),
    hex.slice(10, 16).join(''),
  ].join('-')
}

async function startCheckout(product: StoreProduct) {
  if (preview.value || !isProductPurchasable(product)) {
    checkoutProduct.value = product
    quantity.value = checkoutMinQuantity.value
    return
  }
  if (!authStore.isAuthenticated) {
    router.push({ path: '/login', query: { redirect: '/store' } })
    return
  }
  try {
    await ensureCheckoutInfo()
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'store.errors', t('common.error')))
    return
  }
  if (checkoutProduct.value?.id !== product.id || !checkoutIdempotencyKey.value) {
    checkoutIdempotencyKey.value = createCheckoutIdempotencyKey()
  }
  checkoutProduct.value = product
  quantity.value = Math.max(1, product.min_purchase || 1)
  if (canPayByBalance.value) {
    payMethod.value = 'balance'
  } else if (product.allow_points_payment && canPayByPoints.value) {
    payMethod.value = 'points'
  } else if (product.allow_platform_payment !== false) {
    payMethod.value = 'payment'
  } else if (product.allow_balance_payment !== false) {
    payMethod.value = 'balance'
  } else {
    payMethod.value = 'points'
  }
  if (!selectedMethod.value && enabledMethods.value.length > 0) {
    selectedMethod.value = enabledMethods.value[0]
  }
}

function closeCheckout() {
  if (submitting.value) return
  checkoutProduct.value = null
  checkoutIdempotencyKey.value = ''
}

function closeCompletedOrder() {
  completedOrder.value = null
}

async function copyOrderCards(order: StoreOrder) {
  if (order.delivered_cards.length === 0) return
  await copyToClipboard(order.delivered_cards.join('\n'), t('store.cardsCopied'))
}

function orderStatusText(status: StoreOrder['status']): string {
  return ({ pending: '待支付', paid: '已支付', completed: '已完成', cancelled: '已取消', failed: '失败' })[status] || status
}

function formatOrderTime(value?: string): string {
  if (!value) return '-'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString('zh-CN', { hour12: false })
}

function completedOrderSummary(order: StoreOrder): string {
  if (order.load_factor_credits_awarded > 0) return '已发放 ' + order.load_factor_credits_awarded + ' 点负载积分'
  if (order.draw_reward_amount != null) return '抽奖奖励 ' + formatDrawReward(order)
  return '订单已完成'
}

async function loadOrders() {
  if (preview.value || !authStore.isAuthenticated || ordersLoading.value) return
  ordersLoading.value = true
  try {
    const { data } = await storeAPI.getOrders({ page: 1, page_size: 50 })
    orders.value = data.items || []
    orderTotal.value = data.total || orders.value.length
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'store.errors', t('common.error')))
  } finally {
    ordersLoading.value = false
  }
}

async function openOrderHistory() {
  activeStoreTab.value = 'orders'
  if (orders.value.length === 0) await loadOrders()
}

function showCompletedOrder(order: StoreOrder) {
  completedOrder.value = order
}

async function copyDeliveredCards() {
  const cards = completedOrder.value?.delivered_cards || []
  if (cards.length === 0) return
  await copyToClipboard(cards.join('\n'), t('store.cardsCopied'))
}

async function submitCheckout() {
  if (!checkoutProduct.value || !canSubmitCheckout.value || submitting.value) return
  if (preview.value) {
    const order = preview.value.purchase(checkoutProduct.value, quantity.value)
    orders.value.unshift(order)
    orderTotal.value = orders.value.length
    closeCheckout()
    showCompletedOrder(order)
    return
  }
  submitting.value = true
  try {
    const orderResponse = await storeAPI.createOrder({
      product_id: checkoutProduct.value.id,
      quantity: quantity.value,
      payment_method: payMethod.value === 'payment' ? selectedMethod.value : payMethod.value,
      return_url: `${window.location.origin}/payment/result`,
      payment_source: selectedMethod.value === 'wxpay' && /MicroMessenger/i.test(window.navigator.userAgent)
        ? 'wechat_in_app_resume'
        : 'hosted_redirect',
      is_mobile: isMobileDevice(),
    }, checkoutIdempotencyKey.value)
    const storeOrder = orderResponse.data
    if (payMethod.value === 'balance' || payMethod.value === 'points') {
      if (authStore.user) {
        const drawReward = Number(storeOrder.draw_reward_amount || 0)
        const rewardIsPoints = storeOrder.draw_reward_type === 'points' || storeOrder.product_type === 'points_draw'
        const loadFactorCreditsAwarded = Number(storeOrder.load_factor_credits_awarded || 0)
        if (payMethod.value === 'balance') {
          authStore.user.balance = Math.max(0, currentBalance.value - storeOrder.total_amount + (rewardIsPoints ? 0 : drawReward))
          if (rewardIsPoints && drawReward > 0) {
            authStore.user.points_balance = currentPoints.value + drawReward
          }
        } else {
          authStore.user.points_balance = Math.max(0, currentPoints.value - storeOrder.total_amount + (rewardIsPoints ? drawReward : 0))
          if (!rewardIsPoints && drawReward > 0) {
            authStore.user.balance = currentBalance.value + drawReward
          }
        }
        if (loadFactorCreditsAwarded > 0) {
          authStore.user.load_factor_credits_balance = Number(authStore.user.load_factor_credits_balance || 0) + loadFactorCreditsAwarded
        }
      }
      appStore.showSuccess(t('store.purchaseSuccess'))
      checkoutProduct.value = null
      checkoutIdempotencyKey.value = ''
      showCompletedOrder(storeOrder)
      await loadStore()
      return
    }

    await launchPayment(storeOrder)
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'store.errors', t('common.error')))
  } finally {
    submitting.value = false
  }
}

async function launchPayment(storeOrder: StoreOrder) {
  const result = storeOrder.payment as CreateOrderResult | null | undefined
  if (!result) {
    throw new Error(t('store.errors.UNHANDLED_PAYMENT_SCENARIO'))
  }
  activeShopOrderId.value = storeOrder.id
  const visibleMethod = normalizeVisibleMethod(result.payment_type || selectedMethod.value) || selectedMethod.value
  const stripeRouteUrl = result.client_secret
    ? router.resolve({
      path: '/payment/stripe',
      query: {
        order_id: String(result.order_id),
        client_secret: result.client_secret,
        method: visibleMethod === 'stripe' ? undefined : visibleMethod === 'wxpay' ? 'wechat_pay' : 'alipay',
        resume_token: result.resume_token || undefined,
      },
    }).href
    : ''
  const decision = decidePaymentLaunch(result, {
    visibleMethod,
    orderType: 'shop',
    isMobile: isMobileDevice(),
    isWechatBrowser: /MicroMessenger/i.test(window.navigator.userAgent),
    stripePopupUrl: stripeRouteUrl,
    stripeRouteUrl,
  })
  if (decision.kind === 'wechat_oauth' && decision.oauth?.authorize_url) {
    window.location.href = decision.oauth.authorize_url
    return
  }
  if (decision.kind === 'unhandled') {
    throw new Error(t('store.errors.UNHANDLED_PAYMENT_SCENARIO'))
  }
  paymentState.value = decision.paymentState
  paymentPhase.value = 'paying'
  checkoutProduct.value = null
  checkoutIdempotencyKey.value = ''
  if (decision.kind === 'wechat_jsapi' && decision.jsapi) {
    try {
      const result = await invokeWechatJsapiPayment(decision.jsapi as Record<string, unknown>)
      const errMsg = String(result.err_msg || '').toLowerCase()
      if (errMsg.includes('cancel')) {
        appStore.showInfo(t('payment.qr.cancelled'))
        resetPayment()
      } else if (errMsg && !errMsg.includes('ok')) {
        appStore.showError(t('payment.errors.wechatJsapiFailed'))
        resetPayment()
      }
    } catch {
      appStore.showError(t('payment.errors.wechatJsapiUnavailable'))
      resetPayment()
    }
    return
  }
  if (decision.kind === 'stripe_popup' || decision.kind === 'redirect_waiting') {
    const url = decision.paymentState.payUrl
    if (url) {
      if (decision.kind === 'redirect_waiting' && isMobileDevice()) {
        window.location.href = url
        return
      }
      const win = window.open(url, 'paymentPopup', getPaymentPopupFeatures())
      if (!win || win.closed) window.location.href = url
    }
  }
  if (decision.kind === 'stripe_route' || decision.kind === 'airwallex_route') {
    window.location.href = decision.paymentState.payUrl
  }
}

function resetPayment() {
  paymentState.value = emptyPaymentState()
  paymentPhase.value = 'select'
  activeShopOrderId.value = 0
}

async function handlePaymentSuccess() {
  appStore.showSuccess(t('store.purchaseSuccess'))
  if (activeShopOrderId.value > 0) {
    try {
      const order = await waitForDeliveredOrder(activeShopOrderId.value)
      showCompletedOrder(order)
      if (order.load_factor_credits_awarded > 0) {
        await authStore.refreshUser()
      }
    } catch (err: unknown) {
      appStore.showError(extractI18nErrorMessage(err, t, 'store.errors', t('common.error')))
    }
  }
  await loadStore()
}

function handlePaymentSettled(outcome: string) {
  if (outcome !== 'success') {
    loadStore()
  }
}

async function loadStore() {
  const [categoriesResp, productsResp] = await Promise.all([storeAPI.getCategories(), storeAPI.getProducts()])
  // A failed request or selling the last item must never switch a live session into preview.
  if (import.meta.env.DEV && localPreview && loading.value && productsResp.data.items.length === 0 && !productsResp.data.total) {
    const { createStorePreview } = await import('@/components/store/storePreview')
    const demo = createStorePreview()
    preview.value = demo
    categories.value = demo.categories
    products.value = demo.products
    orders.value = demo.orders
    orderTotal.value = demo.orders.length
    return
  }
  categories.value = categoriesResp.data || []
  products.value = productsResp.data.items || []
  if (authStore.isAuthenticated) {
    await ensureCheckoutInfo()
    const { data } = await storeAPI.getDrawProgress()
    products.value = products.value.map(product => ({
      ...product,
      draw_progress: data?.[product.id] || product.draw_progress || null,
    }))
    await loadOrders()
  }
  if (!selectedMethod.value && enabledMethods.value.length > 0) {
    selectedMethod.value = enabledMethods.value[0]
  }
}

async function ensureCheckoutInfo() {
  if (checkout.value) return
  const { data } = await paymentAPI.getCheckoutInfo()
  checkout.value = data
}

async function waitForDeliveredOrder(orderId: number): Promise<StoreOrder> {
  let latest: StoreOrder | null = null
  for (let attempt = 0; attempt < 5; attempt += 1) {
    const { data } = await storeAPI.getOrder(orderId)
    latest = data
    if (data.status === 'completed' && (data.delivered_cards.length > 0 || data.delivered_files.length > 0 || data.load_factor_credits_awarded > 0 || data.draw_reward_amount !== null && data.draw_reward_amount !== undefined)) {
      return data
    }
    await new Promise(resolve => setTimeout(resolve, 700))
  }
  if (!latest) {
    throw new Error(t('store.errors.SHOP_ORDER_NOT_FOUND'))
  }
  return latest
}

onMounted(async () => {
  try {
    await loadStore()
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'store.errors', t('common.error')))
  } finally {
    loading.value = false
  }
})
</script>

<style scoped>
.store-page {
  container-type:inline-size;
  --store-panel:var(--ui-surface,#121721);
  --store-line:var(--ui-line-light,#283143);
  --store-muted:var(--ui-quiet,#a6b1c7);
  --store-text:var(--ui-ink-light,#f2f5ff);
}
.catalog-head, .catalog-title, .catalog-meta, .catalog-meta span, .catalog-switch,
.catalog-toolbar, .catalog-filters, .store-filter, .catalog-search, .catalog-tools,
.catalog-buy, .catalog-price, .catalog-heading, .catalog-stock, .catalog-body footer, .catalog-reward,
.catalog-demo, .catalog-quantity, .catalog-stepper { display:flex; align-items:center }
.catalog-head, .catalog-toolbar, .catalog-heading, .catalog-body footer, .catalog-reward, .catalog-quantity { justify-content:space-between }
.catalog-head { gap:14px; flex-wrap:wrap; margin-bottom:22px; padding-top:3px }
.catalog-title { gap:12px; flex-wrap:wrap }
.catalog-title h1 { color:var(--store-text); font-size:clamp(23px,2vw,29px); font-weight:650; line-height:1.4; letter-spacing:-.03em }
.catalog-demo { gap:6px; width:fit-content; padding:4px 9px; border:1px solid var(--ui-stroke,#375076); color:var(--ui-link,#bbd3ff); background:var(--ui-selection,#192942); font-size:12px; line-height:1.5; border-radius:7px }
.catalog-demo svg, .catalog-search svg { flex:none }
.catalog-meta { flex-wrap:wrap; margin-top:7px; font-size:13px; color:var(--store-muted); row-gap:4px }
.catalog-meta span { gap:6px }
.catalog-meta span + span::before { content:''; width:3px; height:3px; background:#58667c; border-radius:50%; margin:0 6px 0 12px }
.catalog-meta svg { color:var(--ui-good,#7ce1d2) }
.catalog-switch, .catalog-search, .catalog-sort select {
  background:var(--store-panel);
  border:1px solid var(--store-line);
  border-radius:10px;
  color:var(--ui-secondary,#c9d3e8);
  font-size:13px;
}
.catalog-switch { min-height:40px; gap:9px; padding:0 13px; font-weight:500 }
.catalog-switch span { min-width:21px; padding:1px 6px; border-radius:6px; color:var(--ui-link,#adc6ff); background:var(--ui-selection,#26344e); font-size:12px }
.catalog-switch:hover, .store-filter:hover { color:var(--ui-link,white); background:var(--ui-hover,#20293c) }
.catalog-toolbar { flex-wrap:wrap; gap:12px; margin:0 0 18px; border-top:1px solid var(--ui-line-light,#242c3b); padding-top:18px }
.catalog-filters { gap:4px; flex-wrap:wrap; min-width:0 }
.store-filter { justify-content:center; min-height:37px; border-radius:9px; padding:0 13px; gap:7px; font-size:14px; font-weight:500; color:var(--store-muted); border:1px solid transparent; overflow-wrap:anywhere }
.store-filter[aria-pressed="true"] { background:var(--ui-selection,#202f4e); border-color:var(--ui-stroke,#364d7b); color:var(--ui-link,#c0d4ff) }
.catalog-tools { gap:9px; min-width:0 }
.catalog-search { min-width:0; flex:1 1 204px; padding:0 11px; gap:9px; color:var(--ui-quiet,#8c9ab4) }
.catalog-search:focus-within, .catalog-sort select:focus-visible { border-color:var(--ui-focus,#7596e1) }
.catalog-search input { background:none; padding:0; font-size:13px; border:0; min-width:0; width:100%; color:var(--store-text); height:35px; outline:none; box-shadow:none }
.catalog-search input::placeholder { color:var(--ui-quiet,#95a1b9) }
.catalog-sort { position:relative; flex:none }
.catalog-sort select { appearance:none; cursor:pointer; height:37px; padding:0 32px 0 12px }
.catalog-sort svg { position:absolute; top:50%; transform:translateY(-50%); right:10px; pointer-events:none; color:var(--store-muted) }
.catalog-empty, .catalog-history { border:1px solid var(--store-line); background:var(--store-panel); border-radius:16px; overflow-wrap:anywhere }
.catalog-empty { display:grid; justify-items:center; gap:12px; padding:64px 16px; color:var(--store-muted) }
.catalog-empty button { color:var(--ui-link,#acc7ff); padding:8px }
.catalog-grid { display:grid; grid-template-columns:repeat(4,minmax(0,1fr)); gap:clamp(14px,1.35cqw,21px) }
.store-product-card {
  min-width:0;
  background:var(--store-panel);
  display:flex;
  flex-direction:column;
  border-radius:16px;
  overflow:hidden;
  position:relative;
  border:1px solid var(--store-line);
  transition:border-color .2s ease, background .2s ease;
}
.store-product-card:hover, .store-product-card:focus-within { background:var(--ui-hover,#171d2a); border-color:var(--ui-focus,#485e89) }
.store-product-card:focus-within { outline:2px solid var(--ui-focus,#99b8ff); outline-offset:2px }
.store-product-card.unavailable > .cover { filter:grayscale(.6) brightness(.75) }
.catalog-body { flex:1; display:flex; flex-direction:column; padding:clamp(15px,1.35cqw,21px) }
.catalog-heading { gap:10px; align-items:baseline }
.catalog-heading h2 { font-size:17px; font-weight:600; line-height:1.45; color:var(--ui-ink-light,#f0f4ff); overflow-wrap:anywhere; min-width:0 }
.catalog-details { text-align:left; overflow-wrap:anywhere }
.catalog-details::after { content:''; position:absolute; inset:0; z-index:1 }
.catalog-stock { flex:none; gap:6px; color:var(--ui-secondary,#b1bed4); font-size:12px }
.catalog-stock::before { content:''; width:6px; height:6px; border-radius:50%; background:var(--ui-good,#6fdbc4) }
.unavailable .catalog-stock::before { background:#909cb0 }
.catalog-description { margin:8px 0 15px; color:var(--store-muted); font-size:13px; line-height:1.65; min-height:3.3em; display:-webkit-box; -webkit-box-orient:vertical; -webkit-line-clamp:2; overflow:hidden; overflow-wrap:anywhere }
.catalog-reward { gap:6px; background:var(--ui-subtle,#1b2637); border-radius:8px; padding:7px 10px; margin-bottom:12px; font-size:12px; color:var(--ui-secondary,#bdc9dc) }
.catalog-reward strong { color:var(--ui-good,#85e4dc); font-weight:600 }
.catalog-body footer { margin-top:auto; padding-top:13px; border-top:1px solid var(--ui-line-light,#262f40); gap:8px }
.catalog-price { align-items:baseline; flex-wrap:wrap; gap:1px 7px; min-width:0; line-height:1.3 }
.catalog-price strong { font-size:24px; letter-spacing:-.03em; font-weight:650; color:var(--ui-ink-light,#f6f8ff); overflow-wrap:anywhere }
.catalog-price small { font-size:16px; margin-right:2px }
.catalog-price del { color:var(--ui-quiet,#94a1b9); font-size:12px }
.catalog-buy { position:relative; z-index:2; flex:none; justify-content:center; min-height:38px; border-radius:10px; background:var(--ui-primary,#abc0ff); font-size:14px; font-weight:600; padding:0 15px; gap:7px; color:var(--ui-on-primary,#101935) }
.catalog-buy:hover:enabled { background:var(--ui-primary-active,#c3d3ff) }
.catalog-buy:disabled { background:var(--ui-muted-control,#2e394e); color:var(--ui-disabled-ink,#e1e9fb) }
.store-order-status { font-size:12px; font-weight:500; border-radius:6px; padding:3px 8px; background:var(--ui-subtle,#293348); color:var(--ui-secondary,#b7c5df) }
.store-order-status--completed { background:var(--ui-good-tint,#15332f); color:var(--ui-good,#7de0c2) }
.store-order-status--pending, .store-order-status--paid { background:var(--ui-warning-tint,#382e1b); color:var(--ui-warning,#f5cd81) }
.store-order-status--failed, .store-order-status--cancelled { background:var(--ui-danger-tint,#39242f); color:var(--ui-danger,#ffabbc) }
.catalog-dialog { display:grid; grid-template-columns:minmax(0,1fr); gap:16px; color:var(--ui-ink-light,#dae4f9); font-size:14px; overflow-wrap:anywhere }
.catalog-dialog .cover { border-radius:12px }
.catalog-dialog .catalog-demo { padding:9px 12px; width:100%; gap:8px; font-size:13px }
.catalog-full-description { margin-top:6px; white-space:pre-wrap; color:var(--ui-secondary,#a9b5cd); line-height:1.65 }
.catalog-quantity { gap:12px; flex-wrap:wrap }
.catalog-quantity p { font-size:12px; margin-top:3px; color:var(--ui-quiet,#9daac2) }
.catalog-stepper { border-radius:10px; overflow:hidden; background:var(--ui-subtle,#1a2130); border:1px solid var(--ui-line-light,#323d53) }
.catalog-stepper button { width:38px; height:38px; color:var(--ui-link,#becfff); font-size:18px }
.catalog-stepper button:disabled, .catalog-pay:disabled { cursor:not-allowed; opacity:.48 }
.catalog-stepper button:hover:enabled { background:var(--ui-hover,#283553) }
.catalog-stepper input { width:58px; height:38px; background:var(--ui-surface,#101722); border:none; padding:0; font-size:15px; text-align:center; appearance:textfield }
.catalog-stepper input::-webkit-inner-spin-button, .catalog-stepper input::-webkit-outer-spin-button { appearance:none }
.catalog-stepper :focus-visible { outline:2px solid var(--ui-focus,#a8c3ff); outline-offset:-2px }
.catalog-pay { text-align:left; display:flex; flex-direction:column; gap:4px; border-radius:10px; border:1px solid var(--ui-line-light,#303c54); background:var(--ui-subtle,#171e2b); padding:12px }
.catalog-pay-active { background:var(--ui-selection,#203151); border-color:var(--ui-focus,#88a7ed); color:var(--ui-link,#c5d9ff) }
@container (max-width:1119px) {
  .catalog-grid { grid-template-columns:repeat(3,minmax(0,1fr)) }
}
@container (max-width:839px) {
  .catalog-grid { grid-template-columns:repeat(2,minmax(0,1fr)) }
  .catalog-tools { width:100% }
}
@container (max-width:559px) {
  .catalog-grid { grid-template-columns:minmax(0,1fr) }
  .catalog-head { margin-bottom:14px; gap:12px }
  .catalog-meta { font-size:12px }
  .catalog-switch { min-height:36px; font-size:12px }
  .catalog-toolbar { padding-top:12px; margin-bottom:14px }
  .catalog-filters { flex-wrap:wrap; width:100%; padding:2px 0 4px }
  .store-filter { flex:none; font-size:13px; padding:0 10px }
  .catalog-body { padding:17px }
  .catalog-heading h2 { font-size:17px }
  .catalog-buy { min-height:42px; padding-inline:20px }
}
</style>
