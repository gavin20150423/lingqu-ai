<template>
  <div class="recharge-amount">
    <div v-if="presets.length" class="amount-options" role="group" :aria-label="t('payment.quickAmounts')">
      <button
        v-for="{ value, quote } in presets"
        :key="value"
        type="button"
        :aria-pressed="modelValue === value"
        :data-testid="`quick-amount-${value}`"
        @click="selectAmount(value)"
      >
        <span class="amount-copy">
          <span class="amount-price">
            <small>{{ symbol }}</small>{{ value }}
            <span v-if="quote.percent > 0" class="amount-bonus" data-testid="quick-amount-bonus-badge">
              {{ badgeText(quote.percent) }}
            </span>
          </span>
          <span v-if="bonusTiers.length" class="amount-preview" data-testid="quick-amount-credited">{{ secondLine(quote) }}</span>
          <span v-else-if="multiplier !== 1" class="amount-preview">{{ secondLine(quote) }}</span>
        </span>
        <svg v-if="modelValue === value" class="amount-selected" viewBox="0 0 20 20" fill="none" aria-hidden="true">
          <path d="m4 10 4 4 8-9" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>
    </div>

    <label :for="inputId">{{ t('payment.customAmount') }}</label>
    <div class="amount-field" :class="{ 'amount-field--error': error }">
      <span aria-hidden="true">{{ symbol }}</span>
      <input
        :id="inputId"
        type="text"
        inputmode="decimal"
        autocomplete="off"
        :value="customText"
        :placeholder="placeholderText"
        :aria-invalid="!!error"
        :aria-describedby="error ? inputId + '-error' : undefined"
        @input="handleInput"
      />
      <small>{{ currency }}</small>
    </div>
    <p v-if="error" :id="inputId + '-error'" role="alert">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { RechargeBonusTier } from '@/types/payment'
import { DEFAULT_RECHARGE_AMOUNTS, formatRechargeBonusNumber, quoteRechargeBonus, type RechargeBonusMode, type RechargeBonusQuote } from '@/utils/rechargeBonus'
import { currencySymbol, formatPaymentAmount } from './currency'

const props = withDefaults(defineProps<{
  amounts?: number[]
  modelValue: number | null
  min?: number
  max?: number
  /** 充值优惠阶梯（按 min_amount 升序）；为空时不显示价签与第二行 */
  bonusTiers?: RechargeBonusTier[]
  /** 阶梯模式：bonus 赠金 / discount 折扣 */
  bonusMode?: RechargeBonusMode
  /** 充值倍率（1 支付币种 = multiplier USD），用于计算到账金额 */
  multiplier?: number
  /** 支付币种（折扣模式第二行实付金额的币种与精度） */
  currency?: string
  error?: string
}>(), {
  amounts: () => [...DEFAULT_RECHARGE_AMOUNTS],
  min: 0,
  max: 0,
  bonusTiers: () => [],
  bonusMode: 'bonus',
  multiplier: 1,
  currency: undefined,
})

const emit = defineEmits<{
  'update:modelValue': [value: number | null]
}>()

const { t } = useI18n()

const inputId = useId()
const customText = ref('')
const symbol = computed(() => currencySymbol(props.currency))

// Match the limits used at checkout. Discounts lower the payment base, gifts add credit only.
const presets = computed(() => {
  const options = { multiplier: props.multiplier, mode: props.bonusMode, currencyDigits: currencyDigits() }
  return props.amounts
    .map(value => ({ value, quote: quoteRechargeBonus(props.bonusTiers, value, options) }))
    .filter(({ quote }) =>
      (props.min <= 0 || quote.payBase >= props.min) && (props.max <= 0 || quote.payBase <= props.max)
    )
})

function currencyDigits(): number {
  if (!props.currency) return 2
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency: props.currency }).resolvedOptions().maximumFractionDigits ?? 2
  } catch {
    return 2
  }
}

function badgeText(value: number): string {
  const percent = formatRechargeBonusNumber(value)
  return props.bonusMode === 'discount' ? `${percent}% OFF` : `+${percent}%`
}

function secondLine(quote: RechargeBonusQuote): string {
  if (props.bonusMode === 'discount') {
    return t('payment.rechargeBonus.payShort', { amount: formatPaymentAmount(quote.payBase, props.currency) })
  }
  return t('payment.rechargeBonus.creditedShort', { amount: '$' + quote.credited.toFixed(2) })
}

const placeholderText = computed(() => {
  if (props.min > 0 && props.max > 0) return `${props.min} - ${props.max}`
  if (props.min > 0) return `≥ ${props.min}`
  if (props.max > 0) return `≤ ${props.max}`
  return t('payment.enterAmount')
})

const AMOUNT_PATTERN = /^\d*(\.\d{0,2})?$/

function selectAmount(amt: number) {
  customText.value = String(amt)
  emit('update:modelValue', amt)
}

function handleInput(e: Event) {
  const input = e.target as HTMLInputElement
  const val = input.value
  if (!AMOUNT_PATTERN.test(val)) {
    input.value = customText.value
    return
  }
  customText.value = val
  if (val === '') {
    emit('update:modelValue', null)
    return
  }
  const num = parseFloat(val)
  if (Number.isFinite(num) && num > 0) {
    emit('update:modelValue', num)
  } else {
    emit('update:modelValue', null)
  }
}

watch(() => props.modelValue, (v) => {
  // Keep the user's decimal point and trailing zeros while editing a controlled input.
  if (v === null && Number(customText.value) > 0) {
    customText.value = ''
  } else if (v !== null && Number(customText.value) !== v) {
    customText.value = String(v)
  }
}, { immediate: true })
</script>

<style scoped>
.recharge-amount {
  container: amounts / inline-size;
  display: grid;
  align-items: center;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 12px;
  min-width: 0;
}
.amount-options {
  grid-column: 1 / -1;
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}
.amount-options button {
  display: grid;
  place-items: center;
  position: relative;
  min-height: 40px;
  padding: 7px 12px;
  border-radius: 7px;
  background: var(--ui-surface,#151b26);
  border: 1px solid var(--ui-line-light,#2b3443);
  color: var(--ui-ink-light,#e3e9f5);
  transition: background-color .14s, border-color .14s;
}
.amount-options button:hover { border-color: var(--ui-stroke,#516481) }
.amount-options button[aria-pressed=true] { border-color: var(--ui-primary,#739eff); background: var(--ui-selection,#192740); color: var(--ui-link,#acc8ff) }
.amount-copy { display: grid; justify-items: center; gap: 2px; min-width: 0; overflow-wrap: anywhere }
.amount-price { font-size: 17px; font-weight: 600; line-height: 1.3 }
.amount-price small { font-size: 13px; font-weight: 500; margin-right: 2px }
.amount-preview { color: var(--ui-quiet,#a4b0c6); font-size: 11px; line-height: 1.4 }
button[aria-pressed=true] .amount-preview { color: var(--ui-link,#bad7ff) }
.amount-selected { position: absolute; right: 6px; top: 50%; transform: translateY(-50%); width: 14px; color: var(--ui-link,#8db2ff) }
.amount-bonus {
  display: inline-block;
  font-size: 10px;
  font-weight: 550;
  vertical-align: 2px;
  margin-inline-start: 4px;
  padding: 2px 4px;
  border-radius: 4px;
  color: var(--ui-good,#7ce2c0);
  background: var(--ui-good-tint,#1c3737);
}
.amount-options:has(.amount-bonus) button { padding-inline: 19px }
.recharge-amount label { font-size: 13px; color: var(--ui-secondary,#b4bfd1) }
.amount-field {
  display: flex;
  align-items: center;
  gap: 8px;
  background: var(--ui-subtle,#0c1018);
  border: 1px solid var(--ui-line-light,#2b3443);
  border-radius: 7px;
  padding: 0 11px;
  color: var(--ui-secondary,#afbbd1);
}
.amount-field:focus-within { border-color: var(--ui-primary,#739eff); box-shadow: 0 0 0 2px #739eff1a }
.amount-field input {
  padding: 0;
  height: 34px;
  color: var(--ui-ink-light,#f2f6ff);
  font-size: 14px;
  outline: none;
  border: none;
  background: transparent;
  box-shadow: none;
  flex: 1;
  min-width: 0;
}
.amount-field input::placeholder { font-size: 13px; font-weight: 400 }
.amount-field small { font-size: 12px }
.amount-field--error { border-color: var(--ui-danger,#e18290) }
.recharge-amount p { grid-column: 1 / -1; font-size: 12px; margin: -6px 0 0; color: var(--ui-danger,#ff94a9) }
@container amounts (max-width: 430px) {
  .amount-options { gap: 6px }
  .amount-options button, .amount-options:has(.amount-bonus) button { padding: 8px 3px }
  .amount-options:has(.amount-bonus) .amount-price { display: flex; flex-wrap: wrap; align-items: baseline; justify-content: center; row-gap: 3px }
  .amount-selected { top: 1px; right: 1px; width: 11px; transform: none }
  .amount-price, .amount-field input { font-size: 16px }
  .amount-preview { font-size: 10px }
}
@container amounts (max-width: 255px) {
  .amount-options { grid-template-columns: repeat(2, minmax(0,1fr)) }
}
</style>
