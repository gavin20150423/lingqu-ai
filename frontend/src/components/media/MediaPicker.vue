<template>
  <MediaDialog title="从素材库选择" size="940px" @close="emit('close')">
    <MediaBrowser v-if="auth.user" :key="auth.user.id" picker :kinds="kinds" :max="max" :reference-only="referenceOnly"
      @close="emit('close')" @select="emit('select', $event)" />
  </MediaDialog>
</template>

<script setup lang="ts">
import { useAuthStore } from '@/stores/auth'
import type { MediaKind, MediaAsset } from '@/api/mediaLibrary'
import MediaDialog from './MediaDialog.vue'
import MediaBrowser from './MediaBrowser.vue'
defineProps<{ kinds?: MediaKind[]; max?: number; referenceOnly?: boolean }>()
const emit = defineEmits<{ close: []; select: [items: MediaAsset[]] }>()
const auth = useAuthStore()
</script>
