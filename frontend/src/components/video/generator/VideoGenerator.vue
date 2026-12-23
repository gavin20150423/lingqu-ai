<template>
  <div class="video-generator">
    <header class="top">
      <div class="heading"><Icon name="sparkles" size="lg"/><h2>创作视频</h2></div>
      <div class="access">
        <label v-if="groups.length" class="video-key-bar">
          <span>视频分组</span>
          <select id="video-key-select" :value="selectedKeyId" :disabled="loading || locked" @change="changeKey">
            <option v-for="group in groups" :key="group.id" :value="group.id">
              {{ group.name }}
            </option>
          </select>
        </label>
        <span v-else>{{ loading ? '正在读取模型' : '本机草稿' }}</span>
        <button class="refresh" type="button" :disabled="locked || loading" title="刷新分组与模型" aria-label="刷新分组与模型" @click="connect">
          <Icon name="refresh" size="sm" :class="{spinning:loading}"/>
        </button>
      </div>
    </header>
    <fieldset class="creative" :disabled="locked" :class="{dragging}"
      @dragover="dragOver" @dragleave="dragLeave" @drop="drop" @dragend="dragging=false">
      <div class="mode-bar">
        <div class="modes" aria-label="创作方式">
          <button v-for="item in modes" :key="item.id" type="button" :data-mode="item.id"
            :aria-pressed="mode===item.id" @click="changeMode(item.id)">{{item.label}}</button>
        </div>
        <RouterLink :to="'/videos?tab=story'+suffix"><Icon name="grid" size="sm"/>分镜</RouterLink>
        <RouterLink :to="'/videos?tab=edit'+suffix"><Icon name="edit" size="sm"/>剪辑</RouterLink>
      </div>
      <p v-if="importNote" class="transfer-hint">{{importNote}}</p>
      <div class="writing-panel">
        <VideoMaterials v-if="mode!=='text'" :key="materialKey+mode" ref="materials" v-model:strength="strength"
          :owner="owner" :limits="limits" :uploads="selectedCapability?.supportsUploads!==false" :assets="assets" :busy="locked||loading"
          @files="addFiles" @link="addLink" @remove="removeAsset" @move="moveAsset" @swap="swapFrames"
          library @library="openLibrary" @mention="input?.insert($event)"/>
        <p v-if="assetError" class="alert" role="alert">{{ assetError }}</p>
        <label class="sr-only" for="shot-prompt">画面描述</label>
        <div class="prompt-box" :class="{plain:mode==='text'}">
          <ReferencePrompt id="shot-prompt" ref="input" v-model="prompt" :maxlength="inputLimit" :rows="4" :disabled="locked"
            :references="references" :placeholder="placeholder" @add="openMaterials" @files="addFiles"
            library :links-only="selectedCapability?.supportsUploads===false" @library="openLibrary"/>
          <div class="prompt-meta">
            <span v-if="draftStatus==='saved' && prompt.trim()" title="刷新后需重新添加素材">已保存文字</span>
            <span v-else-if="draftStatus==='failed'" class="alert">无法保存草稿</span>
            <span :class="{alert:prompt.length>inputLimit}">{{prompt.length}} / {{inputLimit}}</span>
            <button v-if="prompt" type="button" aria-label="清空描述" @click="setPrompt('')"><Icon name="trash" size="sm"/></button>
          </div>
        </div>
        <div class="cue-row" aria-label="镜头语言">
          <button v-if="references.length" type="button" class="reference-cue" @click="describeReferences"><Icon name="sparkles" size="xs"/>引用全部</button>
          <button v-for="cue in promptCues" :key="cue.label" type="button" :title="cue.text" @click="appendCue(cue.text)">{{cue.label}}</button>
        </div>
      </div>
      <template v-if="selectedCapability">
        <section class="video-model-shelf">
          <div class="field-title">
            <span>视频模型 <small>{{ capabilities.length }} 个可用</small></span>
            <span v-if="quote" class="quick-quote">{{resolution}} · {{duration}} 秒 <strong>{{quote.label}}</strong></span>
          </div>
          <div class="video-model-grid" role="radiogroup" aria-label="视频模型">
            <button v-for="item in capabilities" :key="item.id" type="button" role="radio" class="video-model-card"
              :aria-checked="item.id===selectedModelId" :title="item.id" @click="selectModel(item.id)">
              <span class="model-icon"><Icon name="play" size="sm"/></span>
              <span class="model-copy">
                <strong>{{ item.label }}</strong>
                <small>{{ item.resolutions.join(' / ') }}{{ item.supportsAudio?' · 音轨':'' }}{{ item.supportsStartFrame?' · 首帧':'' }}</small>
              </span>
              <Icon v-if="item.id===selectedModelId" name="checkCircle" size="sm"/>
            </button>
          </div>
        </section>
        <div class="output">
          <label v-if="selectedCapability.modes.length">
            <span>生成方式</span>
            <select v-model="generationMode">
              <option value="">按素材自动适配</option>
              <option v-for="mode in selectedCapability.modes" :key="mode" :value="mode">{{ modeName(mode) }}</option>
            </select>
          </label>
          <section>
            <div class="field-title">画面比例</div>
            <div class="segments ratios" role="radiogroup" aria-label="画面比例">
              <button v-for="ratio in ratios" :key="ratio" type="button" role="radio" :aria-checked="aspectRatio===ratio" @click="aspectRatio=ratio">
                <i aria-hidden="true" :style="ratioShape(ratio)"/>{{ ratio }}
              </button>
            </div>
          </section>
          <section>
            <div class="field-title">分辨率</div>
            <div class="segments" role="radiogroup" aria-label="分辨率">
              <button v-for="item in selectedCapability.resolutions" :key="item" type="button" role="radio" :aria-checked="resolution===item" @click="resolution=item">{{item}}</button>
            </div>
          </section>
          <label v-if="selectedCapability.qualities.length">
            <span>画质</span>
            <select v-model="quality">
              <option value="">使用模型默认值</option>
              <option v-for="setting in selectedCapability.qualities" :key="setting" :value="setting">{{setting}}</option>
            </select>
          </label>
          <section>
            <div class="field-title">时长 <strong>{{ duration }} 秒</strong></div>
            <input v-if="durations.length>1" v-model.number="durationIndex" aria-label="视频时长" :aria-valuetext="duration+' 秒'"
              type="range" min="0" :max="durations.length-1" step="1"/>
            <div v-if="durations.length>1" class="limits"><span>{{ durations[0] }} 秒</span><span>{{ durations[durations.length-1] }} 秒</span></div>
          </section>
          <label v-if="selectedCapability.supportsPromptEnhance">
            <span>提示词增强</span>
            <select v-model="enhance">
              <option value="AUTO">自动</option>
              <option value="ON" :disabled="restrictEnhance">开启</option>
              <option value="OFF">关闭</option>
            </select>
          </label>
          <label v-if="selectedCapability.supportsAudio" class="output-toggle">
            <span>生成同步音轨</span><input v-model="audio" type="checkbox" role="switch"/>
          </label>
          <label v-if="selectedCapability.metadata.supports_watermark===true" class="output-toggle">
            <span>添加水印</span><input v-model="watermark" type="checkbox" role="switch"/>
          </label>
          <details class="model-info">
            <summary>模型限制与素材要求</summary>
            <p>描述最多 {{ inputLimit }} 字。{{ selectedCapability.requiresStartFrame?'必须添加首帧。':selectedCapability.supportsStartFrame?'可添加首帧。':'不支持首帧。' }}{{ selectedCapability.supportsEndFrame?'尾帧需搭配首帧。':'' }}</p>
            <p>参考图片 {{ selectedCapability.maxReferences.image }} 张，视频 {{ selectedCapability.maxReferences.video }} 段，音频 {{ selectedCapability.maxReferences.audio }} 段。</p>
            <p v-if="!selectedCapability.supportsUploads && mode!=='text'">请从素材库引用，或使用外部 HTTP(S) 链接。本机文件请先存入素材库。</p>
            <p v-if="selectedCapability.capabilitySource==='mixed'">不同分辨率、时长和素材组合的限制可能不同，请按当前规格选择。</p>
          </details>
        </div>
      </template>
      <p v-if="issue || validation" class="alert" role="alert">
        {{issue || validation}}
        <button v-if="missing.length" type="button" @click="removeMissing">清除失效引用</button>
      </p>
      <p v-if="lastJob" class="success" role="status">
        <Icon name="checkCircle" size="sm"/>任务已提交
        <RouterLink :to="historyLink">查看进度 <Icon name="arrowRight" size="xs"/></RouterLink>
      </p>
      <p v-if="selectedCapability && !preview" class="retention">
        成片自生成完成起保留 24 小时，请及时下载或保存到素材库。已保存的副本不受此限制。
      </p>
      <div class="shot-actions">
        <div v-if="selectedCapability" class="estimate" aria-live="polite">
          <div class="quote-total">
            <span>{{ preview ? '模拟总价' : quote && quote.min !== quote.max ? '预计总价' : '订单总价' }}</span>
            <strong>{{quote?.label || '暂无报价'}}</strong>
          </div>
          <div class="quote-detail">
            <span v-if="quote?.unitLabel">单价 {{ quote.unitLabel }}</span>
            <span v-else-if="quote && quote.min !== quote.max">总价不会超过区间上限</span>
            <span>{{modeLabel}} · {{aspectRatio}} · {{resolution}} · {{duration}} 秒</span>
          </div>
          <span v-if="preview && simulated" class="matched" role="status">
            <Icon :name="quote?.simulated ? 'checkCircle' : 'infoCircle'" size="sm"/>
            {{quote?.simulated?'可生成 · '+quote.simulated+' · 不扣费':'当前规格繁忙，请稍后重试'}}
          </span>
          <RouterLink v-if="!preview" :to="{path:'/videos/history',query:{key_id:selectedKeyId}}">历史任务</RouterLink>
        </div>
        <div v-else class="access-note">
          <span>{{status || (loading?'正在连接…':connectionError || (preview?'当前示例暂无可用模型，请刷新后再试。':keys.length?'当前分组没有视频模型':'暂时无法生成视频，可先编排素材并保存分镜文字。'))}}</span>
          <RouterLink v-if="!loading && !preview" to="/keys">查看分组 <Icon name="arrowRight" size="xs"/></RouterLink>
          <RouterLink v-if="localPreview && !loading && preview !== '1'" to="/videos?tab=generate&sample=1">查看默认示例</RouterLink>
        </div>
        <button class="save-shot" type="button" :disabled="!prompt.trim() || !!missing.length" title="仅保存文字与时长" @click="emit('saveShot',prompt.trim(),duration)">
          <Icon name="plus" size="sm"/>存为分镜
        </button>
        <button v-if="selectedCapability && preview" class="generate" :disabled="!quote || loading" type="button" @click="simulated=!simulated">
          <Icon name="play" size="sm"/>{{simulated?'收起结果':'模拟匹配'}}
        </button>
        <button v-else-if="selectedCapability" class="generate" :disabled="!canSubmit" type="button" @click="submit">
          <Icon :name="locked?'refresh':'sparkles'" :class="{spinning:locked}" size="sm"/>
          {{ status || (retryAvailable?'重试本次生成':'生成视频') }}
        </button>
      </div>
    </fieldset>
    <InspirationStrip :disabled="locked" @add="appendCue"/>
    <MediaPicker v-if="picking" :kinds="pickerSlot?[kindOf(pickerSlot)]:libraryKinds" :max="1" :reference-only="true" @close="picking=false" @select="useLibrarySelection"/>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useAuthStore } from '@/stores'
import { supports, usableKey, workspaceKeys } from '@/api/workspaceKeys'
import { videoAPI, VideoAPIError } from '@/api/video'
import { mediaLibrary, type MediaAsset } from '@/api/mediaLibrary'
import MediaPicker from '@/components/media/MediaPicker.vue'
import type { ApiKey } from '@/types'
import { displayWorkspaceName, localPreview } from '@/components/studio/preview'
import { previewGroups, previewSuffix, useVideoPreview } from '../videoPreview'
import type { VideoSampleGroup } from './sampleCatalog'
import Icon from '@/components/icons/Icon.vue'
import { aspectRatiosFor, createIdempotencyKey, durationsFor } from '@/utils/videoCapabilities'
import { normalizeVideoPrompt, validateVideoPromptParameters, type ReferenceImageStrength } from '@/utils/videoWorkbench'
import { modeName, priceQuote, videoOptions, type VideoOption, type OutputPlan } from './catalog'
import { attachAssets, dispose, emptyAssets, kindOf, libraryAsset, libraryWarning, localAsset, privateReferenceError, remoteAsset, slotNames, submitVideo, type MediaSlot } from './media'
import ReferencePrompt from './ReferencePrompt.vue'
import { assetReferences, labelFor, limitsFor, retarget, type ReferenceMode } from './references'
import { consumeMediaIntent, missingMentions, mentionPattern, rememberPrompt, remixPrompt } from './referenceText'
import VideoMaterials from './VideoMaterials.vue'
import InspirationStrip from './InspirationStrip.vue'

const emit = defineEmits<{
  created:[jobId:string,keyId:number]
  saveShot:[prompt:string,seconds?:number]
  consumed:[id:string]
}>()
const route = useRoute()
const auth = useAuthStore()
const owner = computed(() => auth.user?.id)
const keys = shallowRef<ApiKey[]>([])
const preview = useVideoPreview()
const suffix = previewSuffix(preview)
const samples = shallowRef<VideoSampleGroup[]>([])
const groups = computed(() => preview ? samples.value : keys.value.map(key => ({
  id: key.id,
  name: displayWorkspaceName(key.group?.name || '视频分组') + ' · ' + displayWorkspaceName(key.name),
})))
const selectedKeyId = ref<number>()
const selectedKey = computed(() => keys.value.find(item => item.id===selectedKeyId.value))
const capabilities = shallowRef<VideoOption[]>([])
const selectedModelId = ref('')
const selectedCapability = computed(() => capabilities.value.find(item=>item.id===selectedModelId.value))
const prompt = ref('')
const input = ref<InstanceType<typeof ReferencePrompt>>()
const draftStatus = ref<'saved'|'failed'|'idle'>('idle')
const inputLimit = computed(()=>selectedCapability.value?.promptLimit || 5000)
const resolution = ref('')
const aspectRatio = ref('')
const durationIndex = ref(0)
const generationMode = ref('')
const audio = ref(true)
const watermark = ref(false)
const quality = ref('')
const enhance = ref<'AUTO'|'ON'|'OFF'>('AUTO')
const strength = ref<ReferenceImageStrength>('MID')
const storedAssets=ref(emptyAssets())
const mode=ref<ReferenceMode>('references')
const materials=ref<InstanceType<typeof VideoMaterials>>()
const dragging=ref(false)
const modes=computed(()=>{
  const model=selectedCapability.value
  const list:{id:ReferenceMode;label:string}[]=[]
  if(!model || (!model.requiresStartFrame && Object.values(model.maxReferences).some(n=>n>0))) {
    list.push({id:'references',label:!model || (model.maxReferences.image && model.maxReferences.video && model.maxReferences.audio)?'全能参考':'素材参考'})
  }
  if(!model || model.supportsStartFrame) list.push({id:'frames',label:model?.supportsEndFrame===false?'首帧驱动':'首尾帧'})
  if(!model?.requiresStartFrame && (!model?.modes.length || model.modes.some(m=>['t2v','text_to_video','text2video'].includes(m.toLowerCase())) || !list.length)) {
    list.push({id:'text',label:'文生视频'})
  }
  return list
})
const limits=computed(()=>limitsFor(selectedCapability.value,mode.value))
const assets=computed(()=>{
  const current=emptyAssets()
  for(const slot of Object.keys(current) as MediaSlot[]) {
    if(limits.value[slot]) current[slot]=storedAssets.value[slot]
  }
  return current
})
const references=computed(()=>assetReferences(assets.value))
const picking=ref(false)
const pickerSlot=ref<MediaSlot>()
const libraryKinds=computed(()=>[...new Set((Object.keys(limits.value) as MediaSlot[])
  .filter(slot=>limits.value[slot]>assets.value[slot].length && (slot!=='end' || assets.value.start.length))
  .map(kindOf))])
const missing=computed(()=>missingMentions(prompt.value,references.value.map(r=>r.label)))
const placeholder=computed(()=>mode.value==='text'?'描述主体的动作、环境和光线，再加上运镜方式…'
  :mode.value==='frames'?'描述从首帧到尾帧的变化，输入 @ 引用画面…'
  :references.value.length?'输入 @ 选择素材，说明主体、动作、运镜和声音之间的关系…'
  :'输入 @ 引用素材，描述画面、动作和运镜。例如，让 @图片1 中的人物沿海岸奔跑，镜头贴近地面跟拍…')
function removeMissing(){
  prompt.value=prompt.value.replace(mentionPattern,(token,label)=>missing.value.includes(label)?'':token)
  input.value?.focus()
}
function describeReferences(){
  const cues={image:'作为画面参考',video:'参考镜头运动',audio:'跟随音频节奏',start:'作为起始画面',end:'作为结束画面'}
  appendCue(references.value.map(row=>'@'+row.label+' '+cues[row.kind]).join('，'))
}
function changeMode(value:ReferenceMode){
  if(mode.value===value || locked.value || loading.value)return
  mode.value=value
  generationMode.value=''
  issue.value=''
  assetError.value=''
  if(restrictEnhance.value && enhance.value==='ON')enhance.value='AUTO'
}
function openMaterials(){
  if(!ensureMaterialSlot())return
  nextTick(()=>materials.value?.open(undefined,true))
}
function ensureMaterialSlot(){
  if (loading.value || locked.value) return false
  if(mode.value==='text'){
    const available=modes.value.find(m=>m.id!=='text')
    if(!available){assetError.value='当前模型只支持文字描述。';return}
    changeMode(available.id)
  }
  if(!Object.entries(limits.value).some(([k,count])=>count>assets.value[k as MediaSlot].length)){
    assetError.value='素材数量已达上限，请先移除一项。'
    return
  }
  return true
}
function openLibrary(slot?:MediaSlot){
  if(!owner.value || !ensureMaterialSlot())return
  pickerSlot.value=slot
  picking.value=true
}
function useLibrarySelection([item]:MediaAsset[]){
  picking.value=false
  if(item && owner.value)void addAssets([item],pickerSlot.value,true)
}
function dragOver(event:DragEvent){
  if(!event.dataTransfer?.types.includes('Files'))return
  event.preventDefault()
  dragging.value=true
}
function dragLeave(event:DragEvent){
  if(!(event.relatedTarget instanceof Node) || !(event.currentTarget as Node).contains(event.relatedTarget))dragging.value=false
}
function drop(event:DragEvent){
  dragging.value=false
  if(event.defaultPrevented || !event.dataTransfer?.files.length)return
  event.preventDefault()
  addFiles(Array.from(event.dataTransfer.files))
}
const loading = ref(false)
const connectionError = ref('')
const assetError = ref('')
const issue = ref('')
const status = ref('')
const locked = computed(()=>!!status.value)
const retryAvailable = ref(false)
const lastJob = ref<{keyId:number;jobId:string}>()
const historyLink = computed(()=>({
  path:'/videos/history',query:{key_id:lastJob.value?.keyId,job_id:lastJob.value?.jobId}
}))
let session = 0
let request: AbortController | undefined
let pending: {body:string;id:string} | undefined
let requestedDuration: number | undefined
const imported=ref<{seconds:number;ratio:string;note:string}>()
const importNote=computed(()=>{
  const pick=imported.value
  if(!pick)return ''
  const info=['工作流目标 '+pick.ratio+' · '+pick.seconds+' 秒']
  if(loading.value)info.push('正在读取模型设置。')
  else if(!selectedCapability.value)info.push('已带入画面描述，开通视频分组后可生成。')
  else if(duration.value!==pick.seconds || aspectRatio.value!==pick.ratio)info.push('当前设置为 '+aspectRatio.value+' · '+duration.value+' 秒，请确认后再提交。')
  if(pick.note)info.push(pick.note)
  return info.join('  ')
})

const promptCues = [
  {label:'缓慢推进',text:'镜头缓慢向主体推进'},
  {label:'环绕运镜',text:'镜头围绕主体平稳环绕'},
  {label:'手持跟拍',text:'手持镜头跟随主体移动'},
  {label:'升降航拍',text:'航拍镜头逐渐升高并展开环境'},
  {label:'浅景深',text:'浅景深，背景柔和虚化'},
  {label:'电影光影',text:'电影级光影与自然明暗层次'},
]
const materialKey = computed(()=>[owner.value,selectedKeyId.value,selectedModelId.value].join('/'))
const ratios = computed(()=>selectedCapability.value ? aspectRatiosFor(selectedCapability.value,resolution.value):[])
const durations = computed(()=>selectedCapability.value ? durationsFor(selectedCapability.value,resolution.value):[])
const duration = computed(()=>durations.value[durationIndex.value] || durations.value[0])
const hasReferences = computed(()=>!!(assets.value.image.length || assets.value.video.length || assets.value.audio.length))
const modeLabel = computed(()=>assets.value.end.length ? '首尾帧' : assets.value.start.length ? '首帧驱动' : hasReferences.value ? '参考素材' : '文生视频')
const restrictEnhance = computed(()=>['happy-horse-1.1','happyhorse-1.1','happy-horse'].includes(selectedModelId.value) && !!assets.value.start.length)
const quote = computed(()=>selectedCapability.value && priceQuote(
  selectedCapability.value,resolution.value,duration.value,audio.value && selectedCapability.value.supportsAudio,!!assets.value.video.length,
  {aspectRatio:aspectRatio.value, start:!!assets.value.start.length || mode.value==='frames', end:!!assets.value.end.length,
    images:assets.value.image.length, videos:assets.value.video.length, audios:assets.value.audio.length},
))
const simulated = ref(false)
watch(quote,()=>{ simulated.value=false })
const validation = computed(()=>{
  const capability = selectedCapability.value
  if (missing.value.length) return '请重新添加对应素材或修正引用：'+missing.value.map(label=>'@'+label).join('、')
  const warning=libraryWarning(references.value.map(row=>row.asset))
  if (warning)return warning
  if (!capability) return ''
  if (prompt.value.length>capability.promptLimit) return '请将描述缩短到 '+capability.promptLimit+' 字以内。'
  if ((capability.requiresStartFrame || mode.value==='frames') && !assets.value.start.length) return '请先添加一张首帧。'
  if (!references.value.length && capability.modes.length && !modes.value.some(m=>m.id==='text')) return '当前模型需添加参考素材。'
  if (capability.capabilitySource==='aistartlab' && (assets.value.video.length || assets.value.audio.length) &&
    !(assets.value.start.length || assets.value.image.length)) return '该模型的参考视频或音频必须搭配首帧或参考图片。'
  if (capability.capabilitySource!=='aistartlab' && assets.value.audio.length && !(assets.value.video.length || assets.value.image.length)) return '参考音频需搭配参考图片或视频。'
  const selection = generationMode.value.toLowerCase()
  if (['text_to_video','t2v','text2video'].includes(selection) && (hasReferences.value || assets.value.start.length)) return '已添加素材，请切换到对应的生成方式。'
  if (['image_to_video','i2v','image2video','first_frame_to_video'].includes(selection) && !(assets.value.start.length || assets.value.image.length)) return '图生视频需要提供图片。'
  if (['reference_to_video','r2v','omni_reference'].includes(selection) && !hasReferences.value) return '请至少添加一项参考素材。'
  if (['first_last_frame_to_video','flf2v','frames2video'].includes(selection) && !assets.value.end.length) return '请添加首帧和尾帧。'
  if (['video_to_video','v2v'].includes(selection) && !assets.value.video.length) return '请添加参考视频。'
  if (!quote.value) return '当前规格与素材组合暂无报价，请调整时长、分辨率或参考素材。'
  return validateVideoPromptParameters(prompt.value,{aspectRatio:aspectRatio.value,duration:duration.value})
})
const canSubmit = computed(()=>!!(!preview && selectedKey.value && selectedCapability.value && prompt.value.trim() &&
  !validation.value && duration.value && aspectRatio.value && resolution.value && !loading.value && !locked.value))

function ratioShape(value: string) {
  const [w,h]=value.split(':').map(Number)
  const unit=16/Math.max(w,h)
  return w>0 && h>0 ? {width:w*unit+'px',height:h*unit+'px'} : {display:'none'}
}
function setPrompt(value:string,seconds?:number,ratio?:string,note=''):boolean {
  if (locked.value) return false
  imported.value=seconds&&ratio?{seconds,ratio,note}:undefined
  prompt.value = value
  if (ratio && ratios.value.includes(ratio)) aspectRatio.value=ratio
  requestedDuration=selectedCapability.value ? undefined : seconds
  if (seconds && durations.value.includes(seconds)) durationIndex.value=durations.value.indexOf(seconds)
  nextTick(()=>input.value?.focus())
  return true
}
defineExpose({setPrompt})
function appendCue(text:string) {
  const existing=prompt.value.trim()
  const separator=existing && !/[，。！？；]$/.test(existing)?'，':''
  const next=existing+separator+text
  if (next.length>inputLimit.value) {
    issue.value='字数超出当前模型的描述上限，请先精简。'
    return
  }
  setPrompt(next)
}

function storageName(field: string, id=owner.value) {
  return (preview?'lingqu:sample-video:':'lingqu:video:')+id+':'+field
}
function readSetting(field:string) {
  try { return localStorage.getItem(storageName(field)) || '' } catch { return '' }
}
function writeSetting(field:string, value:string, id=owner.value) {
  if (!id) return false
  try {
    const key=storageName(field,id)
    if (value) localStorage.setItem(key,value)
    else localStorage.removeItem(key)
    return true
  } catch { return false }
}
function errorMessage(error:unknown, localInput = false) {
  if (error instanceof VideoAPIError) {
    const labels:Record<string,string> = {
      VIDEO_REFERENCE_IMAGE_STRENGTH_INVALID:'参考图强度无效，请重新选择。',
      VIDEO_PROMPT_ASPECT_RATIO_CONFLICT:'描述中的画幅与当前设置不一致。',
      VIDEO_PROMPT_DURATION_CONFLICT:'描述中的时长与当前设置不一致。',
      VIDEO_MEDIA_ACCOUNT_MISMATCH:'素材来自不同分组，请在当前分组重新添加。',
      VIDEO_OPTION_UNSUPPORTED:'模型不支持此参数或素材组合。',
      VIDEO_PRICE_CHANGED:'当前总价超出了提交时的金额上限，请刷新分组与模型后重新确认。',
      VIDEO_PRICING_UNAVAILABLE:'当前规格暂无报价，请刷新模型或选择其他分辨率。',
    }
    const statuses:Record<number,string> = {
      400:'请检查生成参数和素材格式。', 401:'密钥失效，请重新连接。', 402:'余额或可用额度不足。',
      403:'当前分组没有视频生成权限。', 413:'素材过大，请先压缩。', 422:'素材或参数与模型不匹配。',
      429:'请求过于频繁，请稍后重试。', 503:'当前模型暂不可用，请切换分组或稍后再试。',
    }
    return privateReferenceError(error.code) || labels[error.code] || statuses[error.status] || '视频请求失败（'+error.status+'），请先检查历史任务。'
  }
  if (localInput) {
    return error instanceof Error && error.name==='Error' && !/sk-|https?:|Bearer /i.test(error.message)
      ? error.message : '无法添加素材，请检查文件或链接。'
  }
  return '连接异常，请先检查历史任务，避免重复提交。'
}
function resetAssets() {
  picking.value=false
  dispose(Object.values(storedAssets.value).flat())
  storedAssets.value=emptyAssets()
  mode.value='references'
  assetError.value=''
}
function resetSession() {
  imported.value=undefined
  session++
  request?.abort()
  resetAssets()
  keys.value=[]
  samples.value=[]
  selectedKeyId.value=undefined
  selectedModelId.value=''
  capabilities.value=[]
  issue.value=''
  status.value=''
  lastJob.value=undefined
  connectionError.value=''
  retryAvailable.value=false
  loading.value=false
  pending=undefined
  requestedDuration=undefined
}

async function connect() {
  const account = owner.value
  if (!account || locked.value || loading.value) return
  if (Object.values(storedAssets.value).some(items=>items.length) &&
      !window.confirm('如果刷新后分组或模型能力发生变化，需要重新添加素材。继续刷新吗？')) return
  const previousConnection=!!selectedKey.value
  const version=++session
  loading.value=true
  connectionError.value=''
  if (preview) {
    try {
      const data = await previewGroups(preview)
      if (version!==session) return
      samples.value=data
      const group = data.find(row=>row.id===selectedKeyId.value) ?? data[0]
      await loadModels(group?.id)
    } catch {
      if (version!==session) return
      resetSession()
      connectionError.value='示例已断开，请重新打开预览。'
    }
    return
  }
  try {
    const available=await workspaceKeys(account,'video',()=>owner.value)
    if (version!==session) return
    const previousKey=selectedKey.value
    keys.value=available.filter(item=>usableKey(item,account) && supports(item,'video'))
    if (previousKey && (previousKey.key!==selectedKey.value?.key || previousKey.group_id!==selectedKey.value?.group_id)) {
      resetAssets()
      selectedKeyId.value=undefined
    }
    const ids=new Set(keys.value.map(item=>item.id))
    const queryId=typeof route.query.key_id==='string' ? Number(route.query.key_id) : 0
    const candidates=[selectedKeyId.value,queryId,Number(readSetting('selected')),keys.value[0]?.id]
    const selected=candidates.find(id=>id && ids.has(id))
    await loadModels(selected)
  } catch {
    if (version!==session) return
    keys.value=[]
    selectedKeyId.value=undefined
    selectedModelId.value=''
    lastJob.value=undefined
    issue.value=''
    pending=undefined
    capabilities.value=[]
    if (previousConnection) resetAssets()
    connectionError.value='暂时无法生成视频，可先编排素材并保存分镜文字。'
  } finally {
    if (version===session) loading.value=false
  }
}
function changeKey(event:Event) {
  if (locked.value || loading.value) return
  const select=event.target as HTMLSelectElement
  if (!confirmReplaceAssets()) {
    select.value=String(selectedKeyId.value)
    return
  }
  void loadModels(Number(select.value))
}
function confirmReplaceAssets() {
  return !Object.values(storedAssets.value).some(items=>items.length) ||
    window.confirm('切换后将移除已选素材，画面描述会保留。继续切换吗？')
}
async function loadModels(id?:number) {
  const oldKey=selectedKeyId.value
  if (id!==oldKey) {
    selectedModelId.value=''
    capabilities.value=[]
    lastJob.value=undefined
    pending=undefined
    retryAvailable.value=false
    resetAssets()
  }
  selectedKeyId.value=id
  const key=selectedKey.value
  const version=++session
  request?.abort()
  request=new AbortController()
  issue.value=''
  connectionError.value=''
  const source = preview ? samples.value.find(row=>row.id===id) : key
  loading.value=!!key
  if (!source) {
    capabilities.value=[]
    selectedModelId.value=''
    return
  }
  if (key) writeSetting('selected',String(key.id))
  try {
    const data = 'models' in source ? source.models : await videoAPI.listModels(source.key,request.signal)
    if (version!==session) return
    const available=videoOptions(data)
    const preferred=available.find(item=>item.id===selectedModelId.value) || (!preview && available.find(item=>item.id===readSetting('model:'+id))) || available[0]
    const unchanged=oldKey===id && preferred && JSON.stringify(preferred)===JSON.stringify(selectedCapability.value)
    capabilities.value=available
    if (!unchanged) selectModel(preferred?.id || '',true)
  } catch (error) {
    if (version!==session) return
    capabilities.value=[]
    selectedModelId.value=''
    resetAssets()
    connectionError.value=error instanceof VideoAPIError ? errorMessage(error) : '暂时无法获取视频模型，请刷新后再试。'
  } finally {
    if (version===session) loading.value=false
  }
}
function selectModel(id:string, force=false) {
  if (!force && (selectedModelId.value===id || locked.value || loading.value || !confirmReplaceAssets())) return
  selectedModelId.value=id
  resetAssets()
  issue.value=''
  const model=selectedCapability.value
  if (!model) return
  mode.value=modes.value[0].id
  if (!preview) writeSetting('model:'+selectedKeyId.value,id)
  resolution.value=model.defaultResolution
  const pref=imported.value
  aspectRatio.value=pref && ratios.value.includes(pref.ratio) ? pref.ratio : model.defaultAspectRatio
  if(pref)requestedDuration=pref.seconds
  durationIndex.value=Math.max(0,durations.value.indexOf(
    requestedDuration && durations.value.includes(requestedDuration) ? requestedDuration : model.defaultDuration
  ))
  requestedDuration=undefined
  quality.value=model.qualities.find(value=>value===model.metadata.default_quality) || ''
  audio.value=model.supportsAudio
  generationMode.value=''
  watermark.value=false
  enhance.value='AUTO'
  strength.value='MID'
}

function mutateAssets(mutate:()=>void) {
  if (locked.value || loading.value) return
  const before=references.value
  mutate()
  prompt.value=retarget(prompt.value,before,references.value)
  assetError.value=''
}
function removeAsset(slot:MediaSlot,index:number) {
  mutateAssets(()=>{
    dispose(assets.value[slot].splice(index,1))
    if (slot==='start') dispose(assets.value.end.splice(0))
  })
}
function moveAsset(slot:MediaSlot,index:number) {
  const items=assets.value[slot]
  if(index<=0 || index>=items.length)return
  mutateAssets(()=>items.splice(index-1,0,...items.splice(index,1)))
}
function swapFrames(){
  mutateAssets(()=>{
    const all=storedAssets.value
    const temp=all.start
    all.start=all.end
    all.end=temp
  })
}
function addLink(slot:MediaSlot,value:string,insert?:boolean) {
  void addAssets([value],slot,insert)
}
function addFiles(files:File[],slot?:MediaSlot,insert?:boolean){
  dragging.value=false
  if(!files.length)return
  if(mode.value==='text') {
    const available=modes.value.find(m=>m.id!=='text')
    if(!available){assetError.value='当前模型只支持文字描述。';return}
    changeMode(available.id)
  }
  void addAssets(files,slot,insert)
}
async function addAssets(data:(File|string|MediaAsset)[], target?:MediaSlot,insert=false,remix?:string) {
  const selected=selectedCapability.value
  if (loading.value || locked.value) return
  const version=session
  const next=emptyAssets()
  let first:MediaSlot|undefined
  assetError.value=''
  status.value='正在检查素材…'
  const count=(k:MediaSlot)=>assets.value[k].length+next[k].length
  try {
    for(const item of data){
      if(typeof item!=='string' && !('kind' in item) && selected?.supportsUploads===false)throw Error('本机文件请先存入素材库，再从素材库引用。')
      const kind=typeof item==='string'?'':'kind' in item?item.kind:item.type.split('/')[0]
      const slot=target || (kind==='image'&&mode.value==='frames'?(count('start')?'end':'start'):kind)
      if(!isMediaSlot(slot))throw Error('请选择支持的图片、视频或音频文件。')
      first ??= slot
      if(!limits.value[slot])throw Error('当前模式不支持'+slotNames[slot]+'，请调整素材或切换模式。')
      if(slot==='end' && !count('start'))throw Error('请先添加首帧。')
      if(count(slot)>=limits.value[slot])throw Error(slotNames[slot]+'最多可添加 '+limits.value[slot]+' 份。')
      const asset=typeof item==='string'?remoteAsset(item):'kind' in item
        ? libraryAsset(item,kindOf(slot)) : await localAsset(item,kindOf(slot))
      next[slot].push(asset)
      if (version!==session)return
    }
    const label=first && labelFor(first,assets.value[first].length)
    for(const slot of Object.keys(next) as MediaSlot[])assets.value[slot].push(...next[slot].splice(0))
    if(remix!==undefined && label) {
      imported.value=undefined
      prompt.value=remixPrompt(remix,label)
    } else if(insert && label) nextTick(()=>{ if(session===version) input.value?.insert(label) })
    if (restrictEnhance.value && enhance.value==='ON') enhance.value='AUTO'
  } catch (error) {
    if (version===session) assetError.value=errorMessage(error, true)
  } finally {
    dispose(Object.values(next).flat())
    if (version===session) status.value=''
  }
}
function isMediaSlot(value:string):value is MediaSlot {
  return Object.prototype.hasOwnProperty.call(slotNames,value)
}

// Retain an ambiguous submission's idempotency key across a same-tab reload.
// Only the body digest is stored; never persist the credential or media URLs.
async function submissionId(body:string, slot:string) {
  if (pending?.body===body) return pending.id
  const fresh=createIdempotencyKey()
  if (!window.crypto?.subtle) return fresh
  const digest=await crypto.subtle.digest('SHA-256',new TextEncoder().encode(body))
  const hash=Array.from(new Uint8Array(digest),n=>n.toString(16).padStart(2,'0')).join('')
  try {
    const previous=JSON.parse(sessionStorage.getItem(slot) || 'null')
    if (previous?.hash===hash && typeof previous.id==='string' && /^video-[a-zA-Z0-9-]+$/.test(previous.id)) return previous.id
    sessionStorage.setItem(slot,JSON.stringify({hash,id:fresh}))
  } catch { /* In-memory retry remains available. */ }
  return fresh
}
async function submit() {
  if (preview) return
  const key=selectedKey.value
  const model=selectedCapability.value
  if (!key || !model || !canSubmit.value || !owner.value) return
  if (!usableKey(key,owner.value) || !supports(key,'video')) {
    issue.value='当前视频密钥不可用，请刷新。'
    return
  }
  const version=session
  const controller=new AbortController()
  const ceiling = model.metadata.price_offers?.length ? quote.value?.max : undefined
  request=controller
  const signal=controller.signal
  issue.value=''
  lastJob.value=undefined
  status.value='准备生成…'
  try {
    const description=normalizeVideoPrompt(prompt.value.trim().replace(mentionPattern,'@$1'),{aspectRatio:aspectRatio.value,duration:duration.value})
      .replace(/[，,；;\s]+$/u,'')
    if (!description) {
      issue.value='请填写画面内容，时长和画幅可在下方设置。'
      return
    }
    const plan:OutputPlan={
      model:model.id,prompt:description,resolution:resolution.value,duration:duration.value,
      aspect_ratio:aspectRatio.value,audio:model.supportsAudio && audio.value,
    }
    if (quality.value) plan.quality=quality.value
    if (generationMode.value) plan.generation_mode=generationMode.value
    if (model.metadata.supports_watermark===true) plan.watermark=watermark.value
    if (model.supportsPromptEnhance) plan.prompt_enhance=enhance.value
    await attachAssets(plan,assets.value,strength.value,key.key,signal,(done,total)=>{
      status.value='上传素材 '+(done+1)+' / '+total
    })
    if (version!==session) return
    const body=JSON.stringify(plan)
    const slot=storageName('pending:'+key.id)
    const id=await submissionId(body,slot)
    if (version!==session) return
    pending={body,id}
    // The ceiling is a payment guard. A price refresh must not duplicate an uncertain job.
    if (ceiling !== undefined) plan.max_amount=ceiling
    status.value='正在提交…'
    const created=await submitVideo(key,plan,assets.value,id,signal)
    if (version!==session) return
    if (!created.job_id) throw new Error('任务编号缺失，请先检查历史任务。')
    rememberPrompt(key.user_id,created.job_id,plan.prompt)
    pending=undefined
    retryAvailable.value=false
    try { sessionStorage.removeItem(slot) } catch { /* No stored submission. */ }
    lastJob.value={jobId:created.job_id,keyId:key.id}
    emit('created',created.job_id,key.id)
  } catch (error) {
    if (version===session) {
      issue.value=errorMessage(error)
      retryAvailable.value=!!pending && !(error instanceof VideoAPIError && (privateReferenceError(error.code) || ['VIDEO_PRICE_CHANGED','VIDEO_PRICING_UNAVAILABLE'].includes(error.code)))
    }
  } finally {
    if (version===session) status.value=''
  }
}
watch(resolution,()=>{
  if (durationIndex.value>=durations.value.length) durationIndex.value=Math.max(0,durations.value.length-1)
  if (!ratios.value.includes(aspectRatio.value)) aspectRatio.value=ratios.value[0]
})
watch([prompt,resolution,aspectRatio,durationIndex,audio,enhance,quality,watermark,generationMode,strength,assets],()=>{
  issue.value=''
  retryAvailable.value=false
},{deep:true,flush:'sync'})
watch(owner,account=>{
  resetSession()
  prompt.value=account?readSetting('draft'):''
  draftStatus.value=prompt.value?'saved':'idle'
  if (account) void connect()
},{immediate:true,flush:'sync'})
watch(prompt,value=>{
  draftStatus.value=writeSetting('draft',value)?'saved':'failed'
},{flush:'sync'})
let importedAsset=''
watch([owner,()=>route.query.asset,loading,locked],async ([account,id,busy,sending])=>{
  if(!id){importedAsset='';return}
  if(!account || busy || sending || typeof id!=='string' || importedAsset===id || route.query.tab!=='generate')return
  importedAsset=id
  const remix=route.query.remix==='1'
  const accepted=consumeMediaIntent(id,true)
  emit('consumed',id)
  if(!accepted)return
  if(remix && prompt.value.trim() && !window.confirm('用素材的同款描述替换当前文字草稿？'))return
  const version=session
  status.value='正在读取素材…'
  let item:MediaAsset
  try {
    item=await mediaLibrary.get(id)
  } catch {
    if(version===session)assetError.value='无法读取该素材，请确认当前账号可访问。'
    return
  } finally {
    if(version===session)status.value=''
  }
  if(version!==session)return
  const compatibleMode=()=>modes.value.find(m=>{
    if(m.id==='text')return false
    const available=limitsFor(selectedCapability.value,m.id)
    return available[item.kind]>0 || (item.kind==='image' && available.start>0)
  })
  let compatible=compatibleMode()
  if(!compatible && !references.value.length){
    const next=capabilities.value.find(model=>{
      if(item.kind==='image' && model.supportsStartFrame)return true
      return model.maxReferences[item.kind]>0 && (!model.requiresStartFrame || model.capabilitySource==='aistartlab')
    })
    if(next && next.id!==selectedModelId.value){
      selectModel(next.id)
      compatible=compatibleMode()
    }
  }
  if(!compatible){
    assetError.value='当前模型不支持这类素材，请切换模型后从素材库重新选择。'
    return
  }
  if(!libraryKinds.value.includes(item.kind))changeMode(compatible.id)
  await addAssets([item],undefined,!remix,remix?item.prompt || '':undefined)
},{immediate:true})
onBeforeUnmount(resetSession)
</script>

<style scoped src="./generator.css"></style>
