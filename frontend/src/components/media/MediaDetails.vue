<template>
  <MediaDialog :title="asset.name" size="920px" :locked="saving" @close="emit('close')">
    <div class="detail">
      <div class="stage">
        <template v-if="src">
          <img v-if="asset.kind === 'image'" :src="src" :alt="asset.name" @error="unplayable">
          <video v-else-if="asset.kind === 'video'" :src="src" controls autoplay playsinline controlslist="nodownload" @error="unplayable" />
          <audio v-else :src="src" controls autoplay controlslist="nodownload" @error="unplayable" />
        </template>
        <template v-else>
          <MediaThumbnail :asset="asset" />
          <button type="button" class="open-media" :disabled="busy || saving" @click="load('play')">
            <Icon :name="busy ? 'refresh' : asset.kind === 'image' ? 'eye' : 'play'" size="sm" :class="{ 'ml-busy': busy }" />
            {{ busy ? '读取中' : asset.kind === 'image' ? '查看原图' : '播放' }}
          </button>
        </template>
      </div>
      <div class="ml-stack info">
        <div class="ml-row">
          <strong>{{ mediaKinds[asset.kind] }}</strong>
          <span class="ml-note">{{ asset.mime.split('/')[1]?.toUpperCase() }} · {{ formatMediaBytes(asset.size_bytes) }}</span>
          <button v-if="!picker" type="button" class="ml-btn ml-flat ml-push ml-icon" aria-label="修改名称和文件夹" title="修改名称和文件夹" :disabled="saving" @click="edit">
            <Icon name="edit" size="sm" />
          </button>
        </div>
        <form v-if="mode === 'edit'" class="ml-stack" @submit.prevent="save">
          <label class="ml-stack">名称<input v-model.trim="name" required class="ml-field" maxlength="160"></label>
          <label class="ml-stack">文件夹<input v-model.trim="folder" class="ml-field" list="media-folders" maxlength="64" placeholder="输入新名称，留空移至根目录"></label>
          <datalist id="media-folders"><option v-for="item in folders" :key="item" :value="item" /></datalist>
          <div class="ml-row ml-end">
            <button type="button" class="ml-btn" :disabled="saving" @click="mode = 'detail'">取消</button>
            <button type="submit" class="ml-btn ml-primary" :disabled="saving || !name">保存</button>
          </div>
        </form>
        <template v-else>
          <div class="ml-stack metadata">
            <div class="ml-row"><span class="ml-note">文件夹</span><span class="ml-push ml-truncate">{{ asset.folder || '根目录' }}</span></div>
            <div class="ml-row"><span class="ml-note">保存方式</span><span class="ml-push">{{ asset.source === 'video' ? '视频创作' : asset.prompt ? '创作作品' : '本地上传' }}</span></div>
            <div class="ml-row"><span class="ml-note">保存于</span><span class="ml-push">{{ new Date(asset.created_at).toLocaleString('zh-CN') }}</span></div>
          </div>
          <template v-if="asset.prompt">
            <span class="ml-note">创作提示词</span>
            <p class="prompt">{{ asset.prompt }}</p>
          </template>
          <p class="ml-message ml-note">
            {{ cached ? '原件已缓存。后续从缓存播放、查看或下载时不再扣量。' : '读取原件按文件大小扣量，扣量前会请你确认。' }}
            <template v-if="asset.source === 'video' && !cached">此视频首次播放与首次下载各免一次。</template>
            <template v-if="asset.source === 'video'">此副本已保存，不受原片 24 小时保留期限制。</template>
          </p>
          <template v-if="!picker">
            <div class="ml-row">
              <button type="button" class="ml-btn" :disabled="busy || saving" @click="load('download')"><Icon name="download" size="sm" />下载原件</button>
              <button type="button" class="ml-btn ml-danger ml-push" :disabled="busy || saving" @click="mode = 'delete'"><Icon name="trash" size="sm" />删除</button>
            </div>
          </template>
        </template>
        <p v-if="error" class="ml-error" role="alert">{{ error }}</p>
      </div>
    </div>
    <footer v-if="mode === 'detail'" class="ml-row ml-end ml-wrap">
      <button v-if="picker" type="button" class="ml-btn ml-primary" :disabled="busy" @click="emit('select')"><Icon name="check" size="sm" />选用素材</button>
      <template v-else>
        <button type="button" class="ml-btn" :disabled="busy" @click="create('videos', false)"><Icon name="play" size="sm" />用于视频</button>
        <button v-if="asset.kind === 'image'" type="button" class="ml-btn" :disabled="busy" @click="create('images', false)"><Icon name="image" size="sm" />用于图像</button>
        <button v-if="asset.kind !== 'audio'" type="button" class="ml-btn ml-primary" :disabled="busy" @click="create(asset.kind === 'image' ? 'images' : 'videos', true)">
          <Icon name="sparkles" size="sm" />做同款
        </button>
      </template>
    </footer>
    <MediaDialog v-if="mode === 'delete'" title="永久删除素材？" :locked="saving" @close="mode = 'detail'">
      <p>「{{ asset.name }}」将从私人空间永久移除，删除后无法恢复。</p>
      <p v-if="error" class="ml-error" role="alert">{{ error }}</p>
      <div class="ml-row ml-end">
        <button type="button" class="ml-btn" :disabled="saving" @click="mode = 'detail'">取消</button>
        <button type="button" class="ml-btn ml-danger" :disabled="saving" @click="remove">永久删除</button>
      </div>
    </MediaDialog>
  </MediaDialog>
</template>

<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { useRouter } from 'vue-router'
import { mediaLibrary, formatMediaBytes, mediaKinds, type MediaAsset } from '@/api/mediaLibrary'
import { mediaAccessError } from '@/api/mediaAccess'
import Icon from '@/components/icons/Icon.vue'
import MediaDialog from './MediaDialog.vue'
import MediaThumbnail from './MediaThumbnail.vue'

const props = defineProps<{ asset: MediaAsset; folders: string[]; picker: boolean }>()
const emit = defineEmits<{ close: []; select: []; changed: [asset: MediaAsset | null] }>()
const router = useRouter()
const mode = ref<'detail' | 'edit' | 'delete'>('detail')
const src = ref('')
const cached = ref(mediaLibrary.cached(props.asset))
const error = ref('')
const busy = ref(false)
const saving = ref(false)
const name = ref('')
const folder = ref('')
const request = new AbortController()
function edit() {
  name.value = props.asset.name
  folder.value = props.asset.folder
  mode.value = 'edit'
  error.value = ''
}
async function save() {
  if (!name.value || saving.value) return
  saving.value = true
  try {
    const asset = await mediaLibrary.update(props.asset.id, { name: name.value, folder: folder.value })
    emit('changed', asset)
    mode.value = 'detail'
    error.value = ''
  } catch {
    error.value = '保存失败，请核对名称与文件夹。'
  } finally {
    saving.value = false
  }
}
async function remove() {
  if (saving.value) return
  saving.value = true
  try {
    await mediaLibrary.remove(props.asset)
    emit('changed', null)
  } catch {
    error.value = '删除失败，请刷新列表后重试。'
  } finally {
    saving.value = false
  }
}
function create(page: 'images' | 'videos', remix: boolean) {
  const query: Record<string, string> = { asset: props.asset.id }
  if (page === 'videos') query.tab = 'generate'
  if (remix) query.remix = '1'
  void router.push({ path: '/' + page, query, state: { mediaIntent: props.asset.id } })
}
function unplayable() {
  error.value = '当前浏览器无法预览此格式，可下载原件后用本地应用打开。'
}
async function load(purpose: 'download' | 'play') {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try {
    const blob = await mediaLibrary.content(props.asset, purpose, request.signal)
    if (request.signal.aborted) return
    const url = URL.createObjectURL(blob)
    if (purpose === 'download') {
      const link = document.createElement('a')
      link.href = url
      link.download = props.asset.name
      link.click()
      setTimeout(() => URL.revokeObjectURL(url), 30000)
    } else {
      src.value = url
    }
    cached.value = mediaLibrary.cached(props.asset)
  } catch (e) {
    error.value = mediaAccessError(e)
  } finally {
    busy.value = false
  }
}
onBeforeUnmount(() => {
  request.abort()
  if (src.value) URL.revokeObjectURL(src.value)
})
</script>

<style scoped>
.detail { display:grid; grid-template-columns:minmax(0,1fr) minmax(240px,32%); gap:20px }
.stage { position:relative; background:#080c14; display:grid; grid-template-columns:minmax(0,1fr); place-items:center; min-height:230px; border-radius:11px; overflow:hidden }
.stage > :is(img,video) { width:100%; height:100%; max-height:56vh; object-fit:contain }
.stage > audio { width:90% }
.stage .poster { height:100%; opacity:.8 }
.stage .open-media { position:absolute; display:flex; align-items:center; justify-content:center; gap:6px; background:#081123db; color:#fff; padding:10px 16px; border:1px solid #ffffff40; border-radius:24px; cursor:pointer }
.info { align-content:start; gap:13px }
.metadata { border-block:1px solid var(--ml-line); padding-block:13px }
.prompt { margin-top:-9px; white-space:pre-wrap; overflow:auto; max-height:128px }
footer { border-top:1px solid var(--ml-line); padding-top:14px }
@media(max-width:680px) {
  .detail { grid-template-columns:minmax(0,1fr); gap:12px }
  .stage { min-height:150px; max-height:35vh }
  .stage > :is(img,video) { max-height:35vh }
}
</style>
