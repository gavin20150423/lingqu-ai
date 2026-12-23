<template>
  <div class="mc-identity">
    <span class="mc-logo"><ModelIcon :model="item.id" :size="large ? '29px' : '24px'" /></span>
    <div>
      <strong :title="item.title">{{ item.title }}</strong>
      <button type="button" class="mc-id" :aria-label="'复制模型 ID ' + item.id" :title="'复制 ' + item.id" @click="copyToClipboard(item.id, '已复制模型 ID')">
        <span>{{ item.id }}</span><Icon name="copy" size="xs" />
      </button>
    </div>
  </div>
</template>
<script setup lang="ts">
import type { Entry } from './catalog'
import ModelIcon from '@/components/common/ModelIcon.vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
defineProps<{item: Entry; large?: boolean}>()
const { copyToClipboard } = useClipboard()
</script>
