<template>
  <MediaDialog title="上传素材" size="540px" :locked="uploading" @close="close">
    <div class="ml-stack" @drop.stop.prevent="add($event.dataTransfer?.files)" @dragover.prevent>
      <button class="add-file" type="button" :disabled="uploading" @click="input?.click()">
        <Icon name="upload" size="lg" />
        <strong>选择文件或拖放到这里</strong>
        <span class="ml-note">{{ types.map(k => formats[k]).join(' · ') }}，单个文件上限 {{ formatMediaBytes(usage.max_upload_bytes) }}</span>
      </button>
      <input ref="input" type="file" multiple hidden :accept="accept" @change="choose">
      <label class="ml-stack">保存至
        <input v-model.trim="folder" class="ml-field" list="upload-folders" maxlength="64" :disabled="uploading" placeholder="根目录，可输入新文件夹名称">
      </label>
      <datalist id="upload-folders"><option v-for="item in folders" :key="item" :value="item" /></datalist>
      <div v-if="queue.length" class="files">
        <div v-for="(item, index) in queue" :key="index" class="file">
          <div class="ml-row">
            <span class="ml-truncate">{{ item.file.name }}</span>
            <span class="ml-note ml-push">{{ formatMediaBytes(item.file.size) }}</span>
            <Icon v-if="item.asset" class="done" name="checkCircle" size="sm" />
            <span v-else-if="item.working" class="ml-note">{{ item.percent }}%</span>
            <button v-else-if="!uploading" class="ml-btn ml-flat ml-icon" type="button" aria-label="移除文件" @click="queue.splice(index,1)">
              <Icon name="x" size="xs" />
            </button>
          </div>
          <p v-if="item.error" class="ml-error">{{ item.error }}</p>
          <progress v-if="item.working" :value="item.percent" max="100" />
        </div>
      </div>
      <div class="ml-note ml-row ml-wrap">
        <span>{{ complete }} / {{ queue.length }} 已上传</span>
        <span class="ml-push">剩余空间 {{ formatMediaBytes(available) }}</span>
      </div>
      <p v-if="overLimit" role="alert" class="ml-error">所选文件超出剩余空间，请移除部分文件。</p>
    </div>
    <div class="ml-row ml-end">
      <button type="button" class="ml-btn" :disabled="uploading" @click="close">{{ complete ? '完成' : '取消' }}</button>
      <button type="button" class="ml-btn ml-primary" :disabled="uploading || !ready.length || overLimit" @click="upload">
        <Icon :name="uploading ? 'refresh' : 'upload'" :class="{ 'ml-busy': uploading }" size="sm" />
        {{ uploading ? '上传中' : '开始上传' }}
      </button>
    </div>
  </MediaDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { formatMediaBytes, mediaLibrary, type MediaAsset, type MediaKind, type MediaUsage } from '@/api/mediaLibrary'
import Icon from '@/components/icons/Icon.vue'
import MediaDialog from './MediaDialog.vue'
const props = defineProps<{ initial: File[]; folder: string; folders: string[]; types: MediaKind[]; usage: MediaUsage }>()
const emit = defineEmits<{ close: [files: MediaAsset[]] }>()
interface Upload {
  file: File
  working: boolean
  error: string
  blocked: boolean
  percent: number
  asset?: MediaAsset
}
const formats = { image: 'JPG / PNG / WebP / GIF', video: 'MP4 / MOV / WebM', audio: 'MP3 / WAV / M4A / WebM' }
const extensions = { image: '.jpg,.jpeg,.png,.webp,.gif', video: '.mp4,.mov,.webm', audio: '.mp3,.wav,.m4a,.webm' }
const accept = computed(() => props.types.map(k => extensions[k]).join(','))
const input = ref<HTMLInputElement>()
const folder = ref(props.folder)
const queue = ref<Upload[]>([])
const uploading = ref(false)
const request = new AbortController()
const complete = computed(() => queue.value.filter(item => item.asset).length)
const ready = computed(() => queue.value.filter(item => !item.asset && !item.blocked))
const available = computed(() => Math.max(0, props.usage.storage_limit_bytes - props.usage.storage_bytes -
  queue.value.reduce((bytes, item) => bytes + (item.asset?.size_bytes || 0), 0)))
const overLimit = computed(() => ready.value.reduce((bytes, item) => bytes + item.file.size, 0) > available.value)
function choose() {
  add(input.value?.files)
  if (input.value) input.value.value = ''
}
function add(files?: FileList | File[] | null) {
  if (!files || uploading.value) return
  for (const file of Array.from(files)) {
    const ext = '.' + file.name.toLowerCase().split('.').pop()
    const type = file.type.split('/')[0]
    const matches = props.types.some(k => extensions[k].split(',').includes(ext) && (!['image','video','audio'].includes(type) || type === k))
    const error = !matches ? '文件类型不符合要求' : !file.size ? '文件为空' : file.size > props.usage.max_upload_bytes ? '超过单文件上限' : ''
    queue.value.push({ file, working: false, percent: 0, blocked: !!error, error })
  }
}
function close() {
  if (!uploading.value) emit('close', queue.value.flatMap(item => item.asset ? [item.asset] : []))
}
async function upload() {
  if (uploading.value || overLimit.value) return
  uploading.value = true
  for (const item of ready.value) {
    if (request.signal.aborted) break
    item.working = true
    item.error = ''
    try {
      item.asset = await mediaLibrary.upload(item.file, {
        folder: folder.value,
        signal: request.signal,
        onProgress: value => { item.percent = value },
      })
    } catch (e) {
      const status = (e as { status?: number }).status
      item.error = status === 413 ? '文件过大，请压缩后重试。' : status === 415 || status === 400 ? '请检查文件格式、名称和文件夹。'
        : status === 409 || status === 403 ? '请确认剩余空间和上传权限。' : '未能完成上传，请重试。'
    } finally {
      item.working = false
    }
  }
  uploading.value = false
  if (!request.signal.aborted && complete.value === queue.value.length) close()
}
onMounted(() => add(props.initial))
onBeforeUnmount(() => request.abort())
</script>

<style scoped>
.add-file { border:1px dashed var(--ml-control); border-radius:10px; padding:22px 14px; display:grid; justify-items:center; gap:6px; background:var(--ml-inset); color:var(--ml-blue); cursor:pointer }
.add-file:hover:enabled { border-color:var(--ml-blue) }
.files { max-height:30vh; overflow:auto }
.file { padding:4px 0; border-top:1px solid var(--ml-line) }
.file .ml-note { white-space:nowrap }
.file .ml-row { min-height:32px }
.done { color:var(--ml-teal) }
progress { width:100%; display:block; height:4px; accent-color:var(--ml-blue) }
</style>
