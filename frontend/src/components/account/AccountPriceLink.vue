<template>
  <div>
    <span class="input-label">{{ t('admin.accounts.billingRateMultiplier') }}
      <template v-if="longContext || account?.platform === 'openai'"> · {{ t('admin.accounts.openai.longContextBilling') }}</template>
    </span>
    <div class="flex min-h-10 flex-wrap items-center gap-2 text-sm">
      <span v-if="!bulk" class="font-mono">{{ account?.rate_multiplier ?? 1 }}×</span>
      <span v-if="account?.extra?.upstream_billing_rate_sync_enabled" class="text-xs text-emerald-500">
        {{ zh ? '上游同步' : 'Synced' }}
      </span>
      <button v-if="bulk" type="button" class="text-primary-500 hover:underline" @click="openBulk">
        {{ zh ? '在价格中心批量设置' : 'Bulk edit in price center' }} →
      </button>
      <a v-else :href="'/admin/price-center?tab=accounts' + (account ? '&account=' + account.id : '')"
        class="text-primary-500 hover:underline" target="_blank" rel="noopener">
        {{ zh ? '价格中心' : 'Price center' }} ↗
      </a>
    </div>
    <p class="input-hint">{{ hint }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, inject } from 'vue'
import { routerKey } from 'vue-router'
import { useI18n } from 'vue-i18n'
import type { Account } from '@/types'

const props = defineProps<{ account?: Account | null, bulk?: boolean, ids?: number[], filters?: Record<string, unknown>, longContext?: boolean }>()
const { t, locale } = useI18n()
const zh = computed(() => !locale?.value?.startsWith('en'))
const router = inject(routerKey, null)
const hint = computed(() => {
  if (props.bulk) return zh.value ? '将沿用本次选择。请先保存其他修改。' : 'Save other changes before continuing with this selection.'
  if (!props.account) return zh.value ? '新账号默认 1×，创建后可调整。' : 'New accounts start at 1×. Adjust after creation.'
  return zh.value ? '仅用于账号成本核算，不改变用户单价。' : 'Used for account costs only. User prices are unchanged.'
})

function openBulk() {
  const filters = props.filters
  // A selection can contain thousands of ids or a private search term. Keep it out of the URL.
  const state = filters
    ? { accountPriceFilters: Object.fromEntries(Object.entries(filters).map(([key, value]) => [key, String(value ?? '')])) }
    : { accountPriceIds: [...(props.ids || [])] }
  void router?.push({ path: '/admin/price-center', query: { tab: 'accounts', bulk: '1' },
    state: { ...state, accountPriceLongContext: props.longContext === true } })
}
</script>
