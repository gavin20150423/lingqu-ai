<template>
  <div class="routing">
    <div class="controls">
      <label>用户分组<select v-model="group" class="input"><option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option></select></label>
      <label>模型与规格<select v-model="key" class="input" data-testid="route-model"><option v-for="t in tariffs" :key="spec(t)" :value="spec(t)">{{ t.model }} · {{ t.resolution }}</option></select></label>
      <label>视频时长<select v-model="duration" class="input"><option v-for="d in durations" :key="d" :value="d">{{ d }} 秒</option></select></label>
      <label class="ref"><input v-model="reference" type="checkbox" />使用参考视频</label>
    </div>
    <div v-if="primary" class="scenarios">
      <span>模拟场景</span>
      <button v-for="s in scenarios" :key="s.id" type="button" :data-testid="'route-' + s.id" :aria-pressed="scenario === s.id" @click="scenario = s.id">{{ s.label }}</button>
    </div>
    <section v-if="tariff">
      <div class="summary">
        <div><span>用户统一售价</span><b data-testid="route-sale">{{ usd(sale) }}</b><small>{{ usd(tariff.unit_price) }}{{ tariff.billing_unit === 'per_request' ? ' / 次' : ' × ' + duration + ' 秒' }}{{ reference ? ' × ' + tariff.reference_video_multiplier : '' }}</small></div>
        <div><span>首选渠道</span><b data-testid="route-winner">{{ winner?.account.name ?? '暂无可用渠道' }}</b><small>{{ reason }}</small></div>
        <div><span>预计采购成本</span><b>{{ usd(winner?.cost) }}</b><small>按本次规格折算</small></div>
        <div><span>预计毛利</span><b :class="margin == null ? '' : margin >= 0 ? 'ok' : 'warn'">{{ usd(margin) }}</b><small>{{ sale && margin != null ? '毛利率 ' + (margin * 100 / sale).toFixed(1) + '%' : '—' }}</small></div>
      </div>
      <div class="scroll">
        <table>
          <thead><tr><th>顺序</th><th>渠道账号</th><th>近 24h 成功率</th><th>并发</th><th>渠道单价</th><th>本次成本</th><th>调度结果</th><th></th></tr></thead>
          <tbody>
            <tr v-for="(row, i) in rows" :key="row.account.id" :class="{ selected: row === winner }">
              <td>{{ row.reason ? '—' : i + 1 }}</td>
              <td><strong>{{ row.account.name }}</strong></td>
              <td><span :class="row.tier === 0 ? 'ok' : row.tier === 2 ? 'warn' : ''">{{ row.count ? Number((row.rate * 100).toFixed(1)) + '%' : '—' }}</span>
                <small>{{ row.count }} 次</small></td>
              <td>{{ row.busy ? row.account.concurrency : row.account.current_concurrency ?? 0 }} / {{ row.account.concurrency }}</td>
              <td>{{ row.cost == null ? '未配置' : usd(Number(row.rule.cost_per_unit)) + (row.rule.billing_unit === 'per_request' ? ' / 次' : ' / 秒') }}</td>
              <td><strong>{{ usd(row.cost) }}</strong></td>
              <td><span class="badge" :class="{ chosen: row === winner }">{{ row.reason === 'inactive' ? '不可调度' : row.reason === 'unsupported' ? '规格不支持' : row.reason === 'busy' ? '并发已满' : row === winner ? (row.tier === 2 ? '降级选用' : '本次选用') : row.tier === 0 ? '稳定备选' : row.tier === 1 ? '样本不足' : '成功率偏低' }}</span></td>
              <td><button type="button" @click="emit('edit', row.account)">编辑</button></td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-if="!rows.length">此分组尚未配置该模型与分辨率。</p>
      <p>按渠道和模型统计近 24 小时内完成或失败的任务。至少 10 次且成功率达到 95% 视为稳定。稳定渠道按本次成本从低到高选择，成本未填的排在同档最后。</p>
    </section>
    <p v-else>请先为模型配置统一售价。</p>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { Account, AdminGroup } from '@/types'
import type { VideoStability, VideoTariff } from '@/api/admin/videoTariffs'
import { priceLine } from '@/components/video/generator/catalog'
import { simulateVideoRoutes, type RouteScenario } from '@/components/video/generator/sampleCatalog'

const props = defineProps<{ accounts: Account[]; groups: AdminGroup[]; tariffs: VideoTariff[]; stats: VideoStability[] }>()
const emit = defineEmits<{ edit: [account: Account] }>()
const spec = (t: VideoTariff) => JSON.stringify([t.model, t.resolution])
const group = ref(-1)
const key = ref(JSON.stringify(['seedance-2.0', '720p']))
const duration = ref(5)
const reference = ref(false)
const tariff = computed(() => props.tariffs.find(t => spec(t) === key.value))
const primary = computed(() => group.value === -1 && tariff.value?.model === 'seedance-2.0' && tariff.value.resolution === '720p')
const durations = [4, 5, 6, 8, 9, 10]
const scenarios = [
  { id: 'normal', label: '正常调度' }, { id: 'unstable', label: '星河成功率下降' },
  { id: 'busy', label: '星河并发已满' }, { id: 'fallback', label: '全部波动' }
] as const
const scenario = ref<RouteScenario>('normal')
watch([key, group], () => { scenario.value = 'normal' })
watch(() => props.tariffs, prices => {
  if (!tariff.value && prices.length) key.value = spec(prices[0])
}, { immediate: true })
const rows = computed(() => tariff.value ? simulateVideoRoutes(props.accounts, props.stats, tariff.value, group.value, duration.value, reference.value, scenario.value) : [])
const winner = computed(() => rows.value.find(r => !r.reason))
const sale = computed(() => {
  const t = tariff.value
  return t ? priceLine({ ...t, unit_price: String(t.unit_price), currency: 'USD' }, duration.value, false,
    reference.value ? t.reference_video_multiplier : 1)?.value : undefined
})
const margin = computed(() => winner.value?.cost == null || sale.value == null ? undefined : sale.value - winner.value.cost)
const reason = computed(() => {
  if (!winner.value) return '请检查规格、分组或并发'
  if (winner.value.tier === 2) return '可用渠道中成功率最高'
  if (winner.value.tier === 1) return '样本不足，暂无稳定渠道'
  if (rows.value.filter(r => !r.reason && r.tier === 0).length === 1) return '唯一可用的稳定渠道'
  return winner.value.cost == null ? '同档按优先级选择' : '稳定渠道中成本最低'
})
const money = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', minimumFractionDigits: 2, maximumFractionDigits: 8 })
function usd(n: number | null | undefined) { return n == null ? '—' : money.format(n) }
</script>

<style scoped>
.routing { color:var(--adm-text); font-size:13px; font-variant-numeric:tabular-nums; --good: light-dark(#08765b,#54d7ae); --warning: light-dark(#a6550b,#fbb868) }
.controls,.scenarios { display:flex; flex-wrap:wrap; gap:12px; align-items:flex-end; margin:16px 0 }
label { display:grid; gap:6px; color:var(--adm-muted); font-size:12px }
.controls select { min-width:110px; max-width:100%; color:var(--adm-text); font-size:13px; padding-block:6px }
.ref, .scenarios { display:flex; align-items:center; gap:8px; font-size:13px }
.ref { height:36px; color:var(--adm-text) }
.scenarios { margin:18px 0; color:var(--adm-muted); font-size:12px }
.scenarios button { padding:6px 10px; border:1px solid var(--adm-line); border-radius:6px; color:var(--adm-text) }
.scenarios button[aria-pressed=true],.scenarios button:hover { background:var(--adm-selected); color:var(--adm-accent); border-color:currentColor }
section { background:var(--adm-surface); border:1px solid var(--adm-line); border-radius:10px; overflow:hidden }
.summary { display:grid; grid-template-columns:repeat(4,minmax(0,1fr)); padding:20px 0; gap:12px 0 }
.summary div { padding:0 22px; border-inline-end:1px solid var(--adm-line); font-size:12px; color:var(--adm-muted); display:grid; gap:5px }
.summary div:last-child { border:0 }
b { color:var(--adm-text); font-size:20px; overflow-wrap:anywhere; line-height:1.5 }
small, p, th { color:var(--adm-muted); font-size:12px }
.ok { color:var(--good) }
.warn { color:var(--warning) }
.scroll { overflow:auto }
table { text-align:start; border-collapse:collapse; width:100%; white-space:nowrap }
th,td { text-align:left; border-top:1px solid var(--adm-line); padding:15px 16px }
th { padding-block:10px; font-weight:500 }
th,.badge { background:color-mix(in srgb,var(--adm-muted) 7%,transparent) }
td small { margin-left:7px }
td button,.chosen { color:var(--adm-accent) }
.selected { background:color-mix(in srgb,var(--adm-accent) 6%,transparent) }
.badge { font-size:12px; padding:4px 8px; border-radius:5px }
.chosen { font-weight:600; background:var(--adm-selected) }
p { padding:14px 18px; border-top:1px solid var(--adm-line); line-height:1.8 }
@container (max-width: 800px) { .summary { grid-template-columns:repeat(2,minmax(0,1fr)) } .summary div { padding:0 12px } b { font-size:16px } }
</style>
