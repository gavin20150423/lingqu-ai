<template>
  <Teleport to="body">
    <dialog ref="panel" class="remix" aria-labelledby="remix-title" @cancel.prevent="close">
      <header>
        <h2 id="remix-title"><Icon name="sparkles" size="sm"/>做同款</h2>
        <button type="button" title="关闭" aria-label="关闭" class="dismiss" :disabled="!!stage" @click="close"><Icon name="x" size="sm"/></button>
      </header>
      <div class="body">
        <aside>
          <PublishedFilm :item="item" :active="true" player/>
          <h3>{{ item.title }}</h3>
          <p class="credit">
            <span>{{ item.author }} · {{ item.model }}</span>
            <a :href="item.videoPage" target="_blank" rel="noopener noreferrer">原作 <Icon name="externalLink" size="xs"/></a>
          </p>
          <div class="specs">
            <span>{{ item.outputInfo.width }} × {{ item.outputInfo.height }}</span>
            <span>{{ Number(item.outputInfo.seconds.toFixed(2)) }} 秒</span>
            <span>{{ item.category }}</span>
          </div>
          <details>
            <summary>原作信息</summary>
            <strong>{{ item.original }}</strong>
            <p v-if="item.remix.original">{{ item.remix.original }}</p>
            <p>使用你选择的模型和素材重现镜头效果。原片仅供预览，不会上传给模型。实际画面会因模型与参数而异。</p>
          </details>
        </aside>
        <fieldset :disabled="busy">
          <div class="row">
            <h3>生成模型</h3>
            <button type="button" :disabled="loading" @click="load">
              <Icon name="refresh" size="xs"/>{{ loading ? '正在匹配' : '刷新' }}
            </button>
          </div>
          <div v-if="!item.remix.slots.length" class="remix-input-modes" role="group" aria-label="同款输入方式">
            <button type="button" :aria-pressed="!addImage" @click="addImage=false">
              <Icon name="edit" size="sm"/>文字描述
            </button>
            <button type="button" :aria-pressed="addImage" @click="addImage=true">
              <Icon name="image" size="sm"/>使用我的首帧
            </button>
          </div>
          <p v-if="loading" role="status" class="hint">正在查询你可用的分组和模型…</p>
          <select v-else-if="choice" v-model="choiceId" aria-label="生成模型" class="model-select">
            <option v-for="c in choices" :key="c.id" :value="c.id">
              {{ c.match.model.label }} · {{ c.name }}{{ slots.length && !c.match.model.supportsUploads ? ' · 素材库或链接' : '' }}
            </option>
          </select>
          <div v-else class="notice" role="status">
            {{ unavailable || '当前分组暂无支持' + requiredMode + '的模型。' }}
            <template v-if="!preview">可先编辑描述，开通后再回来生成。
              <RouterLink to="/keys">查看密钥与分组 <Icon name="arrowRight" size="xs"/></RouterLink>
            </template>
          </div>
          <template v-if="slots.length">
            <div class="row">
              <h3>换成我的素材</h3>
              <small v-if="choice">{{ model?.supportsUploads ? '提交时上传' : '选择素材库或填写外部链接' }}</small>
            </div>
            <p v-if="!choice" class="hint">可先在本机预览素材。关闭窗口后需重新选择，提交前不会上传。</p>
            <div class="materials">
              <div v-for="(slot,i) in slots" :key="i" class="slot">
                <div class="row">
                  <b>{{ slot.label }}{{ slot.optional ? '（可选）' : '' }}</b>
                  <button type="button" :disabled="loading"
                    :aria-label="'从素材库选择'+slot.label" @click="openLibrary(i)">
                    <Icon name="grid" size="xs"/>{{ picks[i] ? '从库替换' : '素材库' }}
                  </button>
                  <button v-if="references.some(row => row.index===i)" class="quote" type="button"
                    :aria-label="'引用'+slot.label" @mousedown.prevent @click="editor?.insert(labels[i])">@{{ labels[i] }}</button>
                  <button v-if="picks[i]" type="button" :aria-label="'移除'+slot.label" @click="replace(i)">移除</button>
                  <button v-else-if="model?.supportsUploads !== false && kindOf(slot.kind)==='image'" type="button" @click="openGallery(i)">
                    <Icon name="image" size="xs"/>我的作品
                  </button>
                </div>
                <button v-if="picks[i]?.library" class="drop" type="button" @click="openLibrary(i)">
                  <MediaThumbnail class="library-image" :asset="picks[i]!.library!"/>
                  <span>{{ picks[i]?.name }}<small>素材库 · 点击更换</small></span>
                </button>
                <input v-else-if="model?.supportsUploads === false" v-model="links[i]" type="url" :data-slot="i" :aria-label="slot.label+'链接'"
                  placeholder="https://…" autocomplete="off" spellcheck="false" @input="resetSubmission"/>
                <label v-else class="drop" @dragover.prevent @drop.prevent="pick(i,$event.dataTransfer?.files[0])">
                  <input type="file" :data-slot="i" :aria-label="'选择'+slot.label" :accept="mediaTypes[kindOf(slot.kind)]"
                    @change="browse(i,$event)" @cancel="requested=undefined"/>
                  <template v-if="picks[i]">
                    <img v-if="kindOf(slot.kind)==='image'" :src="picks[i]?.url" alt=""/>
                    <Icon v-else name="checkCircle" size="sm"/>
                    <span>{{ picks[i]?.name }}<small>点击更换</small></span>
                  </template>
                  <template v-else>
                    <Icon name="upload" size="sm"/>
                    <span>选择或拖入{{ kindLabel[slot.kind] }}
                      <small>{{ limits[kindOf(slot.kind)].formats }} · ≤ {{ limits[kindOf(slot.kind)].maxMiB }} MB</small>
                    </span>
                  </template>
                </label>
              </div>
            </div>
            <section v-if="gallerySlot!==undefined" class="library">
              <div class="row"><b>本机图片作品</b><button type="button" @click="closeGallery">收起</button></div>
              <p v-if="galleryMessage">{{ galleryMessage }}</p>
              <div v-else class="artworks">
                <button v-for="photo in photos" :key="photo.art.id" type="button" @click="pickPhoto(photo.art)">
                  <img :src="photo.url" :alt="photo.art.prompt || '选择图片'" loading="lazy"/>
                </button>
              </div>
            </section>
          </template>
          <div class="row">
            <h3><label for="video-prompt">同款描述</label></h3>
            <button type="button" :disabled="prompt===item.remix.prompt" @click="prompt=item.remix.prompt">恢复改写稿</button>
          </div>
          <ReferencePrompt id="video-prompt" ref="editor" v-model="prompt" :rows="4" :references="references"
            library :links-only="model?.supportsUploads===false" @library="openLibrary()"
            :maxlength="model?.promptLimit || 12000" :disabled="busy" @files="pasteFiles" @add="addReference"
            placeholder="换成你的主体，输入 @ 引用素材，描述动作、运镜和光线…"/>
          <p class="hint line">
            <span>{{ draftStatus || '按原片改写，可直接编辑' }}</span>
            <span>{{ prompt.length }}{{ model ? ' / '+model.promptLimit : ' 字' }}</span>
          </p>
          <template v-if="model">
            <div class="row">
              <h3>输出设置</h3>
              <label v-if="model.supportsAudio" class="audio"><input v-model="settings.audio" type="checkbox"/>生成声音</label>
            </div>
            <div class="params">
              <label>画幅
                <select v-model="settings.aspect">
                  <option v-for="ratio in aspectRatiosFor(model,settings.resolution)" :key="ratio">{{ ratio }}</option>
                </select>
              </label>
              <label>时长
                <select v-model="settings.seconds">
                  <option v-for="sec in durationsFor(model,settings.resolution)" :key="sec" :value="sec">{{ sec }} 秒</option>
                </select>
              </label>
              <label>分辨率
                <select v-model="settings.resolution" @change="adjust">
                  <option v-for="size in model.resolutions" :key="size">{{ size }}</option>
                </select>
              </label>
              <label v-if="model.qualities.length">画质
                <select v-model="settings.quality">
                  <option value="">默认</option>
                  <option v-for="q in model.qualities" :key="q" :value="q">{{ qualityName[q] || q }}</option>
                </select>
              </label>
            </div>
          </template>
        </fieldset>
      </div>
      <footer>
        <div aria-live="polite">
          <p v-if="issue" role="alert">{{ issue }} <RouterLink v-if="uncertain" to="/videos/history">查看任务</RouterLink></p>
          <p v-else-if="validation" class="hint">{{ validation }}</p>
          <p v-else-if="!choice" class="hint">仅在本机保存文字草稿</p>
          <template v-if="quote">
            <p>{{ preview ? '模拟总价' : quote.min !== quote.max ? '预计总价' : '订单总价' }} <strong>{{ quote.label }}</strong></p>
            <small v-if="quote.unitLabel">单价 {{ quote.unitLabel }}</small>
            <small v-else-if="quote.min !== quote.max">总价不会超过区间上限</small>
          </template>
          <p v-if="choice && !preview" class="hint">成片自生成完成起保留 24 小时，请及时下载或保存到素材库。</p>
        </div>
        <button v-if="preview" type="button" class="generate" disabled>预览中 · 不扣费</button>
        <button v-else type="button" class="generate" :disabled="!choice || !!validation || busy || loading" @click="submit">
          <Icon name="sparkles" size="sm"/>{{ stage || (checking ? '读取素材…' : uncertain ? '重试提交' : '生成同款') }}
        </button>
      </footer>
    </dialog>
  </Teleport>
  <MediaPicker v-if="library && slots[library.index]" :kinds="[kindOf(slots[library.index].kind)]" :max="1" :reference-only="true"
    @select="pickLibrary" @close="library=undefined"/>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import { useAuthStore } from '@/stores'
import { NoVideoGroupError, supports, usableKey, workspaceKeys } from '@/api/workspaceKeys'
import { videoAPI, VideoAPIError } from '@/api/video'
import { gallery, type Artwork } from '@/api/imageWorkshop'
import type { MediaAsset } from '@/api/mediaLibrary'
import MediaPicker from '@/components/media/MediaPicker.vue'
import MediaThumbnail from '@/components/media/MediaThumbnail.vue'
import type { ApiKey } from '@/types'
import { displayWorkspaceName } from '@/components/studio/preview'
import Icon from '@/components/icons/Icon.vue'
import { aspectRatiosFor, createIdempotencyKey, durationsFor, videoMediaLimits as limits } from '@/utils/videoCapabilities'
import { priceQuote, videoOptions, type VideoOption } from '../generator/catalog'
import { previewGroups, useVideoPreview } from '../videoPreview'
import { attachAssets, dispose, kindOf, libraryAsset, libraryWarning, localAsset, privateReferenceError, remoteAsset, mediaTypes, submitVideo, type Asset } from '../generator/media'
import ReferencePrompt from '../generator/ReferencePrompt.vue'
import { labelFor, rewriteReferences } from '../generator/references'
import { missingMentions, rememberPrompt } from '../generator/referenceText'
import { matchRemix, groupAssets, closestSettings, orderFor, type RemixMatch, type Settings } from './remix'
import type { PublishedExample, RemixSlot } from './published'
import PublishedFilm from './PublishedFilm.vue'

const props = defineProps<{ item: PublishedExample; owner: number }>()
const emit = defineEmits<{ close: []; created: [id: string, keyId: number] }>()
const panel = ref<HTMLDialogElement>()
const auth = useAuthStore()
const owner = props.owner
const item = props.item
const controller = new AbortController()
const { signal } = controller
const active = () => !signal.aborted && owner > 0 && auth.user?.id === owner
const prompt = ref(item.remix.prompt)
const editor = ref<InstanceType<typeof ReferencePrompt>>()
let requested: number | undefined
const preview = useVideoPreview()
const draftKey = (preview?'lingqu:sample-video:':'lingqu:video:') + owner + ':remix:' + item.id
const draftStatus = ref('')
const addImage = ref(false)
const slots = computed<RemixSlot[]>(() => addImage.value ? [{kind:'start', label:'首帧图片'}] : item.remix.slots)
const kindLabel = { start:'图片', end:'图片', image:'图片', video:'视频', audio:'音频' }
const qualityName: Record<string,string> = { standard:'标准', high:'高', low:'低', medium:'中', hd:'高清' }
const requiredMode = computed(() => addImage.value ? '图生视频' : ({
  t2v:'文生视频', i2v:'图生视频', flf:'首尾帧', audio:'音频驱动', v2v:'参考视频', reference:'多图参考',
})[item.remix.mode])
type Candidate = { key: ApiKey; model: VideoOption } | { group: {id:number;name:string}; model: VideoOption }
const candidates = shallowRef<Candidate[]>([])
const choiceId = ref('')
const loading = ref(true)
const unavailable = ref('')
const issue = ref('')
const stage = ref('')
const submitted = ref(false)
const checking = ref(false)
const busy = computed(() => !!stage.value || checking.value || submitted.value)
const picks = shallowRef<(Asset | undefined)[]>([])
const links = ref<string[]>([])
const settings = reactive<Settings>({resolution:'', seconds:0, aspect:'', quality:'', audio:false})
const choices = computed(() => candidates.value.flatMap(candidate => {
  const { model } = candidate
  const match = matchRemix(model, slots.value)
  if (!match) return []
  const key = 'key' in candidate ? candidate.key : undefined
  const group = 'group' in candidate ? candidate.group : candidate.key
  const name = key ? displayWorkspaceName(key.group?.name || '视频分组') + ' · ' + displayWorkspaceName(key.name) : group.name
  const id = group.id + '/' + model.id
  return [{ id, key, name, match }]
}).sort((a,b) => Number(b.match.model.supportsUploads) - Number(a.match.model.supportsUploads)))
const choice = computed(() => choices.value.find(c => c.id === choiceId.value))
const model = computed(() => choice.value?.match.model)
// Display stable recipe labels even when an optional slot is still empty.
const labels = computed(() => slots.value.map(({kind},i) =>
  labelFor(kind,slots.value.slice(0,i).filter(s => s.kind === kind).length)))
const references = computed(() => slots.value.flatMap((slot,index) => {
  let asset = picks.value[index]
  if (model.value?.supportsUploads === false && !asset?.library) {
    try { asset = remoteAsset(links.value[index] || '') }
    catch { return [] }
  }
  if (!asset) return []
  return [{index,kind:slot.kind,label:labels.value[index],name:asset.name,url:asset.url}]
}))
const quote = computed(() => {
  const match = choice.value?.match
  if (!match) return
  const kinds = match.destinations.filter((_,i) => !slots.value[i].optional || references.value.some(ref => ref.index===i))
  return priceQuote(match.model, settings.resolution, settings.seconds, settings.audio, kinds.includes('video'), {
    aspectRatio:settings.aspect, start:kinds.includes('start'), end:kinds.includes('end'),
    images:kinds.filter(k=>k==='image').length, videos:kinds.filter(k=>k==='video').length, audios:kinds.filter(k=>k==='audio').length,
  })
})
const uncertain = ref(false)
let pending: { body: string; id: string } | undefined

async function load() {
  if (!active() || busy.value) return
  loading.value = true
  unavailable.value = ''
  issue.value = ''
  if (preview) {
    try {
      const groups = await previewGroups(preview)
      if (active()) candidates.value = groups.flatMap(group => videoOptions(group.models).map(model => ({group,model})))
    } catch {
      candidates.value = []
      unavailable.value = '无法读取示例，请重新打开预览。'
    } finally {
      loading.value = false
    }
    return
  }
  try {
    const available = await workspaceKeys(owner, 'video', () => auth.user?.id)
    const keys = available.filter(k => usableKey(k,owner) && supports(k,'video'))
    const next: Candidate[] = []
    let loaded = false
    for (const key of keys) {
      if (!active()) return
      try {
        const rows = await withTimeout(15000, request => videoAPI.listModels(key.key,request))
        const models = videoOptions(rows)
        next.push(...models.map(model => ({key,model})))
        loaded = true
      } catch { /* A failed group should not hide the others. */ }
    }
    if (!active()) return
    if (!keys.length) unavailable.value = '当前账号暂无可用视频分组。'
    else if (!loaded) unavailable.value = '暂时无法读取视频模型，请刷新重试。'
    candidates.value = next
  } catch (error) {
    if (!active()) return
    candidates.value = []
    unavailable.value = error instanceof NoVideoGroupError ? error.message : '无法启用视频分组，请检查密钥权限、额度或网络连接。'
  } finally {
    if (active()) loading.value = false
  }
}

async function withTimeout<T>(ms:number, task:(request:AbortSignal) => Promise<T>) {
  signal.throwIfAborted()
  const request = new AbortController()
  const stop = () => request.abort()
  const timeout = window.setTimeout(stop,ms)
  signal.addEventListener('abort',stop,{once:true})
  try {
    return await task(request.signal)
  } finally {
    window.clearTimeout(timeout)
    signal.removeEventListener('abort',stop)
  }
}

function adjust() {
  const m = model.value
  if (!m) return
  const size = settings.resolution
  const nearest = closestSettings(m,item.outputInfo,size)
  if (!aspectRatiosFor(m,size).includes(settings.aspect)) settings.aspect = nearest.aspect
  if (!durationsFor(m,size).includes(settings.seconds)) settings.seconds = nearest.seconds
}

watch(choices, list => {
  if (!list.some(c => c.id === choiceId.value)) choiceId.value = list[0]?.id || ''
}, { flush:'sync' })

watch([choice,slots], ([selected,requirements],[old,previous]) => {
  closeGallery()
  const before = old?.match.model
  const after = selected?.match.model
  if (previous !== requirements || (before?.supportsUploads !== false) !== (after?.supportsUploads !== false)) clearPicks()
  else {
    resetSubmission()
    for (const material of picks.value) if (material) delete material.uploaded
  }
  if (!selected) return
  const m = selected.match.model
  const { resolution, aspect, seconds } = closestSettings(m,item.outputInfo)
  settings.resolution = resolution
  settings.aspect = aspect
  settings.seconds = seconds
  settings.quality = m.qualities.find(q => q === m.metadata.default_quality) || ''
  settings.audio = m.supportsAudio && slots.value.some(s => s.kind === 'audio')
})

function resetSubmission() {
  issue.value = ''
  uncertain.value = false
  pending = undefined
}
watch([settings,prompt],resetSubmission)

function clearPicks() {
  dispose(picks.value.filter((a): a is Asset => !!a))
  picks.value = []
  links.value = []
  resetSubmission()
}

function replace(index:number, asset?:Asset) {
  const previous = picks.value[index]
  if (previous) dispose([previous])
  const next = [...picks.value]
  next[index] = asset
  // Uploads are bound to the same account. Invalidate the batch on edits.
  for (const material of next) if (material) delete material.uploaded
  picks.value = next
  resetSubmission()
}

async function pick(index:number, file?:File, quote=false) {
  const m = model.value
  if (!active() || !file || m?.supportsUploads === false || busy.value || loading.value) return
  checking.value = true
  issue.value = ''
  try {
    const asset = await localAsset(file,kindOf(slots.value[index].kind))
    if (!active() || model.value !== m) return dispose([asset])
    replace(index,asset)
    closeGallery()
  } catch (error) {
    if (active()) issue.value = error instanceof Error ? error.message : '读取素材失败。'
  } finally {
    checking.value = false
  }
  if (quote && picks.value[index]?.file === file) {
    await nextTick()
    if (active()) editor.value?.insert(labels.value[index])
  }
}

function browse(index:number, event:Event) {
  const input = event.target as HTMLInputElement
  void pick(index,input.files?.[0],requested === index)
  requested = undefined
  input.value = ''
}

async function addReference() {
  if (loading.value || busy.value || !active()) return
  if (!slots.value.length) {
    addImage.value = true
    await nextTick()
  }
  const i = slots.value.findIndex((_,index) => !references.value.some(row => row.index === index))
  if (i < 0) {
    issue.value = '所需素材已齐全，可点击素材旁的 @ 标签插入描述。'
    return
  }
  const field = panel.value?.querySelector<HTMLInputElement>('[data-slot="'+i+'"]')
  if (field?.type === 'file') {
    requested = i
    field.click()
  } else field?.focus()
}

async function pasteFiles(files:File[]) {
  if (loading.value || busy.value || !active()) return
  if (!slots.value.length && files.some(f => f.type.startsWith('image/'))) {
    addImage.value = true
    await nextTick()
  }
  if (model.value?.supportsUploads === false) {
    issue.value = '请从素材库选择或上传文件，也可在素材栏粘贴外部链接。'
    return
  }
  let skipped = 0
  for (const file of files) {
    if (!active()) return
    const i = slots.value.findIndex((s,index) => !picks.value[index] && mediaTypes[kindOf(s.kind)].split(',').includes(file.type))
    if (i < 0) { skipped++; continue }
    await pick(i,file,true)
    if (!picks.value[i]) return
  }
  if (skipped) issue.value = skipped + ' 个文件没有匹配的空位，请检查素材类型或先移除已有素材。'
}

const photos = shallowRef<{ art: Artwork; url: string }[]>([])
const gallerySlot = ref<number>()
const library=ref<{index:number;mention:boolean}>()
async function openLibrary(slot?:number) {
  if (!active() || loading.value || busy.value) return
  if (!slots.value.length) {
    addImage.value=true
    await nextTick()
  }
  const index=slot ?? slots.value.findIndex((_,i)=>!references.value.some(row=>row.index===i))
  if (index<0) {
    issue.value='素材已齐全，可在对应素材旁选择「从库替换」。'
    return
  }
  closeGallery()
  library.value={index,mention:slot==null}
}
async function pickLibrary([item]:MediaAsset[]) {
  const target=library.value
  library.value=undefined
  if(!target || !item || !active() || loading.value || busy.value)return
  const {index,mention}=target
  const slot=slots.value[index]
  if(!slot)return
  issue.value=''
  try {
    const asset=libraryAsset(item,kindOf(slot.kind))
    links.value[index]=''
    replace(index,asset)
  } catch(error) {
    if(active())issue.value=error instanceof Error?error.message:'素材读取失败。'
    return
  }
  await nextTick()
  if(active() && mention)editor.value?.insert(labels.value[index])
}
const galleryMessage = ref('')
let galleryVersion = 0
function closeGallery() {
  galleryVersion++
  gallerySlot.value = undefined
  for (const photo of photos.value) URL.revokeObjectURL(photo.url)
  photos.value = []
}
async function openGallery(index:number) {
  closeGallery()
  const version = galleryVersion
  gallerySlot.value = index
  galleryMessage.value = '读取中…'
  try {
    const items = await gallery(owner)
    if (!active() || version !== galleryVersion) return
    photos.value = items.filter(a => a.owner === owner && a.blob instanceof Blob)
      .map(art => ({ art, url:URL.createObjectURL(art.blob) }))
    galleryMessage.value = photos.value.length ? '' : '本机还没有作品，可直接上传自己的图片。'
  } catch {
    if (version === galleryVersion) galleryMessage.value = '本机作品暂时无法读取，请直接上传。'
  }
}
function pickPhoto(art:Artwork) {
  if (art.owner !== owner || gallerySlot.value === undefined) return
  const name = '作品-' + art.created + '.' + (art.blob.type.split('/')[1] || 'png')
  void pick(gallerySlot.value,new File([art.blob],name,{type:art.blob.type}))
}

function prepare(match: RemixMatch) {
  const materials = match.model.supportsUploads ? picks.value : slots.value.map((_,i) =>
    picks.value[i]?.library ? picks.value[i] : links.value[i]?.trim() ? remoteAsset(links.value[i]) : undefined)
  const unresolved = missingMentions(prompt.value,references.value.map(row => row.label))
  if (unresolved.length) throw Error('请补齐或删除引用 ' + unresolved.map(label => '@'+label).join('、'))
  const grouped = groupAssets(match,slots.value,materials)
  // The API numbers each destination densely, excluding omitted optional slots.
  const replacements = new Map<string,string>()
  for (const {index,label} of references.value) {
    const kind = match.destinations[index]
    const offset = match.destinations.slice(0,index).filter((k,i) => k === kind && materials[i]).length
    replacements.set(label,labelFor(kind,offset))
  }
  const plan = orderFor(match,settings,rewriteReferences(prompt.value,replacements))
  return { plan, grouped }
}
const validation = computed(() => {
  const warning=libraryWarning(picks.value)
  if (warning) return warning
  if (!choice.value) return ''
  try {
    prepare(choice.value.match)
    if (!quote.value) return '当前规格与素材组合暂无报价，请调整参数。'
    return ''
  } catch (error) { return error instanceof Error ? error.message : '请检查输入。' }
})

async function submit() {
  if (preview || !active() || !choice.value?.key || validation.value || busy.value || loading.value) return
  const {key,match} = choice.value
  const ceiling = match.model.metadata.price_offers?.length ? quote.value?.max : undefined
  if (!usableKey(key,owner) || !supports(key,'video')) {
    issue.value = '当前分组不可用，请刷新模型。'
    return
  }
  stage.value = '准备生成…'
  issue.value = ''
  let sent = false
  try {
    const {plan,grouped} = prepare(match)
    await withTimeout(300000, request => attachAssets(plan,grouped,'MID',key.key,request,(done,total) => {
      stage.value = '上传素材 ' + (done+1) + '/' + total
    }))
    if (!active()) return
    const body = JSON.stringify(plan)
    if (body !== pending?.body) pending = { body, id:createIdempotencyKey() }
    if (ceiling !== undefined) plan.max_amount=ceiling
    stage.value = '提交中…'
    sent = true
    const id = pending.id
    const job = await withTimeout(90000,request => submitVideo(key,plan,grouped,id,request))
    if (!active()) return
    if (!job.job_id) throw Error()
    rememberPrompt(owner,job.job_id,plan.prompt)
    submitted.value = true
    try { localStorage.removeItem(draftKey) } catch { /* Local storage may be disabled. */ }
    emit('created',job.job_id,key.id)
  } catch (error) {
    if (!active()) return
    const status = error instanceof VideoAPIError ? error.status : 0
    if(error instanceof VideoAPIError && privateReferenceError(error.code)){
      uncertain.value=false
      issue.value=privateReferenceError(error.code)
      return
    }
    if (error instanceof VideoAPIError && ['VIDEO_PRICE_CHANGED','VIDEO_PRICING_UNAVAILABLE'].includes(error.code)) {
      uncertain.value = false
      issue.value = error.code==='VIDEO_PRICE_CHANGED'
        ? '当前总价超出了提交时的金额上限，请刷新模型后重新确认。'
        : '当前规格暂无报价，请刷新模型或选择其他分辨率。'
      return
    }
    uncertain.value = sent && (!status || status >= 500 || status === 408 || status === 409)
    issue.value = uncertain.value ? '未确认提交结果，请先查看任务，避免重复生成。'
      : status === 402 ? '当前额度不足，请检查余额或切换分组。'
      : status === 401 || status === 403 ? '当前分组无权限，请刷新模型。'
      : status === 429 ? '请求较多，请稍后再试。'
      : sent ? '未能提交，请检查模型参数和素材。' : '素材上传失败，请检查文件或切换模型后重试。'
  } finally {
    if (active()) stage.value = ''
  }
}

watch(prompt, value => {
  if (!active()) return
  try {
    if (value !== item.remix.prompt && value.trim()) {
      localStorage.setItem(draftKey,value)
      draftStatus.value = '文字已存本机，素材需重新选择'
    } else {
      localStorage.removeItem(draftKey)
      draftStatus.value = ''
    }
  } catch { draftStatus.value = '本机无法保存草稿' }
},{flush:'sync'})

function close() {
  if (!stage.value) emit('close')
}
function cleanup() {
  panel.value?.close?.()
  controller.abort()
  closeGallery()
  clearPicks()
}
watch([() => props.owner, () => auth.user?.id, () => props.item.id], () => {
  cleanup()
  emit('close')
},{flush:'sync'})
onMounted(() => {
  if (!active()) return emit('close')
  panel.value?.showModal?.()
  try { prompt.value = localStorage.getItem(draftKey) || item.remix.prompt } catch { /* Optional draft. */ }
  void load()
})
onBeforeUnmount(cleanup)
</script>

<style scoped src="./remix.css"></style>
