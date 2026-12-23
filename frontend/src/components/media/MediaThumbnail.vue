<template>
  <div ref="frame" class="poster" :class="asset.kind" aria-hidden="true">
    <img v-if="url" :src="url" alt="" decoding="async" @error="clear">
    <svg v-else-if="asset.kind === 'audio'" viewBox="0 0 120 40" class="wave">
      <path d="M2 18v4m5-8v12m5-18v24m5-19v14m5-10v6m5-15v24m5-30v36m5-26v16m5-12v8m5-14v20m5-23v26m5-19v12m5-15v18m5-26v34m5-29v24m5-15v6m5-11v16m5-21v26m5-18v10m5-16v22m5-18v14m5-9v4m5-7v10m5-7v4"
        fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" />
    </svg>
    <Icon v-else :name="asset.kind === 'image' ? 'image' : 'play'" size="xl" />
  </div>
</template>

<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { mediaLibrary, type MediaAsset } from '@/api/mediaLibrary'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ asset: MediaAsset }>()
const frame = ref<HTMLDivElement>()
const visible = ref(false)
const url = ref('')
let observer: IntersectionObserver | undefined
function clear() {
  if (url.value) URL.revokeObjectURL(url.value)
  url.value = ''
}
onMounted(() => {
  if (!frame.value || typeof IntersectionObserver === 'undefined') {
    visible.value = true
    return
  }
  observer = new IntersectionObserver(([entry]) => {
    if (!entry.isIntersecting) return
    visible.value = true
    observer?.disconnect()
  }, { rootMargin: '180px' })
  observer.observe(frame.value)
})
watch([visible, () => props.asset.id, () => props.asset.has_thumbnail], ([show, id, has], _, onCleanup) => {
  if (!show || !has) return
  const request = new AbortController()
  onCleanup(() => { request.abort(); clear() })
  mediaLibrary.thumbnail(id, request.signal).then(blob => {
    if (!request.signal.aborted) url.value = URL.createObjectURL(blob)
  }).catch(() => { /* Keep the file type placeholder. */ })
})
onBeforeUnmount(() => observer?.disconnect())
</script>

<style scoped>
.poster { aspect-ratio: 16/10; width:100%; background:var(--ml-inset); color:var(--ml-muted); display:grid; place-items:center; overflow:hidden }
.poster img { width:100%; height:100%; object-fit:cover; min-height:0 }
.poster.audio { color:var(--cr-violet,#bfa6ff); background:var(--cr-violet-soft,#201e39) }
.poster.video { color:var(--ml-blue); background:var(--ml-selected) }
.wave { width:56% }
</style>
