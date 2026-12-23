<template>
  <aside v-if="notice" class="price-alert" role="status">
    <RouterLink :to="{ path: '/admin/price-center', query: { channel: notice.channel_id, tab: 'pending' } }" @click="store.dismiss">
      <strong><Icon name="calculator" size="sm" />{{ t('nav.priceCenter') }}</strong>
      <span v-if="notice.pending > 0">{{ t('admin.priceCenter.pending', notice.pending) }}</span>
      <span v-if="notice.errors > 0">{{ t('admin.priceCenter.errors', notice.errors) }}</span>
      <span class="review">{{ t('admin.priceCenter.review') }}<Icon name="arrowRight" size="xs" /></span>
    </RouterLink>
    <button type="button" :aria-label="t('common.close')" @click="store.dismiss"><Icon name="x" size="sm" /></button>
  </aside>
</template>

<script setup lang="ts">
import { watch } from 'vue'
import { storeToRefs } from 'pinia'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import { PRICE_NOTICE_INTERVAL, usePriceCenterNoticeStore } from '@/stores/priceCenterNotice'

const props = defineProps<{ adminId: number }>()
const { t } = useI18n()
const route = useRoute()
const store = usePriceCenterNoticeStore()
const { notice } = storeToRefs(store)

watch([() => props.adminId, () => route.path === '/admin/price-center'], ([id, onPage], _, cleanup) => {
  store.enter(id, onPage)
  if (onPage) return

  const controller = new AbortController()
  const poll = () => { void store.poll(controller.signal) }
  poll()
  const timer = window.setInterval(poll, PRICE_NOTICE_INTERVAL)
  document.addEventListener('visibilitychange', poll)
  cleanup(() => {
    controller.abort()
    window.clearInterval(timer)
    document.removeEventListener('visibilitychange', poll)
  })
}, { immediate: true })
</script>

<style scoped>
.price-alert {
  display: flex;
  align-items: center;
  margin: var(--adm-pad) var(--adm-gutter) 0;
  border: 1px solid var(--adm-line);
  border-radius: 10px;
  color: var(--adm-text);
  background: var(--adm-selected);
  font-size: 13px;
}
a, strong, .review, button { display: flex; align-items: center; gap: 6px }
a { flex: 1; flex-wrap: wrap; gap: 5px 16px; padding: 9px 14px; border-radius: 9px }
strong, .review, button { color: var(--adm-accent) }
.review { margin-left: auto }
a:hover .review { text-decoration: underline }
button { justify-content: center; width: 36px; height: 36px; margin: 2px; border-radius: 8px }
button:hover { background: var(--adm-hover) }
a:focus-visible, button:focus-visible { outline: 2px solid var(--adm-accent) }
@media (max-width: 640px) {
  .price-alert { align-items: flex-start }
  strong { width: 100% }
}
</style>
