<template>
  <UserWorkspaceLayout hide-announcement>
    <div v-if="owner" :key="owner + ':' + preview" class="film-studio">
      <VideoWorkspaceNav :active="tab" @show="show" />
      <div v-if="preview" class="preview-note" role="status">
        <strong>本地预览</strong>
        <span>预览模式仅供试算，不会提交任务或扣费。{{ preview !== '1' ? '点击刷新可同步最新模型与价格。' : '' }}</span>
        <RouterLink :to="{path:'/videos',query:{tab}}">退出预览</RouterLink>
      </div>
      <p v-if="notice" role="status" class="film-note">{{notice}}<button v-if="!transferring" aria-label="关闭提示" @click="notice=''"><Icon name="x" size="sm"/></button></p>
      <div class="film-content" :class="{editing:tab==='edit',workflow:tab==='discover'||tab==='flow'}">
        <WorkflowStudio v-if="mounted.discover || mounted.flow" v-show="tab==='discover'||tab==='flow'" ref="flows"
          :owner="owner" :page="tab==='flow'?'flow':'discover'" :active="tab==='discover'||tab==='flow'" @show="show" @story="addToBoard" @generate="generate" @edit="assemble"/>
        <VideoGenerator v-if="mounted.generate" v-show="tab==='generate'" ref="generator" @save-shot="saveShot" @consumed="consumeAsset"/>
        <Storyboard v-if="mounted.story" v-show="tab==='story'" ref="board" :owner="owner" @generate="generate" @reuse="reuse"/>
        <VideoEditor v-if="mounted.edit" v-show="tab==='edit'" ref="editor" :owner="owner"/>
      </div>
    </div>
  </UserWorkspaceLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, provide, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { videoHistory } from '@/api/videoHistory'
import { gallery } from '@/api/imageWorkshop'
import { useAuthStore } from '@/stores'
import Icon from '@/components/icons/Icon.vue'
import UserWorkspaceLayout from '@/components/layout/UserWorkspaceLayout.vue'
import VideoGenerator from '@/components/video/generator/VideoGenerator.vue'
import { consumeMediaIntent } from '@/components/video/generator/referenceText'
import { localPreview } from '@/components/studio/preview'
import { previewQuery, videoPreviewKey } from '@/components/video/videoPreview'
import { galleryOrigin } from '@/utils/publicMedia'
import VideoEditor from '@/components/video/editor/VideoEditor.vue'
import Storyboard from '@/components/video/Storyboard.vue'
import WorkflowStudio from '@/components/video/workflows/WorkflowStudio.vue'
import type { Row } from '@/components/video/workflows/plan'

import VideoWorkspaceNav, { studioTabs as tabs, type StudioTab as Tab } from '@/components/video/VideoWorkspaceTabs.vue'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const owner = computed(()=>auth.user?.id)
const preview = computed(() => {
  if (!localPreview || route.query.sample !== '1') return ''
  const id = route.query.preview
  return typeof id === 'string' && /^[a-f0-9-]{36}$/.test(id) ? id : '1'
})
provide(videoPreviewKey, preview)
const tab = computed<Tab>(()=>tabs.find(item=>item.id===route.query.tab)?.id ?? (route.query.key_id?'generate':'discover'))
const flows=ref<InstanceType<typeof WorkflowStudio>>()
const mounted = ref<Partial<Record<Tab,boolean>>>({})
const generator = ref<InstanceType<typeof VideoGenerator>>()
const editor = ref<InstanceType<typeof VideoEditor>>()
const board = ref<InstanceType<typeof Storyboard>>()
const notice = ref('')
const transferring = ref(false)
let handoff: AbortController | undefined

watch([owner,preview],()=>{
  handoff?.abort()
  notice.value=''
  transferring.value=false
  mounted.value={}
},{immediate:true})
watch([owner,tab,preview],([,id])=>{ mounted.value[id]=true },{immediate:true})
async function show(id:Tab|'comfy'|'tips'|'favorites'|'mine',example?:string) {
  if (!transferring.value) notice.value=''
  await router.replace({path:'/videos',query:{...previewQuery(preview.value),tab:id==='discover'?undefined:id,example:id==='comfy'?example:undefined}})
  await nextTick()
  document.querySelector('.film-studio')?.scrollIntoView({block:'start'})
  document.querySelector('.film-top button[aria-pressed=true]')?.scrollIntoView({block:'nearest',inline:'nearest'})
}
async function saveShot(text:string,seconds?:number) {
  const id=owner.value
  await show('story')
  if (id===owner.value) board.value?.add(text,seconds)
}
function consumeAsset(id:string) {
  if(route.query.asset===id)void router.replace({query:{...route.query,asset:undefined,remix:undefined}})
}
async function reuse(rows:Row[]){
  const id=owner.value
  await show('flow')
  if(id===owner.value)flows.value?.reuse(rows)
}
async function addToBoard(rows:Row[]) {
  const id=owner.value
  await show('story')
  if(id===owner.value && board.value?.addBatch(rows))notice.value='已追加 '+rows.length+' 个镜头，原分镜已保留。'
}
async function assemble(sequence:Parameters<InstanceType<typeof VideoEditor>['importSequence']>[0], ratio:string) {
  const id=owner.value
  await show('edit')
  if(id===owner.value) await editor.value?.importSequence(sequence,ratio)
}
async function generate(prompt:string,seconds:number,ratio?:string,note?:string) {
  const id=owner.value
  await show('generate')
  if (id===owner.value && !generator.value?.setPrompt(prompt,seconds,ratio,note)) {
    notice.value='当前正在提交任务，请稍后再从分镜发送。'
  }
}

// The session checks job ownership on the server. Artwork belongs to the local user.
watch([owner,()=>route.fullPath],async ([user])=>{
  const {art,job_id,key_id}=route.query
  if (!user || preview.value || tab.value!=='edit' || (!art && !job_id)) return
  if(!art && job_id && !consumeMediaIntent('job:'+key_id+':'+job_id)){
    await show('edit')
    return
  }
  handoff?.abort()
  const task = new AbortController()
  handoff=task
  const valid=()=>!task.signal.aborted && user===owner.value
  transferring.value=true
  notice.value='正在导入剪辑素材…'
  try {
    await show('edit')
    if (!valid()) return
    if (typeof art==='string') {
      const item=(await gallery(user)).find(row=>row.id===art && row.owner===user)
      if (!item) throw Error()
      if (valid()) await editor.value?.importVideo(item.blob,'画面-'+item.created+'.'+item.blob.type.split('/')[1])
    } else {
      if (typeof key_id!=='string' || !/^[1-9]\d*$/.test(key_id) || typeof job_id!=='string' || !/^[\w.:-]{1,256}$/.test(job_id) || job_id==='..' || job_id==='.') throw Error()
      const jobRef={key_id:Number(key_id),job_id}
      const job=await videoHistory.refresh(jobRef,task.signal)
      if (!valid() || job.status!=='completed' || job.job_id!==job_id) throw Error()
      const blob=await videoHistory.forEditing({...job,...jobRef},task.signal)
      if (valid()) await editor.value?.importVideo(blob,job.model+'-'+job_id.slice(-6)+'.mp4')
    }
    if (valid()) notice.value=''
  } catch {
    if (valid()) notice.value=art?'无法读取作品，请检查是否在同一浏览器、同一账号下。':'无法导入成片。原片自生成完成起保留 24 小时，已保存的副本可从素材库添加。'
  } finally {
    if (valid()) transferring.value=false
  }
},{immediate:true})
function guardUnload(event:BeforeUnloadEvent) {
  if (!editor.value?.dirty && !editor.value?.exporting) return
  event.preventDefault()
  event.returnValue=true
}
onBeforeRouteLeave(()=>{
  if (!owner.value) return true
  if (editor.value?.exporting) return confirm('离开将中断导出，未保存的剪辑也会丢失。确定离开吗？')
  return !editor.value?.dirty || confirm('剪辑有未保存的更改。确定放弃更改并离开吗？')
})
let mediaConnection: HTMLLinkElement | undefined
onMounted(()=>{
  window.addEventListener('beforeunload',guardUnload)
  const origin=galleryOrigin()
  if(origin && origin!==location.origin){
    mediaConnection=document.createElement('link')
    mediaConnection.rel='preconnect'
    mediaConnection.href=origin
    document.head.appendChild(mediaConnection)
  }
})
onBeforeUnmount(()=>{
  mediaConnection?.remove()
  handoff?.abort()
  window.removeEventListener('beforeunload',guardUnload)
})
</script>

<style scoped>
.preview-note{display:flex;align-items:center;gap:10px;padding:9px var(--workspace-gutter);color:var(--cr-copy, #aec4df);background:var(--cr-active-soft, #142337);font-size:12px}
.preview-note strong,.preview-note a{flex:none;color:var(--cr-blue, #95e5f2)}
.preview-note a{margin-left:auto}
.preview-note a:hover{text-decoration:underline}
.film-note{display:flex;align-items:center;justify-content:space-between;gap:8px;padding:10px 22px;background:var(--cr-panel, #1b2941);color:var(--cr-blue, #cee5ff)}
</style>
