import { defineStore } from 'pinia'
import { computed, shallowRef, ref } from 'vue'
import { apiClient } from '@/api/client'

interface PriceSummary {
  pending: number
  errors: number
  channel_id: number
}

export const PRICE_NOTICE_INTERVAL = 60_000

// AppLayout remounts on navigation. Keep freshness and dismissal scoped to
// this administrator, without persisting any pricing data in browser storage.
export const usePriceCenterNoticeStore = defineStore('priceCenterNotice', () => {
  const summary = shallowRef<PriceSummary>()
  const dismissed = ref('')
  let owner = 0
  let checkedAt: number | undefined
  let request: AbortSignal | undefined

  const signature = computed(() => {
    const value = summary.value
    return value ? [value.channel_id, value.pending, value.errors].join('/') : ''
  })
  const notice = computed(() => signature.value === dismissed.value ? undefined : summary.value)

  function dismiss() {
    dismissed.value = signature.value
  }

  function enter(adminId: number, inPriceCenter: boolean) {
    if (owner === adminId && !inPriceCenter) return
    if (owner !== adminId) dismissed.value = ''
    owner = adminId
    summary.value = undefined
    checkedAt = undefined
    request = undefined
  }

  async function poll(signal: AbortSignal) {
    if (document.hidden || signal.aborted || (request && !request.aborted)) return
    const started = Date.now()
    if (checkedAt !== undefined && started - checkedAt < PRICE_NOTICE_INTERVAL) return
    request = signal
    try {
      const { data } = await apiClient.get<PriceSummary>('/admin/price-center/summary', { signal })
      if (signal.aborted || request !== signal) return
      if (data.pending > 0 || data.errors > 0) {
        summary.value = data
        if (signature.value !== dismissed.value) dismissed.value = ''
      } else {
        summary.value = undefined
        dismissed.value = ''
      }
    } catch {
      // A transient failure of the summary endpoint is not a pricing error.
    } finally {
      if (request === signal) {
        if (!signal.aborted) checkedAt = started
        request = undefined
      }
    }
  }

  return { notice, enter, poll, dismiss }
})
