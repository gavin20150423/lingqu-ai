<template>
  <img :crossorigin="url !== src ? 'anonymous' : undefined" :src="url" @error="fallback" />
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { publicImage } from '@/utils/publicMedia'

const props = defineProps<{ src: string; assetKey?: string }>()
const emit = defineEmits<{ error: [event: Event] }>()
const remote = computed(() => publicImage(props.src, props.assetKey))
const failed = ref(false)
const url = computed(() => failed.value ? props.src : remote.value)
watch(remote, () => { failed.value = false })
function fallback(event: Event) {
  if (url.value !== props.src) failed.value = true
  else emit('error', event)
}
</script>
