<template>
  <span class="channel-metric">
    {{ windowLabel }}
    <strong>{{ formatPercent(value) }}</strong>
  </span>
</template>

<script setup lang="ts">
import { useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'

defineProps<{
  windowLabel: string
  value: number | null
}>()

const { formatPercent } = useChannelMonitorFormat()
</script>
