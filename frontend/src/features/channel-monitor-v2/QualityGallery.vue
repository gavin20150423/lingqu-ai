<template>
  <slot name="reading" :view="view" />
  <button v-if="latest" type="button" class="gallery-trigger" :class="{ compact:admin }"
          aria-haspopup="dialog" :aria-label="action + ' · ' + result.model" @click="view(latest)">
    <img v-if="thumbnail && thumbnailImage" :key="latest.checked_at" :src="thumbnailImage" width="48" height="32" alt=""
         :data-preview="latest.preview_id" @error="broken" />
    <Icon v-else :name="latest.task ? 'play' : 'image'" size="sm" />
    {{ action }}
  </button>
  <BaseDialog v-if="visited" :show="!!active" title="鹈鹕骑车 · 巡检作品" width="wide"
              close-on-click-outside @close="selected = ''">
    <div v-if="active" class="gallery" @keydown.left.prevent="step(-1)" @keydown.right.prevent="step(1)">
      <div class="caption">
        <div class="identity">
          <strong>{{ result.model }}</strong>
          <span>{{ displayWorkspaceName(result.group_name) || '#' + result.group_id }}</span>
          <span v-if="examples" class="demo">示例动画 · 非模型实测</span>
          <div v-if="active.has_frames && active.preview_id" class="modes" role="group" aria-label="切换作品视图">
            <button type="button" :aria-pressed="!showFrames" @click="showFrames = false">原动画</button>
            <button type="button" :aria-pressed="showFrames" @click="showFrames = true">评审六帧</button>
          </div>
        </div>
        <span v-if="active.task !== visionTask">{{ active.task ? '历史 HTML 动画' : '旧版作品' }} · 结构评分</span>
        <span v-else-if="!sameScale(active, result)">此前的评审配置 · 未计入当前基线</span>
        <span v-else-if="result.baseline != null">当前基线 {{ result.baseline }}</span>
        <span v-else-if="active.status === 'baseline'">正在积累基线</span>
      </div>
      <div v-if="showFrames && active.has_frames" class="frame-view" :aria-busy="!sheet && !sheetFailed">
        <img v-if="sheet" :src="sheet" alt="按时间顺序排列的六帧评审画面" />
        <button v-else-if="sheetFailed" type="button" @click="sheetRetry++">加载失败，点击重试</button>
        <span v-else role="status">正在加载评审画面…</span>
      </div>
      <div v-else class="work" :class="{ reviewed:hasReview }">
      <figure :aria-busy="loading">
        <QualityAnimation v-if="picture && typeof picture !== 'string'" :key="active.checked_at"
                          :source="picture.html" :motion="active.motion" />
        <img v-else-if="picture && typeof picture === 'string'" :key="active.checked_at" :src="picture"
             :alt="(examples ? '示例插画' : result.model + ' 的巡检绘图') + ' · ' + timestamp(active.checked_at)"
             :data-preview="active.preview_id" @error="broken" />
        <div v-else class="placeholder" role="status">
          <Icon name="image" size="lg" />
          <span v-if="loading">正在加载绘图…</span>
          <template v-else-if="failed">
            <span>绘图加载失败，记录可能已更新或不可访问。</span>
            <button type="button" @click="retry++">重试</button>
          </template>
          <span v-else-if="active.status === 'failed'">本次请求失败，没有生成绘图。</span>
          <span v-else-if="active.status === 'invalid'">输出被截断或未通过格式检查，无法展示。</span>
          <span v-else>这次巡检没有留存绘图。</span>
        </div>
      </figure>
      <aside v-if="hasReview" aria-label="视觉评审依据">
        <div class="review-head">
          <strong>评审依据</strong>
          <span v-if="active.reviews">{{ active.reviews }} 次评审</span>
        </div>
        <p v-if="active.summary">{{ active.summary }}</p>
        <div v-if="active.checks?.length" class="checks vision">
          <div v-for="check in active.checks" :key="check.label">
            <span>{{ check.label }}</span>
            <strong :data-state="check.earned < check.max ? 'watch' : 'normal'">{{ check.earned }} / {{ check.max }}</strong>
            <p v-if="check.reason">{{ check.reason }}</p>
          </div>
        </div>
      </aside>
      </div>
      <div class="caption">
        <div class="selection" aria-live="polite">
          <b>{{ score(active) }}</b>
          <span :data-state="active.status">{{ stateLabels[active.status] }}</span>
          <span v-if="active.moving != null">{{ active.moving ? '检测到画面变化' : '采样画面无明显变化' }}</span>
          <time :datetime="active.checked_at">{{ timestamp(active.checked_at) }}</time>
        </div>
        <nav aria-label="切换巡检记录">
          <button type="button" :disabled="index <= 0" aria-label="上一次" @click="step(-1)"><Icon name="chevronLeft" size="sm" /></button>
          <span>{{ index + 1 }} / {{ history.length }}</span>
          <button type="button" :disabled="index >= history.length - 1" aria-label="下一次" @click="step(1)"><Icon name="chevronRight" size="sm" /></button>
        </nav>
      </div>
      <p v-if="statusExplanation" class="state-note">{{ statusExplanation }}</p>
      <div class="timeline" role="group" aria-label="选择巡检绘图，从早到晚">
        <button v-for="sample in history" :key="sample.checked_at" type="button"
                :title="label(sample)" :aria-label="label(sample)" :aria-pressed="sample === active"
                :class="{ previous: !sameScale(sample, result) }" :data-state="sample.status" @click="view(sample)">
          <span class="track"><i :style="{ height:sameScale(sample, result) ? Math.max(sample.score ?? 0, 5) + '%' : '4px' }" /></span>
          {{ sample.score ?? '—' }}
        </button>
      </div>
      <div class="caption legend"><span>较早</span><span>{{ hasEarlier ? '灰色虚线框为旧评分版本' : '选择记录查看作品' }}</span><span>最新</span></div>
      <div v-if="admin && active.task !== visionTask && active.checks?.length" class="checks">
        <div v-for="check in active.checks" :key="check.label">
          <span>{{ check.label }}</span>
          <strong :data-state="check.earned < check.max ? 'watch' : 'normal'">{{ check.earned }} / {{ check.max }}</strong>
        </div>
      </div>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { qualityPreview, qualityFrames, type QualityResult, type QualitySample } from '@/api/monitorQuality'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { displayWorkspaceName } from '@/components/studio/preview'
import { ratingLabel, sameScale, stateLabels, visionTask } from './qualityFormat'
import QualityAnimation from './QualityAnimation.vue'

const props = defineProps<{
  result: QualityResult
  admin?: boolean
  thumbnail?: boolean
  examples?: boolean
  pictures?: Record<string, string>
}>()
const history = computed(() => (props.result.history || []).slice(0, 12).reverse())
const latest = computed(() => history.value[history.value.length - 1])
const action = computed(() => props.examples || latest.value?.task ? '查看作品' : '查看绘图')
const visited = ref(false)
const selected = ref('')
const index = computed(() => history.value.findIndex(item => item.checked_at === selected.value))
const active = computed<QualitySample | undefined>(() => history.value[index.value])
const hasEarlier = computed(() => history.value.some(item => !sameScale(item, props.result)))
const hasReview = computed(() => active.value?.task === visionTask &&
  !!(active.value.summary || active.value.checks?.length))
const statusExplanation = computed(() => {
  switch (active.value?.status) {
    case 'unscored': return '本次仅生成作品，未启用视觉评审。'
    case 'render_failed': return '评审画面未能渲染，本次不计分。可查看留存的原作品。'
    case 'judge_failed': return '视觉评审未完成，本次不计分，不影响基线。'
    default: return ''
  }
})
const formatter = new Intl.DateTimeFormat('zh-CN', { dateStyle:'medium', timeStyle:'medium', hourCycle:'h23' })
function timestamp(time: string) {
  return Number.isFinite(Date.parse(time)) ? formatter.format(new Date(time)) : '—'
}
function score(sample: QualitySample) {
  return sample.score == null ? '未评分' : ratingLabel(sample) + ' ' + sample.score + ' 分'
}
function label(sample: QualitySample) {
  return [timestamp(sample.checked_at), score(sample), stateLabels[sample.status]].join(' · ')
}
function view(sample: QualitySample) {
  visited.value = true
  selected.value = sample.checked_at
}
function step(delta: number) {
  const sample = history.value[index.value + delta]
  if (sample) view(sample)
}

// Bound the cache to this row and its current history. Never reuse a private image
// after switching models, groups or portals, even if the preview ID is repeated.
const cache = ref(new Map<string, string | { html:string }>())
const loading = ref(false)
const failed = ref(false)
const retry = ref(0)
const scope = computed(() => JSON.stringify([props.admin, props.examples, props.result.group_id, props.result.model]))
const showFrames = ref(false)
const sheet = ref('')
const sheetFailed = ref(false)
const sheetRetry = ref(0)
watch([scope, selected], () => { showFrames.value = false })
watch([scope, selected, showFrames, sheetRetry], async ([,, frames], _, onCleanup) => {
  sheet.value = ''
  sheetFailed.value = false
  if (!frames || !active.value?.has_frames || !active.value.preview_id || props.examples) return
  const request = new AbortController()
  onCleanup(() => request.abort())
  try {
    const png = await qualityFrames(props.result.group_id, props.result.model, active.value.preview_id, !!props.admin, request.signal)
    if (!request.signal.aborted) sheet.value = png
  } catch {
    if (!request.signal.aborted) sheetFailed.value = true
  }
})
// HTML is opened only on demand, never executed in a thumbnail.
const target = computed(() => (active.value || (props.thumbnail && latest.value?.task !== 'pelican-html-v1' ? latest.value : undefined))?.preview_id)
function image(sample?: QualitySample) {
  const id = sample?.preview_id
  if (!id) return
  return props.examples ? props.pictures?.[id] : cache.value.get(id)
}
const thumbnailImage = computed(() => {
  const item = image(latest.value)
  return typeof item === 'string' ? item : undefined
})
const picture = computed(() => image(active.value))
function broken(event: Event) {
  const id = (event.currentTarget as HTMLImageElement).dataset.preview
  if (!id) return
  cache.value.delete(id)
  if (id === target.value) failed.value = true
}
watch(scope, () => {
  selected.value = ''
  cache.value.clear()
})
watch(history, records => {
  const retained = new Set(records.map(item => item.preview_id))
  for (const id of cache.value.keys()) if (!retained.has(id)) cache.value.delete(id)
  if (!active.value) selected.value = ''
})
watch([scope, target, retry], async ([, id], _, onCleanup) => {
  failed.value = false
  loading.value = false
  if (!id || props.examples || cache.value.has(id)) return
  const request = new AbortController()
  onCleanup(() => request.abort())
  loading.value = true
  try {
    const src = await qualityPreview(props.result.group_id, props.result.model, id, !!props.admin, request.signal)
    if (request.signal.aborted) return
    if (typeof src === 'object' || src.startsWith('data:image/svg+xml;base64,')) cache.value.set(id, src)
    else failed.value = true
  } catch {
    if (!request.signal.aborted) failed.value = true
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}, { immediate:true })
</script>

<style scoped>
.gallery-trigger {
  color:var(--adm-accent,var(--accent)); justify-self:end; display:inline-flex; gap:7px; align-items:center;
  white-space:nowrap; font-size:12px; min-height:32px;
}
.gallery-trigger:hover { text-decoration:underline }
.gallery-trigger img { display:block; border-radius:5px; background:#fff; object-fit:contain; height:32px; width:48px }
.gallery-trigger.compact { gap:4px; min-height:24px }
.gallery {
  --text:#182438; --muted:#586d87; --line:#dce4f0; --tile:#f3f6fa; --blue:#285cca;
  --green:#0c806b; --amber:#a2550b; --red:#b92c47;
  color:var(--muted); display:grid; grid-template-columns:minmax(0,1fr); gap:12px; font-size:13px;
  font-variant-numeric:tabular-nums;
}
.dark .gallery {
  --text:#ecf1fb; --muted:#abb8ce; --line:#333c4e; --tile:#1c2432; --blue:#9bbcff;
  --green:#65d6ad; --amber:#ffc071; --red:#ff889d;
}
.caption,.identity,.selection,nav,.checks > div,.review-head { display:flex; align-items:center; gap:8px; flex-wrap:wrap }
.caption,.checks > div,.review-head { justify-content:space-between }
.identity { min-width:0; overflow-wrap:anywhere }
.modes { display:flex; gap:2px; background:var(--tile); border-radius:8px; padding:3px }
.modes button { border-radius:6px; padding:4px 10px; font-size:12px }
.modes [aria-pressed=true] { background:var(--line); color:var(--text); font-weight:600 }
.frame-view { display:grid; place-items:center; min-height:175px; border-radius:10px; overflow:hidden; background:var(--tile) }
.frame-view img { width:100%; max-height:54vh; object-fit:contain }
.frame-view button { color:var(--blue) }
strong,b { font-size:14px; color:var(--text); font-weight:600 }
.demo { font-size:12px; color:var(--amber) }
figure,.placeholder { display:grid; place-items:center }
figure { grid-template:minmax(0,1fr)/minmax(0,1fr); height:clamp(195px,44vh,400px); border-radius:12px; background:var(--tile); overflow:hidden }
figure img { display:block; width:100%; height:100%; min-height:0; object-fit:contain; background:#fff }
.work { --height:clamp(235px,48vh,440px) }
.reviewed { display:grid; gap:16px; grid-template-columns:minmax(0,1.65fr) minmax(260px,1fr) }
.reviewed figure { height:var(--height) }
aside { overflow:auto; max-height:var(--height); padding:4px 10px 4px 0; font-size:12px; line-height:1.55; overflow-wrap:anywhere }
.review-head { margin-bottom:6px }
.state-note { font-size:12px }
.placeholder { gap:10px; padding:16px; text-align:center }
.placeholder button { color:var(--blue) }
[data-state=normal] { color:var(--green) }
[data-state=watch], [data-state=invalid] { color:var(--amber) }
:is([data-state=decline],[data-state=failed],[data-state=render_failed],[data-state=judge_failed]) { color:var(--red) }
.selection b { font-size:18px }
nav { gap:10px; font-size:12px }
nav button,.timeline button { border:1px solid var(--line); border-radius:8px }
nav button { display:grid; width:32px; height:32px; place-items:center; color:var(--text) }
nav button:disabled { opacity:.36; cursor:default }
nav button:enabled:hover,.timeline button:is(:hover,[aria-pressed=true]) { background:var(--tile); border-color:var(--blue) }
.timeline { display:flex; gap:5px }
.timeline button { flex:1; max-width:84px; font-size:12px; min-width:0; padding:7px 0 4px; font-weight:550 }
.timeline button.previous { border-style:dashed; color:var(--muted) }
.timeline button[aria-pressed=true] { box-shadow:inset 0 0 0 1px var(--blue) }
.track { display:flex; align-items:end; height:28px; margin:0 auto 3px; max-width:24px; width:65% }
.track i { width:100%; background:currentColor; border-radius:3px; opacity:.5 }
[aria-pressed=true] i { opacity:1 }
.legend { font-size:11px; margin-top:-6px }
.checks { border-top:1px solid var(--line); padding-top:10px; display:grid; gap:5px 24px; grid-template-columns:repeat(auto-fit,minmax(182px,1fr)) }
.checks,.checks strong { font-size:12px }
.checks.vision { margin-top:10px; gap:10px; grid-template-columns:1fr }
.checks.vision > div { gap:3px; color:var(--text) }
.checks p { width:100%; color:var(--muted) }
@media(max-width:760px) {
  .reviewed { grid-template-columns:minmax(0,1fr); gap:6px }
  .reviewed figure { height:min(60vw,34vh) }
  aside { max-height:185px; padding-right:4px }
}
@media(max-width:640px) {
  .timeline { display:grid; grid-template-columns:repeat(6,1fr) }
  .gallery { font-size:12px; gap:10px }
  figure { height:min(60vw,34vh) }
  nav { margin-left:auto }
  .track { height:20px }
}
</style>
