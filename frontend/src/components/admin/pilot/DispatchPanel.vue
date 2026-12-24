<template>
  <section class="dispatch-panel" :aria-busy="loading">
    <DispatchGroups v-if="groups.length" :groups="groups" :counts="groupCounts" :user-id="auth.user?.id"
      :preview="preview" :model-value="groupId" :allow-all="tab !== 'policy'" :disabled="loading || trialBusy"
      @update:model-value="tab === 'policy' ? selectPolicyGroup($event) : switchGroup($event)" />
    <div class="dp-bar" :class="tab === 'policy' ? 'dp-policy-tools' : 'dp-filters'">
      <template v-if="tab === 'policy'">
        <template v-if="currentGroup && members.length">
          <label v-if="providers.size > 1" class="dp-picker">平台
            <PilotSelect v-model="previewPlatform" aria-label="试算平台" :options="platformOptions"
              :disabled="loading || trialBusy || example" @update:model-value="resetModel" />
          </label>
          <div class="dp-picker">
            <label for="dp-policy-model" class="dp-group-title">试算模型</label>
            <Select v-if="models.length" id="dp-policy-model" class="dp-group-picker" aria-label="请求模型"
              :model-value="previewModel" :options="models" :disabled="loading || trialBusy || example"
              searchable creatable creatable-prefix="试算" search-placeholder="搜索或输入模型名" placeholder="请选择模型"
              @update:model-value="chooseModel" />
            <input v-else id="dp-policy-model" v-model.trim="previewModel" aria-label="请求模型" type="search"
              :disabled="loading || trialBusy || example" placeholder="输入模型名自动试算" maxlength="256" />
          </div>
          <span class="dp-note">{{ previewPlatform }} · {{ enabledCount }} / {{ previewMembers.length }} 个账号已启用</span>
        </template>
      </template>
      <template v-if="tab !== 'policy' && tab !== 'records'">
        <PilotSelect v-model="provider" class="dp-choose-platform" aria-label="筛选平台"
          :options="[{ value: '', label: '全部平台' }, ...platformOptions]" :searchable="providers.size > 6" />
        <label class="dp-keywords">
          <Icon name="search" size="sm" />
          <input v-model.trim="text" type="search" placeholder="搜索账号、模型、分组" aria-label="搜索账号、模型、分组" />
        </label>
        <button v-if="filtered" type="button" class="dp-link" @click="resetFilters">重置筛选</button>
      </template>
      <span v-if="tab !== 'policy'" class="dp-push dp-note dp-updated">{{ dashboard ? '更新于 ' + time(dashboard.updatedAt) : '' }}</span>
      <button class="dp-btn" :class="{ 'dp-push': tab === 'policy' }" type="button" :disabled="loading || trialBusy" @click="refresh">
        <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />{{ loading ? '读取中…' : '刷新' }}
      </button>
    </div>
    <p v-if="error" class="dp-alert" role="alert">{{ error }}</p>
    <p v-if="dashboard?.healthDataStale" class="dp-alert">健康数据尚未更新，下方保留上次结果。</p>
    <div v-if="loading && !dashboard" class="dp-empty" role="status">正在读取调度数据…</div>
    <DispatchRecords v-if="tab === 'records'" :recent="dashboard?.recentDecisions || []" :group-id="groupId" :revision="reload" :isolated="isolated" />
    <template v-else-if="dashboard">
      <template v-if="tab === 'policy'">
        <DispatchPolicy v-if="currentGroup" ref="policy" :key="currentGroup.id + '-' + reload"
          :group="currentGroup" :members="members" :writable="writable" :refreshing="loading" @saved="load(false)"
          :platform="previewPlatform" :model="previewModel" :legacy-strategy="legacyStrategy"
          :isolated="isolated" :embedded="embedded" v-model:example="example" v-model:testing="trialBusy" />
        <div v-else class="dp-empty">{{ groups.length ? '找不到所选分组，请重新选择。' : '暂无分组，请先关联账号与分组。' }}</div>
      </template>
      <template v-else>
        <div class="dp-stats" role="group" aria-label="按调度状态筛选">
          <button type="button" class="dp-total" :aria-pressed="!gradeFilter" @click="gradeFilter = ''">
            <svg class="dp-ring" viewBox="0 0 40 40" aria-hidden="true">
              <circle cx="20" cy="20" r="17" />
              <circle v-for="stat in stats" :key="stat.id" cx="20" cy="20" r="17" pathLength="100"
                :data-grade="stat.id" :stroke-dasharray="stat.percent + ' 100'" :stroke-dashoffset="-stat.offset" />
            </svg>
            <span>全部<small>按分组统计</small></span>
            <b>{{ matches.length }}</b>
          </button>
          <button v-for="stat in stats" type="button" :key="stat.id" :data-grade="stat.id"
            :aria-pressed="gradeFilter === stat.id" @click="gradeFilter = gradeFilter === stat.id ? '' : stat.id">
            <span><i class="dp-dot"></i>{{ stat.label }}</span>
            <b>{{ stat.count }}</b>
            <span class="dp-share" aria-hidden="true"><i :style="{ width: stat.percent + '%' }" /></span>
          </button>
        </div>
        <section ref="directory" class="dp-directory">
          <div class="dp-bar dp-directory-head">
            <strong>{{ tab === 'health' ? '调度健康与恢复' : '调度账号' }}</strong>
            <span class="dp-note" aria-live="polite">{{ gradeFilter ? healthLabels[gradeFilter] + ' · ' : '' }}{{ visible.length }} 条</span>
            <div class="dp-note dp-legend">
              <span><i data-state="healthy"></i>正常</span><span><i data-state="degraded"></i>慢响应</span>
              <span><i data-state="failed"></i>失败</span><span><i data-state="cooldown"></i>冷却</span>
            </div>
            <span v-if="tab === 'health'" class="dp-note dp-push">{{ canProbe ? '手动探测将调用上游' : '手动探测已关闭' }}</span>
            <div v-else-if="dashboard.runtime" class="dp-push dp-runtime">
              <span v-for="flag in runtimeFlags" :key="flag.name" :class="{ 'is-on': flag.enabled }">
                <Icon :name="flag.enabled ? 'checkCircle' : 'ban'" size="xs" />{{ flag.name }}{{ flag.enabled ? '' : '已关' }}
              </span>
            </div>
          </div>
          <div class="dp-scroll dp-list-scroll">
            <table class="dp-table dp-list" aria-label="调度账号与分组">
              <thead><tr>
                <th>账号 / 平台</th>
                <th>{{ tab === 'overview' ? '分组 / 策略' : '分组' }}</th>
                <th title="健康、降级、待恢复、待检测、暂停">调度状态 <Icon name="arrowDown" size="xs" class="inline" /></th>
                <th title="近 24 小时每类最近 24 次，右侧为最新，详情可查看最近 60 次">探测历史 <span class="dp-recent">24h · 最新在右</span></th>
                <th class="dp-num">24h 请求</th><th class="dp-num">24h 成功率</th><th class="dp-num">首字耗时</th>
                <th v-if="tab === 'overview'" class="dp-num">综合分</th>
                <th v-else>健康说明</th>
                <th>操作</th>
              </tr></thead>
              <tbody>
                <tr v-for="row in slice" :key="row.group.id + '/' + row.id" :data-grade="state(row)">
                  <td class="dp-account">
                    <div class="dp-identity">
                      <span class="dp-platform" :data-provider="row.provider"><PlatformIcon :platform="row.provider as GroupPlatform" size="md" /></span>
                      <div>
                        <button type="button" class="dp-link dp-name" :title="row.name" @click="selected = row">{{ row.name }}</button>
                        <small>{{ row.providerLabel || row.provider }} · #{{ row.id }}</small>
                      </div>
                    </div>
                  </td>
                  <td class="dp-scope"><span class="dp-name" :title="row.group.name">{{ row.group.name }}</span>
                    <small v-if="tab === 'overview' || row.forced || row.preferred">
                      <template v-if="tab === 'overview'">
                        <button v-if="router && !preview" type="button" class="dp-strategy" :title="'设置「' + row.group.name + '」的调度策略'"
                          @click="router.push({ path: '/admin/dispatch', query: { tab: 'policy', group: row.group.id } })">
                          {{ strategy(row.group.dispatchStrategy) }}<Icon name="chevronRight" size="xs" />
                        </button>
                        <span v-else>{{ strategy(row.group.dispatchStrategy) }}</span>
                      </template>
                      <span v-if="row.forced || row.preferred" class="dp-pinned">{{ row.forced ? '指定账号' : '优先账号' }}</span>
                    </small>
                  </td>
                  <td class="dp-status"><span class="dp-health" :title="healthReason(row, now)">
                    <Icon :name="gradeIcons[state(row)]" size="xs" />{{ healthLabels[state(row)] }}
                  </span></td>
                  <td class="dp-history">
                    <DispatchHistory :timeline="timeline(row)" @retry="retry(row.group.id)" />
                  </td>
                  <td class="dp-num" data-label="24h 请求">{{ requests(row) }}</td>
                  <td class="dp-num" data-label="成功率">
                    <span class="dp-percent" :class="{ 'has-rate': dailyRate(row) != null }" :title="failureCount(row)">
                      <span v-if="dailyRate(row) != null" class="dp-meter" aria-hidden="true">
                        <i :style="{width: dailyRate(row) + '%'}"></i>
                      </span>{{ success(row) }}
                    </span>
                  </td>
                  <td class="dp-num" data-label="首字耗时">{{ ms(row.ttftMs) }}</td>
                  <td v-if="tab === 'overview'" class="dp-num" data-label="综合分">
                    <b v-if="row.dispatchScore && row.healthDataAvailable !== false">{{ row.dispatchScore.total.toFixed(1) }}</b><span v-else>—</span>
                  </td>
                  <td v-else class="dp-explain"><span class="dp-name dp-reason" :title="healthReason(row, now)">{{ healthReason(row, now) }}</span></td>
                  <td class="dp-row-action">
                    <button class="dp-link dp-probe" type="button" :title="probeBlock(row) || '手动探测 · 将调用上游，可能产生费用'"
                      :disabled="!!probeBlock(row) || probing.has(row.id)" @click="probe(row)">
                      <Icon :name="probing.has(row.id) ? 'refresh' : 'bolt'" :class="{ 'animate-spin': probing.has(row.id) }" size="xs" />
                      {{ probing.has(row.id) ? '探测中' : '探测' }}
                    </button>
                    <button type="button" class="dp-link" @click="selected = row">详情<Icon name="chevronRight" size="xs" /></button>
                    <small v-if="result[row.id]" class="dp-result" role="status" :class="{ failed: !result[row.id].success }">{{ result[row.id].label }}</small>
                  </td>
                </tr>
              </tbody>
            </table>
            <div v-if="!slice.length" class="dp-empty">{{ !dashboard.channels?.length ? '还没有关联账号' : '没有符合条件的账号' }}
              <button v-if="filtered" class="dp-link" type="button" @click="resetFilters">重置筛选</button>
            </div>
          </div>
          <div v-if="pages > 1" class="dp-bar dp-footer">
            <span class="dp-note dp-push">第 {{ page }} / {{ pages }} 页</span>
            <button type="button" class="dp-btn" :disabled="page <= 1" @click="changePage(-1)">上一页</button>
            <button type="button" class="dp-btn" :disabled="page >= pages" @click="changePage(1)">下一页</button>
          </div>
        </section>
        <DispatchAccount v-if="selected" ref="account" :row="selected" :preview="preview"
          :writable="!preview && writable && (!!isolated || !!manage)" :probe-allowed="canProbe"
          :timeline="timeline(selected)" :probing="probing.has(selected.id)" :probe-block="probeBlock(selected)" :result="result[selected.id]"
          @probe="probe(selected)" @retry="retry(selected.group.id)" @close="selected = undefined" @saved="load(false)" />
      </template>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, inject, nextTick, ref, shallowRef, watch } from 'vue'
import { routerKey } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import type { GroupPlatform } from '@/types'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Icon from '@/components/icons/Icon.vue'
import Select from '@/components/common/Select.vue'
import PilotSelect from './PilotSelect.vue'
import { pilotGet, pilotPost } from './api'
import { usePilotAction } from './usePilotAction'
import { useDispatchHistory } from './useDispatchHistory'
import DispatchGroups from './DispatchGroups.vue'
import DispatchHistory from './DispatchHistory.vue'
import { type Dashboard, type Channel, grade, healthLabels, healthReason, ms, strategy, success, time } from './DispatchData'
import DispatchPolicy from './DispatchPolicy.vue'
import DispatchAccount from './DispatchAccount.vue'
import DispatchRecords from './DispatchRecords.vue'
import './Dispatch.css'

const props = defineProps<{ tab: string, writable: boolean, probeAllowed: boolean, isolated?: boolean, embedded?: boolean, manage?: boolean, preview?: boolean }>()
const router = inject(routerKey, null)
const auth = useAuthStore()
const groupKey = computed(() => auth.user?.id ? 'lingqu:pilot:group:' + auth.user.id : '')
const dashboard = shallowRef<Dashboard>()
const loading = ref(false)
const error = ref('')
const reload = ref(0)
const groupId = ref('all')
const provider = ref('')
const text = ref('')
const gradeFilter = ref<keyof typeof healthLabels | ''>('')
const page = ref(1)
const directory = ref<HTMLElement>()
async function changePage(delta: number) {
  page.value += delta
  await nextTick()
  directory.value?.scrollIntoView?.({ block: 'start' })
}
const now = ref(Date.now())
const selected = shallowRef<Channel>()
const account = ref<{ canLeave: () => boolean }>()
const policy = ref<{ canLeave: () => boolean }>()
const groups = computed(() => dashboard.value?.groups || [])
const groupCounts = computed(() => {
  const result = new Map<string, number>()
  for (const row of dashboard.value?.channels || []) result.set(row.group.id, (result.get(row.group.id) || 0) + 1)
  return result
})
const currentGroup = computed(() => groups.value.find(group => group.id === groupId.value))
const members = computed(() => (dashboard.value?.channels || []).filter(row => groupId.value === 'all' || row.group.id === groupId.value))
const previewPlatform = ref('')
const previewModel = ref('')
const trialBusy = ref(false)
const example = ref(false)
const providers = computed(() => new Map(members.value.map(row => [row.provider, row.providerLabel || row.provider])))
const platformOptions = computed(() => Array.from(providers.value, ([value, label]) => ({ value, label, platform: value })))
const previewMembers = computed(() => members.value.filter(row => row.provider === previewPlatform.value))
const enabledCount = computed(() => previewMembers.value.filter(row => row.enabled).length)
const models = computed(() => {
  const preferred = previewMembers.value.filter(row => row.enabled)
  const rest = previewMembers.value.filter(row => !row.enabled)
  const names = [...preferred, ...rest].flatMap(row => [...(row.availableModels ?? []), row.probeModel, row.model])
    .map(name => name?.trim()).filter(Boolean)
  return Array.from(new Set(names), value => ({ value, label: value }))
})
function resetModel() {
  previewModel.value = models.value[0]?.value || ''
}
function chooseModel(value: string | number | boolean | null) {
  if (typeof value === 'string') previewModel.value = value.trim()
}
const query = computed(() => router?.currentRoute.value.query)
const legacyStrategy = computed(() => query.value?.group === groupId.value && typeof query.value?.strategy === 'string'
  ? query.value.strategy : '')
function initPreview() {
  example.value = false
  const match = members.value.find(row => row.enabled && row.provider === currentGroup.value?.platform)
    || members.value.find(row => row.enabled) || members.value[0]
  const requested = query.value?.group === groupId.value ? query.value : undefined
  previewPlatform.value = typeof requested?.platform === 'string' && providers.value.has(requested.platform)
    ? requested.platform : match?.provider || ''
  if (typeof requested?.model === 'string' && requested.model.trim() && requested.model.length <= 256) chooseModel(requested.model)
  else resetModel()
}
const matches = computed(() => members.value.filter(row => {
  if (provider.value && row.provider !== provider.value) return false
  if (!text.value) return true
  return [row.name, row.provider, row.providerLabel, row.id, '#' + row.id, row.group.name, row.model, row.probeModel, ...(row.availableModels || [])]
    .some(value => value?.toLowerCase().includes(text.value.toLowerCase()))
}))
function state(row: Channel) {
  return grade(row, now.value)
}
const gradeIcons = {
  healthy: 'checkCircle', degraded: 'exclamationTriangle', unhealthy: 'exclamationCircle', unknown: 'clock', paused: 'ban'
} as const
const gradeOrder = Object.keys(gradeIcons) as (keyof typeof gradeIcons)[]
const runtimeFlags = computed(() => [
  { name: '自动恢复', enabled: dashboard.value?.runtime?.dispatchAutoRecover },
  { name: '故障回退', enabled: dashboard.value?.runtime?.dispatchFailOpen }
].filter(f => f.enabled != null))
function dailyRate(row: Channel) {
  const day = row.healthWindows?.find(w => w.window === '24h')
  return day?.requests && Number.isFinite(day.successRate) ? Math.min(100, Math.max(0, day.successRate)) : null
}
function failureCount(row: Channel) {
  const day = row.healthWindows?.find(w => w.window === '24h')
  return day?.requests && Number.isFinite(day.failures)
    ? '近 24 小时失败 ' + day.failures.toLocaleString() + ' 次' : '近 24 小时暂无失败统计'
}
function requests(row: Channel) {
  // Use the same rolling sample as the success column, including failed attempts.
  return (row.healthWindows?.find(w => w.window === '24h')?.requests ?? row.request24h)?.toLocaleString() ?? '—'
}
// Respect server order within each grade and leave the scheduler snapshot untouched.
const buckets = computed(() => {
  const result = new Map(gradeOrder.map(id => [id, [] as Channel[]]))
  for (const row of matches.value) result.get(state(row))?.push(row)
  return result
})
const stats = computed(() => {
  let offset = 0
  return Array.from(buckets.value, ([id, rows]) => {
    const percent = rows.length / (matches.value.length || 1) * 100
    const result = { id, label: healthLabels[id], count: rows.length, percent, offset }
    offset += percent
    return result
  })
})
const visible = computed(() => gradeFilter.value
  ? buckets.value.get(gradeFilter.value) ?? []
  : Array.from(buckets.value.values()).flat())
const filtered = computed(() => Boolean(text.value || provider.value || gradeFilter.value || groupId.value !== 'all'))
const pages = computed(() => Math.max(1, Math.ceil(visible.value.length / 30)))
const slice = computed(() => visible.value.slice((page.value - 1) * 30, page.value * 30))
const previewActive = computed(() => import.meta.env.DEV && !!props.isolated && !!props.preview && props.tab === 'overview')
const historyRows = computed(() => {
  if (!['overview', 'health'].includes(props.tab)) return []
  return selected.value ? [...slice.value, selected.value] : slice.value
})
const { timeline, retry } = useDispatchHistory(dashboard, historyRows, previewActive)
const runAction = usePilotAction()
const probing = ref(new Set<string>())
const result = ref<Record<string, { success: boolean, label: string }>>({})
const canProbe = computed(() => previewActive.value || (props.probeAllowed && !props.isolated && !props.preview))
function probeBlock(row: Channel) {
  if (!canProbe.value) return '手动探测未开启'
  if ((row.quotaSuspendedUntilMs || 0) > now.value) return '账号配额已挂起'
  if (row.accountStatus !== 'error' && state(row) === 'paused') return '账号已暂停'
  return ''
}
interface ProbeResponse { success: boolean, latencyMs?: number, statusCode?: number }
async function probe(row: Channel) {
  const id = row.id
  if (probeBlock(row) || probing.value.has(id)) return
  probing.value.add(id)
  delete result.value[id]
  try {
    const response = import.meta.env.DEV && previewActive.value
      ? await (await import('./DispatchPreview')).previewProbe(row)
      : await runAction(() => pilotPost<ProbeResponse>('channels/' + encodeURIComponent(id) + '/probe', {}))
    const status = response.statusCode && response.statusCode >= 400 ? ' · HTTP ' + response.statusCode : ''
    result.value[id] = {
      success: response.success,
      label: response.success ? '探测成功 · ' + ms(response.latencyMs) : '探测失败' + status
    }
    await load(false)
  } catch (e) {
    if ((e as { code?: string })?.code === 'STEP_UP_CANCELLED') return
    result.value[id] = { success: false, label: '未获得探测结果' }
  } finally {
    probing.value.delete(id)
  }
}
function canLeave() {
  return !trialBusy.value && (policy.value?.canLeave() ?? true) && (account.value?.canLeave() ?? true)
}
defineExpose({ canLeave })
function switchGroup(value: string) {
  if (!canLeave() || groupId.value === value) return
  groupId.value = value
  provider.value = ''
  gradeFilter.value = ''
}
function resetFilters() {
  if (!canLeave()) return
  groupId.value = 'all'
  provider.value = ''
  text.value = ''
  gradeFilter.value = ''
}
function selectPolicyGroup(value: string | number | boolean | null) {
  if (typeof value !== 'string' || value === groupId.value || !canLeave()) return
  groupId.value = value
  if (groupKey.value) {
    try { sessionStorage.setItem(groupKey.value, value) } catch { /* Storage can be unavailable. */ }
  }
  const route = router?.currentRoute.value
  if (route?.query.group && route.query.group !== value) {
    void router?.replace({ query: { ...route.query, group: value, strategy: undefined, platform: undefined, model: undefined } })
  }
}
function alignGroup() {
  if (props.tab !== 'policy') {
    if (!currentGroup.value) groupId.value = 'all'
    return
  }
  const requested = router?.currentRoute.value.query.group
  if (typeof requested === 'string' && requested) {
    groupId.value = groups.value.some(g => g.id === requested) ? requested : ''
    return
  }
  if (currentGroup.value) return
  let last: string | null = null
  if (groupKey.value) {
    try { last = sessionStorage.getItem(groupKey.value) } catch { /* Fall back to a populated group. */ }
  }
  const active = new Set(dashboard.value?.channels?.filter(row => row.enabled).map(row => row.group.id))
  const first = groups.value.find(g => g.id === last)
    || (props.isolated && groups.value.find(g => g.name === '本地演示 · 动态分组'))
    || groups.value.find(g => active.has(g.id))
    || groups.value.find(g => groupCounts.value.has(g.id)) || groups.value[0]
  groupId.value = first?.id || 'all'
}
function refresh() {
  if (canLeave()) void load(true)
}
let request = 0
async function load(reset: boolean) {
  const seq = ++request
  error.value = ''
  loading.value = true
  try {
    const data = import.meta.env.DEV && previewActive.value
      ? (await import('./DispatchPreview')).previewDashboard()
      : await pilotGet<Dashboard>('dashboard')
    if (seq !== request) return
    dashboard.value = data
    now.value = Date.now()
    if (selected.value) {
      const active = selected.value
      selected.value = data.channels?.find(row => row.id === active.id && row.group.id === active.group.id) || active
    }
    alignGroup()
    if (!providers.value.has(provider.value)) provider.value = ''
    if (reset) {
      reload.value++
      example.value = false
      if (props.tab === 'policy' && !providers.value.has(previewPlatform.value)) initPreview()
    }
  } catch {
    if (seq === request) error.value = '读取调度概览失败，请检查连接后刷新。'
  } finally {
    if (seq === request) loading.value = false
  }
}
// Direct links and history navigation can change the group without remounting this tab.
watch(() => router?.currentRoute.value.query.group, () => {
  if (props.tab === 'policy' && dashboard.value) alignGroup()
})
watch([groupId, () => props.tab, () => query.value?.model, () => query.value?.platform], () => {
  if (props.tab === 'policy') initPreview()
})
watch(() => props.tab, () => {
  selected.value = undefined
  gradeFilter.value = ''
  provider.value = ''
  text.value = ''
  page.value = 1
  alignGroup()
})
watch([groupId, text, provider, gradeFilter], () => { page.value = 1 })
watch(pages, value => { page.value = Math.min(page.value, value) })
void load(false)
</script>
