<template>
  <section class="service-summary" :data-state="state">
    <div role="status">
      <h1 :class="titleClass">{{ title }}</h1>
      <p v-if="description">{{ description }}</p>
    </div>
    <slot />
  </section>
</template>

<script setup lang="ts">
defineProps<{
  state: 'healthy' | 'critical' | 'warning' | 'unknown' | 'loading' | 'unavailable'
  title: string
  description: string
  titleClass?: string
}>()
</script>

<style scoped>
.service-summary { display:flex; align-items:center; flex-wrap:wrap; justify-content:space-between; gap:10px; padding:4px 0 14px; border-bottom:1px solid var(--ui-line-light,#262d3b) }
.service-summary h1 { display:flex; align-items:center; gap:8px; font-size:15px; line-height:22px; font-weight:600; color:var(--fg); margin:0 }
.service-summary h1::before { content:''; width:7px; height:7px; border-radius:50%; background:var(--dot,var(--ui-quiet,#8f9db6)) }
[data-state=healthy] { --dot:var(--ui-good,#42c69b) }
[data-state=critical] { --dot:var(--ui-danger,#f67980) }
[data-state=warning] { --dot:var(--ui-warning,#eaba68) }
.service-summary p { font-size:12px; line-height:19px; margin:4px 0 0 15px; color:var(--soft) }
</style>
