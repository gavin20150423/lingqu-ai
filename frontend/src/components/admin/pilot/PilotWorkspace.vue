<template>
  <div class="pilot-root">
    <TotpStepUpDialog v-if="stepUp.visible.value" :controller="stepUp" />
    <PilotTasks v-if="tab === 'tasks'" ref="tasks" />
    <div v-else-if="loading" class="pilot-hint" role="status">正在读取管理权限…</div>
    <div v-else-if="!status?.configured" class="pilot-hint" role="status">
      <Icon name="server" size="sm" />
      <span>{{ status ? '尚未连接调度管理服务。请在服务端配置管理地址与授权。' : '未能读取调度服务配置。' }} 网关原有调度不受影响。</span>
      <button @click="connect">重新读取</button>
    </div>
    <aside v-else-if="status.isolated" class="pilot-hint preview">
      <Icon name="shield" size="sm" />
      <b>{{ preview ? '本地演示' : status.embedded ? '内置引擎 · 隔离预览' : '隔离预览' }}</b>
      <span>{{ hint }}</span>
      <button v-if="preview" type="button" @click="exitPreview">退出演示</button>
    </aside>
    <aside v-else-if="!status.writable" class="pilot-hint">
      <Icon name="lock" size="sm" /> 只读连接 · 保留现有调度与计费
    </aside>
    <template v-if="tab !== 'tasks' && !loading && (status?.configured || tab === 'profit')">
      <template v-if="tab === 'membership'">
        <PilotMembership v-if="status?.embedded" :enabled="!!status.membership" :isolated="!!status.isolated" />
        <div v-else class="pilot-hint">当前连接为独立调度服务，请在原服务管理分组及账号归属。</div>
      </template>
      <DispatchPanel v-else-if="['overview','policy','records','health'].includes(tab)" ref="dispatch" :preview="preview" :key="String(preview)"
        :tab="tab" :writable="!!status?.writable" :manage="!!status?.manage" :probe-allowed="!!status?.probeAllowed"
        :isolated="!!status?.isolated" :embedded="!!status?.embedded" />
      <OperationsPanel v-else :key="tab + preview" :preview="preview" :tab="tab" :writable="!!status?.writable" :probe-allowed="!!status?.probeAllowed"
        :reports-allowed="!!status?.reportsAllowed" :manage="!!status?.manage" :isolated="!!status?.isolated" />
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, inject, onUnmounted, provide, ref, watch } from 'vue'
import { routerKey } from 'vue-router'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { useStepUp } from '@/composables/useStepUp'
import { pilotAction } from './usePilotAction'
import Icon from '@/components/icons/Icon.vue'
import { pilotGet, type PilotStatus } from './api'
const DispatchPanel = defineAsyncComponent(() => import('./DispatchPanel.vue'))
const OperationsPanel = defineAsyncComponent(() => import('./OperationsPanel.vue'))
const PilotTasks = defineAsyncComponent(() => import('./PilotTasks.vue'))
const PilotMembership = defineAsyncComponent(() => import('./PilotMembership.vue'))
const props = defineProps<{ tab: string }>()
const stepUp = useStepUp()
provide(pilotAction, stepUp.run)
onUnmounted(stepUp.onCancel)
const tasks = ref<{ canLeave: () => boolean }>()
const dispatch = ref<{ canLeave?: () => boolean }>()
const status = ref<PilotStatus>()
const router = inject(routerKey, null)
function exitPreview() {
  if (router) void router.replace({ query: { ...router.currentRoute.value.query, preview: undefined } })
}
const preview = computed(() => import.meta.env.DEV && status.value?.isolated === true &&
  ['overview', 'balances'].includes(props.tab) && router?.currentRoute.value.query.preview === '1')
const loading = ref(true)
const hint = computed(() => {
  if (preview.value) return props.tab === 'balances'
    ? '使用模拟数据，查询不发送真实请求。点击「北辰网关」的查询余额可查看失败提醒。'
    : '以下为模拟账号与请求，筛选和查看详情不会改变实际调度。'
  switch (props.tab) {
    case 'records': return 'local-demo 开头的请求为本地模拟记录，未向上游发送或扣费。'
    case 'profit': return '站内用量来自本地账本，未连接外部上游。'
    case 'policy': return '预览库未复制账号凭据和模型白名单。保存只更新本地副本，不影响实际调度与计费。'
    case 'costs': case 'video': return '审批只修改预览库。试用示例可体验提交、核对和确认报价，用户售价保持不变。'
    case 'health': return '主动探测已关闭。查看结果不会向上游发送请求。'
    case 'alerts': case 'diagnostics': case 'balances': return '仅编辑隔离库配置。未导入外部凭据，主动探测、余额刷新与通知发送均已关闭。'
    default: return '策略修改只保存在独立预览库，现有请求继续使用原调度和价格。'
  }
})
async function connect() {
  loading.value = true
  try { status.value = await pilotGet<PilotStatus>('status') }
  catch { status.value = undefined }
  finally { loading.value = false }
}
defineExpose({canLeave: () => tasks.value?.canLeave() ?? dispatch.value?.canLeave?.() ?? true})
watch(() => props.tab === 'tasks', isTasks => {
  if (!isTasks) void connect()
}, { immediate: true })
</script>

<style scoped>
.pilot-root{min-width:0;display:grid;grid-template-columns:minmax(0,1fr);gap:14px}
.pilot-hint{font-size:12px;line-height:1.6;color:var(--adm-muted);display:flex;align-items:center;flex-wrap:wrap;gap:6px 9px;border-radius:7px;padding:8px 12px;background:var(--adm-raised);border:1px solid var(--adm-line)}
.pilot-hint span{flex:1;min-width:min(100%,240px)}
.pilot-hint b,.pilot-hint button,.pilot-hint.preview :deep(svg){color:var(--adm-accent)}
.pilot-hint.preview{background:color-mix(in srgb,var(--adm-accent) 5%,var(--adm-surface))}
@media(max-width:580px){
  .pilot-hint.preview{display:grid;grid-template-columns:auto 1fr auto}
  .pilot-hint.preview span{grid-column:1/-1;grid-row:2;min-width:0}
  .pilot-hint.preview button{grid-row:1;grid-column:3}
}
</style>
