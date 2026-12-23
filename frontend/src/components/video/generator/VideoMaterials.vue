<template>
  <div class="materials">
    <input ref="picker" type="file" hidden aria-label="添加本机素材" :multiple="!target" :accept="accept" @change="browse"/>
    <div class="rail">
      <template v-for="row in references" :key="row.label">
        <article class="tile" :title="row.name">
          <button type="button" class="insert" :aria-label="'引用'+row.label" @click="emit('mention',row.label)">
            <MediaThumbnail v-if="row.asset.library" class="library-preview" :asset="row.asset.library"/>
            <img v-else-if="row.url && kindOf(row.kind)==='image'" :src="row.url" :alt="row.name"/>
            <video v-else-if="row.url && row.kind==='video'" :src="row.url" muted playsinline preload="metadata"/>
            <svg v-else-if="row.kind==='audio'" class="wave" viewBox="0 0 60 32" aria-hidden="true">
              <path d="M3 13v6m5-11v16m5-21v26m5-18v10m5-15v20m5-12v4m5-10v16m5-22v28m5-20v12m5-14v16m5-11v6" stroke="currentColor" stroke-width="2.8" stroke-linecap="round"/>
            </svg>
            <Icon v-else name="link" size="md"/>
            <b>@{{row.label}}</b>
          </button>
          <div class="tile-tools">
            <button v-if="row.index" type="button" :aria-label="'前移'+row.label" @click="emit('move',row.kind,row.index)"><Icon name="arrowLeft" size="xs"/></button>
            <button v-if="row.url" type="button" :aria-label="'预览'+row.label" @click="showPreview(row)"><Icon name="eye" size="xs"/></button>
            <button type="button" :aria-label="'移除'+row.label" @click="emit('remove',row.kind,row.index)"><Icon name="x" size="xs"/></button>
          </div>
        </article>
        <button v-if="row.kind==='start' && limits.end && assets.end.length" type="button" class="swap" title="交换首尾帧" @click="emit('swap')"><Icon name="swap" size="sm"/></button>
      </template>
      <button v-for="frame in frames" :key="frame" class="add" type="button" :disabled="frame==='end' && !assets.start.length" @click="open(frame)">
        <Icon name="plus" size="md"/>{{slotNames[frame]}}
      </button>
      <button v-if="canAddOther" class="add" type="button" @click="open()"><Icon :name="uploads || library?'plus':'link'" size="md"/>{{uploads || library?'添加素材':'添加链接'}}</button>
      <div class="tools">
        <span v-if="!references.length">{{uploads?'点击、拖放或粘贴素材':library?'从素材库引用，或添加外部链接':'使用公开的素材链接'}}</span>
        <span v-else>点击素材引用到描述</span>
        <small>{{counts}}</small>
        <div class="sources">
          <button v-if="library && options.length" type="button" :disabled="busy" @click="emit('library')"><Icon name="grid" size="xs"/>素材库</button>
          <button v-if="uploads && imageSlot && owner" type="button" @click="showGallery"><Icon name="image" size="xs"/>我的作品</button>
          <button v-if="options.length" type="button" class="link-mode" :aria-expanded="linksOpen" @click="fromPrompt=false;linksOpen=!linksOpen"><Icon name="link" size="xs"/>素材链接</button>
          <label v-if="assets.image.length">参考强度
            <select :value="strength" aria-label="参考强度" @change="emit('update:strength',($event.target as HTMLSelectElement).value as ReferenceImageStrength)">
              <option value="LOW">弱</option><option value="MID">中</option><option value="HIGH">强</option>
            </select>
          </label>
        </div>
      </div>
    </div>
    <div v-if="linksOpen" class="links">
      <label v-for="slot in options" :key="slot">
        <span>{{slotNames[slot]}}</span>
        <input v-model="links[slot]" type="url" :aria-label="slotNames[slot]+'链接'" placeholder="https://…" @keydown.enter.prevent="sendLink(slot)"/>
        <button type="button" :disabled="!links[slot]?.trim()" @click="sendLink(slot)">添加</button>
      </label>
    </div>
    <dialog ref="dialog" aria-label="查看素材" @close="clear" @click.self="dialog?.close()">
      <section>
        <header>{{preview?.name || '我的图片作品'}}<button type="button" aria-label="关闭" @click="dialog?.close()"><Icon name="x"/></button></header>
        <template v-if="preview">
          <img v-if="kindOf(preview.kind)==='image'" :src="preview.url" :alt="preview.name"/>
          <video v-else-if="preview.kind==='video'" :src="preview.url" controls playsinline/>
          <audio v-else :src="preview.url" controls/>
          <button type="button" class="use" @click="dialog?.close();emit('mention',preview.label)">引用 @{{preview.label}}</button>
        </template>
        <p v-else-if="message">{{message}}</p>
        <div v-else class="gallery">
          <button v-for="photo in photos" :key="photo.art.id" type="button" @click="usePhoto(photo.art)">
            <img :src="photo.url" loading="lazy" :alt="photo.art.prompt || '添加图片'"/>
          </button>
        </div>
      </section>
    </dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import MediaThumbnail from '@/components/media/MediaThumbnail.vue'
import type { ReferenceImageStrength } from '@/utils/videoWorkbench'
import { remoteAsset, kindOf, mediaTypes, slotNames, type Assets, type MediaSlot } from './media'
import { assetReferences, type SlotLimits } from './references'
import type { Artwork } from '@/api/imageWorkshop'

const props=defineProps<{
  library?:boolean
  owner?:number; assets:Assets; limits:SlotLimits; uploads:boolean; busy:boolean; strength:ReferenceImageStrength
}>()
const emit=defineEmits<{
  library:[slot?:MediaSlot]
  files:[files:File[],slot?:MediaSlot,insert?:boolean]
  link:[slot:MediaSlot,value:string,insert?:boolean]
  move:[slot:MediaSlot,index:number]
  swap:[]
  remove:[slot:MediaSlot,index:number]
  mention:[label:string]
  'update:strength':[value:ReferenceImageStrength]
}>()
const references=computed(()=>assetReferences(props.assets))
type Row = ReturnType<typeof assetReferences>[number]
const picker=ref<HTMLInputElement>()
const target=ref<MediaSlot>()
const slots=computed(()=>(Object.keys(props.limits) as MediaSlot[]).filter(k=>props.limits[k]))
const free=computed(()=>slots.value.filter(k=>props.assets[k].length<props.limits[k]))
const frames=computed(()=>free.value.filter(k=>k==='start'||k==='end'))
const options=computed(()=>free.value.filter(k=>k!=='end'||props.assets.start.length))
const canAddOther=computed(()=>free.value.some(k=>k!=='start'&&k!=='end'))
const imageSlot=computed(()=>options.value.find(k=>kindOf(k)==='image'))
const counts=computed(()=>slots.value.map(k=>slotNames[k].replace('参考','')+' '+props.assets[k].length+'/'+props.limits[k]).join('   ·   '))
const linksOpen=ref(false)
const links=ref<Partial<Record<MediaSlot,string>>>({})
const accept=computed(()=>[...new Set((target.value?[target.value]:free.value).map(k=>mediaTypes[kindOf(k)]))].join(','))
const fromPrompt=ref(false)
function open(slot?:MediaSlot,insert=false) {
  if (props.busy || !options.value.length) return
  fromPrompt.value=insert
  if (!props.uploads) {
    if (props.library && !insert) emit('library',slot)
    else linksOpen.value=true
    return
  }
  target.value=slot
  nextTick(()=>picker.value?.click())
}
defineExpose({open})
function browse(event:Event) {
  const field=event.target as HTMLInputElement
  const files=Array.from(field.files||[])
  if(files.length) emit('files',files,target.value,fromPrompt.value)
  fromPrompt.value=false
  field.value=''
}
function sendLink(slot:MediaSlot) {
  const value=links.value[slot]?.trim()
  if(!value)return
  try {
    remoteAsset(value)
  } catch {
    emit('link',slot,value)
    return
  }
  emit('link',slot,value,fromPrompt.value)
  fromPrompt.value=false
  links.value[slot]=''
  linksOpen.value=false
}
const dialog=ref<HTMLDialogElement>()
const preview=shallowRef<Row>()
const photos=shallowRef<{art:Artwork;url:string}[]>([])
const message=ref('')
let version=0
function clear(){
  ++version
  preview.value=undefined
  photos.value.forEach(row=>URL.revokeObjectURL(row.url))
  photos.value=[]
}
onBeforeUnmount(clear)
function showPreview(row:Row){
  preview.value=row
  dialog.value?.showModal()
}
async function showGallery(){
  const owner=props.owner
  if(!owner)return
  const current=++version
  dialog.value?.showModal()
  message.value='正在读取作品…'
  try{
    const {gallery}=await import('@/api/imageWorkshop')
    const items=await gallery(owner)
    if(version!==current || owner!==props.owner)return
    photos.value=items.filter(a=>a.owner===owner && a.blob instanceof Blob)
      .map(art=>({art,url:URL.createObjectURL(art.blob)}))
    message.value=photos.value.length?'':'本机还没有图片作品，可以直接上传图片。'
  }catch{ if(version===current)message.value='读取作品失败，请直接上传图片。' }
}
function usePhoto(art:Artwork){
  if(art.owner!==props.owner || !imageSlot.value)return
  const file=new File([art.blob],'作品-'+art.created+'.'+(art.blob.type.split('/')[1]||'png'),{type:art.blob.type})
  emit('files',[file],imageSlot.value)
  dialog.value?.close()
}
</script>
<style scoped>
.rail,.sources,.sources button,.sources label,.add,.tile-tools,.links label,header{display:flex;align-items:center;gap:8px}
.rail,.sources{flex-wrap:wrap}
.rail{gap:11px}
button,select{font:inherit;color:inherit}
button{transition:color .16s,background .16s,border-color .16s}
button:disabled{opacity:.36}
button:enabled:hover,.use{color:var(--cr-blue, #92eced)}
.add,.tile{position:relative;width:94px;height:94px;border-radius:15px}
.add{justify-content:center;flex-direction:column;gap:6px;color:var(--cr-copy, #ccddf0);background:linear-gradient(145deg,var(--cr-inset, #25324a70),var(--cr-inset, #222a3d42));border:1px dashed var(--cr-control-line, #536583);font-size:12px}
.add svg{color:var(--cr-blue, #8cddea)}
.add:enabled:hover{background:var(--cr-hover, #213243);border-color:var(--cr-line-strong, #76cdde)}
.tile{isolation:isolate;border:1px solid var(--cr-line, #394760);overflow:hidden}
.insert{display:grid;place-items:center;width:100%;height:100%;background:var(--cr-teal-soft, #1c263a);color:var(--cr-teal, #9ae3de)}
.insert img,.insert video{width:100%;height:100%;object-fit:cover;position:absolute;inset:0}
.insert .library-preview{height:100%;aspect-ratio:1;--ml-inset:var(--cr-inset);--ml-blue:var(--cr-blue);--ml-selected:var(--cr-teal-soft)}
.wave{width:64%;margin-bottom:6px;color:var(--cr-violet, #b9a6ff)}
.insert b{position:absolute;bottom:0;width:100%;padding:16px 0 6px;background:linear-gradient(transparent,#080e19ee);font-size:11px;font-weight:550;color:white}
.tile-tools{position:absolute;right:3px;top:3px;gap:3px}
.tile-tools button,.swap{display:grid;place-items:center;width:24px;height:24px;border-radius:8px;background:#0c101acc;color:#e7ecfa}
.tools{padding:3px 6px;color:var(--cr-copy, #d9deeb);font-size:13px;line-height:1.7}
.tools small{display:block;color:var(--cr-muted, #94a2b9);white-space:pre-wrap;font-size:12px}
.sources{margin-top:9px;gap:14px;color:var(--cr-copy, #aec8dc);font-size:12px}
.sources button,.sources label{gap:5px}
.sources select{background:var(--cr-panel, #263046);color:var(--cr-ink, #e0e8fb);border-radius:5px;padding:1px 4px}
.links{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,272px),1fr));gap:8px;margin-top:12px}
.links label{padding:6px 12px;background:var(--cr-panel, #101621);border:1px solid var(--cr-line, #2b364d);border-radius:10px;color:var(--cr-blue, #abb9d0);font-size:12px}
.links input{min-width:0;flex:1;padding:4px;background:none;color:var(--cr-ink, white);outline:none;border:none}
.links label:focus-within{border-color:var(--cr-focus, #6ca6ca)}
.links button{color:var(--cr-blue, #8ce1ec)}
dialog{margin:auto;max-width:94vw;max-height:86dvh;padding:0;background:var(--cr-panel, #141b29);border:1px solid var(--cr-line, #324057);border-radius:18px;color:var(--cr-ink, #e0e8f9)}
dialog::backdrop{background:var(--cr-backdrop, #02060dcc);backdrop-filter:blur(8px)}
section{padding:18px;min-width:min(320px,94vw);text-align:center;font-size:13px}
header{justify-content:space-between;word-break:break-all;margin-bottom:14px}
section>img,section>video{max-width:min(82vw,840px);max-height:64dvh;object-fit:contain;margin:auto;border-radius:12px}
.use{margin-top:14px}
.gallery{display:grid;width:min(720px,80vw);grid-template-columns:repeat(auto-fill,minmax(102px,1fr));gap:9px}
.gallery img{width:100%;aspect-ratio:1;object-fit:cover;border-radius:9px}
@media(max-width:600px){.add,.tile{width:84px;height:84px}.tools{padding:0}.rail{gap:8px}}
</style>
