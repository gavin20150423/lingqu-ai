<template>
  <aside class="inspector" aria-label="任务详情">
    <header>
      <h2>任务详情</h2>
      <button class="close" aria-label="关闭详情" @click="emit('close')"><Icon name="x" size="sm" /></button>
    </header>
    <div v-if="job.accessible && playback" class="player">
      <video :src="playback" controls autoplay playsinline :controlslist="expired?'nodownload':undefined" @play="checkPlayback" @ended="expired && clearPlayer()" @error="mediaFailed" />
      <button title="关闭预览" @click="clearPlayer"><Icon name="x" size="sm" /></button>
    </div>
    <div v-else class="scene" :class="job.status">
      <div class="frame"></div>
      <button v-if="ready" class="play" :disabled="!!busy" @click="getContent(false)">
        <Icon :name="busy==='play'?'refresh':'play'" :class="{'animate-spin':busy==='play'}" />
        {{ busy==='play' ? '读取中' : '播放视频' }}
      </button>
      <template v-else>
        <Icon :name="!job.accessible?'lock':active?'refresh':failed?'exclamationCircle':'ban'" :class="{'animate-spin':active && job.accessible}" size="xl" />
        <strong>{{ expired ? '成片已过期' : job.accessible ? taskStatus[job.status] : '仅可查看记录' }}</strong>
        <div v-if="active && job.accessible" class="progress">
          <span v-for="(step,i) in phases" :key="step" :class="{ reached:i<=phase }">{{ taskStatus[step] }}</span>
        </div>
      </template>
    </div>
    <p v-if="!job.accessible" class="note">原密钥已不可用。此处保留任务信息和费用记录。</p>
    <template v-if="job.status==='completed'">
      <p class="retention">
        <Icon name="clock" size="sm" /> 成片保留24小时
        <span v-if="expiry">{{ expiryTime(expiry) }} {{ expired ? '已过期' : '到期' }}</span>
      </p>
      <div v-if="ready" class="actions">
        <button class="primary" title="如浏览器自动播放，可在播放器菜单中下载" :disabled="!!busy" @click="getContent(true)">
          <Icon name="download" size="sm" />{{ busy==='download'?'下载中…':'下载视频' }}
        </button>
        <RouterLink title="加入剪辑" :to="{path:'/videos',query:{tab:'edit',job_id:job.job_id,key_id:job.key_id},state:{mediaIntent:'job:'+job.key_id+':'+job.job_id}}">
          <Icon name="edit" size="sm" />加入剪辑
        </RouterLink>
      </div>
      <div v-if="ready || assetId" class="actions save">
        <button v-if="!assetId" :disabled="!!busy || saving" @click="emit('save',job)">
          <Icon name="grid" size="sm"/>{{ saving ? '正在保存…' : '保存到素材库' }}
        </button>
        <template v-else>
          <RouterLink :to="{path:'/media-library',query:{asset:assetId}}"><Icon name="checkCircle" size="sm"/>查看素材库</RouterLink>
          <RouterLink :to="{path:'/videos',query:{tab:'generate',asset:assetId,remix:'1',key_id:job.key_id},state:{mediaIntent:assetId}}">
            <Icon name="sparkles" size="sm"/>做同款
          </RouterLink>
        </template>
      </div>
      <p v-if="assetId" class="note">已保存到个人素材库，成片到期后仍可查看和使用。</p>
      <p v-else-if="ready" class="note">请及时下载成片或尽快保存到素材库。</p>
      <p v-else-if="expired" class="note">成片已过期，任务和费用记录仍可查看。</p>
    </template>
    <template v-else-if="active && job.accessible">
      <p class="note">进度会自动更新，离开页面不影响视频生成。</p>
      <button v-if="job.cancelable && job.status!=='settling'" class="cancel" :disabled="!!busy" @click="cancel">
        {{ busy==='cancel' ? '取消中…' : '取消任务' }}
      </button>
    </template>
    <div v-if="failed" class="failure">
      <h3>生成失败</h3><p>{{ failureInfo(job) }}</p>
      <div class="row">
        <button title="复制全部诊断信息" @click="copyDiagnostics"><Icon name="copy" size="xs" />复制诊断信息</button>
        <RouterLink to="/conversations">联系支持 <Icon name="arrowRight" size="xs" /></RouterLink>
      </div>
    </div>
    <p v-if="noResult && ready" role="alert">{{ assetId ? '暂时无法打开成片，请前往素材库查看。' : '暂时无法打开成片，请先保存到素材库。' }}</p>
    <p v-else-if="issue && !expired" role="alert">{{ issue }}</p>
    <dl>
      <div>
        <dt>来源密钥</dt>
        <dd><RouterLink class="scope" :to="{path:'/videos/history',query:{key_id:job.key_id}}">#{{job.key_id}} · 查看相关任务 <Icon name="arrowRight" size="xs" /></RouterLink></dd>
      </div>
      <div v-for="[name, value] in fields" :key="name">
        <dt>{{name}}</dt>
        <dd>
          <button v-if="['任务编号','请求追踪号'].includes(name)" :title="'复制'+name" @click="copy(value)">
            {{ value }}<Icon name="copy" size="xs" />
          </button>
          <template v-else>{{value}}</template>
        </dd>
      </div>
    </dl>
  </aside>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { useAppStore } from '@/stores/app'
import Icon from '@/components/icons/Icon.vue'
import { videoExpiresAt, videoHistory, type HistoryJob } from '@/api/videoHistory'
import { expiryTime, failureInfo, inProgress, jobFields, taskStatus } from './taskDisplay'

const props = defineProps<{job:HistoryJob; saving:boolean; expired:boolean}>()
const emit = defineEmits<{close:[]; changed:[]; save:[job:HistoryJob]; expire:[job:HistoryJob]}>()
const app = useAppStore()
const playback = ref('')
const busy = ref<''|'play'|'download'|'cancel'>('')
const assetId=computed(()=>props.job.library_asset_id)
const issue = ref('')
const noResult = ref(false)
const phases = ['pending','running','settling'] as const
const phase = computed(() => phases.findIndex(value => value === props.job.status))
const expiry = computed(() => videoExpiresAt(props.job))
const ready = computed(() => props.job.status === 'completed' && props.job.accessible && !props.expired)
const failed = computed(() => props.job.status === 'failed')
const active = computed(() => inProgress(props.job.status))
const fields = computed(() => jobFields(props.job))
const controller = new AbortController()
const { signal } = controller

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    app.showSuccess('已复制')
  } catch { app.showError('复制失败，请手动选择文本') }
}
function copyDiagnostics() {
  void copy([failureInfo(props.job), ...fields.value.map(pair => pair.join('  '))].join('\n'))
}
async function cancel() {
  const job = props.job
  if (busy.value || !job.cancelable || !window.confirm('确定取消这条视频任务吗？')) return
  busy.value = 'cancel'
  issue.value = ''
  try {
    const result = await videoHistory.cancel(job, signal)
    if (signal.aborted) return
    app.showSuccess(result.status === 'canceled' ? '任务已取消' : '已提交取消请求')
  } catch {
    if (!signal.aborted) issue.value = '当前任务无法取消，请确认最新进度。'
  } finally {
    busy.value = ''
    if (!signal.aborted) emit('changed')
  }
}
function clearPlayer() {
  playback.value = ''
}
function checkPlayback(){
  if(props.expired || expiry.value<=Date.now())clearPlayer()
}
function mediaFailed() {
  clearPlayer()
  issue.value = '浏览器无法播放这个文件，请尝试下载后查看。'
}
async function getContent(download:boolean) {
  if (busy.value || !ready.value) return
  const job = props.job
  if (expiry.value<=Date.now()){emit('expire',job);return}
  busy.value = download ? 'download' : 'play'
  issue.value = ''
  noResult.value = false
  try {
    const result = await videoHistory.result(job, signal)
    if (signal.aborted || !ready.value || props.job.job_id!==job.job_id || expiry.value<=Date.now()) return
    const url = new URL(result)
    if (url.protocol!=='https:' || url.username || url.password || url.origin===window.location.origin) {
      noResult.value = true
      return
    }
    if (!download) {
      playback.value = url.href
      return
    }
    const a = document.createElement('a')
    a.href = url.href
    a.target = '_blank'
    a.rel = 'noopener noreferrer'
    a.download = job.model + '-' + job.job_id + '.mp4'
    a.click()
  } catch (error) {
    if (signal.aborted) return
    const status=(error as {status?:number})?.status
    if (status===410) emit('expire',job)
    else if (status===422) noResult.value = true
    else issue.value = '视频暂时无法读取，文件可能已过期。请稍后重试或联系支持。'
  } finally { busy.value = '' }
}
onBeforeUnmount(() => { controller.abort(); clearPlayer() })
</script>
<style scoped>
.inspector{min-width:0;align-self:start;padding:19px;background:var(--cr-panel, #121925);border:1px solid var(--cr-line, #293347);border-radius:16px;scroll-margin-top:6px}
header,.actions,.actions a,button,.row,.row a,.progress,dl div{display:flex;align-items:center;gap:7px}
header,.row,dl div{justify-content:space-between}
header{margin-bottom:15px}
h2{font-size:16px;font-weight:600}
.close{color:var(--cr-muted, #9dacc6);padding:4px}
.scene,.player{position:relative;display:flex;align-items:center;justify-content:center;flex-direction:column;background:#070c14;border-radius:12px;overflow:hidden}
.player button{position:absolute;right:10px;top:10px;background:#050912aa;color:#e6edff;border-radius:50%;padding:7px}
video{width:100%;max-height:46dvh}
.scene{width:100%;aspect-ratio:2.05;min-height:165px;gap:11px;color:var(--cr-blue, #9ec6ff);background:radial-gradient(ellipse at 50% 46%,var(--cr-active, #21335088),transparent 66%),var(--cr-inset, #0b111d)}
.scene:before{content:'';position:absolute;inset:0;background:radial-gradient(var(--cr-dots, #b7ccff25) .75px,transparent 1px) center/13px 13px;mask-image:linear-gradient(90deg,black,transparent 45%,transparent 55%,black)}
.frame{position:absolute;inset:14px;border:1px solid var(--cr-active-line, #a6c7f56b);mask:conic-gradient(at 14px 14px,transparent 0 270deg,#000 0) 0% 0%/51% 51% no-repeat,conic-gradient(at calc(100% - 14px) 14px,#000 0 90deg,transparent 0) 100% 0%/51% 51% no-repeat,conic-gradient(at calc(100% - 14px) calc(100% - 14px),transparent 0 90deg,#000 0 180deg,transparent 0) 100% 100%/51% 51% no-repeat,conic-gradient(at 14px calc(100% - 14px),transparent 0 180deg,#000 0 270deg,transparent 0) 0% 100%/51% 51% no-repeat;pointer-events:none}
.failed{color:var(--cr-bad, #ffad9f)}
.canceled{color:var(--cr-muted, #97a6bf)}
.play{position:relative;background:#e2edff;color:#102038;padding:11px 19px;border-radius:30px;font-weight:600}
.play:hover{background:white}
.progress{gap:18px;color:var(--cr-subtle, #8692a8);font-size:12px}
.progress span{border-top:2px solid var(--cr-line, #32405a);padding:6px 5px 0}
.progress .reached{border-color:var(--cr-active-line, #8dbbff);color:var(--cr-blue-deep, #b2d8ff)}
.note{margin-top:11px;color:var(--cr-muted, #a1afc7);font-size:12px;line-height:1.7}
.retention{display:flex;align-items:center;flex-wrap:wrap;gap:5px;color:var(--cr-copy, #dce7fa);font-size:12px;margin-top:12px}
.retention span{margin-left:auto;color:var(--cr-muted, #a1afc7)}
.actions{margin-top:16px}
.actions.save{margin-top:7px}
.actions a,.actions button,.cancel{flex:1;justify-content:center;min-height:38px;border-radius:9px;background:var(--cr-inset, #212d40);color:var(--cr-copy, #d6e6ff);font-weight:550}
.actions .primary{background:var(--cr-primary, #b0cbff);color:var(--cr-on-primary, #0c1b37)}
.actions>*:hover,.cancel:hover{filter:brightness(1.12)}
.cancel{width:100%;margin-top:12px}
.scope{color:var(--cr-blue, #a8cbff)}
.failure,[role=alert]{margin-top:15px;border-radius:10px;color:var(--cr-bad, #ffbeae);background:var(--cr-bad-soft, #301f26);padding:14px;line-height:1.65}
.failure h3{font-weight:600}
.failure p{margin-top:3px}
.row{margin-top:10px;flex-wrap:wrap;color:var(--cr-bad, #ffd1c6);font-size:12px}
.row>*:hover{color:var(--cr-blue, white)}
dl{margin-top:17px;border-top:1px solid var(--cr-line, #273144);padding-top:6px;font-size:12px}
dl div{align-items:start;padding:8px 0;gap:16px}
dt{flex:none;color:var(--cr-muted, #99a9c1)}
dd{color:var(--cr-copy, #dce7fa);text-align:right;overflow-wrap:anywhere;min-width:0;font-variant-numeric:tabular-nums}
dd button{display:inline;word-break:break-all;text-align:right;user-select:text}
dd svg{display:inline;vertical-align:middle;margin-left:5px;color:var(--cr-blue, #9cb8e3)}
dd button:hover{color:var(--cr-blue, #adceff)}
button:disabled{opacity:.6;cursor:wait}
</style>
