<template>
  <svg viewBox="0 0 24 24" width="16" height="16" stroke="currentColor" stroke-width="1.65" stroke-linejoin="round" :fill="on ? 'currentColor' : 'none'" aria-hidden="true">
    <path d="M11.5 3q.5-1 1 0l2.7 5.4 6 .9q1.1.2.3 1l-4.4 4.2 1.1 6q.2 1-.8.5L12 18.2 6.6 21q-1 .5-.8-.5l1.1-6-4.4-4.2q-.8-.8.3-1l6-.9z"/>
  </svg>
</template>
<script setup lang="ts">
defineProps<{on: boolean}>()
</script>
