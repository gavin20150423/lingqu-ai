<template>
  <AppLayout>
    <nav class="price-sections" aria-label="价格中心">
      <RouterLink v-for="item in sections" :key="item.id" :to="target(item.id)"
        :aria-current="active === item.id ? 'page' : undefined" :class="{ selected: active === item.id }">
        {{ item.label }}
      </RouterLink>
    </nav>
    <GroupPriceWorkspace v-if="active === 'groups'" ref="workspace" />
    <VideoPriceWorkspace v-else-if="active === 'video'" ref="workspace" />
    <AccountPriceWorkspace v-else-if="active === 'accounts'" ref="workspace" />
    <PilotWorkspace v-else-if="active === 'upstream-costs' || active === 'video-watch'"
      :tab="active === 'upstream-costs' ? 'costs' : 'video'" />
    <ChannelPriceWorkspace v-else :key="active" ref="workspace" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, ref } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import ChannelPriceWorkspace from '@/components/admin/channel/ChannelPriceWorkspace.vue'

const GroupPriceWorkspace = defineAsyncComponent(() => import('@/components/admin/channel/GroupPriceWorkspace.vue'))
const PilotWorkspace = defineAsyncComponent(() => import('@/components/admin/pilot/PilotWorkspace.vue'))
const VideoPriceWorkspace = defineAsyncComponent(() => import('@/components/admin/channel/VideoPriceWorkspace.vue'))
const AccountPriceWorkspace = defineAsyncComponent(() => import('@/components/admin/channel/AccountPriceWorkspace.vue'))
const route = useRoute()
const sections = [
  { id: 'rates', label: '模型价格' },
  { id: 'rules', label: '高级规则' },
  { id: 'groups', label: '分组定价' },
  { id: 'accounts', label: '账号计费' },
  { id: 'video', label: '视频定价' },
  { id: 'upstream-costs', label: '成本追踪' },
  { id: 'video-watch', label: '视频价格监控' },
]
function section(tab: unknown) {
  return sections.find(s => s.id === tab)?.id || 'rates'
}
const active = computed(() => section(route.query.tab))
const workspace = ref<{ canLeave?: () => boolean }>()
function target(tab: string) {
  if (active.value === tab) return route.fullPath
  const model = ['rates', 'rules']
  const { channel, platform } = route.query
  const scope = model.includes(active.value) && model.includes(tab) ? { channel, platform } : {}
  return { path: '/admin/price-center', query: { tab, ...scope } }
}
function canLeave() { return workspace.value?.canLeave?.() ?? true }
onBeforeRouteLeave(canLeave)
onBeforeRouteUpdate((to, from) => section(to.query.tab) === section(from.query.tab) || canLeave())
</script>

<style scoped>
.price-sections {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-bottom: 18px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--adm-line);
  overflow-x: auto;
  scrollbar-width: thin;
}
.price-sections a {
  flex: none;
  padding: 7px 14px;
  border-radius: 8px;
  color: var(--adm-muted);
  font-size: 13px;
  font-weight: 550;
}
.price-sections a:hover { color: var(--adm-text); background: var(--adm-hover) }
.price-sections .selected { color: var(--adm-accent); background: var(--adm-selected) }
@media (max-width: 620px) {
  .price-sections a { padding: 6px 9px }
}
</style>
