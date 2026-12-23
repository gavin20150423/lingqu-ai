<template>
  <UserWorkspaceLayout hide-announcement>
    <div class="image-workshop" @dragover.prevent @drop.prevent="drop" @paste="paste">
      <nav class="panes">
        <button v-for="(title,i) in ['生成设置','创作画布','我的作品']" :key="title" :aria-pressed="pane===i" @click="pane=i">{{ title }}</button>
        <button :disabled="locked" @click="reset" aria-label="新建画布"><Icon name="plus" size="sm"/>新建</button>
      </nav>
      <aside class="settings" :class="{visible:pane===0}">
        <header><span class="magic"><Icon name="sparkles"/></span><b>图像创作</b>
          <button :disabled="locked" @click="reset" title="新建画布"><Icon name="plus" size="sm"/>新建</button>
        </header>
        <div class="fields">
          <div v-if="problem" class="notice" role="alert">{{ problem }}<button @click="connect">重新连接</button></div>
          <label v-if="keys.length>1" class="channel">创作分组
            <select :value="keyId" @change="switchKey" :disabled="locked || loading" aria-label="创作分组">
              <option v-for="k in keys" :key="k.id" :value="k.id">{{ displayWorkspaceName(k.group?.name || '') }} · {{ displayWorkspaceName(k.name) }}</option>
            </select>
          </label>
          <section class="model-field">
            <div class="row"><b>生成模型</b><small v-if="cap">{{ cap.family }}</small></div>
            <button class="model-switch" aria-label="生成模型" aria-haspopup="listbox" :aria-expanded="choosing"
              :disabled="loading || !models.length || locked" @click="choosing=!choosing" @keydown.esc="choosing=false">
              <ModelIcon :model="model" size="26px"/><span><b>{{ cap?.label || (loading?'正在连接…':'暂无可用模型') }}</b>
                <small v-if="cap">{{ cap.requiresReference?'图像编辑':cap.maxReferences?'文生图 · 图生图':'文生图' }}{{ cap.mask?' · 局部重绘':'' }}</small></span><Icon name="chevronDown" size="sm"/>
            </button>
            <div v-if="choosing" class="model-list" role="listbox" aria-label="选择图像模型" @keydown.esc="choosing=false">
              <div v-for="[family,list] in modelGroups" :key="family">
                <small>{{family}}</small>
                <button v-for="entry in list" :key="entry.id" role="option" :aria-selected="model===entry.id" :title="entry.id" @click="selectModel(entry.id)">
                  <ModelIcon :model="entry.id" size="19px"/><span>{{ entry.cap.label }}</span>
                  <small>{{entry.cap.maxReferences ? '最多 '+entry.cap.maxReferences+' 图' : '仅文本'}}</small>
                  <Icon v-if="entry.id===model" name="check" size="sm"/>
                </button>
              </div>
            </div>
          </section>
          <section>
            <div class="row">
              <label for="prompt">画面描述</label><small>{{ prompt.length }} / 4000</small>
              <button :disabled="locked" @click="inspire()"><Icon name="lightbulb" size="sm"/>换个灵感</button>
              <button v-if="prompt" :disabled="locked" @click="prompt=''" aria-label="清空描述"><Icon name="trash" size="xs"/></button>
            </div>
            <ReferencePrompt id="prompt" ref="promptBox" v-model="prompt" :rows="4" :maxlength="4000" :disabled="locked"
              :library="!!remaining" :references="mentions" @library="picking=true" @add="browseMention" @files="addImages($event,true)"
              :placeholder="reference?(cap?.mask?'描述保留的细节，或涂抹后说明修改区域…':'输入 @ 引用图片，描述保留或改变的内容…'):'描绘主体、风格、构图和光线，输入 @ 引用图片…'"
              @keydown.ctrl.enter.prevent="submit" @keydown.meta.enter.prevent="submit"/>
            <button v-if="missing.length" :disabled="locked" class="brush-launch" @click="clearMissing">清除失效引用</button>
          </section>
          <section v-if="maxReferences || references.length">
            <div class="row"><b>参考图 <em v-if="cap?.requiresReference">必选</em></b><small>{{ references.length }} / {{ maxReferences }}</small>
              <button :disabled="locked || !remaining" @click="picking=true"><Icon name="grid" size="xs"/>素材库</button>
            </div>
            <input type="file" hidden ref="upload" :multiple="remaining>1" accept="image/png,image/jpeg,image/webp" @change="chooseFile" @cancel="quoteFile=false"/>
            <div class="ref-list">
              <div class="ref" v-for="(pic,i) in references" :key="pic.url">
                <button :disabled="locked" :title="i?'设为主图':'查看主图'" @click="promote(i)"><img :src="pic.url" :alt="'参考图 '+(i+1)"/><small>{{i?i+1:'主图'}}</small></button>
                <button :aria-label="'移除参考图 '+(i+1)" :disabled="locked" @click="reorder(()=>removeReference(i))"><Icon name="x" size="xs"/></button>
              </div>
              <button v-if="remaining" class="drop" :class="{wide:!reference}" :disabled="locked" @click="quoteFile=false;upload?.click()">
                <Icon :name="reference?'plus':'upload'" size="sm"/><span v-if="!reference">{{preparing?'正在处理…':'上传、拖放或粘贴图片'}}</span>
              </button>
            </div>
            <button v-if="reference && cap?.mask" class="brush-launch" :disabled="locked" @click="pane=1;brush=true"><Icon name="edit" size="sm"/>涂抹主图需要修改的区域</button>
            <p v-if="!loading && !cap" class="hint">可先编排图片和描述，选择可用模型后才能生成。</p>
            <p v-else-if="tooMany && cap" class="notice">该模型最多支持 {{cap.maxReferences}} 张参考图，请移除多余图片或切换模型。</p>
          </section>
          <section v-if="cap && Object.keys(cap.sizes).length">
            <div class="row"><b>画幅</b><small>{{ size.includes('x')?size.replace('x',' × '):cap.sizes[size] }}</small></div>
            <div class="options ratios">
              <button v-for="(ratio,value) in cap.sizes" :key="value" :aria-pressed="size===value" :disabled="locked" :title="value" @click="size=value">
                <i :style="ratioBox(ratio)"/>{{ratio}}
              </button>
            </div>
          </section>
          <section v-if="cap && Object.keys(cap.qualities).length">
            <div class="row"><b>{{ cap.qualityLabel }}</b></div>
            <div class="options"><button v-for="(label,value) in cap.qualities" :key="value" :aria-pressed="quality===value" :disabled="locked" @click="quality=value">{{ label }}</button></div>
          </section>
          <p class="hint" v-if="cap?.hint">{{ cap.hint }}</p>
        </div>
        <footer>
          <button class="generate" :disabled="!ready" @click="submit"><Icon :name="busy?'clock':'sparkles'"/>
            {{ busy ? '生成中 · '+elapsed+' 秒' : preparing ? '正在处理…' : strokes.length ? '生成局部修改' : reference ? '生成修改图' : '生成图片' }}
          </button>
          <small>每次 1 张 · 按模型计费<span>Ctrl + Enter</span></small>
        </footer>
      </aside>
      <section class="canvas" :class="{visible:pane!==0}">
        <header class="stage-head">
          <button :aria-pressed="pane!==2" @click="pane=1"><Icon name="image" size="sm"/>画布</button>
          <button :aria-pressed="pane===2" @click="pane=2"><Icon name="grid" size="sm"/>我的作品 <small>{{works.length}}</small></button>
          <div class="spacer"/>
          <button v-if="selected && !reference && pane!==2" :disabled="!!saving" @click="saveToLibrary(selected)"><Icon name="grid" size="sm"/>{{ saving===selected.id ? '保存中…' : '存入素材库' }}</button>
          <button v-if="selected && !reference && pane!==2 && !job?.unsaved" :disabled="locked" @click="$router.push({path:'/videos',query:{tab:'edit',art:selected.id}})"><Icon name="play" size="sm"/>加入剪辑</button>
          <button v-if="source && pane!==2 && !reference && cap?.maxReferences" :disabled="locked" @click="useReference"><Icon name="edit" size="sm"/>继续编辑</button>
          <button v-if="source && pane!==2" title="下载原图" aria-label="下载原图" @click="download"><Icon name="download" size="sm"/></button>
        </header>
        <div v-show="pane!==2" class="stage" :class="{showcase:!source&&!busy}" ref="stage" @wheel.ctrl.prevent="zoomBy($event.deltaY>0?-0.1:0.1)">
          <div v-if="source" v-show="!busy" class="sheet" :style="{width:frame.width+'px',height:frame.height+'px'}">
            <img :src="source" alt="画布预览" draggable="false" @load="measure" />
            <canvas v-if="reference && cap?.mask" ref="mask" :class="{paint:brush && !locked}" :width="reference.width" :height="reference.height"
              @pointerdown="startPaint" @pointermove="paint" @pointercancel="finish" @pointerup="finish" @lostpointercapture="finish" />
          </div>
          <div v-else-if="!busy" class="inspiration">
            <div class="feature">
              <PublicImage :key="featured.id" :src="artwork(index)" :alt="featured.title[0]"/>
              <div class="caption">
                <span><Icon name="sparkles" size="sm"/>灵感展廊 · {{featured.kind[0]}}</span>
                <h2>{{ featured.title[0] }}</h2>
                <p>{{ featured.line[0] }}</p>
                <button @click="inspire(index)">使用提示词<Icon name="arrowRight" size="sm"/></button>
              </div>
              <div class="arrows"><button aria-label="上一张" @click="step(-1)"><Icon name="chevronLeft" size="sm"/></button><button aria-label="下一张" @click="step(1)"><Icon name="chevronRight" size="sm"/></button></div>
            </div>
            <div class="moods">
              <button v-for="(item,i) in ideas" :key="item.id" :aria-pressed="index===i" @click="index=i">
                <PublicImage :src="artwork(i)" alt=""/><span>{{item.title[0]}}</span>
              </button>
            </div>
          </div>
          <div v-if="job?.pending" class="workshop-progress" role="status" aria-live="polite">
            <div class="progress-card">
              <div class="progress-visual" aria-hidden="true"><i/><Icon name="sparkles" size="lg"/></div>
              <div class="progress-copy"><span class="progress-kicker">生成任务进行中</span><b>{{ job.pending.editing ? '正在按描述修改图片' : '正在把描述变成画面' }}</b><p>{{ pretty(job.pending.model) }} · {{ job.pending.size.replace('x',' × ') }}</p></div>
              <div class="progress-track"><i/></div>
              <div class="progress-steps"><span class="done">已提交</span><span class="active">生成中 · {{ elapsed }} 秒</span><span>自动保存到作品库</span></div>
              <p class="progress-prompt">{{ job.pending.prompt }}</p>
            </div>
          </div>
        </div>
        <div v-if="source && pane!==2 && !busy" class="controls">
          <template v-if="reference && cap?.mask">
            <button :disabled="locked" :aria-pressed="brush" @click="brush=!brush"><Icon name="edit" size="sm"/>{{ brush ? '退出画笔' : '开启画笔' }}</button>
            <input v-if="brush" type="range" v-model.number="radius" :disabled="locked" min="5" max="70" aria-label="画笔大小"/>
            <button :disabled="!strokes.length || locked" @click="undo">撤销</button>
            <button :disabled="!strokes.length || locked" @click="clearMask">清空</button>
          </template>
          <button title="缩小" @click="zoomBy(-.2)">−</button>
          <button title="适应画布" @click="zoom=1">{{ Math.round(zoom*100) }}%</button>
          <button title="放大" @click="zoomBy(.2)">＋</button>
          <button v-if="selected && !reference" @click="reuse()" :disabled="locked">复用参数</button>
        </div>
        <p class="paint-hint" v-if="brush && reference && !busy && pane!==2">{{ strokes.length?'蓝色区域将按描述修改，其余区域尽量保留。':'在主图上拖动画笔，涂蓝要修改的区域。' }}</p>
        <div v-if="pane===2" class="gallery">
          <div v-if="!works.length" class="placeholder"><Icon name="image" size="xl"/><b>还没有作品</b><p>生成的图片会按账号保存在此浏览器。</p><button @click="pane=0">开始创作</button></div>
          <div class="thumbs">
            <article v-for="art in works" :key="art.id">
              <button class="art" @click="selectArt(art)" :disabled="locked"><img :src="art.url" loading="lazy" :alt="art.prompt"/></button>
              <div class="row"><small>{{ pretty(art.model) }} · {{art.size}}</small>
                <button :disabled="!!saving" @click="saveToLibrary(art)">{{ saving===art.id ? '保存中…' : '存入素材库' }}</button>
                <button aria-label="删除作品" :disabled="locked || saving===art.id" @click="erase(art)"><Icon name="trash" size="sm"/></button>
              </div>
              <p>{{ art.prompt }}</p><div class="row"><button :disabled="locked" @click="reuse(art)">复用参数</button><button v-if="!job?.unsaved || job.art?.id!==art.id" @click="$router.push({path:'/videos',query:{tab:'edit',art:art.id}})">加入剪辑</button><button @click="downloadArt(art)">下载原图</button></div>
            </article>
          </div>
        </div>
      </section>
      <p v-if="message || job?.error || job?.unsaved" class="feedback" role="alert">
        {{ message || job?.error || '浏览器存储空间不足，请下载图片。' }}
        <button aria-label="关闭提示" @click="dismiss"><Icon name="x" size="sm"/></button>
      </p>
    </div>
    <MediaPicker v-if="picking && remaining" :kinds="['image']" :max="remaining" @close="picking=false" @select="useLibrary"/>
  </UserWorkspaceLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { mediaLibrary, type MediaAsset } from '@/api/mediaLibrary'
import { mediaAccessError } from '@/api/mediaAccess'
import MediaPicker from '@/components/media/MediaPicker.vue'
import ReferencePrompt from '@/components/video/generator/ReferencePrompt.vue'
import { consumeMediaIntent, mentionPattern, missingMentions, remixPrompt } from '@/components/video/generator/referenceText'
import { rewriteReferences } from '@/components/video/generator/references'
import Icon from '@/components/icons/Icon.vue'
import ModelIcon from '@/components/common/ModelIcon.vue'
import UserWorkspaceLayout from '@/components/layout/UserWorkspaceLayout.vue'
import { useAuthStore } from '@/stores'
import { workspaceKeys, supports } from '@/api/workspaceKeys'
import { imageCapability, type ImageCapability } from '@/utils/imageCapabilities'
import { listImageModels } from '@/api/imageWorkshop'
import { works as ideas, artwork } from '@/components/home/works'
import PublicImage from '@/components/common/PublicImage.vue'
import { gallery, generateArtwork, imageJobs, removeArtwork, type Artwork } from '@/api/imageWorkshop'
import { displayWorkspaceName } from '@/components/studio/preview'
import type { ApiKey } from '@/types'
import { useImageMask } from '@/components/studio/useImageMask'

type Work = Artwork & {url:string}
const auth = useAuthStore()
const route=useRoute()
const router=useRouter()
const owner = computed(() => auth.user?.id)
const keys = shallowRef<ApiKey[]>([])
const keyId = ref<number>()
const key = computed(() => keys.value.find(item => item.id === keyId.value))
const models = ref<string[]>([])
const model = ref('')
const problem = ref('')
const loading = ref(true)
const pane = ref(0)
const promptBox = ref<InstanceType<typeof ReferencePrompt>>()
const picking=ref(false)
const saving=ref('')
let quoteFile=false
const prompt = ref('')
const upload = ref<HTMLInputElement>()
const stage = ref<HTMLElement>()
const choosing=ref(false)
const preparing=ref(false)
const locked=computed(()=>busy.value || preparing.value)
const cap=computed(()=>imageCapability(model.value,key.value?.group?.platform))
const modelGroups=computed(()=>{
  const groups=new Map<string,{id:string;cap:ImageCapability}[]>()
  for(const id of models.value){
    const profile=imageCapability(id,key.value?.group?.platform)
    if(!profile)continue
    if(!groups.has(profile.family))groups.set(profile.family,[])
    groups.get(profile.family)!.push({id,cap:profile})
  }
  return groups
})
const size=ref('')
const quality=ref('')
const works = shallowRef<Work[]>([])
const selected = shallowRef<Work>()
const message = ref('')
const job = computed(() => owner.value ? imageJobs.get(owner.value) : undefined)
const busy = computed(() => !!job.value?.started)
const now = ref(Date.now())
const elapsed = computed(() => Math.max(0,Math.floor((now.value-(job.value?.started || now.value))/1000)))
const maxReferences=computed(()=>cap.value?.maxReferences ?? (!loading.value && owner.value ? 16:0))
const tooMany=computed(()=>references.value.length>maxReferences.value)
const ready = computed(() => !!key.value && !!cap.value && !!prompt.value.trim() && !locked.value && !loading.value &&
  !tooMany.value && !missing.value.length && prompt.value.length<=4000 && (!cap.value.requiresReference || !!reference.value))
const {reference, references, makePrimary, loadReference, removeReference, brush, mask, radius, strokes, startPaint, paint, finish, undo, clearMask, exportMask} = useImageMask()
const remaining=computed(()=>Math.max(0,maxReferences.value-references.value.length))
const mentions=computed(()=>references.value.map((item,i)=>({
  kind:'image' as const, label:'图片'+(i+1), name:item.name || (i?'参考图 '+(i+1):'主图'), url:item.url,
})))
const missing=computed(()=>missingMentions(prompt.value,mentions.value.map(row=>row.label)))
function clearMissing(){
  prompt.value=prompt.value.replace(mentionPattern,(token,label:string)=>missing.value.includes(label)?'':token)
}
function reorder(change:()=>void){
  const before=references.value
  change()
  const labels=new Map(before.map((row,i)=>{
    const next=references.value.indexOf(row)
    return ['图片'+(i+1),next<0?'缺失图片'+(i+1):'图片'+(next+1)]
  }))
  prompt.value=rewriteReferences(prompt.value,labels)
}
const source = computed(() => reference.value?.url || selected.value?.url)
const zoom = ref(1)
const dimensions = ref({width:1,height:1})
const bounds = ref({width:1,height:1})
const frame = computed(() => {
  const {width,height} = dimensions.value
  const ratio = Math.min(bounds.value.width/width,bounds.value.height/height)*zoom.value
  return {width:width*ratio,height:height*ratio}
})
function pretty(id:string) { return imageCapability(id,key.value?.group?.platform)?.label || id }
function ratioBox(text:string){
  const [w,h]=text.split(':').map(Number)
  if(!w||!h)return {width:'15px',height:'15px',borderStyle:'dashed'}
  return {width:Math.max(6,19*w/Math.max(w,h))+'px',height:Math.max(6,19*h/Math.max(w,h))+'px'}
}
function selectModel(id:string,preferred?:{size:string;quality:string}){
  const next=imageCapability(id,key.value?.group?.platform)
  if(!next)return
  if(!next.mask && strokes.value.length && !confirm('此模型不支持局部重绘。切换后会清除涂抹选区，继续吗？'))return
  model.value=id
  choosing.value=false
  const nextSize=preferred?.size ?? size.value
  const nextQuality=preferred?.quality ?? quality.value
  size.value=nextSize in next.sizes?nextSize:next.defaultSize
  quality.value=nextQuality in next.qualities?nextQuality:next.defaultQuality
  if(!next.mask){brush.value=false;clearMask()}
}
function zoomBy(amount:number) { zoom.value = Math.min(3,Math.max(.4,zoom.value+amount)) }
function measure(e:Event) {
  const image=e.target as HTMLImageElement
  dimensions.value={width:image.naturalWidth,height:image.naturalHeight}
}
const index=ref(0)
const featured=computed(()=>ideas[index.value])
function step(delta:number){index.value=(index.value+delta+ideas.length)%ideas.length}
function inspire(i?:number){
  if(i==null)step(1)
  else index.value=i
  prompt.value=featured.value.prompt[0]
  pane.value=0
  promptBox.value?.focus()
}
let version=0
let listing:AbortController | undefined
let importing:AbortController | undefined
async function connect() {
  const id=owner.value
  if(!id) return
  const seq=++version
  listing?.abort()
  loading.value=true
  problem.value=''
  try {
    const result=await workspaceKeys(id,'image',()=>auth.user?.id)
    if(seq!==version)return
    keys.value=result.filter(k=>supports(k,'image'))
    const nextKey=keys.value.find(k=>k.id===(job.value?.pending?.keyId ?? keyId.value)) ?? keys.value[0]
    if(!nextKey){problem.value='当前分组暂未开通图像创作。';loading.value=false;return}
    if(nextKey.id===keyId.value) await loadModels()
    else keyId.value=nextKey?.id
  } catch {
    if(seq===version){problem.value='暂时无法加载图像模型，请检查可用额度或稍后重试。';loading.value=false}
  }
}
function switchKey(event:Event){
  const select=event.target as HTMLSelectElement
  if(strokes.value.length && !confirm('切换分组将清除主图上的涂抹选区，继续吗？')){
    select.value=String(keyId.value)
    return
  }
  keyId.value=Number(select.value)
}
async function loadModels() {
  listing?.abort()
  const target=key.value
  choosing.value=false
  brush.value=false
  clearMask()
  model.value=''
  models.value=[]
  if(!target){loading.value=false;return}
  const controller=new AbortController()
  listing=controller
  loading.value=true
  problem.value=''
  try {
    const list=await listImageModels(target,controller.signal)
    if(controller.signal.aborted)return
    models.value=list.filter(id=>imageCapability(id,target.group?.platform))
    const preferred=job.value?.pending
    const id=models.value.find(id=>id===preferred?.model) || models.value.find(id=>id==='gpt-image-2') || models.value[0]
    if(id)selectModel(id,preferred)
    else problem.value='此分组暂无可用图像模型，请切换分组。'
  } catch { if(!controller.signal.aborted)problem.value='读取生图模型失败，请重新连接。' }
  finally { if(!controller.signal.aborted)loading.value=false }
}
watch(keyId,loadModels)

function include(art:Artwork) {
  if(art.owner!==owner.value)return
  const existing=works.value.find(item=>item.id===art.id)
  if(existing)return existing
  const item={...art,url:URL.createObjectURL(art.blob)}
  works.value=[item,...works.value]
  return item
}
function selectArt(item:Work) {
  selected.value=item
  removeReference()
  zoom.value=1
  pane.value=1
}
function dispose() {
  ++version
  listing?.abort()
  importing?.abort()
  importing=undefined
  saving.value=''
  picking.value=false
  quoteFile=false
  preparing.value=false
  removeReference()
  for (const item of works.value) URL.revokeObjectURL(item.url)
  works.value=[]
  selected.value=undefined
  keys.value=[]
  keyId.value=undefined
  prompt.value=''
  message.value=''
}
watch(owner,async id=>{
  dispose()
  if(!id)return
  const pending=job.value?.pending
  if(pending){
    prompt.value=pending.prompt
    pane.value=1
  }
  void connect()
  const seq=version
  const items=await gallery(id).catch(()=>{message.value='无法打开作品库，请及时下载生成结果。';return []})
  if(seq!==version || owner.value!==id)return
  for(const item of items.reverse())include(item)
  if(job.value?.art)include(job.value.art)
  if(!selected.value)selected.value=works.value[0]
},{immediate:true})
watch(job,value=>{
  if(!value?.art)return
  void auth.refreshUser().catch(()=>{})
  const art=include(value.art)
  if(art)selectArt(art)
})
function dismiss(){
  message.value=''
  if(!busy.value && owner.value)imageJobs.delete(owner.value)
}
function reset() {
  removeReference()
  prompt.value=''
  selected.value=undefined
  zoom.value=1
  dismiss()
  pane.value=0
  promptBox.value?.focus()
}
function reuse(art=selected.value){
  if(!art || locked.value)return
  if(models.value.includes(art.model))selectModel(art.model,art)
  else message.value='原模型在当前分组不可用，已复用提示词。'
  prompt.value=art.prompt
  pane.value=0
  promptBox.value?.focus()
}
async function erase(art:Work) {
  if(!confirm('从此浏览器删除这张作品？'))return
  try {
    await removeArtwork(art)
    if(art.owner!==owner.value)return
    if(job.value?.art?.id===art.id)imageJobs.delete(art.owner)
    works.value=works.value.filter(item=>item.id!==art.id)
    URL.revokeObjectURL(art.url)
    if(selected.value?.id===art.id)selected.value=works.value[0]
  } catch { message.value='删除失败，请稍后再试。' }
}
function download(){downloadArt(reference.value || selected.value)}
async function saveToLibrary(art:Work){
  if(saving.value || owner.value!==art.owner)return
  saving.value=art.id
  const name='作品-'+art.created+'.'+(art.blob.type.split('/')[1] || 'png')
  try{
    await mediaLibrary.upload(new File([art.blob],name,{type:art.blob.type}),{prompt:art.prompt})
    if(owner.value===art.owner)message.value='已保存到素材库，可在图像或视频创作中引用。'
  }catch{
    if(owner.value===art.owner)message.value='保存失败，请检查素材库剩余空间和图片格式。'
  }finally{
    if(saving.value===art.id)saving.value=''
  }
}
function downloadArt(art?:{url:string;blob:Blob}){
  if(!art)return
  const link=document.createElement('a')
  link.href=art.url
  link.download='灵渠AI-'+Date.now()+'.'+(art.blob.type.split('/')[1] || 'png')
  link.click()
}
function promote(i:number){
  if(i && strokes.value.length && !confirm('更换主图将清除选区，继续吗？'))return
  reorder(()=>makePrimary(i))
  zoom.value=1
  pane.value=1
}
async function addImages(files:(Blob|MediaAsset)[],quote=false,remix?:string){
  if(!files.length || locked.value)return
  const max=maxReferences.value
  if(!max){message.value='当前模型不可添加参考图。';return}
  if(files.length+references.value.length>max){message.value='当前模型最多允许 '+max+' 张参考图。请减少图片数量。';return}
  const seq=version
  const first=references.value.length
  const privateFiles=files.some(item=>'kind' in item)
  if(privateFiles && files.some(item=>'kind' in item && (item.kind!=='image' || item.size_bytes>15*1024*1024 || !['image/png','image/jpeg','image/webp'].includes(item.mime)))){
    message.value='请选择单张不超过 15 MB 的 PNG、JPEG 或 WebP 图片。'
    return
  }
  const transfer=privateFiles?new AbortController():undefined
  importing=transfer
  preparing.value=true
  try {
    for(const item of files){
      if(seq!==version)return
      const file='kind' in item?await mediaLibrary.file(item,transfer?.signal):item
      if(seq!==version)return
      await loadReference(file)
      if(seq!==version)return
    }
    zoom.value=1
    pane.value=quote || remix!==undefined?0:1
    message.value=''
    if(remix!==undefined)prompt.value=remixPrompt(remix,'图片'+(first+1))
  } catch (error) {
    if(seq!==version)return
    message.value=privateFiles?mediaAccessError(error):'请上传单张不超过 15 MB 的 PNG、JPEG 或 WebP 图片。'
    return
  } finally {
    if(importing===transfer)importing=undefined
    if(seq===version)preparing.value=false
  }
  if(quote && remix===undefined){
    await nextTick()
    if(seq===version)promptBox.value?.insert(mentions.value.slice(first).map(row=>row.label).join(' @'))
  }
}
function useLibrary(items:MediaAsset[]){
  picking.value=false
  void addImages(items,true)
}
function browseMention(){
  if(!remaining.value){message.value='当前模型无法继续添加参考图。';return}
  quoteFile=true
  upload.value?.click()
}
function useReference(){if(selected.value)void addImages([selected.value.blob])}
function chooseFile(e:Event) {
  const el=e.target as HTMLInputElement
  void addImages(Array.from(el.files || []),quoteFile)
  quoteFile=false
  el.value=''
}
function drop(e:DragEvent){void addImages(Array.from(e.dataTransfer?.files || []))}
function paste(e:ClipboardEvent){
  const files=Array.from(e.clipboardData?.files || [])
  if(files.length){e.preventDefault();void addImages(files)}
}
async function submit(){
  const id=owner.value
  const target=key.value
  if(!id || !target || !ready.value)return
  const seq=version
  message.value=''
  choosing.value=false
  preparing.value=true
  const params={prompt:prompt.value.trim(),model:model.value,size:size.value,quality:quality.value,
    platform:target.group?.platform,references:references.value.map(item=>item.blob)}
  pane.value=1
  try {
    const overlay=cap.value?.mask?await exportMask():undefined
    if(seq===version && owner.value===id && target===key.value)await generateArtwork(id,target.key,{...params,mask:overlay},target.id)
  } catch { message.value='选区处理失败，请重新涂抹。' }
  finally{preparing.value=false}
}
function dismissMenu(event:Event){
  if(!(event.target as Element)?.closest?.('.model-field'))choosing.value=false
}
watch([owner,()=>route.query.asset,loading,busy],async ([account,id,connecting,running])=>{
  if(!account || connecting || running || typeof id!=='string' || !id)return
  const remix=route.query.remix==='1'
  const authorized=consumeMediaIntent(id)
  void router.replace({query:{...route.query,asset:undefined,remix:undefined}})
  if(!authorized || locked.value)return
  if(!remaining.value && !references.value.length){
    const compatible=models.value.find(modelId=>imageCapability(modelId,key.value?.group?.platform)?.maxReferences)
    if(compatible)selectModel(compatible)
  }
  if(!remaining.value){
    message.value='请选择支持参考图的模型后，从素材库添加图片。'
    return
  }
  if(remix && prompt.value.trim() && !window.confirm('用素材的同款描述替换当前描述？'))return
  const seq=version
  preparing.value=true
  let item:MediaAsset
  try {
    item=await mediaLibrary.get(id)
  } catch {
    if(seq===version)message.value='无法读取该素材，请确认当前账号可访问。'
    return
  } finally {
    if(seq===version)preparing.value=false
  }
  if(seq===version)await addImages([item],true,remix?item.prompt || '':undefined)
},{immediate:true})
let timer:number
let observer:ResizeObserver
onMounted(()=>{
  try {
    sessionStorage.removeItem('lingqu:image-playground:bridge')
    localStorage.removeItem('lingqu:image-playground:bridge')
  } catch { /* Storage may be unavailable in private mode. */ }
  document.addEventListener('pointerdown',dismissMenu)
  timer=window.setInterval(()=>{now.value=Date.now()},1000)
  observer=new ResizeObserver(([entry])=>{
    bounds.value={width:Math.max(1,entry.contentRect.width-48),height:Math.max(1,entry.contentRect.height-48)}
  })
  if(stage.value)observer.observe(stage.value)
})
onBeforeUnmount(()=>{
  dispose()
  document.removeEventListener('pointerdown',dismissMenu)
  clearInterval(timer)
  observer.disconnect()
})
</script>

<style scoped src="./image-workshop.css"></style>
