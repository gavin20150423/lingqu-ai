<template>
  <section class="dispatch-panel" :aria-busy="loading">
    <div class="dp-bar" :class="{ 'dp-policy-tools': tab === 'policy' }">
      <template v-if="tab === 'policy'">
        <div class="dp-picker">
          <label for="dp-policy-group" class="dp-group-title">调度分组</label>
          <Select id="dp-policy-group" class="dp-group-picker" aria-label="选择调度分组" :model-value="groupId"
            :options="policyGroups" searchable search-placeholder="搜索分组、平台或编号" placeholder="请选择分组"
            :disabled="loading || !groups.length || trialBusy" @update:model-value="selectPolicyGroup">
            <template #selected>{{ currentGroup?.name || '请选择分组' }}</template>
          </Select>
        </div>
        <template v-if="currentGroup && members.length">
          <label v-if="providers.size > 1" class="dp-picker">平台
            <select v-model="previewPlatform" aria-label="试算平台" :disabled="loading || trialBusy || example" @change="resetModel">
              <option v-for="[key, label] in providers" :key="key" :value="key">{{ label }}</option>
            </select>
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
      <select v-else :value="groupId" aria-label="选择调度分组" :disabled="loading || !groups.length" @change="switchGroup">
        <option value="all">全部分组 · {{ groups.length }}</option>
        <option v-for="group in groups" :value="group.id" :key="group.id">{{ group.name }} · {{ groupCounts.get(group.id) || 0 }} 个账号</option>
      </select>
      <template v-if="tab !== 'policy' && tab !== 'records'">
        <select v-model="provider" aria-label="筛选平台">
          <option value="">全部平台</option>
          <option v-for="[id, label] in providers" :key="id" :value="id">{{ label }}</option>
        </select>
        <input v-model.trim="text" type="search" placeholder="搜索账号、模型、分组" aria-label="搜索账号、模型、分组" />
      </template>
      <span v-if="tab !== 'policy'" class="dp-push dp-note">{{ dashboard ? '更新于 ' + time(dashboard.updatedAt) : '' }}</span>
      <button class="dp-btn" :class="{ 'dp-push': tab === 'policy' }" type="button" :disabled="loading || trialBusy" @click="refresh">{{ loading ? '读取中…' : '刷新' }}</button>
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
        <div class="dp-stats">
          <button v-for="stat in stats" type="button" :key="stat.id" :aria-pressed="gradeFilter === stat.id" @click="gradeFilter = stat.id">
            <span><i v-if="stat.id" class="dp-dot" :data-state="stat.id"></i>{{ stat.label }}</span>
            <b>{{ stat.count }}</b>
          </button>
        </div>
        <div class="dp-bar">
          <strong>{{ tab === 'health' ? '调度健康与恢复' : '账号分布' }}</strong>
          <span class="dp-note">共 {{ visible.length }} 条 · 按账号与分组分别统计</span>
          <span v-if="tab === 'health'" class="dp-note dp-push">{{ probeAllowed ? '手动探测将调用上游' : '手动探测已关闭' }}</span>
          <template v-else>
            <span class="dp-push dp-note" v-if="dashboard.runtime">调度器配置 · 自动恢复{{ dashboard.runtime.dispatchAutoRecover ? '开启' : '关闭' }} · 故障回退{{ dashboard.runtime.dispatchFailOpen ? '开启' : '关闭' }}</span>
          </template>
        </div>
        <div class="dp-scroll">
          <table class="dp-table">
            <thead><tr>
              <th>账号 / 平台</th>
              <th>分组</th>
              <th>调度状态</th><th>24h 请求</th><th>24h 成功率</th><th>首字耗时</th>
              <template v-if="tab === 'overview'"><th>策略</th><th>综合分</th></template>
              <th v-else>健康说明</th>
              <th>操作</th>
            </tr></thead>
            <tbody>
              <tr v-for="row in slice" :key="row.group.id + '/' + row.id">
                <td>
                  <button type="button" class="dp-link dp-name" :title="row.name" @click="selected = row">{{ row.name }}</button>
                  <small>{{ row.providerLabel || row.provider }} · #{{ row.id }}</small>
                </td>
                <td><span class="dp-name" :title="row.group.name">{{ row.group.name }}</span>
                  <small v-if="row.forced || row.preferred">{{ row.forced ? '指定账号' : '优先账号' }}</small>
                </td>
                <td><i class="dp-dot" :data-state="state(row)"></i>{{ healthLabels[state(row)] }}</td>
                <td>{{ requests(row) }}</td>
                <td>{{ success(row) }}</td>
                <td>{{ ms(row.ttftMs) }}</td>
                <template v-if="tab === 'overview'">
                  <td>
                    <button v-if="router" type="button" class="dp-link" :title="'设置「' + row.group.name + '」的调度策略'"
                      @click="router.push({ path: '/admin/dispatch', query: { tab: 'policy', group: row.group.id } })">
                      {{ strategy(row.group.dispatchStrategy) }}
                    </button>
                    <span v-else>{{ strategy(row.group.dispatchStrategy) }}</span>
                  </td>
                  <td><span v-if="row.dispatchScore && row.healthDataAvailable !== false" class="dp-score">{{ row.dispatchScore.total.toFixed(1) }}</span><span v-else>—</span></td>
                </template>
                <td v-else><span class="dp-name dp-reason" :title="healthReason(row, now)">{{ healthReason(row, now) }}</span></td>
                <td><button type="button" class="dp-link" @click="selected = row">查看详情</button></td>
              </tr>
            </tbody>
          </table>
          <div v-if="!slice.length" class="dp-empty">{{ !dashboard.channels?.length ? '还没有关联账号' : '没有符合条件的账号' }}</div>
        </div>
        <div v-if="pages > 1" class="dp-bar">
          <span class="dp-note dp-push">第 {{ page }} / {{ pages }} 页</span>
          <button type="button" class="dp-btn" :disabled="page <= 1" @click="page--">上一页</button>
          <button type="button" class="dp-btn" :disabled="page >= pages" @click="page++">下一页</button>
        </div>
        <DispatchAccount v-if="selected" ref="account" :row="selected"
          :writable="writable && (!!isolated || !!manage)" :probe-allowed="probeAllowed" @close="selected = undefined" @saved="load(false)" />
      </template>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, inject, ref, shallowRef, watch } from 'vue'
import { routerKey } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import Select from '@/components/common/Select.vue'
import { pilotGet } from './api'
import { type Dashboard, type Channel, grade, healthLabels, healthReason, ms, strategy, success, time } from './DispatchData'
import DispatchPolicy from './DispatchPolicy.vue'
import DispatchAccount from './DispatchAccount.vue'
import DispatchRecords from './DispatchRecords.vue'
import './Dispatch.css'

const props = defineProps<{ tab: string, writable: boolean, probeAllowed: boolean, isolated?: boolean, embedded?: boolean, manage?: boolean }>()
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
const gradeFilter = ref('')
const page = ref(1)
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
const policyGroups = computed(() => groups.value.map(group => ({
  value: group.id, label: group.name + ' · ' + (groupCounts.value.get(group.id) || 0) + ' 个账号',
  description: group.platform + ' #' + group.id
})))
const previewPlatform = ref('')
const previewModel = ref('')
const trialBusy = ref(false)
const example = ref(false)
const providers = computed(() => new Map(members.value.map(row => [row.provider, row.providerLabel || row.provider])))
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
  return [row.name, row.provider, row.id, row.group.name, row.model, row.probeModel, ...(row.availableModels || [])]
    .some(value => value?.toLowerCase().includes(text.value.toLowerCase()))
}))
function state(row: Channel) {
  return grade(row, now.value)
}
function requests(row: Channel) {
  // Use the same rolling sample as the success column, including failed attempts.
  return (row.healthWindows?.find(w => w.window === '24h')?.requests ?? row.request24h)?.toLocaleString() ?? '—'
}
const stats = computed(() => {
  const counts = new Map<string, number>()
  for (const row of matches.value) counts.set(state(row), (counts.get(state(row)) || 0) + 1)
  return [{ id: '', label: '全部', count: matches.value.length },
    ...Object.entries(healthLabels).map(([id, label]) => ({ id, label, count: counts.get(id) || 0 }))]
})
const visible = computed(() => matches.value.filter(row => !gradeFilter.value || state(row) === gradeFilter.value))
const pages = computed(() => Math.max(1, Math.ceil(visible.value.length / 30)))
const slice = computed(() => visible.value.slice((page.value - 1) * 30, page.value * 30))
function canLeave() {
  return !trialBusy.value && (policy.value?.canLeave() ?? true) && (account.value?.canLeave() ?? true)
}
defineExpose({ canLeave })
function switchGroup(event: Event) {
  const select = event.target as HTMLSelectElement
  if (!canLeave()) { select.value = groupId.value; return }
  groupId.value = select.value
  provider.value = ''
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
    const data = await pilotGet<Dashboard>('dashboard')
    if (seq !== request) return
    dashboard.value = data
    now.value = Date.now()
    if (selected.value) {
      const active = selected.value
      selected.value = data.channels?.find(row => row.id === active.id && row.group.id === active.group.id) || active
    }
    alignGroup()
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
