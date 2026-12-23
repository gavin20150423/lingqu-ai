<template>
  <span class="channel-metric">
    {{ primaryLabel }}
    <strong>{{ primaryValue }}<small v-if="primaryUnit">{{ primaryUnit }}</small></strong>
  </span>
  <span class="channel-metric">
    {{ secondaryLabel }}
    <strong>{{ secondaryValue }}<small v-if="secondaryUnit">{{ secondaryUnit }}</small></strong>
  </span>
</template>

<script setup lang="ts">
defineProps<{
  primaryLabel: string
  primaryValue: string
  primaryUnit: string
  secondaryLabel: string
  secondaryValue: string
  secondaryUnit: string
}>()
</script>
