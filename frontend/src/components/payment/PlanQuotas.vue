<template>
  <dl class="subscription-plan-card__metrics">
    <div v-if="granted > 0"><dt>套餐额度</dt><dd>${{ granted.toFixed(2) }}</dd></div>
    <div v-if="!granted && !hasLimits"><dt>计费方式</dt><dd>按量使用</dd></div>
    <template v-if="hasLimits">
      <div v-for="limit in limits" :key="limit.label">
        <dt>{{ limit.label }}</dt>
        <dd>{{ limit.amount != null && limit.amount > 0 ? '$' + limit.amount.toFixed(2) : '不限' }}</dd>
      </div>
    </template>
  </dl>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { SubscriptionPlan } from '@/types/payment'

const props = defineProps<{ plan: SubscriptionPlan }>()
// Gifted credits and rolling limits are separate USD values, regardless of the payment currency.
const granted = computed(() => Object.values(props.plan.entitlements ?? {})
  .reduce((sum, value) => sum + (Number(value) > 0 ? Number(value) : 0), 0))
const limits = computed(() => [
  { label: '日限额', amount: props.plan.daily_limit_usd },
  { label: '周限额', amount: props.plan.weekly_limit_usd },
  { label: '月限额', amount: props.plan.monthly_limit_usd },
])
const hasLimits = computed(() => limits.value.some(limit => Number(limit.amount) > 0))
</script>

<style scoped>
.subscription-plan-card__metrics { margin:0; display:grid; gap:6px; line-height:18px }
.subscription-plan-card__metrics div { display:flex; align-items:baseline; justify-content:space-between; gap:8px }
dt { color:var(--soft); font-size:12px; flex:none }
dd { margin:0; font-size:13px; font-weight:600; text-align:right; color:var(--fg); font-variant-numeric:tabular-nums }
</style>
