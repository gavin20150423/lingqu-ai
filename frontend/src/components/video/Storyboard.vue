<template>
  <div class="story">
    <aside>
      <div class="hero"><PublicImage :src="artwork(4)" alt=""/>
        <div><small>示例分镜 · 15 秒</small><b>寂静信号</b>
          <button @click="sample">添加示例 <Icon name="plus" size="xs"/></button>
        </div>
      </div>
      <section>
        <div class="bar"><label for="script-input">脚本拆分</label>
          <input hidden type="file" ref="file" accept=".txt,.md,.json" @change="loadFile"/>
          <button @click="file?.click()"><Icon name="upload" size="xs"/>导入文件</button>
        </div>
        <textarea v-model="script" id="script-input" rows="7" maxlength="60000"
          placeholder="每行写一个镜头，或导入 TXT、Markdown 脚本。也可导入之前导出的 JSON 分镜。"/>
        <small>支持粘贴或导入 <a :href="toonflowSource" target="_blank" rel="noopener noreferrer">Toonflow 七列分镜表 ↗</a>，时长按整秒取整。</small>
        <button class="primary" :disabled="!script.trim()" @click="splitScript">添加到分镜</button>
      </section>
    </aside>
    <section class="board">
      <div class="bar">
        <div><h2>镜头清单</h2><small>{{ shots.length }} / {{ maxShots }} 个镜头 · 计划 {{ duration }} 秒</small></div>
        <button v-if="shots.length" class="reuse" @click="reuse"><Icon name="grid" size="sm"/>存为工作流</button>
        <button :disabled="!shots.length" @click="download"><Icon name="download" size="sm"/>导出分镜</button>
        <button class="primary" :disabled="shots.length>=maxShots" @click="append([makeShot('')])"><Icon name="plus" size="sm"/>新镜头</button>
      </div>
      <p class="note" :class="{error:!saved || error}" role="status">{{ error || (saved ? '分镜保存在此浏览器。发送到生成页后，请按模型支持的时长确认参数。' : '分镜保存失败，请导出分镜备份。') }}</p>
      <div v-if="!shots.length" class="welcome">
        <span><Icon name="grid" size="xl"/></span>
        <h3>从第一个镜头开始</h3>
        <p>按行拆分脚本，逐镜编辑画面、运镜和时长。</p>
        <button @click="sample">试用三镜头示例 <Icon name="arrowRight" size="sm"/></button>
      </div>
      <article v-for="(shot,i) of shots" :key="shot.id">
        <div class="bar">
          <b>镜头 {{ String(i+1).padStart(2,'0') }}</b>
          <button title="上移" :disabled="!i" @click="move(i,-1)"><Icon name="arrowUp" size="sm"/></button>
          <button title="下移" :disabled="i===shots.length-1" @click="move(i,1)"><Icon name="arrowDown" size="sm"/></button>
          <button title="复制镜头" :disabled="shots.length>=maxShots" @click="shots.splice(i+1,0,makeShot(shot.text,shot.seconds,shot.motion,shot))"><Icon name="copy" size="sm"/></button>
          <button title="删除镜头" @click="remove(i)"><Icon name="trash" size="sm"/></button>
        </div>
        <textarea v-model="shot.text" rows="3" :maxlength="maxPrompt" :aria-label="'镜头 '+(i+1)+' 画面描述'" placeholder="描述画面、人物、光线和动作…"/>
        <input class="caption" v-model="shot.caption" maxlength="180" :aria-label="'镜头 '+(i+1)+' 字幕'" placeholder="字幕或旁白（可选）"/>
        <p v-if="shot.requirements" class="note">{{shot.requirements}}</p>
        <div class="choices">
          <span v-if="shot.ratio">{{shot.ratio}}</span>
          <select aria-label="运镜" v-model="shot.motion"><option v-for="m in motions" :key="m">{{m}}</option></select>
          <label><input type="number" min="1" :max="Math.max(maxWorkflowSeconds,shot.seconds)" aria-label="计划时长" :value="shot.seconds" @change="setSeconds($event,shot)"/> 秒</label>
          <button :disabled="!shot.text.trim()" @click="emit('generate',shotPrompt(shot),shot.seconds,shot.ratio,shot.requirements)">去生成 <Icon name="arrowRight" size="xs"/></button>
        </div>
      </article>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { artwork } from '@/components/home/works'
import PublicImage from '@/components/common/PublicImage.vue'
import { makeShot, maxPrompt, maxShots, maxWorkflowSeconds, motions, readShots, scriptShots, shotPrompt, workflowShots, type Shot, type WorkflowShot } from './storyboard'
import { readToonflow, toonflowSource } from './workflows/toonflow'

const props = defineProps<{owner:number}>()
const emit = defineEmits<{generate:[prompt:string,seconds:number,ratio?:string,note?:string]; reuse:[rows:WorkflowShot[]]}>()
const storageKey = 'lingqu:story:v1:' + props.owner
const shots = ref<Shot[]>([])
const script = ref('')
const file = ref<HTMLInputElement>()
const error = ref('')
const saved = ref(true)
const duration = computed(()=>shots.value.reduce((n,shot)=>n+shot.seconds,0))
try {
  const raw = localStorage.getItem(storageKey)
  if (raw) {
    const data = JSON.parse(raw)
    shots.value = readShots(data.shots)
    if (typeof data.script === 'string') script.value = data.script
  }
} catch { error.value = '无法读取本机分镜。' }
watch([shots,script],()=>{
  try {
    localStorage.setItem(storageKey, JSON.stringify({shots:shots.value,script:script.value}))
    saved.value = true
  } catch { saved.value = false }
}, {deep:true})

function append(items:Shot[]) {
  if (!items.length) { error.value='没有可用镜头。'; return false }
  if (items.length+shots.value.length>maxShots) { error.value='镜头总数不能超过 50，请先导出并整理已有镜头。'; return false }
  error.value=''
  shots.value.push(...items)
  return true
}
function add(text:string, seconds?:number) {
  try { append([makeShot(text,seconds || 5)]) }
  catch { error.value='无法添加，请检查描述长度与时长。' }
}
function addBatch(rows:WorkflowShot[]):boolean {
  try {
    return append(workflowShots(rows).map(row=>makeShot(row.text,row.seconds,undefined,row)))
  } catch(e) {
    error.value=(e as Error).message
    return false
  }
}
function reuse() {
  const blank=shots.value.findIndex(shot=>!shot.text.trim())
  if(blank>=0){ error.value='镜头 '+(blank+1)+' 还没有画面描述。'; return }
  try {
    const rows=workflowShots(shots.value.map(shot=>({...shot,text:shotPrompt(shot)})))
    const ratios=new Set(rows.map(row=>row.ratio).filter(Boolean))
    const first=rows.find(row=>row.ratio)?.ratio
    if(first&&ratios.size>1&&!confirm('工作流统一使用一个画幅。要以 '+first+' 保存这组分镜吗？'))return
    if(first)rows[0].ratio=first
    error.value=''
    emit('reuse',rows)
  } catch(e) { error.value=(e as Error).message }
}
defineExpose({add,addBatch})
function sample() {
  append([
    makeShot('黎明前的雪山倒映在镜湖里，冰面上一名身披红斗篷的旅人缓慢前行。',4,'缓慢推近'),
    makeShot('镜头越过旅人肩头，巨大的黑色石碑从蓝色晨雾中显现，中央亮起一道红光。',6,'横向平移'),
    makeShot('一道红光在冰面蔓延，远山和星空在冰下重新亮起。旅人停下脚步。',5,'缓慢拉远'),
  ])
}
function setSeconds(e:Event, shot:Shot) {
  const input = e.target as HTMLInputElement
  shot.seconds = Math.min(Number(input.max), Math.max(1, Math.round(input.valueAsNumber || shot.seconds)))
  input.value = String(shot.seconds)
}
function move(i:number, step:number) {
  shots.value.splice(i+step,0,shots.value.splice(i,1)[0])
}
function remove(i:number) {
  if (!shots.value[i].text.trim() || confirm('删除这个镜头？')) shots.value.splice(i,1)
}
function splitScript() {
  try { if (append(readToonflow(script.value) ?? scriptShots(script.value))) script.value='' }
  catch(e) { error.value=(e as Error).message }
}
async function loadFile(e:Event) {
  const input = e.target as HTMLInputElement
  const data = input.files?.[0]
  input.value=''
  if (!data) return
  try {
    if (data.size>3*1024*1024) throw Error('文件过大，请导入 3 MB 以内的分镜文件。')
    const content = await data.text()
    append(data.name.toLowerCase().endsWith('.json') ? readShots(JSON.parse(content)) : readToonflow(content) ?? scriptShots(content))
  } catch(e) { error.value=e instanceof SyntaxError ? '请导入有效的 JSON 分镜文件。' : (e as Error).message }
}
function download() {
  const data = shots.value.map(({text,seconds,motion,caption,ratio,requirements,sourceId})=>({text,seconds,motion,caption,ratio,requirements,sourceId}))
  const url = URL.createObjectURL(new Blob([JSON.stringify(data,null,2)],{type:'application/json'}))
  const link=document.createElement('a')
  link.href=url
  link.download='分镜计划-'+Date.now()+'.json'
  link.click()
  setTimeout(()=>URL.revokeObjectURL(url),2000)
}
</script>
<style scoped>
.story{display:grid;grid-template-columns:minmax(300px,31%) minmax(0,1fr);align-items:start;gap:18px;color:var(--cr-ink, #eef4ff);font-size:13px}
aside,.board{min-width:0}
section,.hero{border:1px solid var(--cr-line, #2a3345);border-radius:17px;background:var(--cr-panel, #131924);overflow:hidden}
section{padding:20px}
.hero{height:205px;position:relative;margin-bottom:16px}
.hero img,.hero div{position:absolute;inset:0;width:100%;height:100%;object-fit:cover}
.hero div{display:flex;align-items:flex-start;justify-content:flex-end;flex-direction:column;background:linear-gradient(transparent 12%,rgba(8,10,17,.85));padding:20px}
.hero b{font-size:24px;margin:3px 0 12px;color:#eef4ff}
.hero small{color:#e8e6ee}
button,.bar,.choices,label{display:flex;align-items:center;gap:6px}
button{font-size:12px;justify-content:center;min-height:32px;padding:6px 10px;background:var(--cr-inset, #1d2637);border:1px solid var(--cr-line, #303c51);color:var(--cr-copy, #dbe7ff);border-radius:9px;transition:.18s}
button:hover:enabled{border-color:var(--cr-line-strong, #85baff);background:var(--cr-hover, #283c56)}
button:disabled{opacity:.42;cursor:not-allowed}
button.reuse{background:var(--cr-violet-soft, #22283f);color:var(--cr-violet, #c7c7ff);border-color:var(--cr-violet-line, #414c74)}
button.reuse:enabled:hover{background:var(--cr-violet-soft, #30375b);border-color:var(--cr-violet-line, #939df0)}
button.primary,.hero button{background:var(--cr-primary, #c0ddff);color:var(--cr-on-primary, #121b32);border:0;font-weight:600}
button.primary:enabled:hover,.hero button:hover{background:var(--cr-primary-hover, #94caff)}
.bar{flex-wrap:wrap}
.bar>:first-child{margin-right:auto}
.bar label,h2{font-size:16px;font-weight:600}
small,p{color:var(--cr-muted, #99a9c2);font-size:12px}
.note{margin:12px 0 16px}
.error{color:var(--cr-bad, #ffbb8b)}
textarea,select,.choices label,.caption{background:var(--cr-panel, #0d111b);color:var(--cr-ink, #eef3fc);border:1px solid var(--cr-control-line, #2e394f);border-radius:10px;padding:9px;font-size:13px;outline:none}
.caption{width:100%;margin-bottom:12px}
.caption:focus{border-color:var(--cr-focus, #8fa8fc)}
textarea{width:100%;resize:vertical;display:block;margin:12px 0;line-height:1.8}
textarea:focus,select:focus,.choices label:focus-within{border-color:var(--cr-focus, #8fa8fc)}
aside .primary{width:100%;min-height:38px}
.welcome{display:grid;place-items:center;justify-content:center;align-content:center;gap:10px;min-height:335px;border-radius:14px;border:1px dashed var(--cr-line, #33415a);background:radial-gradient(ellipse at top,var(--cr-panel-soft, #1a2439),transparent 78%)}
.welcome span{padding:14px;color:var(--cr-blue-deep, #a5beff);background:var(--cr-active, #263353);border-radius:17px}
.welcome h3{font-size:18px}
.welcome button{margin-top:10px}
article{padding:14px 16px;border-radius:13px;background:var(--cr-panel-soft, #181f2e);border:1px solid var(--cr-line, #30394d);margin-top:12px}
article b{color:var(--cr-copy, #c0d8ff);font-size:14px}
article .bar button{padding:6px;border-color:transparent;background:transparent}
.choices{flex-wrap:wrap;gap:9px}
.choices label{color:var(--cr-muted, #99aac5)}
.choices input{width:52px;background:none;outline:none;color:var(--cr-ink, white);padding:0;border:0}
.choices button{margin-left:auto;color:var(--cr-blue, #9cdcfe)}
@media(max-width:940px){.story{grid-template-columns:1fr}.hero{height:138px}.welcome{min-height:230px}section{padding:14px}article{padding:12px}.choices{gap:5px}}
</style>
