<template>
  <AppLayout>
    <nav v-if="options.length > 1" class="pilot-nav" aria-label="管理功能">
      <RouterLink v-for="[id, title] in options" :key="id"
        :aria-current="id === tab ? 'page' : undefined" :to="tabTarget(id)">{{ title }}</RouterLink>
    </nav>
    <PilotWorkspace ref="panel" :tab="tab" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute, onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import PilotWorkspace from '@/components/admin/pilot/PilotWorkspace.vue'

const routes: Record<string, [string, string][]> = {
  '/admin/dispatch': [
    ['overview', '调度概览'], ['policy', '调度策略'],
    ['records', '调度记录'], ['health', '健康与隔离'], ['membership', '动态分组'],
  ],
  '/admin/upstreams': [['balances', '上游余额'], ['tasks', '后台任务中心'], ['diagnostics', '运行诊断']],
  '/admin/operations': [['profit', '经营分析']],
  '/admin/alerts': [['alerts', '告警中心']],
}
const route = useRoute()
const options = computed(() => routes[route.path] ?? routes['/admin/dispatch'])
const tab = computed(() => {
  // Previously shared comparison links carry the group, platform and model.
  if (route.path === '/admin/dispatch' && route.query.tab === 'compare') return 'policy'
  return options.value.find(([id]) => id === route.query.tab)?.[0] ?? options.value[0][0]
})
function tabTarget(id: string) {
  if (id === tab.value) return route.fullPath
  const group = route.query.group
  const carryGroup = id === 'policy' && typeof group === 'string' && group
  return { path: route.path, query: carryGroup ? { tab: id, group } : { tab: id } }
}
const panel = ref<InstanceType<typeof PilotWorkspace>>()
const leave = () => panel.value?.canLeave() ?? true
onBeforeRouteLeave(leave)
onBeforeRouteUpdate((to, from) => {
  if (to.path !== from.path || to.query.tab !== from.query.tab) return leave()
  return tab.value !== 'policy' || to.query.group === from.query.group || leave()
})
</script>

<style scoped>
.pilot-nav{display:flex;gap:6px;align-items:center;overflow-x:auto;border-bottom:1px solid var(--adm-line);margin-bottom:16px;scrollbar-width:thin}
.pilot-nav a{position:relative;flex:none;color:var(--adm-muted);font-size:13px;padding:8px 14px 14px;font-weight:550}
.pilot-nav a:hover,.pilot-nav a[aria-current]{color:var(--adm-accent)}
.pilot-nav a[aria-current]::after{content:"";position:absolute;inset:auto 10px 0;height:2px;background:currentColor}
@media(max-width:720px){.pilot-nav a{padding:6px 8px 11px}}
</style>
