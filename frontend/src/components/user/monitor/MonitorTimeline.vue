<template>
  <div class="monitor-timeline" :class="{ compact }" @mouseleave="hideTooltip">
    <div v-if="!compact && !maintenance && series.length" class="latencies">
      <div class="scale" aria-hidden="true">
        <span v-for="tick in [4, 3, 2, 1, 0]" :key="tick" :style="{ top: (4 - tick) * 25 + '%' }">
          {{ axisLabel(tick) }}
        </span>
      </div>
      <div class="plot" @pointermove="inspect" @pointerdown="inspect" @pointerleave="leavePlot">
        <svg viewBox="0 0 1000 180" preserveAspectRatio="none" aria-hidden="true">
          <defs>
            <linearGradient v-for="line in series" :id="uid + line.key" :key="line.key" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0" :stop-color="line.color" stop-opacity=".23" />
              <stop offset="1" :stop-color="line.color" stop-opacity=".01" />
            </linearGradient>
          </defs>
          <path v-for="tick in [0, 45, 90, 135, 180]" :key="tick" :d="'M0 ' + tick + 'h1000'" stroke="#2a3141" stroke-dasharray="4 5" vector-effect="non-scaling-stroke" />
          <g v-for="line in series" :key="line.key">
            <template v-for="segment in line.segments" :key="segment.x">
              <path :d="segment.area" :fill="`url(#${uid}${line.key})`" />
              <path :d="segment.path" :stroke="line.color" stroke-width="2" fill="none" stroke-linejoin="round" stroke-linecap="round" vector-effect="non-scaling-stroke" />
            </template>
          </g>
        </svg>
        <span v-if="active" class="cursor" :style="{ left: cursor + '%' }" />
        <template v-for="line in series" :key="line.key">
          <span v-for="dot in line.dots" :key="dot.x" class="dot"
            :style="{ left: dot.x / 10 + '%', bottom: (180 - dot.y) / 1.8 + '%', color: line.color }" />
        </template>
        <div class="time-scale">
          <time v-for="tick in timeLabels" :key="tick.checkedAt + tick.index">{{ tick.label }}</time>
        </div>
      </div>
    </div>
    <div v-if="!compact" class="monitor-timeline__meta">
      <span>{{ displayBars.length ? `最近 ${displayBars.length} 次检测` : '检测记录' }}</span>
      <span v-if="latestCheckedAt">
        {{ t('monitorCommon.updatedAt', { time: formatTime(latestCheckedAt) }) }}
      </span>
      <span v-else-if="countdownSeconds > 0">{{ t('monitorCommon.nextUpdateIn', { n: countdownSeconds }) }}</span>
    </div>
    <div v-if="maintenance" class="monitor-timeline__maintenance">{{ t('monitorCommon.maintenancePaused') }}</div>
    <div
      v-else-if="displayBars.length > 0" class="monitor-timeline__bars"
      ref="barsElement" :style="barsStyle" tabindex="0" role="slider" aria-label="查看各次检测记录"
      :aria-valuemin="1" :aria-valuemax="displayBars.length" :aria-valuenow="activeIndex + 1"
      :aria-valuetext="displayBars[activeIndex]?.title" @focus="hovered = activeIndex"
      @keydown.left.prevent="hovered = Math.max(0, activeIndex - 1)"
      @keydown.right.prevent="hovered = Math.min(displayBars.length - 1, activeIndex + 1)"
      @keydown.home.prevent="hovered = 0" @keydown.end.prevent="hovered = displayBars.length - 1"
      @keydown.esc="hideTooltip" @blur="hideTooltip" @mouseleave="hideTooltip"
    >
      <div v-for="(bar, idx) in displayBars" :key="idx"
        class="monitor-timeline__bar" :class="[bar.colorClass, { inspected: hovered === idx }]"
        :style="{ height: bar.heightPct + '%' }" :aria-label="bar.title" role="img"
        @mouseenter="hovered = idx" @pointerdown="hovered = idx" @click="hovered = idx"
      />
    </div>
    <div v-else class="monitor-timeline__empty">{{ t('monitorCommon.noProbeResults') }}</div>
    <div v-if="active" class="monitor-timeline__tooltip" :class="{ 'has-plot': !compact && series.length, below }" role="tooltip"
      :style="{ left: `clamp(min(50%, 104px), ${cursor}%, max(50%, 100% - 104px))` }">
      <strong>{{ formatTime(active.checkedAt) }} · {{ active.label }}</strong>
      <div v-for="line in lines" :key="line.key">
        <i :style="{background:line.color}" />{{ line.name }} <b>{{ duration(active[line.key]) }}</b>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MonitorTimelinePoint } from '@/api/channelMonitor'
import { probeLabels, probeLatency, probeState } from './probeStatus'

const props = withDefaults(defineProps<{
  buckets?: MonitorTimelinePoint[]
  countdownSeconds: number
  length?: number
  compact?: boolean
  maintenance?: boolean
}>(), {
  buckets: () => [],
  length: 60,
  maintenance: false,
})

const { t } = useI18n()
const dateFormat = new Intl.DateTimeFormat('zh-CN', {
  month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false,
})
const formatTime = (iso: string) => dateFormat.format(new Date(iso))
const hovered = ref<number | null>(null)
const barsElement = ref<HTMLElement>()
const below = ref(false)
watch(hovered, (index, previous) => {
  // Leave room for the sticky column headings when inspecting the top rows.
  if (props.compact && index != null && previous == null && barsElement.value) {
    below.value = barsElement.value.getBoundingClientRect().top < 154
  }
})
const uid = 'probe-' + useId()
watch(() => props.buckets, () => hideTooltip())

interface Bar {
  colorClass: string
  heightPct: number
  title: string
  checkedAt: string
  label: string
  response: number | null
  ping: number | null
}

// Each bar is one real probe result. Height and colour encode its health.
const STATUS_HEIGHT: Record<string, number> = {
  operational: 100,
  degraded: 65,
  failed: 35,
  error: 35,
  unknown: 30,
}

const STATUS_COLOR: Record<string, string> = {
  operational: 'monitor-timeline__bar--ok',
  degraded: 'monitor-timeline__bar--warn',
  failed: 'monitor-timeline__bar--bad',
  error: 'monitor-timeline__bar--bad',
  unknown: 'monitor-timeline__bar--unknown',
}

const displayBars = computed<Bar[]>(() => {
  const bucketCount = Math.max(1, props.length)
  return [...(props.buckets ?? [])]
    .map(point => ({ point, checkedAt: Date.parse(point.checked_at) }))
    .filter(({ checkedAt }) => !Number.isNaN(checkedAt))
    .sort((a, b) => a.checkedAt - b.checkedAt)
    .slice(-bucketCount)
    .map(({ point }) => {
      const status = point.status as keyof typeof STATUS_HEIGHT
      const colorClass = STATUS_COLOR[status] ?? STATUS_COLOR.unknown
      const heightPct = STATUS_HEIGHT[status] ?? STATUS_HEIGHT.unknown
      const { value, unit } = probeLatency(point.latency_ms)
      const latency = unit ? ` · ${value} ${unit}` : ''
      const label = probeLabels[probeState(point.status)]
      return {
        colorClass,
        heightPct,
        title: `${formatTime(point.checked_at)} · ${label}${latency}`,
        checkedAt: point.checked_at,
        label,
        response: point.latency_ms,
        ping: point.ping_latency_ms,
      }
    })
})

const latestCheckedAt = computed(() => displayBars.value.at(-1)?.checkedAt ?? '')
const barsStyle = computed(() => ({
  gridTemplateColumns: `repeat(${displayBars.value.length}, minmax(0, ${props.compact && displayBars.value.length < props.length ? '9px' : '1fr'}))`,
  gap: props.compact ? 'clamp(1px, .85cqi, 3px)' : displayBars.value.length > 36 ? 'min(.32cqi, 4px)' : '4px',
}))

const lines = [
  { name:'模型响应', key:'response', color:'#7bb2ff' },
  { name:'网络延迟', key:'ping', color:'#b097ff' },
] as const
const active = computed(() => hovered.value == null ? null : displayBars.value[hovered.value])
const activeIndex = computed(() => active.value ? hovered.value! : displayBars.value.length - 1)
const cursor = computed(() => (activeIndex.value + .5) * 100 / displayBars.value.length)
function duration(value: number | null) {
  const d = probeLatency(value)
  return d.unit ? d.value + ' ' + d.unit : d.value
}
function hideTooltip() { hovered.value = null }
function leavePlot(event: PointerEvent) {
  if (event.pointerType !== 'touch') hideTooltip()
}
function inspect(event: PointerEvent) {
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
  hovered.value = Math.max(0, Math.min(displayBars.value.length - 1, Math.floor((event.clientX - rect.left) / rect.width * displayBars.value.length)))
}
const timeLabels = computed(() => {
  const bars = displayBars.value
  const n = Math.min(5, bars.length)
  if (!n) return []
  const multiDay = formatTime(bars[0].checkedAt).slice(0,5) !== formatTime(bars.at(-1)!.checkedAt).slice(0,5)
  return Array.from({length:n}, (_, i) => {
    const index = Math.round(i * (bars.length - 1) / Math.max(1,n - 1))
    const {checkedAt} = bars[index]
    const stamp = formatTime(checkedAt)
    return { checkedAt, index, label:multiDay ? stamp.slice(0,5) : stamp.slice(-8,-3) }
  })
})
function hasValue(v: number | null): v is number {
  return v != null && Number.isFinite(v) && v >= 0
}

const maxMs = computed(() => {
  const max = Math.max(1, ...displayBars.value.flatMap(bar => [bar.response,bar.ping].filter(hasValue)))
  const magnitude = 10 ** Math.floor(Math.log10(max / 4))
  return Math.ceil(max / 4 / magnitude) * magnitude * 4
})
function axisLabel(tick: number) {
  const ms = tick * maxMs.value / 4
  return ms === 0 ? '0' : maxMs.value >= 1000 ? ms / 1000 + 's' : Number(ms.toFixed(2)) + 'ms'
}
type Point = { x:number; y:number }
// Keep each point aligned to the corresponding check below, and break the line at missing measurements.
const plots = computed(() => lines.map(line => {
  const runs: Point[][] = []
  const values: (Point | null)[] = []
  let run: Point[] = []
  displayBars.value.forEach((bar, index) => {
    const ms = bar[line.key]
    if (!hasValue(ms)) {
      values.push(null)
      run = []
      return
    }
    if (!run.length) runs.push(run)
    const point = { x:(index + .5) * 1000 / displayBars.value.length, y:180 * (1 - ms / maxMs.value) }
    values.push(point)
    run.push(point)
  })
  const segments = runs.map(points => {
    const path = 'M' + points.map(p => p.x + ' ' + p.y).join(' L')
    return { path, x:points[0].x, area:path + ' V180 H' + points[0].x + ' Z' }
  })
  return { ...line, segments, values, singles:runs.filter(run => run.length === 1).flat() }
}).filter(line => line.segments.length))
const series = computed(() => plots.value.map(line => {
  const current = line.values[activeIndex.value]
  const dots = current && !line.singles.includes(current) ? [...line.singles,current] : line.singles
  return { ...line, dots }
}))
</script>

<style scoped>
.monitor-timeline { position:relative; width:100%; font-variant-numeric:tabular-nums }
.latencies { display:grid; grid-template-columns:48px minmax(0,1fr); padding:14px 0 40px; color:var(--ui-quiet,#8896ae); font-size:11px }
.plot,.scale { position:relative; height:clamp(116px,15cqi,184px) }
.plot { cursor:crosshair; touch-action:pan-y }
.scale span { position:absolute; left:0; transform:translateY(-50%) }
.plot svg { width:100%; height:100%; overflow:visible }
.time-scale { display:flex; justify-content:space-between; margin-top:9px }
.time-scale time:only-child { margin:auto }
.dot { position:absolute; transform:translate(-50%,50%); border:2px solid var(--ui-surface,#121a27); border-radius:50%; background:currentColor; width:10px; height:10px; box-shadow:0 0 10px currentColor; pointer-events:none }
.cursor { position:absolute; inset-block:0; border-left:1px dashed #a9c3ef99; pointer-events:none }
.monitor-timeline__meta { display:flex; flex-wrap:wrap; justify-content:space-between; gap:4px; margin:12px 0 8px; color:var(--soft); font-size:12px }
.monitor-timeline__bars { display:grid; height:16px; align-items:end; border-radius:3px }
.monitor-timeline__bar { border-radius:3px; cursor:crosshair; min-height:6px }
.monitor-timeline__bar.inspected { filter:brightness(1.3); outline:1px solid currentColor }
.monitor-timeline__bar--ok { background:#3dc29e }
.monitor-timeline__bar--warn { background:#ffca79 }
.monitor-timeline__bar--bad { background:#ff889e }
.monitor-timeline__bar--unknown { background:#8898b4 }
.monitor-timeline__empty,.monitor-timeline__maintenance { padding:16px; text-align:center; border:1px dashed var(--ui-line-light,#30384b); border-radius:10px; font-size:13px; color:var(--soft) }
.monitor-timeline__tooltip { position:absolute; z-index:2; bottom:44px; width:min(208px,100%); transform:translateX(-50%); background:var(--ui-surface,#1b2333f7); border:1px solid var(--ui-stroke,#37445b); box-shadow:0 8px 32px var(--ui-shadow,#0004); border-radius:12px; color:var(--ui-ink-light,#eaf2ff); pointer-events:none; font-size:12px; padding:12px }
.monitor-timeline__tooltip div { display:flex; align-items:center; gap:7px; margin-top:6px; color:var(--soft) }
.monitor-timeline__tooltip.has-plot { bottom:98px }
.monitor-timeline__tooltip b { margin-left:auto; color:var(--ui-ink-light,#f6f9ff); font-weight:500 }
.monitor-timeline__tooltip i { width:7px; height:7px; border-radius:2px }
@container channel (max-width:480px) {
  .latencies { grid-template-columns:38px 1fr; padding-bottom:32px }
  .time-scale time:nth-child(even):not(:last-child) { display:none }
  .monitor-timeline__meta { font-size:11px }
  .monitor-timeline__bar { border-radius:1.5px }
}
.compact .monitor-timeline__bars { height:16px; justify-content:end }
@container board (max-width: 660px) {
  .compact .monitor-timeline__bars { height:11px }
}
.compact .monitor-timeline__bar { border-radius:1.5px; min-height:7px }
.compact .monitor-timeline__bar--ok { background:#3eb38e }
.compact .monitor-timeline__bar--bad { background:#f47880 }
.compact .monitor-timeline__tooltip { bottom:24px; padding:9px; font-size:11px; border-radius:6px; width:180px }
.compact .monitor-timeline__tooltip.below { top:24px; bottom:auto }
.compact .monitor-timeline__empty,.compact .monitor-timeline__maintenance { font-size:12px; color:var(--ui-quiet,#8794aa); border:0; padding:0 }
</style>
