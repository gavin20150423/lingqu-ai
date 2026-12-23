<template>
  <UserWorkspaceLayout hide-announcement>
    <div class="film-studio">
      <VideoWorkspaceNav active="docs" />
      <main class="film-content api-guide">
        <header class="title-bar">
          <h1>视频生成 API <small>v1</small></h1>
          <div class="actions">
            <a href="/video-api.openapi.json" download><Icon name="download" size="sm" />OpenAPI 3.1</a>
            <RouterLink to="/keys"><Icon name="key" size="sm" />管理密钥</RouterLink>
          </div>
        </header>

        <div class="doc-layout">
          <nav aria-label="接口目录">
            <RouterLink to="#quickstart" :class="{ active: quick }"><Icon name="bolt" size="sm" />快速开始</RouterLink>
            <div v-for="section in sections" :key="section.title">
              <h2>{{ section.title }}</h2>
              <RouterLink v-for="id in section.items" :key="id" :to="'#' + id" :class="{ active: topic === id }">
                <b class="method" :class="operations[id].method">{{ operations[id].method }}</b>
                {{ operations[id].title }}
              </RouterLink>
            </div>
            <h2>接入指南</h2>
            <RouterLink to="#billing" :class="{ active: topic === 'billing' }"><Icon name="creditCard" size="sm" />计费与幂等</RouterLink>
            <RouterLink to="#errors" :class="{ active: topic === 'errors' }"><Icon name="exclamationCircle" size="sm" />错误与重试</RouterLink>
          </nav>
          <label class="mobile-nav">
            <Icon name="book" size="sm" />
            <select aria-label="接口目录" :value="topic" @change="changeTopic">
              <option value="quickstart">快速开始</option>
              <optgroup v-for="section in sections" :key="section.title" :label="section.title">
                <option v-for="id in section.items" :key="id" :value="id">{{ operations[id].method }} · {{ operations[id].title }}</option>
              </optgroup>
              <option value="billing">计费与幂等</option>
              <option value="errors">错误与重试</option>
            </select>
          </label>

          <article>
            <template v-if="quick">
              <h2>快速开始</h2>
              <p>用视频分组的密钥完成第一次调用。查询、下载和取消都使用创建任务的同一把密钥。</p>
              <p class="note">临时成片请在生成完成后 24 小时内下载或保存到素材库。已归档的成片和素材库副本不受此限制。</p>
              <div class="base">
                <div><span>接口地址</span><code>{{ origin }}</code></div>
                <button type="button" title="复制接口地址" aria-label="复制接口地址" @click="copyToClipboard(origin)"><Icon name="copy" size="sm" /></button>
              </div>
              <p class="env"><Icon name="lock" size="sm" /><span>在服务端环境变量 <code>VIDEO_API_KEY</code> 中设置密钥。请求头使用 <code>Authorization: Bearer &lt;密钥&gt;</code>。</span></p>
              <div class="steps" role="group" aria-label="接入步骤">
                <button v-for="(step, index) in guides" :key="step.id" type="button"
                  :aria-pressed="endpoint === step.id" @click="chooseStep(step.id)">
                  <b>{{ index + 1 }}</b>
                  <span><strong>{{ step.label }}</strong><small>{{ step.hint }}</small></span>
                  <Icon name="chevronRight" size="sm" />
                </button>
              </div>
            </template>
            <template v-else-if="topic === 'errors'">
              <h2>错误与重试</h2>
              <p>先区分请求被拒绝和任务生成失败。若已拿到 job_id，请先查任务，避免重复创建。</p>
              <dl>
                <div v-for="[status, message, hint] in failures" :key="status">
                  <dt><code>{{ status }}</code>{{ message }}</dt><dd>{{ hint }}</dd>
                </div>
              </dl>
              <p class="note">排查时提供任务编号、发生时间、错误码和可用的 X-Request-Id。请勿发送完整密钥。</p>
            </template>
            <template v-else-if="topic === 'billing'">
              <h2>计费与幂等</h2>
              <p>同一公开模型和分辨率在所有分组使用统一单价。先从 <code>price_offers</code> 中筛选符合时长、画幅和素材要求的规格。多条记录同时匹配也只计费一次。未定价的规格无法生成视频。</p>
              <dl>
                <div><dt><code>per_second</code>按秒</dt><dd>单价乘以生成时长。例如每秒 0.15 美元，生成 5 秒的订单总价为 0.75 美元。</dd></div>
                <div><dt><code>per_request</code>按次</dt><dd>每个任务收取一次单价，时长不影响总价。单价为 0 时免费。</dd></div>
                <div><dt><code>reference_video_multiplier</code>参考视频倍率</dt><dd>使用参考视频时，将上述金额乘以所选规格的倍率一次。例如 0.75 美元乘以 1.5，订单总价为 1.125 美元。请按十进制计算，最后将总价四舍五入到小数点后 8 位。</dd></div>
                <div><dt><code>max_amount</code>总价上限</dt><dd>可在创建请求中填写已确认的最高美元金额，允许填 0。新任务超出上限时返回 409 VIDEO_PRICE_CHANGED，不冻结资金。请刷新模型并重新确认价格。已有任务沿用原预留金额。</dd></div>
                <div><dt><code>Idempotency-Key</code>防止重复提交</dt><dd>提交前为本次请求生成唯一标识并保存到 VIDEO_REQUEST_ID。网络超时后复用原请求与标识。修改参数或主动创建另一个任务时请换新标识。</dd></div>
                <div><dt><code>held</code>已冻结</dt><dd>创建时预留费用。任务仍在处理或结算中，请保留 job_id 查询状态。</dd></div>
                <div><dt><code>captured</code>已结算</dt><dd>完成后按任务返回的 amount 与 currency 核对费用。</dd></div>
                <div><dt><code>released</code>已释放</dt><dd>任务失败或取消后，冻结的费用将释放。以 settlement_status 与账单为准。</dd></div>
              </dl>
              <RouterLink to="/billing" class="more">查看账单中心<Icon name="arrowRight" size="sm" /></RouterLink>
            </template>
            <template v-else>
              <h2>{{ operation.title }}</h2>
              <p>{{ operation.summary }}</p>
              <a class="sample-link" href="#request-sample" @click.prevent="showExample">查看代码示例<Icon name="arrowDown" size="sm" /></a>
            </template>

            <div v-if="quick || topic === 'models' || topic === 'generate'" class="catalog">
              <div class="catalog-header">
                <h3>我的模型</h3>
                <button type="button" :disabled="loading" @click="loadModels">
                  <Icon :name="queried ? 'refresh' : 'sync'" size="sm" />{{ loading ? '读取中…' : queried ? '刷新模型' : '读取可用模型' }}
                </button>
              </div>
              <p v-if="notice" role="status">{{ notice }} <RouterLink to="/keys">查看密钥</RouterLink></p>
              <template v-else-if="models.length">
                <select v-model="modelId" aria-label="示例使用的模型">
                  <option v-for="model in models" :key="model.id" :value="model.id">{{ model.label }}</option>
                </select>
                <p v-if="selectedModel" class="model-info">
                  <code>{{ selectedModel.id }}</code>
                  {{ selectedModel.resolutions.join(' / ') }} · {{ selectedModel.durations.join(' / ') }} 秒
                  <span v-if="selectedModel.metadata.aspect_ratios?.length">{{ selectedModel.metadata.aspect_ratios.join(' / ') }}</span>
                </p>
                <p v-if="estimate && endpoint === 'generate'">
                  示例订单总价 <strong>{{ estimate.label }}</strong>
                  <span v-if="estimate.unitLabel"> · 单价 {{ estimate.unitLabel }}</span>
                </p>
              </template>
              <p v-else>读取默认视频密钥的模型，用实际参数填入创建示例。此操作不会生成视频。</p>
            </div>

            <template v-if="topic === endpoint">
              <dl>
                <div v-for="[name, type, hint] in operation.fields" :key="name">
                  <dt><code>{{ name }}</code>{{ type }}</dt>
                  <dd>{{ hint }}</dd>
                </div>
              </dl>
              <p class="note"><Icon name="infoCircle" size="sm" />{{ operation.note }}</p>
            </template>
          </article>

          <aside v-if="topic === 'errors'" aria-label="错误示例">
            <details v-for="item in errorExamples" :key="item.code" open class="example">
              <summary>{{ item.title }} <b>{{ item.code }}</b><Icon name="chevronDown" size="sm" /></summary>
              <pre tabindex="0"><code><span v-for="(part, i) in codeParts(item.body)" :key="i" :class="part.kind">{{ part.value }}</span></code></pre>
            </details>
            <div class="bottom-links">
              <RouterLink to="#jobs" class="more">查询任务进度<Icon name="arrowRight" size="sm" /></RouterLink>
              <RouterLink to="/videos/history" class="more">历史任务<Icon name="arrowRight" size="sm" /></RouterLink>
            </div>
          </aside>
          <aside v-else id="request-sample" ref="sample" aria-label="接口示例">
            <header class="sample-head">
              <div>
                <b class="method" :class="operation.method">{{ operation.method }}</b>
                <code>{{ operation.path }}</code>
              </div>
              <button type="button" title="复制请求地址" aria-label="复制请求地址" @click="copyToClipboard(origin + operation.path)"><Icon name="copy" size="sm" /></button>
            </header>
            <div v-if="endpoint === 'generate' && modes.length" class="example-choices" role="group" aria-label="生成方式">
              <button v-for="mode in modes" :key="mode.name" type="button" :aria-pressed="scenario === mode.name" @click="scenario = mode.name">{{ mode.name }}</button>
            </div>
            <div v-if="code" class="example">
              <header>
                <div role="group" aria-label="示例语言">
                  <button v-for="item in languages" :key="item" type="button" :aria-pressed="language === item" @click="language = item">{{ item }}</button>
                </div>
                <button type="button" aria-label="复制请求示例" @click="copyToClipboard(code)"><Icon name="copy" size="sm" />复制</button>
              </header>
              <pre tabindex="0" aria-label="请求示例"><code><span v-for="(part, i) in codeParts(code)" :key="i" :class="part.kind">{{ part.value }}</span></code></pre>
            </div>
            <p v-else class="hint">当前模型没有匹配的示例，请根据模型能力构建请求或换一个模型。</p>
            <p v-if="code" class="hint">
              <template v-if="language === 'Python'">请先安装 requests。</template>
              <template v-if="endpoint === 'generate'">
                为本次任务设置独立的 <code>VIDEO_REQUEST_ID</code>，同一请求重试时复用。
                <template v-if="!selectedModel">按模型列表替换 ID、分辨率和时长。</template>
                <template v-if="scenario !== '文生视频'">将示例链接替换为自己的公开 HTTPS 地址。</template>
                提交前请确认总价并设置 <code>max_amount</code>，实际提交会预留费用。
              </template>
              <template v-else-if="endpoint === 'models'">从 data 中读取模型的 id，保留分辨率和时长选项。</template>
              <template v-else-if="endpoint === 'list'">返回当前密钥的最近 20 条记录。</template>
              <template v-else-if="endpoint === 'uploads'">替换模型 ID 和本地图片文件名。调用前确认支持上传。</template>
              <template v-else-if="endpoint === 'asset'">替换 YOUR_MEDIA_ID 与保存文件名。</template>
              <template v-else>用创建响应里的 job_id 替换 YOUR_JOB_ID。</template>
            </p>
            <details class="example" open>
              <summary>响应示例 <b>{{ operation.status }}</b><Icon name="chevronDown" size="sm" /></summary>
              <pre tabindex="0" aria-label="响应示例"><code><span v-for="(part, i) in codeParts(response)" :key="i" :class="part.kind">{{ part.value }}</span></code></pre>
            </details>
            <div class="bottom-links">
              <RouterLink v-if="topic !== endpoint" :to="'#' + endpoint" class="more">{{ operation.title }}文档<Icon name="arrowRight" size="sm" /></RouterLink>
              <RouterLink v-else to="#quickstart" class="more"><Icon name="arrowLeft" size="sm" />快速开始</RouterLink>
              <RouterLink v-if="endpoint === 'jobs' || endpoint === 'list' || endpoint === 'download'" to="/videos/history" class="more">历史任务<Icon name="arrowRight" size="sm" /></RouterLink>
            </div>
          </aside>
        </div>
      </main>
    </div>
  </UserWorkspaceLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { apiClient } from '@/api/client'
import { buildGatewayUrl } from '@/api/url'
import { useAuthStore } from '@/stores'
import { useClipboard } from '@/composables/useClipboard'
import Icon from '@/components/icons/Icon.vue'
import UserWorkspaceLayout from '@/components/layout/UserWorkspaceLayout.vue'
import VideoWorkspaceNav from '@/components/video/VideoWorkspaceTabs.vue'
import { priceQuote, videoOptions, type ModelMetadata, type VideoOption } from '@/components/video/generator/catalog'
import {
  createPayload, exampleTemplates, guides, operations, parseTopic, type Language
} from '@/components/video/videoApiReference'
import { codeParts, exampleResponse, failedJob, invalidRequest, requestExample } from '@/components/video/videoApiExamples'

const sections = [
  { title: '生成', items: ['models', 'generate'] },
  { title: '任务与成片', items: ['jobs', 'list', 'download', 'cancel'] },
  { title: '素材 · 按模型开放', items: ['uploads', 'asset'] },
] as const
const failures = [
  ['400', '请求格式错误', '检查 JSON 字段、类型和 Idempotency-Key。不要原样重试错误的请求。'],
  ['401 / 403', '密钥或权限异常', '检查 Bearer 头和密钥所属的视频分组。'],
  ['402', '余额不足', '检查可用余额与本次预留费用。'],
  ['404', '资源不可用', '检查任务或素材编号、密钥和有效期。临时成片请在生成完成后 24 小时内读取。'],
  ['409', '操作冲突', 'VIDEO_PRICE_CHANGED 表示新任务超出总价上限，请刷新报价并确认。IDEMPOTENCY_KEY_CONFLICT 表示原标识对应另一份请求。VIDEO_JOB_NOT_CANCELABLE 表示无法取消。'],
  ['422', '参数不受支持', '核对模型、素材类型、可选画幅与时长，检查提示词里的数值是否冲突。'],
  ['429 / 503', '限流或暂时不可用', 'VIDEO_PRICING_UNAVAILABLE 表示当前规格暂无报价，请刷新模型或调整规格。遇到限流或 VIDEO_REQUEST_IN_PROGRESS 时，检查 Retry-After，保留原参数和幂等键，延迟后重试。']
]
const errorExamples = [
  { code: 400, title: '创建请求被拒绝', body: invalidRequest },
  { code: 200, title: '查询成功，任务失败', body: failedJob },
]
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const { copyToClipboard } = useClipboard()
const origin = new URL(buildGatewayUrl('/'), window.location.origin).origin
const topic = computed(() => parseTopic(route.hash))
const quick = computed(() => topic.value === 'quickstart')
const step = ref<typeof guides[number]['id']>('models')
const endpoint = computed(() => {
  const id = topic.value
  if (id === 'quickstart') return step.value
  if (id === 'errors') return 'jobs'
  if (id === 'billing') return 'generate'
  return id
})
const operation = computed(() => operations[endpoint.value])
const sample = ref<HTMLElement>()
function showExample() {
  sample.value?.scrollIntoView({ block: 'start' })
}
async function chooseStep(id: typeof step.value) {
  step.value = id
  await nextTick()
  if (sample.value && sample.value.getBoundingClientRect().top > window.innerHeight * 0.7) showExample()
}
function changeTopic(event: Event) {
  void router.push({ hash: '#' + (event.target as HTMLSelectElement).value })
}

const languages: Language[] = ['cURL', 'Python']
const language = ref<Language>('cURL')
const models = shallowRef<VideoOption[]>([])
const modelId = ref('')
const selectedModel = computed(() => models.value.find(item => item.id === modelId.value))
const modes = computed(() => exampleTemplates(selectedModel.value))
const scenario = ref('文生视频')
watch(modes, choices => {
  if (!choices.some(option => option.name === scenario.value)) scenario.value = choices[0]?.name ?? ''
})
watch(() => route.hash, hash => {
  if (hash === '#references') scenario.value = modes.value.find(option => option.name === '参考图')?.name ?? modes.value[0]?.name ?? ''
}, { immediate: true })
const payload = computed(() => createPayload(selectedModel.value, scenario.value))
const estimate = computed(() => {
  const model = selectedModel.value
  const body = payload.value
  return model && body?.resolution && body.duration
    ? priceQuote(model, body.resolution, body.duration, !!body.audio, !!body.guidances?.video_reference_base?.length, {
        aspectRatio:body.aspect_ratio, start:!!body.start_frame_url, end:!!body.end_frame_url,
        images:body.guidances?.image_reference?.length, audios:body.guidances?.audio_reference?.length,
        videos:body.guidances?.video_reference_base?.length,
      })
    : undefined
})
const code = computed(() => {
  const body = payload.value
  if (endpoint.value === 'generate' && body && selectedModel.value?.metadata.price_offers?.length) {
    if (!estimate.value) return ''
    return requestExample(endpoint.value, language.value, origin, { ...body, max_amount: estimate.value.max })
  }
  return requestExample(endpoint.value, language.value, origin, body)
})
const response = computed(() => exampleResponse(endpoint.value))

const notice = ref('')
const loading = ref(false)
const queried = ref(false)
let request: AbortController | undefined
function clearModels() {
  request?.abort()
  models.value = []
  modelId.value = ''
  notice.value = ''
  loading.value = false
  queried.value = false
}
watch(() => auth.user?.id, clearModels, { flush: 'sync' })
onBeforeUnmount(() => request?.abort())

async function loadModels() {
  const previous = modelId.value
  clearModels()
  loading.value = true
  const controller = new AbortController()
  request = controller
  try {
    // Read the same catalogue through the session endpoint. No credentials are loaded into the docs.
    const result = await apiClient.get<{ data: ModelMetadata[] }>('/video/models', { signal: controller.signal })
    if (controller.signal.aborted) return
    if (!Array.isArray(result.data.data)) throw new Error()
    const options = videoOptions(result.data.data)
    models.value = options
    modelId.value = (options.find(model => model.id === previous) ?? options[0])?.id ?? ''
    if (!options.length) notice.value = '当前密钥暂无可用于创建示例的模型。'
  } catch (error) {
    if (controller.signal.aborted) return
    notice.value = (error as { status?: number })?.status === 403
      ? '暂无可用的视频密钥。请检查视频分组的开通状态。'
      : '模型读取失败，请稍后刷新。'
  } finally {
    if (!controller.signal.aborted) {
      queried.value = true
      loading.value = false
    }
  }
}
</script>

<style scoped>
.api-guide { --line:var(--cr-line, #283143); --muted:var(--cr-muted, #a2afc7); --blue:var(--cr-blue, #adcbff); --sheet:var(--cr-panel, #131a27); --mono:"SFMono-Regular",Consolas,"Liberation Mono",monospace; line-height:1.65 }
.title-bar,.actions,.actions a,h1,nav a,.base,.catalog-header,.catalog button,.sample-head,.sample-head div,.example header,.example header div,.example button,summary,.bottom-links,.more,.env,.note,.sample-link { display:flex; align-items:center; gap:9px }
.title-bar,.base,.catalog-header,.sample-head,.example header,.bottom-links { justify-content:space-between }
.title-bar { gap:12px; margin-bottom:22px; flex-wrap:wrap }
h1,h2 { font-weight:650; color:var(--cr-ink, #f2f6ff); line-height:1.35 }
h1 { font-size:22px; letter-spacing:-.02em }
h1 small { border-radius:6px; padding:3px 8px; color:var(--cr-ink, #aabfff); background:var(--cr-panel-soft, #222d47); font:600 12px var(--mono); letter-spacing:0 }
.actions a,.mobile-nav,select { background:var(--sheet); border:1px solid var(--cr-control-line, #303b50); border-radius:9px; padding:8px 13px; color:var(--cr-copy, #d3def4) }
.actions a:last-child { color:var(--cr-on-primary, #0e1b32); background:linear-gradient(110deg,var(--cr-primary, #b2e5ff),var(--cr-primary-end, #b0b6ff)); border-color:transparent; font-weight:600 }
.actions a:hover { filter:brightness(1.12) }
.doc-layout { display:grid; grid-template-columns:clamp(180px,14vw,232px) minmax(0,1fr) minmax(430px,41%); align-items:start; gap:clamp(22px,2.1vw,42px) }
nav,aside { position:sticky; top:82px; min-width:0 }
nav { border-right:1px solid var(--line); padding-right:14px; max-height:calc(100dvh - 100px); overflow-y:auto }
nav h2 { color:var(--cr-muted, #90a0ba); font-size:12px; font-weight:500; margin:22px 12px 9px }
nav a { padding:10px; color:var(--cr-copy, #c2cce0); border-radius:8px; margin-bottom:2px }
nav a:hover,.steps button:hover { background:var(--cr-hover, #171f2f) }
nav a.active { color:var(--cr-blue-deep, #e1ecff); background:var(--cr-active, #21304b); font-weight:600 }
nav a.active svg { color:var(--cr-blue-deep, #9bcdff) }
.method { background:var(--cr-good-soft, #123432); color:var(--cr-good, #70dfca); font:600 11px/1.8 var(--mono); text-align:center; border-radius:5px; padding:0 5px; min-width:47px; flex:none }
.method.POST { color:var(--cr-blue-deep, #96c1ff); background:var(--cr-active, #1c3055) }
.method.DELETE { color:var(--cr-bad, #ffabb5); background:var(--cr-bad-soft, #402332) }
.mobile-nav,.sample-link { display:none }
article { min-width:0; padding-top:5px; font-size:14px }
article h2 { font-size:21px; margin-bottom:9px }
article p,dd,.hint { line-height:1.8; color:var(--muted) }
code { font-family:var(--mono); font-size:.94em; color:var(--cr-blue, #c6dbff); overflow-wrap:anywhere }
.base,.catalog { border:1px solid var(--line); border-radius:12px; background:var(--sheet); padding:12px 16px; margin:18px 0 12px; font-size:13px }
.base span { color:var(--muted); margin-right:16px }
.base code { color:var(--cr-ink, #e1ecff); font-size:13px }
.base button,.sample-head button { flex:none; color:var(--muted); padding:5px }
.env,.note { font-size:13px; align-items:start }
svg { flex:none }
.env svg,.note svg { margin-top:3px; color:var(--cr-blue, #91a8ce) }
.steps { display:grid; gap:5px; margin-top:17px }
.steps button { display:grid; align-items:center; text-align:left; grid-template-columns:32px minmax(0,1fr) auto; gap:12px; border-radius:11px; border:1px solid transparent; padding:10px 14px }
.steps button[aria-pressed=true] { background:linear-gradient(115deg,var(--cr-active, #1c2e4a),var(--cr-active, #141f31)); border-color:var(--cr-active-line, #334d73) }
.steps b { display:grid; place-items:center; width:32px; height:32px; border-radius:50%; color:var(--cr-blue, #a4b2ca); border:1px solid var(--cr-line, #30405b); font:600 13px var(--mono) }
.steps button[aria-pressed=true] b { color:var(--cr-on-primary, #151e33); background:var(--cr-primary, #acd5ff); border-color:var(--cr-primary, #acd5ff) }
.steps strong { display:block; font-weight:600 }
.steps small { font-size:12px; color:var(--muted); display:block; margin-top:2px }
.steps svg { color:var(--cr-blue, #7186a4) }
.steps button[aria-pressed=true] svg { color:var(--blue) }
.catalog { padding-block:14px; margin-bottom:0 }
.catalog h3 { font-weight:600; font-size:14px }
.catalog button,.catalog a,.more,.sample-link { color:var(--blue); font-size:13px; gap:6px }
.catalog p { font-size:12px; margin-top:6px }
select { width:100%; min-width:0; margin-top:9px; background:var(--cr-panel, #101623); padding:8px }
.model-info { display:flex; flex-wrap:wrap; gap:8px }
.model-info code { font-size:12px }
dl { margin:18px 0 14px }
dl div { border-top:1px solid var(--line); padding:14px 0 }
dt { color:var(--cr-copy, #afbad1); font-size:12px; display:flex; flex-wrap:wrap; gap:12px; align-items:baseline }
dt code { font-weight:600; color:var(--cr-blue, #b4d6ff); font-size:13px }
dd { color:var(--cr-copy, #c1cbdf); font-size:13px; margin-top:4px }
.note { padding:12px 16px; border-radius:10px; background:var(--cr-panel-soft, #161f2e); color:var(--cr-copy, #b9cbe5) }
aside { font-size:13px; scroll-margin-top:84px }
.sample-head { background:var(--cr-panel-soft, #161f2f); padding:12px 15px; border:1px solid var(--cr-line, #2d3a50); border-radius:12px }
.sample-head div { min-width:0; gap:12px }
.sample-head code { font-size:13px; color:var(--cr-ink, #deebff) }
.example { margin-top:12px; background:var(--cr-panel, #090d15); border:1px solid var(--line); border-radius:12px; overflow:hidden }
.example:first-child { margin-top:0 }
aside[aria-label="错误示例"] .example:first-child summary b { color:var(--cr-bad, #ffadbc) }
.example header,summary { padding:0 16px; min-height:45px; background:var(--cr-panel-soft, #131925); color:var(--cr-copy, #b3bfd5); font-size:12px }
.example header { border-bottom:1px solid var(--line) }
.example header div { gap:17px }
.example button { gap:6px; min-height:44px; border-bottom:2px solid transparent }
.example button[aria-pressed=true] { border-bottom-color:var(--cr-active-line, #9abfff); color:var(--cr-blue-deep, #c4deff); font-weight:600 }
.example-choices { margin-top:14px; display:flex; flex-wrap:wrap; gap:5px }
.example-choices button { color:var(--muted); border-radius:7px; font-size:12px; padding:5px 9px; background:var(--cr-inset, #171f2f) }
.example-choices button[aria-pressed=true] { background:var(--cr-active, #273e62); color:var(--cr-blue-deep, #d8e9ff) }
pre { padding:16px 18px; white-space:pre-wrap; overflow-wrap:anywhere; margin:0; font:13px/1.85 var(--mono); overflow:auto; max-height:48dvh; scrollbar-width:thin }
pre code { font:inherit; color:var(--cr-copy, #d8e5ff) }
.literal { color:var(--cr-good, #88dec3) }
.keyword { color:var(--cr-violet, #c5a7ff) }
.flag { color:var(--cr-warn, #f4c079) }
.hint { margin:10px 3px 17px; font-size:12px }
.hint code { font-size:12px }
summary { list-style:none; cursor:pointer }
summary::-webkit-details-marker { display:none }
summary b { color:var(--cr-good, #77ddc4); margin-left:auto; font-family:var(--mono) }
details[open] summary { border-bottom:1px solid var(--line) }
details[open] summary svg { transform:rotate(180deg) }
details pre { max-height:31dvh }
.bottom-links { margin:16px 2px 0 }
.catalog button:hover,.catalog a:hover,.more:hover,aside button:hover,.base button:hover { color:var(--cr-blue, #fff) }
@media (max-width:1190px) {
  .doc-layout { grid-template-columns: minmax(0,1fr) minmax(0,1fr); gap:20px }
  nav { display:none }
  .mobile-nav { grid-column:1/-1; padding:0 12px; display:flex; align-items:center; gap:6px }
  .mobile-nav select { background:var(--sheet); border:none; margin:0; padding:10px 2px }
}
@media (max-width:860px) {
  .doc-layout { grid-template-columns:minmax(0,1fr); gap:16px }
  .title-bar { margin-bottom:14px }
  aside { position:static }
  .sample-link { display:flex; margin-top:12px }
  article h2,h1 { font-size:19px }
  .steps button { padding:8px 11px }
  .base,.catalog { margin-top:12px }
  .catalog { padding:11px 13px }
  .actions a { font-size:12px; gap:5px; padding:7px 10px }
  pre { font-size:12px; padding:13px; max-height:none }
}
@media(max-width:470px) {
  .title-bar { gap:9px }
  .actions { width:100% }
  .actions a { flex:1; justify-content:center }
  .base span { display:block }
  .sample-head code { font-size:12px }
  .sample-head { padding:10px }
}
</style>
