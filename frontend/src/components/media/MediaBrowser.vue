<template>
  <div class="media-space browser" :class="{ picker, dragging }"
    @dragover.stop.prevent="drag" @dragleave="leave" @drop.stop.prevent="drop">
    <MediaQuota v-if="usage && !picker" :usage="usage" @updated="quotaUpdated" />
    <div class="ml-row ml-wrap tools">
      <div class="ml-row filters">
        <button v-for="option in options" :key="option.value" type="button" class="ml-btn ml-flat"
          :aria-pressed="kind === option.value" @click="kind = option.value">{{ option.title }}</button>
      </div>
      <button type="button" class="ml-btn ml-flat" :aria-pressed="favorite" @click="favorite = !favorite">
        <svg viewBox="0 0 24 24" height="15" width="15" :fill="favorite ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.7"><path :d="heart" /></svg>
        收藏
      </button>
      <div class="ml-row ml-push search-bar">
        <label class="search">
          <Icon name="search" size="sm" />
          <input v-model="q" type="search" class="ml-field" placeholder="搜索素材" aria-label="搜索素材" maxlength="160">
        </label>
        <select v-model="folder" aria-label="选择文件夹" class="ml-field folder">
          <option value="">全部文件夹</option>
          <option v-for="f in folders" :key="f" :value="f">{{ f }}</option>
        </select>
      </div>
      <div class="ml-row">
        <button type="button" class="ml-btn ml-icon" title="刷新" aria-label="刷新" :disabled="loading" @click="reload">
          <Icon name="refresh" size="sm" :class="{ 'ml-busy': loading }" />
        </button>
        <button type="button" class="ml-btn ml-primary" :disabled="!usage" @click="uploads = []">
          <Icon name="upload" size="sm" />上传素材
        </button>
      </div>
    </div>
    <div class="ml-row ml-wrap status">
      <strong>{{ folder || (favorite ? '我的收藏' : '全部素材') }}</strong>
      <span class="ml-note">{{ total }} 项</span>
      <span class="ml-push ml-note ml-row"><Icon name="lock" size="xs" />仅自己可见</span>
    </div>
    <p v-if="notice" class="ml-message ml-row" role="status">
      {{ notice }}
      <button type="button" class="ml-btn ml-flat ml-icon ml-push" aria-label="关闭提示" @click="notice = ''"><Icon name="x" size="xs" /></button>
    </p>
    <div v-if="error" class="empty">
      <Icon name="exclamationCircle" size="lg" />
      <p class="ml-error" role="alert">{{ error }}</p>
      <button type="button" class="ml-btn" @click="reload">重新读取</button>
    </div>
    <div v-else-if="!items.length && loading" class="empty"><Icon name="refresh" class="ml-busy" />正在读取素材</div>
    <div v-else-if="!items.length" class="empty">
      <template v-if="q || favorite || folder || (kind && kinds.length > 1)">
        <Icon name="search" size="lg" />
        <strong>没有符合条件的素材</strong>
        <button type="button" class="ml-btn" @click="reset">清空筛选</button>
      </template>
      <template v-else>
        <span class="art"><Icon name="image" size="xl" /><Icon name="play" size="lg" /></span>
        <strong>{{ picker ? '还没有可选素材' : '把常用素材放在这里' }}</strong>
        <p class="ml-note">拖入文件，或从创作作品中保存素材。之后可输入 @ 引用，也可直接做同款。</p>
        <button type="button" class="ml-btn ml-accent" :disabled="!usage" @click="uploads = []"><Icon name="plus" size="sm" />选择文件</button>
      </template>
    </div>
    <div v-else class="asset-grid" :aria-busy="loading">
      <article v-for="asset in items" :key="asset.id" class="tile" :class="{ chosen: indexOf(asset) >= 0 }">
        <button type="button" class="asset" :aria-pressed="picker ? indexOf(asset) >= 0 : undefined"
          :aria-label="(picker ? '选择' : '查看') + asset.name" @click="picker ? toggle(asset) : detail = asset">
          <MediaThumbnail :asset="asset" />
          <span class="type">{{ mediaKinds[asset.kind] }}</span>
          <span class="meta">
            <strong class="ml-truncate" :title="asset.name">{{ asset.name }}</strong>
            <span class="ml-row ml-note">
              <span class="ml-truncate">{{ asset.folder || dateLabel(asset.created_at) }}</span>
              <span class="ml-push">{{ formatMediaBytes(asset.size_bytes) }}</span>
            </span>
          </span>
        </button>
        <button v-if="!picker" type="button" class="corner" :class="{ liked: asset.favorite }" :disabled="busy.has(asset.id)"
          :aria-label="asset.favorite ? '取消收藏' : '收藏'" :aria-pressed="asset.favorite" @click="like(asset)">
          <svg viewBox="0 0 24 24" width="16" height="16" :fill="asset.favorite ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.7"><path :d="heart" /></svg>
        </button>
        <template v-else>
          <span v-if="indexOf(asset) >= 0" class="corner index">{{ indexOf(asset) + 1 }}</span>
          <button type="button" class="corner inspect" :aria-label="'查看' + asset.name" title="查看素材" @click="detail = asset">
            <Icon name="eye" size="sm" />
          </button>
        </template>
      </article>
    </div>
    <div v-if="pages > 1" class="ml-row ml-end">
      <button type="button" class="ml-btn ml-icon" aria-label="上一页" :disabled="page <= 1 || loading" @click="page--"><Icon name="chevronLeft" size="xs" /></button>
      <span class="ml-note">{{ page }} / {{ pages }}</span>
      <button type="button" class="ml-btn ml-icon" aria-label="下一页" :disabled="page >= pages || loading" @click="page++"><Icon name="chevronRight" size="xs" /></button>
    </div>
    <footer v-if="picker" class="ml-row ml-wrap select-footer">
      <span class="ml-note">{{ referenceOnly ? '引用素材时无需下载原件。' : '读取原件按文件大小扣量，命中本地缓存免费。' }}</span>
      <button type="button" class="ml-btn ml-flat ml-push" @click="emit('close')">取消</button>
      <button type="button" class="ml-btn ml-primary" :disabled="!selected.length || selected.length > max" @click="emit('select', selected)">
        确认引用 {{ selected.length }}/{{ max }}
      </button>
    </footer>
    <div v-if="dragging" class="dropzone">松开文件，上传到{{ folder || '素材库' }}</div>
    <MediaUpload v-if="uploads && usage" :initial="uploads" :types="kinds" :folder="folder" :folders="folders" :usage="usage" @close="uploaded" />
    <MediaDetails v-if="detail" :asset="detail" :folders="folders" :picker="picker" @close="detail = null"
      @select="selectDetail" @changed="changed" />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { mediaUsageRevision } from '@/api/mediaAccess'
import { formatMediaBytes, mediaKinds, mediaLibrary, type MediaAsset, type MediaKind, type MediaUsage } from '@/api/mediaLibrary'
import MediaDetails from './MediaDetails.vue'
import MediaQuota from './MediaQuota.vue'
import MediaThumbnail from './MediaThumbnail.vue'
import MediaUpload from './MediaUpload.vue'
import './media.css'

const props = withDefaults(defineProps<{ picker?: boolean; max?: number; kinds?: MediaKind[]; referenceOnly?: boolean; openId?: string }>(), {
  picker: false, max: 1, kinds: () => ['image', 'video', 'audio'],
})
const emit = defineEmits<{ close: []; select: [items: MediaAsset[]]; opened: [] }>()
const heart = 'M12 20.5 3.5 12C-2 5.5 6.3-.7 12 6c5.7-6.7 14 .1 8.5 6z'
const options = computed(() => {
  const allowed: { value: MediaKind | ''; title: string }[] = props.kinds.map(value => ({ value, title: mediaKinds[value] }))
  if (allowed.length === 3) allowed.unshift({ value: '', title: '全部' })
  return allowed
})
const pageSize = props.picker ? 12 : 30
const kind = ref<MediaKind | ''>(options.value[0]?.value || '')
const favorite = ref(false)
const folder = ref('')
const folders = ref<string[]>([])
const q = ref('')
const query = ref('')
const page = ref(1)
const total = ref(0)
const pages = computed(() => Math.ceil(total.value / pageSize))
const items = ref<MediaAsset[]>([])
const usage = ref<MediaUsage>()
const loading = ref(false)
const notice = ref('')
const error = ref('')
const dragging = ref(false)
const detail = ref<MediaAsset | null>(null)
const uploads = ref<File[] | null>(null)
const selected = ref<MediaAsset[]>([])
const busy = ref(new Set<string>())
let listRequest: AbortController | undefined
let disposed = false

function dateLabel(iso: string) {
  return new Date(iso).toLocaleDateString('zh-CN', { month: 'short', day: 'numeric' })
}
async function reload() {
  if (disposed) return
  listRequest?.abort()
  const controller = new AbortController()
  listRequest = controller
  loading.value = true
  error.value = ''
  try {
    const data = await mediaLibrary.list({
      q: query.value || undefined, folder: folder.value || undefined, kind: kind.value || undefined,
      favorite: favorite.value ? 1 : undefined, page: page.value, page_size: pageSize,
    }, controller.signal)
    if (controller.signal.aborted) return
    total.value = data.total
    usage.value = data.usage
    items.value = (data.items || []).filter(item => props.kinds.includes(item.kind))
    folders.value = (data.folders || []).filter(Boolean)
    if (folder.value && !folders.value.includes(folder.value)) folder.value = ''
    if (page.value > 1 && page.value > pages.value) page.value = Math.max(1, pages.value)
  } catch {
    if (!controller.signal.aborted) error.value = '素材库暂时无法访问，请稍后重试。'
  } finally {
    if (!controller.signal.aborted) loading.value = false
  }
}
function quotaUpdated(updated: MediaUsage) {
  usage.value = updated
  void reload()
}
function reset() {
  q.value = ''
  query.value = ''
  kind.value = options.value[0]?.value || ''
  favorite.value = false
  folder.value = ''
  page.value = 1
}
watch(q, (value, _, onCleanup) => {
  const timer = setTimeout(() => { query.value = value.trim() }, 260)
  onCleanup(() => clearTimeout(timer))
})
watch(() => props.kinds.join(','), () => {
  selected.value = selected.value.filter(item => props.kinds.includes(item.kind))
  kind.value = options.value[0]?.value || ''
})
watch([query, kind, favorite, folder], () => { page.value = 1 }, { flush: 'sync' })
watch([page, query, kind, favorite, folder], reload, { immediate: true })
watch(mediaUsageRevision, reload)
watch(() => props.openId, async (id, _, onCleanup) => {
  if (!id || props.picker) return
  let current = true
  onCleanup(() => { current = false })
  try {
    // History links carry only an asset ID. Opening a detail never fetches the original.
    const target = await mediaLibrary.get(id)
    if (current && !detail.value && !uploads.value) detail.value = target
  } catch {
    if (current) notice.value = '找不到这份素材，可能已删除或当前账号无权查看。'
  } finally {
    if (current) emit('opened')
  }
}, { immediate: true })
onBeforeUnmount(() => { disposed = true; listRequest?.abort() })

function changed(value: MediaAsset | null) {
  detail.value = value
  notice.value = value ? '素材信息已保存。' : '素材已永久删除。'
  void reload()
}
async function like(asset: MediaAsset) {
  busy.value.add(asset.id)
  try {
    const updated = await mediaLibrary.update(asset.id, { favorite: !asset.favorite })
    asset.favorite = updated.favorite
    if (favorite.value) await reload()
  } catch {
    notice.value = '收藏未更新，请稍后重试。'
  } finally {
    busy.value.delete(asset.id)
  }
}
function indexOf(value: MediaAsset) {
  return selected.value.findIndex(item => item.id === value.id)
}
function toggle(value: MediaAsset) {
  const index = indexOf(value)
  notice.value = ''
  if (index >= 0) selected.value.splice(index, 1)
  else if (props.max === 1) selected.value = [value]
  else if (selected.value.length < props.max) selected.value.push(value)
  else notice.value = '本次最多可选 ' + props.max + ' 项。'
}
function selectDetail() {
  if (detail.value && indexOf(detail.value) < 0) toggle(detail.value)
  detail.value = null
}
function drag(event: DragEvent) {
  if (event.dataTransfer?.types.includes('Files') && usage.value) dragging.value = true
}
function leave(event: DragEvent) {
  if (!(event.currentTarget as HTMLElement).contains(event.relatedTarget as Node | null)) dragging.value = false
}
function drop(event: DragEvent) {
  dragging.value = false
  const files = event.dataTransfer?.files
  if (usage.value && files?.length) uploads.value = Array.from(files)
}
function uploaded(files: MediaAsset[]) {
  uploads.value = null
  if (!files.length) return
  reset()
  folder.value = files[0].folder
  if (props.kinds.length < 3 && props.kinds.includes(files[0].kind)) kind.value = files[0].kind
  if (props.picker) selected.value = files.filter(item => props.kinds.includes(item.kind)).slice(0, props.max)
  notice.value = '已保存 ' + files.length + ' 个素材。'
  void reload()
}
</script>

<style scoped>
.browser { position:relative; display:grid; grid-template-columns:minmax(0,1fr); gap:16px; align-content:start; min-height:390px }
.tools { gap:10px }
.filters { gap:3px; background:var(--ml-inset); padding:3px; border-radius:10px; flex-shrink:0 }
.filters .ml-btn { height:29px }
.tools .ml-btn[aria-pressed=true] { color:var(--ml-blue); background:var(--ml-selected) }
.filters .ml-btn[aria-pressed=true] { background:var(--ml-panel); color:var(--ml-ink); box-shadow:0 1px 4px #0001 }
.search-bar { flex-wrap:nowrap; min-width:220px }
.search { position:relative; display:flex; align-items:center; width:210px; min-width:90px }
.search .ml-field { padding-left:32px }
.search svg { position:absolute; left:10px; color:var(--ml-muted) }
.search-bar .folder { width:132px; flex-shrink:1 }
.status { border-top:1px solid var(--ml-line); padding-top:14px }
.status strong { font-size:14px; font-weight:620; color:var(--ml-ink) }
.empty { border:1px dashed var(--ml-control); border-radius:15px; padding:32px 18px; display:grid; min-height:clamp(280px,43vh,520px); align-content:center; justify-items:center; gap:12px; text-align:center; color:var(--ml-muted) }
.empty strong { color:var(--ml-ink); font-size:16px }
.empty p { max-width:330px; margin-top:-4px }
.art { display:flex; margin:4px 0 16px }
.art svg { width:62px; height:58px; border-radius:12px; padding:16px; background:var(--ml-selected); color:var(--ml-blue); border:1px solid var(--cr-active-line,#365881); transform:rotate(-10deg) }
.art svg + svg { width:54px; height:50px; margin:12px 0 0 -12px; padding:14px; transform:rotate(10deg); background:var(--cr-teal-soft,#163639); color:var(--ml-teal); border-color:var(--cr-teal-line,#245858) }
.asset-grid { display:grid; grid-template-columns:repeat(auto-fill,minmax(min(100%,206px),1fr)); gap:16px }
.tile { border:1px solid var(--ml-line); background:var(--ml-panel); border-radius:12px; overflow:hidden; position:relative; transition:border-color .15s }
.tile:hover, .tile:focus-within { border-color:var(--cr-line-strong,#537298) }
.tile.chosen { border-color:var(--ml-blue); box-shadow:0 0 0 1px var(--ml-blue); background:var(--ml-selected) }
.asset { width:100%; display:block; text-align:left; cursor:pointer }
.asset:focus-visible { outline-offset:-3px }
.meta { padding:10px 12px; display:grid; grid-template-columns:minmax(0,1fr); gap:3px }
.meta strong { color:var(--ml-ink); font-weight:550 }
.meta .ml-push { white-space:nowrap }
.type, .corner { position:absolute; top:9px; background:#091120a8; backdrop-filter:blur(6px); color:#fff; display:grid; place-items:center }
.type { left:9px; border-radius:5px; padding:2px 6px; font-size:11px }
.corner { right:9px; border-radius:8px; height:28px; width:28px }
.corner.liked { color:#ff8eae }
.corner:hover { background:#0c1123e6 }
.corner.index { background:var(--ml-blue); color:var(--ml-panel); pointer-events:none; right:42px }
.picker .asset-grid { grid-template-columns:repeat(auto-fill,minmax(min(100%,168px),1fr)); gap:12px }
.picker .empty { min-height:240px }
.picker .search { width:176px }
.select-footer { position:sticky; bottom:0; border-top:1px solid var(--ml-line); padding:12px 0; margin-bottom:-12px; background:var(--ml-panel); z-index:2 }
.dropzone { position:absolute; inset:0; z-index:5; display:grid; place-items:center; border-radius:14px; border:2px dashed var(--ml-blue); background:var(--ml-selected); color:var(--ml-blue); font-size:16px; pointer-events:none }
@media(max-width:920px) {
  .search-bar { order:3; flex:1 0 100% }
  .search-bar .search { flex:1 }
  .tools > div:last-child { margin-left:auto }
}
@media(max-width:560px) {
  .browser { gap:12px }
  .tools { gap:6px }
  .filters .ml-btn { padding:0 8px }
  .tools > div:last-child { width:100%; justify-content:flex-end }
  .search-bar { order:0; min-width:0; flex:1 1 50% }
  .tools:has(.search-bar) > div:last-child { width:auto }
  .search-bar .folder { width:105px }
  .browser .asset-grid { grid-template-columns:repeat(2,minmax(0,1fr)); gap:10px }
  .meta { padding:8px }
  .meta .ml-note { font-size:11px }
  .select-footer .ml-note { width:100% }
}
@media(max-width:450px) {
  .tools .search-bar { flex-basis:100% }
  .tools > div:last-child, .tools:has(.search-bar) > div:last-child { width:100% }
}
</style>
