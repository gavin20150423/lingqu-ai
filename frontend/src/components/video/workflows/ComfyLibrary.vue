<template>
  <div class="comfy">
    <form class="importer" @submit.prevent="load()">
      <button type="button" class="browse" @click="browse">
        <Icon name="arrowLeft" size="sm" />返回案例库
      </button>
      <div class="address">
        <Icon name="link" size="sm" />
        <input
          v-model="url"
          :disabled="!!busy"
          type="url"
          autocomplete="off"
          maxlength="2048"
          aria-label="GitHub 工作流地址"
          placeholder="粘贴 GitHub 上的 ComfyUI 工作流 JSON 链接"
        />
        <button v-if="url && !busy" type="button" aria-label="清空地址" @click="url = ''">
          <Icon name="x" size="sm" />
        </button>
      </div>
      <button v-if="busy" type="button" class="button" @click="cancel">取消读取</button>
      <button v-else class="button" type="submit" :disabled="!url.trim()">
        <Icon name="globe" size="sm" />读取链接
      </button>
      <input ref="picker" hidden type="file" accept=".json,application/json" @change="pick" />
      <button type="button" class="button light" :disabled="!!busy" @click="picker?.click()">
        <Icon name="upload" size="sm" />导入 JSON
      </button>
    </form>

    <p v-if="busy" class="message" role="status"><Icon name="refresh" size="sm" class="spin" />{{ busy }}</p>
    <p v-if="error" class="message issue" role="alert">
      {{ error }}<button aria-label="关闭提示" @click="error = ''"><Icon name="x" size="sm" /></button>
    </p>
    <div v-if="offered && !busy" class="offer" role="status">
      <span>{{ dirty ? '已保留当前编辑。' : '' }}可读取《{{ offered.title }}》的原始节点。</span>
      <button type="button" class="button" @click="load(undefined, offered)">
        <Icon name="refresh" size="sm" />读取案例
      </button>
      <a :href="offered.json" target="_blank" rel="noopener noreferrer">
        GitHub JSON <Icon name="externalLink" size="xs" />
      </a>
    </div>
    <p v-else-if="!busy && !flow" class="help">
      从案例库选择作品，或导入 ComfyUI 画布、API 工作流和已保存的参数文件。JSON 在浏览器中解析，最大 2 MB。
    </p>

    <div v-if="flow" class="panels">
      <section>
        <header>
          <div class="title">
            <span class="dot" /><b :title="title">{{ title }}</b>
          </div>
          <a v-if="origin" :href="origin" target="_blank" rel="noopener noreferrer"
            >GitHub JSON <Icon name="externalLink" size="xs"
          /></a>
          <small v-else>本地文件</small>
        </header>
        <div v-if="selected" class="credits">
          <div class="author">
            <b>作者 · {{ selected.author }}</b>
            <span>{{ selected.model }} · {{ selected.category }}</span>
            <button type="button" class="screen" @click="emit('remix',selected)"><Icon name="sparkles" size="xs"/>做同款</button>
            <button type="button" class="screen" :aria-expanded="showFilm" @click="showFilm = !showFilm">
              <Icon :name="showFilm ? 'x' : 'play'" size="xs" />{{ showFilm ? '收起原片' : '查看原片' }}
            </button>
          </div>
          <div v-if="showFilm" class="film">
            <PublishedFilm :key="selected.video" :item="selected" player :active="visible"/>
            <a :href="selected.video" target="_blank" rel="noopener noreferrer">
              打开原片文件 <Icon name="externalLink" size="xs" />
            </a>
          </div>
          <div v-if="selected.inputs.length" class="inputs">
            <span>输入素材</span>
            <a
              v-for="input in selected.inputs"
              :key="input.url"
              :href="input.url"
              target="_blank"
              rel="noopener noreferrer"
            >
              {{ input.name }} <Icon name="externalLink" size="xs" />
            </a>
          </div>
        </div>
        <p v-if="!source" class="compatibility">
          已恢复提示词与镜头参数。查看节点图需要导入原始工作流 JSON。
        </p>
        <template v-else>
          <div class="map">
            <NodeMap :key="revision" ref="map" :nodes="nodes" :selected="nodeId" @select="nodeId = $event" />
          </div>
          <div class="node-info">
            <select v-model="nodeId" aria-label="定位工作流节点" @change="focusNode">
              <option v-for="node in flow.nodes" :key="node.id" :value="node.id">
                #{{ node.id }} · {{ node.title }}
              </option>
            </select>
            <span v-if="active">{{ active.type }} · {{ active.inputs.length }} 个输入</span>
          </div>
        </template>
        <div class="facts">
          <div>
            <small>节点画面尺寸</small
            ><b>{{ flow.width && flow.height ? flow.width + ' × ' + flow.height : '未指定' }}</b>
          </div>
          <div>
            <small>节点长度 / 帧率</small><b>{{ flow.frames ?? '—' }} 帧 · {{ flow.fps ?? '—' }} fps</b>
          </div>
          <div>
            <small>采样步数</small><b>{{ flow.steps ?? '未指定' }}</b>
          </div>
          <div>
            <small>种子</small><b :title="flow.seed">{{ flow.seed ?? '未指定' }}</b>
          </div>
        </div>
        <div v-if="source" class="compatibility">
          <p v-if="flow.model" class="model">原模型 · {{ flow.model }}</p>
          <p v-for="warning in flow.warnings" :key="warning">{{ warning }}</p>
          <details v-if="flow.unsupported.length">
            <summary>未映射到生成面板的节点类型（{{ flow.unsupported.length }}）</summary>
            <div>
              <code v-for="type in flow.unsupported" :key="type">{{ type }}</code>
            </div>
          </details>
        </div>
      </section>

      <section class="params">
        <header>
          <b>镜头参数</b><span class="pill">{{ labels[flow.mode] }}</span>
          <small v-if="dirty">已编辑</small>
        </header>
        <div class="body">
          <details v-if="selected && flow.excerpts?.length" class="source-text" :open="!flow.prompt">
            <summary>原节点文本 · {{flow.excerpts.length}} 条</summary>
            <p class="help">部分节点负责写脚本或生成参考图。请按用途选取片段。</p>
            <article v-for="(part,i) of flow.excerpts" :key="i">
              <button type="button" @click="nodeId=part.id;focusNode()">#{{part.id}} · {{part.label}}</button>
              <p>{{part.value}}</p>
              <div class="part-controls">
                <button type="button" class="button" @click="positive=part.value">用于镜头描述</button>
                <button type="button" class="button" @click="emit('saveText',part.value,selected.id)">存为技巧</button>
              </div>
            </article>
          </details>
          <div class="field">
            <label for="comfy-pos">{{flow.prompt?'正向提示词':'镜头描述（需补充）'}}</label>
            <button v-if="positive.trim()" type="button" @click="emit('saveText',positive,selected?.id)">存为技巧</button>
            <small v-else>{{ positive.length }} / 12,000</small>
          </div>
          <textarea
            id="comfy-pos"
            v-model="positive"
            :disabled="!!busy"
            maxlength="12000"
            rows="5"
            placeholder="描述主体、动作和运镜…"
          />
          <div class="field"><label for="comfy-neg">负向提示词</label><small>仅用于原工作流</small></div>
          <textarea
            id="comfy-neg"
            v-model="negative"
            :disabled="!!busy"
            maxlength="12000"
            rows="2"
            placeholder="原工作流中需有可编辑的负向提示词节点"
          />
          <div class="settings">
            <label
              >套用画幅<select v-model="ratio" :disabled="!!busy">
                <option v-for="item in ratios" :key="item">{{ item }}</option>
              </select></label
            >
            <label
              >镜头时长（秒）<input
                v-model.number="seconds"
                :disabled="!!busy"
                type="number"
                min="1"
                max="30"
                step="1"
            /></label>
          </div>
          <p v-if="conversion.note" class="help">{{ conversion.note }}</p>
          <p v-if="!validDuration" class="warning" role="alert">请填写 1 至 30 之间的整数秒数。</p>
          <p v-if="requirements" class="assets"><Icon name="image" size="sm" />{{ requirements }}</p>
          <button class="use" :disabled="!!busy || !positive.trim() || !validDuration" @click="use(false)">
            创建单镜头工作流<Icon name="arrowRight" size="sm" />
          </button>
          <button
            v-if="currentRatio"
            class="button extend"
            :disabled="!!busy || !positive.trim() || !validDuration"
            @click="use(true)"
          >
            <Icon name="plus" size="sm" />追加到当前工作流 · {{ currentRatio }}
          </button>
          <p class="help">创建镜头会使用正向描述、画幅和时长。追加时沿用当前画幅。原始节点仍需在 ComfyUI 中运行。</p>
          <div class="exports">
            <button class="button" :disabled="!!busy || !validDuration" @click="saveParameters">
              <Icon name="download" size="sm" />导出参数
            </button>
            <button v-if="source" class="button" :disabled="!!busy" @click="saveGraph">
              <Icon name="download" size="sm" />{{ promptsChanged ? '导出修改版' : '导出原工作流' }}
            </button>
          </div>
          <p v-if="source" class="help">
            导出工作流仅修改可定位的正负提示词，保留原文件中的节点、画幅和时长。分享前请检查原文件中的私有信息。
          </p>
          <p v-else class="help">参数文件可以再次导入。读取原始 JSON 后可以编辑提示词并导出完整工作流。</p>
          <p v-if="exportError" role="alert" class="warning">{{ exportError }}</p>
        </div>
      </section>
    </div>
  </div>
</template>
<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import NodeMap from './NodeMap.vue'
import PublishedFilm from './PublishedFilm.vue'
import { ratios, type Handoff } from './plan'
import type { PublishedExample } from './published'
import { parameterFormat, readParameters } from './comfyCatalog'
import {
  fetchComfySource,
  parseComfy,
  patchComfyPrompts,
  readComfySource,
  type ComfyMode,
  type ComfyWorkflow
} from './comfy'

const props = defineProps<{ currentRatio?: string; example?: PublishedExample; visible:boolean }>()
const emit = defineEmits<{ use: [shot: Handoff, append: boolean]; browse: []; saveText:[text:string,sourceId?:string]; remix:[item:PublishedExample] }>()
const labels: Record<ComfyMode, string> = {
  t2v: '文生视频',
  i2v: '图生视频',
  flf: '首尾帧',
  audio: '音频驱动',
  v2v: '视频参考',
  unknown: '其他'
}
const ratioNumber = (ratio: string) => {
  const [a, b] = ratio.split(':').map(Number)
  return a / b
}
const picker = ref<HTMLInputElement>()
// Bind attribution and handoff to the graph actually loaded, never an incoming
// selection whose download may fail or whose replacement the editor declined.
const selected = shallowRef<PublishedExample>()
const offered = shallowRef<PublishedExample>()
const showFilm = ref(false)
const source = shallowRef<unknown>()
const originalFile = shallowRef<File>()
const imported = shallowRef<ReturnType<typeof readParameters>>()
const flow = shallowRef<ComfyWorkflow>()
const map = ref<InstanceType<typeof NodeMap>>()
const nodeId = ref('')
const revision = ref(0)
const title = ref('')
const origin = ref('')
const url = ref('')
const error = ref('')
const exportError = ref('')
const busy = ref('')
const positive = ref('')
const negative = ref('')
const seconds = ref(5)
const ratio = ref('16:9')
let request: AbortController | undefined
const conversion = computed(() => {
  if (imported.value) return { aspect: imported.value.ratio, duration: imported.value.seconds, note: '' }
  const output=selected.value?.outputInfo
  const { fps, frames } = flow.value ?? {}
  const width=output?.width ?? flow.value?.width
  const height=output?.height ?? flow.value?.height
  const notes: string[] = []
  let aspect = ratios[0]
  let duration = 5
  if (width && height) {
    const diff = (item: string) => Math.abs(Math.log(ratioNumber(item) / (width / height)))
    aspect = ratios.reduce((a, b) => (diff(a) < diff(b) ? a : b))
    if (diff(aspect) > 0.001) notes.push('使用最接近的 ' + aspect + ' 画幅。')
  } else notes.push('缺少尺寸，默认 16:9。')
  if (output || (frames && fps)) {
    const time = output?.seconds ?? Number(frames) / Number(fps)
    if(output)notes.push('原片 '+width+' × '+height+'，'+time.toFixed(2)+' 秒。')
    duration = Math.min(30, Math.max(1, Math.round(time)))
    if (time > 30 || time < 1) notes.push('原时长超出范围，请确认调整后的时长。')
    else if (Math.abs(time - duration) > 0.1) notes.push('已按帧率取整到秒。')
  } else notes.push('无法换算时长，默认 5 秒。')
  return { aspect, duration, note: notes.join('') }
})
const requirements = computed(() => {
  const names = { image: '参考图', start: '首帧', end: '尾帧', video: '参考视频', audio: '参考音频' }
  const items = (flow.value?.references ?? []).map((key) => names[key])
  return items.length ? '生成前请手动补充' + items.join('、') + '。' : ''
})
const validDuration = computed(
  () => Number.isInteger(seconds.value) && seconds.value >= 1 && seconds.value <= 30
)
const promptsChanged = computed(
  () => positive.value !== flow.value?.prompt || negative.value !== flow.value?.negative
)
const dirty = computed(
  () =>
    !!flow.value &&
    (promptsChanged.value ||
      seconds.value !== conversion.value.duration ||
      ratio.value !== conversion.value.aspect)
)
const active = computed(() => flow.value?.nodes.find((n) => n.id === nodeId.value))
const nodes = computed(() =>
  (flow.value?.nodes ?? []).map((n) => ({
    ...n,
    kind: 'source' as const,
    label: '#' + n.id,
    detail: n.title === n.type ? n.inputs.length + ' 个输入' : n.type
  }))
)

function focusNode() {
  nextTick(() => map.value?.focusNode())
}
function confirmReplace() {
  return !dirty.value || confirm('新的工作流会替换当前编辑的参数，确定继续吗？')
}
function cancel() {
  request?.abort()
  request = undefined
  busy.value = ''
}
onBeforeUnmount(cancel)
function browse() {
  cancel()
  showFilm.value = false
  emit('browse')
}
watch(
  () => props.example,
  (row) => {
    cancel()
    showFilm.value = false
    offered.value = row
    error.value = ''
    if (!row) {
      if (selected.value && !dirty.value) {
        selected.value = undefined
        flow.value = undefined
        source.value = undefined
        originalFile.value = undefined
        origin.value = ''
      }
      return
    }
    if (selected.value?.id === row.id && origin.value === row.json) {
      offered.value = undefined
      return
    }
    if (!dirty.value) void load(undefined, row)
  },
  { immediate: true }
)
watch([positive, negative], () => {
  exportError.value = ''
})
async function load(file?: File, row?: PublishedExample) {
  if (!confirmReplace()) return
  cancel()
  const task = new AbortController()
  request = task
  error.value = ''
  busy.value = file
    ? '正在解析本地文件…'
    : row
      ? '正在读取《' + row.title + '》的工作流…'
      : '正在读取 GitHub 工作流…'
  const target = row?.json ?? url.value.trim()
  try {
    let original=file
    const json = file ? await readComfySource(file) : await fetchComfySource(target, task.signal, value=>{original=value})
    if (task.signal.aborted) return
    const params = readParameters(json)
    const next = params?.flow ?? parseComfy(json)
    imported.value = params
    title.value =
      params?.title ??
      row?.title ??
      (file?.name || decodeURIComponent(target.split('/').pop() || '')).replace(/\.json$/i, '')
    selected.value = row
    offered.value = undefined
    showFilm.value = false
    origin.value = file ? '' : target
    source.value = params ? undefined : json
    originalFile.value = params ? undefined : original
    flow.value = next
    revision.value++
    nodeId.value =
      next.nodes.find((n) => n.type === 'CLIPTextEncode' && !/negative|负向/i.test(n.title))?.id ||
      next.nodes[0]?.id ||
      ''
    positive.value = next.prompt
    negative.value = next.negative
    seconds.value = conversion.value.duration
    ratio.value = conversion.value.aspect
    exportError.value = ''
    if (row || file) url.value = ''
  } catch (e) {
    if (!task.signal.aborted) error.value = e instanceof Error ? e.message : '无法读取工作流，请检查文件。'
  } finally {
    if (request === task) {
      request = undefined
      busy.value = ''
    }
  }
}
function openFile(file: File) {
  return load(file)
}
defineExpose({ openFile })
function pick(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (file) void openFile(file)
}
function use(append: boolean) {
  if (!flow.value || !positive.value.trim() || !validDuration.value || busy.value) return
  showFilm.value = false
  emit(
    'use',
    {
      title: title.value.slice(0, 64),
      prompt: positive.value.trim(),
      seconds: seconds.value,
      ratio: ratio.value,
      requirements: requirements.value,
      cover: 'source',
      ...(selected.value ? { sourceId: selected.value.id } : {})
    },
    append
  )
}
function download(data: unknown, file: string) {
  const a = document.createElement('a')
  const blob = data instanceof File ? data : new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' })
  const href = URL.createObjectURL(blob)
  a.href = href
  a.download = 'ComfyUI-' + file
  a.click()
  setTimeout(() => URL.revokeObjectURL(href), 3000)
}
function saveGraph() {
  try {
    if (!promptsChanged.value && originalFile.value) {
      download(originalFile.value, originalFile.value.name)
    } else {
      const result = patchComfyPrompts(source.value, positive.value, negative.value)
      download(result, 'workflow.json')
    }
    exportError.value = ''
  } catch (e) {
    exportError.value = e instanceof Error ? e.message : '无法安全导出原工作流。'
  }
}
function saveParameters() {
  if (!flow.value) return
  const { mode, model, frames, fps, width, height, seed, steps, references } = flow.value
  download(
    {
      format: parameterFormat,
      title: title.value.slice(0, 255),
      prompt: positive.value,
      negative: negative.value,
      ratio: ratio.value,
      seconds: seconds.value,
      original: { mode, model, frames, fps, width, height, seed, steps, references }
    },
    'parameters.json'
  )
}
</script>
<style scoped>
.comfy {
  --line: var(--cr-line, #2c3446);
  --muted: var(--cr-muted, #98a9c6);
  --accent: var(--cr-blue, #acb9ff);
  --mint: var(--cr-teal, #90e6ce);
  --panel: var(--cr-panel, #141925);
  --base: var(--cr-base, #0c1019);
  color: var(--cr-ink, #eef3ff);
  container-type: inline-size;
  font-size: 13px;
  line-height: 1.55;
  min-width: 0;
}
.comfy * {
  min-width: 0;
}
.importer,
.browse,
.address,
.button,
.field,
.title,
.use,
.screen,
.node-info,
.exports,
.message,
.author,
.inputs,
.offer,
header,
a,
.assets {
  display: flex;
  align-items: center;
  gap: 8px;
}
button,
a {
  transition:
    background 0.17s,
    color 0.17s,
    border-color 0.17s;
}
button:disabled {
  opacity: 0.48;
  cursor: not-allowed;
}
button:focus-visible,
a:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
a,
.screen,
.browse {
  font-size: 12px;
  color: var(--accent);
}
a:hover,
.screen:hover,
.browse:hover {
  color: var(--cr-blue, #fff);
}
svg {
  flex: none;
  width: 16px;
  height: 16px;
}
.importer {
  background: var(--panel);
  border-radius: 14px;
  border: 1px solid var(--line);
  padding: 12px 14px;
  gap: 10px;
}
.browse {
  padding: 7px 10px 7px 0;
  border-right: 1px solid var(--line);
  font-size: 13px;
  flex: none;
}
.address,
select,
input[type='number'],
textarea {
  padding: 10px 12px;
  color: var(--cr-ink, #e7edff);
  border: 1px solid var(--line);
  background: var(--base);
  border-radius: 10px;
  outline: none;
}
.address {
  flex: 1;
  min-height: 40px;
  color: var(--muted);
}
.address input {
  border: none;
  background: none;
  flex: 1;
  padding: 0;
  outline: none;
  line-height: 18px;
  color: var(--cr-ink, #f0f4ff);
  width: 100%;
  box-shadow: none;
}
.address:focus-within,
textarea:focus,
select:focus,
input[type='number']:focus {
  border-color: var(--cr-focus, #849bef);
}
input::placeholder,
textarea::placeholder {
  color: var(--cr-subtle, #75859f);
}
.button,
.use {
  border-radius: 10px;
  padding: 9px 15px;
  border: 1px solid var(--cr-line, #394562);
  background: var(--cr-inset, #222c43);
  font-weight: 550;
  color: var(--cr-ink, #dee5ff);
  justify-content: center;
  white-space: nowrap;
}
.button:enabled:hover {
  background: var(--cr-hover, #2b3959);
  border-color: var(--cr-line-strong, #849bef);
}
.button.light {
  background: var(--cr-inset, #1a2333);
  border-color: var(--cr-line, #323b51);
}
.message {
  margin-top: 10px;
  color: var(--accent);
}
.issue,
.warning {
  color: var(--cr-warn, #ffb893);
}
.issue {
  padding: 10px 14px;
  background: var(--cr-warn-soft, #33232b);
  border-radius: 10px;
  justify-content: space-between;
  overflow-wrap: anywhere;
}
.spin {
  animation: spin 1s linear infinite;
}
@keyframes spin {
  to {
    transform: rotate(1turn);
  }
}
header b,
.title {
  font-size: 15px;
  font-weight: 600;
}
header small,
.field small,
.facts small {
  font-size: 12px;
  color: var(--muted);
}
.title b,
.facts b {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.panels {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(350px, 34%);
  gap: 16px;
  align-items: start;
  margin-top: 20px;
}
section {
  border: 1px solid var(--line);
  border-radius: 16px;
  overflow: hidden;
  background: var(--panel);
}
header {
  height: 57px;
  padding: 0 18px;
  border-bottom: 1px solid var(--line);
}
.title,
header .pill {
  margin-right: auto;
}
.dot {
  height: 7px;
  width: 7px;
  flex: none;
  border-radius: 50%;
  background: var(--mint);
}
header a,
header small {
  flex: none;
}
.credits {
  padding: 12px 18px;
  border-bottom: 1px solid var(--line);
  background: var(--cr-panel-soft, #111827);
}
.author,
.offer,
.inputs {
  flex-wrap: wrap;
  color: var(--muted);
  font-size: 12px;
  overflow-wrap: anywhere;
}
.author b {
  font-weight: 600;
  color: var(--mint);
}
.author span {
  margin-right: auto;
}
.offer {
  margin-top: 14px;
  gap: 12px;
}
.screen {
  padding: 5px 9px;
  border-radius: 8px;
  background: var(--cr-panel, #25304b);
  flex: none;
}
.film {
  margin: 12px 0;
}
.film video {
  background: #060910;
  border-radius: 10px;
  width: 100%;
  max-height: min(50vh, 440px);
  object-fit: contain;
  display: block;
}
.film a {
  justify-content: flex-end;
  margin-top: 8px;
}
.inputs {
  margin-top: 8px;
}
.inputs a {
  background: var(--cr-panel, #202a3e);
  border-radius: 6px;
  padding: 3px 8px;
}
.map {
  height: clamp(365px, 32cqw, 510px);
}
.node-info {
  padding: 8px 16px;
  border-top: 1px solid var(--line);
  color: var(--muted);
  font-size: 12px;
}
.node-info select {
  max-width: 48%;
  padding: 7px 10px;
}
.node-info span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.facts {
  display: grid;
  grid-template-columns: 1fr 1.3fr 0.85fr 1.2fr;
  border-block: 1px solid var(--line);
  background: var(--cr-panel-soft, #101520);
  padding: 16px 0;
}
.facts div {
  padding: 0 18px;
}
.facts div + div {
  border-left: 1px solid var(--line);
}
.facts b {
  font-weight: 550;
  margin-top: 3px;
  font-variant-numeric: tabular-nums;
}
.compatibility {
  padding: 16px 19px;
}
.compatibility p {
  font-size: 12px;
  color: var(--cr-copy, #b8c5dc);
  margin-top: 4px;
  overflow-wrap: anywhere;
}
.compatibility .model {
  margin: 0 0 8px;
  color: var(--cr-ink, #e1e8fa);
}
details {
  margin-top: 9px;
  font-size: 12px;
  color: var(--accent);
}
summary {
  cursor: pointer;
}
details div {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  margin-top: 10px;
}
code {
  border-radius: 6px;
  padding: 3px 8px;
  background: var(--cr-panel-soft, #252d42);
  color: var(--cr-blue, #c4cfeb);
  overflow-wrap: anywhere;
}
.pill {
  border-radius: 6px;
  font-size: 11px;
  color: var(--mint);
  background: var(--cr-teal-soft, #153238);
  padding: 3px 8px;
}
.body {
  padding: 17px 18px;
}
.field {
  justify-content: space-between;
}
.field label,
.settings label {
  font-size: 13px;
  color: var(--cr-copy, #d9e1f4);
  font-weight: 500;
}
textarea {
  resize: vertical;
  line-height: 1.75;
  width: 100%;
  max-height: 370px;
  min-height: 76px;
  display: block;
  margin: 8px 0 15px;
}
.settings {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}
.settings select,
.settings input {
  display: block;
  width: 100%;
  margin-top: 7px;
}
.help,
.assets,
.warning {
  margin-top: 9px;
  color: var(--muted);
  font-size: 12px;
  line-height: 1.7;
}
.warning {
  color: var(--cr-warn, #ffb893);
}
.assets {
  color: var(--mint);
}
.use {
  background: var(--cr-primary, #b7c4ff);
  border: 0;
  color: var(--cr-on-primary, #101831);
  font-size: 14px;
  height: 43px;
  width: 100%;
  margin-top: 17px;
}
.use:enabled:hover {
  background: var(--cr-primary-hover, #d0d8ff);
}
.extend {
  width: 100%;
  margin-top: 8px;
}
.part-controls{display:flex;flex-wrap:wrap;gap:6px}
.source-text{margin:0 0 15px;border-radius:10px;background:var(--cr-panel-soft, #101623);padding:12px;color:var(--cr-copy, #b4ccff);max-height:305px;overflow:auto}
.source-text summary{cursor:pointer}
.source-text article{margin-top:10px;border-top:1px solid var(--line);padding-top:10px}
.source-text article p{white-space:pre-wrap;max-height:120px;overflow:auto;line-height:1.65;font-size:12px;color:var(--cr-copy, #d2def5);margin:8px 0;overflow-wrap:anywhere}
.source-text button{color:var(--cr-blue, #bad7ff);font-size:12px;overflow-wrap:anywhere}
.exports {
  margin-top: 17px;
  border-top: 1px solid var(--line);
  padding-top: 15px;
}
.exports .button {
  flex: 1;
  padding-inline: 8px;
}
@container (max-width:1120px) {
  .facts {
    grid-template-columns: 1fr 1fr;
    row-gap: 14px;
  }
  .facts div:nth-child(3) {
    border-left: none;
  }
}
@container (max-width:870px) {
  .panels {
    grid-template-columns: 1fr;
  }
  .facts {
    grid-template-columns: 1fr 1.3fr 0.85fr 1.2fr;
  }
  .facts div:nth-child(3) {
    border-left: 1px solid var(--line);
  }
  .importer {
    display: grid;
    grid-template-columns: 1fr 1fr;
  }
  .browse,
  .address {
    grid-column: 1/-1;
  }
  .browse {
    justify-self: start;
    border: none;
    padding: 0;
  }
}
@container (max-width:610px) {
  .panels {
    margin-top: 12px;
  }
  .credits {
    padding: 10px 12px;
  }
  .facts {
    grid-template-columns: 1fr 1fr;
  }
  .facts div:nth-child(3) {
    border-left: none;
  }
  .importer,
  .body {
    padding: 12px;
  }
  header {
    padding: 0 12px;
  }
  .node-info {
    padding: 8px;
  }
  .map {
    height: 330px;
  }
}
@media (prefers-reduced-motion: reduce) {
  .spin {
    animation: none;
    transition: none;
  }
}
</style>
