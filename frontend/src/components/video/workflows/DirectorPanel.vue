<template>
  <Teleport to="body">
    <dialog ref="panel" class="director-panel" aria-labelledby="director-title" @cancel.prevent="dismiss">
      <header class="toolbar">
        <div class="mark"><Icon name="sparkles" size="lg"/></div>
        <div>
          <h2 id="director-title">AI 分镜导演</h2>
          <p>从创意到可编辑的镜头脚本</p>
        </div>
        <button class="quiet close" aria-label="关闭分镜导演" @click="dismiss"><Icon name="x"/></button>
      </header>

      <div class="split">
        <aside>
          <fieldset :disabled="running">
            <div class="field-head"><label for="director-story">故事与主题</label>
              <span>{{brief.subject.length}} / 4000</span>
            </div>
            <textarea id="director-story" v-model="brief.subject" autofocus rows="4" maxlength="4000"
              placeholder="主角是谁？发生了什么？想让观众带走什么感受？"/>
            <div class="examples">
              <button v-for="tip in tips" :key="tip.title" :title="tip.subject" @click="loadTip(tip)">{{tip.title}}</button>
            </div>
            <label for="director-style">视觉风格</label>
            <input id="director-style" v-model="brief.style" maxlength="240" placeholder="例如，暖色逆光、颗粒胶片"/>
            <div class="numbers">
              <label>画幅
                <select v-model="brief.ratio" aria-label="分镜画幅">
                  <option v-for="ratio in ratios" :key="ratio">{{ratio}}</option>
                </select>
              </label>
              <label>镜头数
                <input v-model.number="brief.count" aria-label="分镜镜头数" type="number" min="1" max="12"/>
              </label>
              <label>总时长（秒）
                <input v-model.number="brief.duration" aria-label="分镜总时长" type="number" :min="brief.count" :max="brief.count*30"/>
              </label>
            </div>
            <span class="field-title">叙事节奏</span>
            <div class="pacing" role="group" aria-label="节奏">
              <button v-for="p in paces" :key="p.value" :aria-pressed="brief.pace===p.value"
                @click="brief.pace=p.value">{{p.label}}</button>
            </div>
            <div v-if="times.length" class="timeline" aria-label="预计镜头时长">
              <span v-for="(duration,i) in times" :key="i" :style="{flexGrow:duration}"
                :title="'镜头 '+(i+1)+' · '+duration+' 秒'">{{duration}}s</span>
            </div>
            <p v-else class="warn">请设置 1 至 12 个镜头，每镜 1 至 30 秒，时长为整数。</p>
            <div class="field-head">
              <label for="director-model">编写模型</label>
              <button class="quiet" :disabled="loading" @click="connect()"><Icon name="refresh" size="xs"/>刷新</button>
            </div>
            <select v-if="keys.length>1" aria-label="对话分组" :value="keyId" :disabled="loading" @change="changeKey">
              <option v-for="item in keys" :key="item.id" :value="item.id">
                {{ displayWorkspaceName(item.group?.name || '对话分组') }} · {{ displayWorkspaceName(item.name) }}
              </option>
            </select>
            <select id="director-model" v-model="model" :disabled="loading || !models.length">
              <option v-if="!models.length" value="">{{loading?'正在读取模型…':'暂无对话模型'}}</option>
              <option v-for="id in models" :key="id" :value="id">{{ pretty(id) }}</option>
            </select>
            <p v-if="connection" class="warn" role="alert">{{connection}}</p>
          </fieldset>
          <div class="write-actions">
            <p class="billing">编写或改写时会向所选模型发送创作资料，按对话用量计费。不会自动生成视频。</p>
            <button v-if="running" class="stop" @click="stop"><i/>停止编写</button>
            <button v-else class="write" :disabled="!canWrite" @click="write()">
              <Icon name="sparkles" size="sm"/>{{rows.length?'重新编写分镜':'编写分镜'}}
            </button>
          </div>
        </aside>

        <section ref="preview" aria-label="分镜预览">
          <div class="review-head">
            <h3>镜头脚本</h3>
            <span v-if="rows.length">{{rows.length}} 镜 · {{duration}} 秒 · {{resultRatio}}</span>
            <button v-if="previous && !running" class="quiet" @click="restore">恢复上一版</button>
            <button v-if="rows.length && !running" class="quiet" @click="selectAll">{{allChosen?'取消全选':'全选'}}</button>
          </div>
          <p v-if="running" role="status" class="live"><i/>{{progress}}</p>
          <p v-if="issue" role="alert" class="warn">{{issue}}</p>
          <div v-if="!rows.length" class="example">
            <div class="film">
              <PublicImage :src="artwork(4)" alt="雪山与冰湖上发出微光的巨碑"/>
              <div><span>分镜示例</span><b>寂静信号</b></div>
              <small>01 / 03</small>
            </div>
            <h4>远景 · 缓慢推进 · 5 秒</h4>
            <p>雪山倒映在结冰的湖面，红斗篷旅人向远处的巨碑走去。镜头沿冰面缓慢推进，碑身中央亮起一线红光。</p>
            <blockquote>「有人在回应我们。」</blockquote>
            <button v-if="!running" class="quiet" @click="loadTip(tips[0])">用这个故事开始 <Icon name="arrowRight" size="xs"/></button>
          </div>
          <article v-for="(shot,i) in rows" :key="i" :class="{unpicked:!shot.chosen}">
            <div class="shot-bar">
              <label><input type="checkbox" v-model="shot.chosen" :disabled="running"/>
                镜头 {{String(i+1).padStart(2,'0')}}</label>
              <label><input v-model.number="shot.seconds" type="number" min="1" max="30"
                :disabled="running" :aria-label="'镜头 '+(i+1)+' 秒数'"/>秒</label>
              <button :disabled="running" class="quiet" :aria-expanded="rewrite===i" @click="pickRewrite(i)">
                <Icon name="edit" size="xs"/>{{rewrite===i?'收起':'单镜改写'}}
              </button>
            </div>
            <textarea v-model="shot.text" :disabled="running" :aria-label="'镜头 '+(i+1)+' 画面描述'"
              maxlength="600" rows="4" placeholder="填写画面、动作与运镜"/>
            <input v-model="shot.caption" :disabled="running" maxlength="60" :aria-label="'镜头 '+(i+1)+' 字幕'"
              placeholder="字幕或旁白（可选）"/>
            <div v-if="rewrite===i" class="revision">
              <input v-model="note" maxlength="300" :disabled="running" placeholder="例如，改成第一人称视角" aria-label="改写要求"/>
              <button :disabled="!canWrite || !note.trim() || !valid(shot)" @click="write(i)">改写此镜</button>
            </div>
            <p v-if="!valid(shot)" class="warn">请填写画面描述和 1 至 30 秒的整数时长。</p>
          </article>
        </section>
      </div>
      <footer>
        <div>
          <strong>已选 {{selected.length}} 镜 · {{selectedDuration}} 秒</strong>
          <p>{{tokens ? '本次编写共用 '+tokens.toLocaleString()+' Token' : '采纳前可调整描述、时长和字幕'}}</p>
        </div>
        <button class="apply" :disabled="!canApply" @click="apply">采纳分镜<Icon name="arrowRight" size="sm"/></button>
      </footer>
    </dialog>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import { readModels, streamChat } from '@/api/studioChat'
import { workspaceKeys, verifyChatKey, supports, usableKey } from '@/api/workspaceKeys'
import { useAuthStore } from '@/stores'
import type { ApiKey } from '@/types'
import { pretty } from '@/components/studio/chat/catalog'
import { displayWorkspaceName } from '@/components/studio/preview'
import Icon from '@/components/icons/Icon.vue'
import { artwork } from '@/components/home/works'
import PublicImage from '@/components/common/PublicImage.vue'
import { directorTurns, scriptModel, shotStream, shotTimes, type DirectorBrief, type DirectorShot } from './director'

const props = defineProps<{owner:number;initial:string;styleHint:string;ratio:string}>()
const emit = defineEmits<{apply:[shots:DirectorShot[],ratio:string];close:[]}>()
const auth = useAuthStore()
const panel = ref<HTMLDialogElement>()
const preview = ref<HTMLElement>()
const ratios = ['16:9','9:16','1:1','4:3','3:4','21:9']
const paces = [
  {label:'均匀',value:'steady'}, {label:'渐快',value:'faster'}, {label:'渐慢',value:'slower'}
] as const
const tips = [
  {title:'科幻短片',subject:'雪山脚下，一位红斗篷旅人收到来自冰湖黑色巨碑的信号。他敲击冰层，远处星河逐渐显现。',style:'冷灰蓝雪山，红色光线点缀，电影感写实'},
  {title:'新品广告',subject:'一双轻量跑鞋从设计草图走向城市街道，落脚时露出回弹结构，清晨第一束阳光照亮鞋面。',style:'高速摄影，利落的轮廓光，城市运动广告'},
  {title:'旅行纪实',subject:'清晨的海边小镇逐渐苏醒。沿着鱼市的声音穿过旧巷，看见一家人将船推入浅海。',style:'手持跟拍，自然光，低饱和胶片'},
]
const brief = reactive<DirectorBrief>({
  subject:props.initial.slice(0,4000),
  style:props.styleHint.slice(0,240),
  ratio:ratios.includes(props.ratio)?props.ratio:ratios[0],
  count:4, duration:20, pace:'steady',
})
const times = computed(()=>shotTimes(brief))
const keys = shallowRef<ApiKey[]>([])
const keyId = ref<number>()
const models = shallowRef<string[]>([])
const model = ref('')
const active = computed(()=>keys.value.find(item=>item.id===keyId.value))
const loading = ref(false)
const connection = ref('')
const running = ref(false)
const issue = ref('')
const progress = ref('')
const tokens = ref(0)
type Row = DirectorShot & { chosen:boolean }
const rows = ref<Row[]>([])
const resultRatio = ref(brief.ratio)
const previous = ref<{rows:Row[];ratio:string}>()
const rewrite = ref<number>()
const note = ref('')
const selected = computed(()=>rows.value.filter(row=>row.chosen))
const allChosen = computed(()=>rows.value.length===selected.value.length)
const total = (list:Row[])=>list.reduce((sum,row)=>sum+Number(row.seconds || 0),0)
const duration = computed(()=>total(rows.value))
const selectedDuration = computed(()=>total(selected.value))
const valid = (shot:DirectorShot)=>!!shot.text.trim() && Number.isInteger(shot.seconds) &&
  shot.seconds>=1 && shot.seconds<=30 && shot.text.length<=600 && shot.caption.length<=60
const canApply = computed(()=>!running.value && selected.value.length>0 && selected.value.every(valid))
const canWrite = computed(()=>!loading.value && !running.value && !!brief.subject.trim() &&
  !!times.value.length && !!active.value && models.value.includes(model.value))
let request:AbortController|undefined
let dead = false
const owner = props.owner
const signedIn = ()=>!dead && auth.user?.id===owner && props.owner===owner

function newTask() {
  request?.abort()
  request = new AbortController()
  return request.signal
}
function loadTip(tip:typeof tips[number]) {
  if (brief.subject.trim() && !confirm('用示例替换当前的故事和风格？')) return
  brief.subject=tip.subject
  brief.style=tip.style
  brief.count=3
  brief.duration=15
}
function pickRewrite(index:number) {
  rewrite.value=rewrite.value===index ? undefined : index
  note.value=''
}
function selectAll() {
  const chosen=!allChosen.value
  rows.value.forEach(row=>{row.chosen=chosen})
}
function restore() {
  if (!previous.value || running.value) return
  rows.value=previous.value.rows
  resultRatio.value=previous.value.ratio
  previous.value=undefined
  issue.value=''
  tokens.value=0
  rewrite.value=undefined
}
function apply() {
  if (!canApply.value || !signedIn()) return
  emit('apply',selected.value.map(({text,seconds,caption})=>({text:text.trim(),seconds,caption:caption.trim()})),resultRatio.value)
}

function changeKey(event:Event) {
  void connect(Number((event.target as HTMLSelectElement).value))
}
async function connect(chosen?:number) {
  if (!signedIn() || running.value) return
  const signal = newTask()
  const priorModel=model.value
  const priorKey=chosen ?? keyId.value
  loading.value=true
  connection.value=''
  model.value=''
  models.value=[]
  try {
    if (!chosen) {
      keys.value=[]
      const result=await workspaceKeys(owner,'chat',()=>auth.user?.id)
      if (signal.aborted || !signedIn()) return
      keys.value=result.filter(item=>usableKey(item,owner) && supports(item,'chat'))
    }
    keyId.value=keys.value.find(item=>item.id===priorKey)?.id ?? keys.value[0]?.id
    const key=active.value
    if (!key) {connection.value='没有可用的对话分组，请检查密钥。';return}
    const result=await readModels(key.key,signal)
    if (signal.aborted || !signedIn()) return
    models.value=result.map(item=>item.id).filter(scriptModel)
    model.value=(models.value.includes(priorModel)?priorModel:models.value[0]) || ''
    if (!model.value) connection.value='当前分组没有可用的编写模型。'
  } catch {
    if (!signal.aborted && signedIn()) connection.value='无法读取对话模型，请检查分组和密钥后刷新。'
  } finally {
    if (!signal.aborted && signedIn()) loading.value=false
  }
}
async function write(index?:number) {
  const key=active.value
  if (!key || !signedIn() || !canWrite.value) return
  if (!usableKey(key,owner) || !supports(key,'chat')) {
    connection.value='当前密钥不可用，请刷新模型。'
    return
  }
  const edit=index!==undefined ? {index,shots:rows.value,note:note.value.trim()} : undefined
  if (edit && (!edit.note || !valid(rows.value[edit.index]))) return
  const schedule = edit ? [rows.value[edit.index].seconds] : times.value
  const messages = directorTurns(edit ? {...brief,ratio:resultRatio.value} : brief, edit)
  const signal=newTask()
  running.value=true
  issue.value=''
  progress.value='正在连接编写模型…'
  if (!edit) {
    void nextTick(()=>{
      if (signal.aborted || !preview.value) return
      preview.value.scrollTop=0
      if (window.innerWidth<=820) preview.value.scrollIntoView?.({block:'start'})
    })
  }
  tokens.value=0
  let count=0
  let sent=false
  const feed=shotStream(schedule,shot=>{
    if (signal.aborted || !signedIn()) return
    if (!count) {
      previous.value=rows.value.length ? {rows:rows.value.map(row=>({...row})),ratio:resultRatio.value} : undefined
      if (!edit) {
        rows.value=[]
        rewrite.value=undefined
        resultRatio.value=brief.ratio
      }
    }
    if (edit) {
      Object.assign(rows.value[edit.index],shot)
      rewrite.value=undefined
      note.value=''
    } else {
      rows.value.push({...shot,chosen:true})
    }
    count++
    progress.value=count===schedule.length?'正在收尾…':'已完成 '+count+' / '+schedule.length+' 镜'
  })
  try {
    await verifyChatKey(key,()=>auth.user?.id)
    if (signal.aborted || !signedIn()) return
    sent=true
    progress.value=edit?'正在改写镜头 '+(edit.index+1)+'…':'正在设计镜头…'
    const {usage}=await streamChat(key.key,model.value,messages,signal,feed,Math.max(2048,schedule.length*450))
    if (signal.aborted || !signedIn()) return
    if (usage) tokens.value=usage.input+usage.output+(usage.cached || 0)
    if (!count) issue.value='没有读到完整的分镜，请调整故事或切换编写模型。'
    else if (count<schedule.length) issue.value='模型仅返回 '+count+' 个完整镜头，已保留这些镜头。'
  } catch {
    if (signal.aborted || !signedIn()) return
    issue.value=sent?'编写未完成。已有镜头已保留，请先核对使用记录。':'当前密钥不可用，请刷新模型。'
  } finally {
    if (!signal.aborted && signedIn()) running.value=false
  }
}
function stop() {
  request?.abort()
  running.value=false
  issue.value='已停止编写。已完成的镜头可以继续编辑。'
}
function dispose() {
  dead=true
  request?.abort()
  keys.value=[]
  rows.value=[]
  previous.value=undefined
  panel.value?.close?.()
}
function dismiss() {
  if ((rows.value.length || running.value) && !confirm('关闭后将丢弃未采纳的分镜，确定关闭吗？')) return
  dispose()
  emit('close')
}
watch([()=>props.owner,()=>auth.user?.id],()=>{
  if (!signedIn() && !dead) {
    dispose()
    emit('close')
  }
},{flush:'sync'})
onMounted(()=>{
  if (!signedIn()) { emit('close');return }
  panel.value?.showModal?.()
  void connect()
})
onBeforeUnmount(dispose)
</script>

<style scoped>
.director-panel {
  --muted:var(--cr-muted, #9ea9bf); --rule:var(--cr-line, #2a3140); --active:var(--cr-blue, #accaff);
  margin:auto; border-radius:20px; padding:0; color-scheme:var(--cr-scheme, dark);
  width:min(1020px,95vw); height:min(812px,94dvh); max-width:none; max-height:none;
  border:1px solid var(--cr-line, #353d50); background:var(--cr-panel, #10141d); color:var(--cr-ink, #ebf1ff); font-size:13px;
  box-shadow:0 30px 90px var(--cr-shadow-raised, #0008); overflow:hidden; line-height:1.5
}
.director-panel[open]{display:flex;flex-direction:column}
.director-panel::backdrop{background:var(--cr-backdrop, #02050cb8);backdrop-filter:blur(9px)}
.toolbar,.field-head,.examples,.numbers,.pacing,.timeline,.review-head,.shot-bar,.revision,button,footer,.live {
  display:flex;align-items:center;gap:10px
}
.toolbar,footer{padding:15px 22px;background:var(--cr-panel-soft, #151a25);flex:none}
.toolbar{border-bottom:1px solid var(--rule)}
.toolbar p,footer p,.field-head span,.review-head span,.billing{font-size:12px;color:var(--muted)}
.mark{display:grid;place-items:center;background:linear-gradient(130deg,var(--cr-inset, #233956),var(--cr-inset, #353051));color:var(--cr-ink, #bcd8ff);border:1px solid var(--cr-line, #394561);border-radius:13px;width:42px;height:42px}
h2{font-size:17px;font-weight:650}
h3,h4{font-size:15px;font-weight:600}
b,strong{font-weight:600}
.close{margin-left:auto;height:34px;width:34px}
.split{display:grid;grid-template-columns:38% minmax(0,1fr);flex:1;min-height:0}
aside,section{padding:20px 22px;overflow:auto;overscroll-behavior:contain;scrollbar-width:thin;scrollbar-color:var(--cr-scroll, #363e51) transparent}
aside{background:var(--cr-panel-soft, #131822);border-right:1px solid var(--rule);display:flex;flex-direction:column;overflow:hidden;padding-bottom:15px}
section{background:radial-gradient(ellipse at 50% 0%,var(--cr-panel, #161e30),transparent 70%)}
fieldset{padding:3px 6px 5px;margin:-3px -6px 0;min-width:0;min-height:0;border:0;overflow-y:auto;scrollbar-width:thin;scrollbar-color:var(--cr-scroll, #363e51) transparent}
.field-head{justify-content:space-between}
.field-head .quiet{padding:0}
label,.field-title{display:block;font-weight:550}
select,input:not([type=checkbox]),textarea {
  display:block;width:100%;min-width:0;padding:9px 11px;background:var(--cr-panel, #0d111a);border:1px solid var(--cr-control-line, #303949);
  outline:0;border-radius:10px;color:var(--cr-ink, #e2e9f8);font-size:13px;line-height:1.6;transition:border-color .15s,box-shadow .15s
}
select,input,textarea{margin-top:7px}
input[type=checkbox]{margin:0;accent-color:var(--cr-blue, #a6caff);width:15px;height:15px}
textarea{resize:vertical;min-height:72px}
textarea::placeholder,input::placeholder{color:var(--cr-subtle, #828fa6)}
select:focus,input:not([type=checkbox]):focus,textarea:focus{border-color:var(--cr-focus, #8cb7ff);box-shadow:0 0 0 3px var(--cr-ring, #81b7f416)}
button{justify-content:center;padding:7px 10px;gap:6px;border-radius:9px;font-size:12px;background:var(--cr-inset, #20283a);border:1px solid var(--cr-line, #313a50);color:var(--cr-copy, #d3e2fc);transition:.15s}
button.quiet{background:transparent;border-color:transparent;color:var(--active)}
button:enabled:hover{background:var(--cr-hover, #2b364d);color:var(--cr-blue, #f7faff)}
button:focus-visible{outline:2px solid var(--active)}
button:disabled,input:disabled,textarea:disabled,select:disabled{cursor:not-allowed;opacity:.55}
.examples{gap:6px;flex-wrap:wrap;margin:9px 0 12px}
.examples button{padding:5px 9px;border-radius:16px}
.numbers{gap:9px;margin:12px 0}
.numbers label{flex:1;min-width:0;white-space:nowrap}
.numbers select,.numbers input{padding:8px}
.pacing{padding:4px;margin:7px 0 10px;background:var(--cr-inset, #0c1018);gap:3px;border-radius:10px}
.pacing button{flex:1;background:none;border:1px solid transparent;padding:5px;border-radius:7px;color:var(--muted)}
.pacing button[aria-pressed=true]{background:var(--cr-active, #243250);color:var(--cr-blue-deep, #d3e6ff);border-color:var(--cr-active-line, #364e72)}
.timeline{gap:3px;margin-bottom:12px}
.timeline span{font-variant-numeric:tabular-nums;flex-basis:0;overflow:hidden;text-align:center;color:var(--cr-blue, #c8e4ff);background:var(--cr-inset, #263d5a);border-radius:4px;font-size:11px;line-height:24px}
.timeline span:nth-child(even){color:var(--cr-violet, #dfdcff);background:var(--cr-violet-soft, #423b67)}
.write-actions{margin-top:auto;flex:none}
.billing{padding-top:10px;line-height:1.7}
button.write,button.stop,button.apply{background:linear-gradient(104deg,var(--cr-primary, #9edbff),var(--cr-primary-end, #adaaff));color:var(--cr-on-primary, #121b33);font-weight:650;font-size:13px;padding:11px 15px;border:0}
button.write,button.stop{width:100%;margin-top:10px}
button.write:enabled:hover,button.apply:enabled:hover{background:var(--cr-primary-hover, #c1daff);color:var(--cr-on-primary, #142441)}
button.stop{background:var(--cr-bad-soft, #43323e);color:var(--cr-bad, #ffccce)}
.stop i{background:currentColor;width:9px;height:9px;border-radius:2px}
.review-head{min-height:34px;flex-wrap:wrap}
.review-head button:first-of-type,.shot-bar button{margin-left:auto}
.review-head button,.shot-bar button{padding:5px}
.example{margin:22px auto;max-width:480px}
.film{position:relative;aspect-ratio:2/1;overflow:hidden;border-radius:15px;border:1px solid var(--cr-line, #414b5e)}
.film img,.film div{position:absolute;inset:0;width:100%;height:100%;object-fit:cover}
.film div{display:flex;flex-direction:column;justify-content:flex-end;padding:16px;background:linear-gradient(15deg,#040811ed,transparent 68%)}
.film b{font-size:23px;color:#ebf1ff}
.film span,.film small{font-size:12px;color:#d2e5ff}
.film small{position:absolute;top:14px;right:14px;padding:3px 8px;border-radius:7px;background:#111829ce}
.example h4{margin:20px 0 8px}
.example p{line-height:1.9;color:var(--cr-copy, #c0cee5)}
.example blockquote{margin:13px 0;padding:11px;color:var(--cr-copy, #bfcffd);background:var(--cr-panel-soft, #1a2132);border-left:2px solid var(--cr-line, #818dbc)}
.example button{padding-inline:0}
.live,.warn{border-radius:8px;font-size:12px;padding:9px 11px;margin:9px 0}
.live{background:var(--cr-panel, #1d2c45);color:var(--cr-blue, #c3dbff)}
.live i{height:8px;width:8px;background:var(--cr-blue, #89d4ff);border-radius:50%;box-shadow:0 0 10px var(--cr-shadow, #62b5ff)}
.warn{background:var(--cr-bad-soft, #372630);color:var(--cr-bad, #ffbfaf)}
article{margin-top:13px;padding:14px;border:1px solid var(--cr-line, #3b4862);border-radius:14px;background:var(--cr-panel-soft, #171e2c)}
article.unpicked{border-color:var(--cr-line, #2c3445);background:var(--cr-panel-soft, #141823)}
.shot-bar label{display:flex;align-items:center;gap:7px;color:var(--cr-copy, #c9ddff)}
.shot-bar input[type=number]{width:57px;padding:4px 6px;margin:0;border-radius:7px}
article textarea{margin-top:12px}
.revision{margin-top:10px}
.revision input{margin-top:0}
.revision button{flex:none}
footer{border-top:1px solid var(--rule);justify-content:space-between;gap:7px}
button.apply{min-width:124px}
@media(max-width:820px){
  .director-panel{width:100vw;height:100dvh;border:none;border-radius:0}
  .toolbar,footer{padding:12px 14px}
  .split{display:block;overflow:auto;overscroll-behavior:contain}
  aside,section{overflow:visible;padding:16px;border:0}
  aside{border-bottom:1px solid var(--rule)}
  fieldset{overflow:visible;padding:0;margin:0}
  section{min-height:200px;scroll-margin-top:65px}
  .example{margin:12px auto}
  .shot-bar{gap:7px}
  .review-head{gap:5px}
  article{padding:11px}
  button.apply{min-width:104px;padding:11px 9px}
  footer{padding-bottom:max(12px,env(safe-area-inset-bottom))}
}
</style>
