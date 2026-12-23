<template>
  <header class="film-top">
    <nav aria-label="视频创作">
      <template v-for="item in studioTabs" :key="item.id">
        <RouterLink v-if="external" :to="item.id === 'discover' ? '/videos' : '/videos?tab=' + item.id">
          <Icon :name="item.icon" size="sm" />{{ item.label }}
        </RouterLink>
        <button v-else type="button" :aria-pressed="active === item.id" @click="$emit('show', item.id)">
          <Icon :name="item.icon" size="sm" />{{ item.label }}
        </button>
      </template>
    </nav>
    <div v-if="!preview" class="links">
      <RouterLink to="/videos/history" aria-label="历史任务" title="历史任务" :class="{current:active==='history'}">
        <Icon name="clock" size="sm" /><span>历史任务</span>
      </RouterLink>
      <RouterLink to="/docs/video-api" aria-label="API 文档" title="API 文档" :class="{current:active==='docs'}">
        <Icon name="book" size="sm" /><span>API 文档</span>
      </RouterLink>
    </div>
  </header>
</template>

<script lang="ts">
export const studioTabs = [
  { id: 'discover', label: '灵感中心', icon: 'lightbulb' },
  { id: 'flow', label: '工作流', icon: 'grid' },
  { id: 'story', label: '分镜计划', icon: 'clipboard' },
  { id: 'generate', label: '视频生成', icon: 'sparkles' },
  { id: 'edit', label: '剪辑成片', icon: 'edit' },
] as const
export type StudioTab = typeof studioTabs[number]['id']
</script>

<script setup lang="ts">
import { computed } from 'vue'
import { useVideoPreview } from './videoPreview'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ active: StudioTab | 'history' | 'docs' }>()
defineEmits<{ show: [id: StudioTab] }>()
const external = computed(() => props.active === 'history' || props.active === 'docs')
const preview = useVideoPreview()
</script>

<style>
.film-studio{min-height:var(--studio-content-height);background:var(--cr-base, #0c1019);color:var(--cr-ink, #e6edff);font-size:13px}
.film-studio > .film-content{min-width:0;width:100%;padding:22px var(--workspace-gutter) 32px}
.film-studio > .film-content.editing{padding:0}
@media(max-width:740px){
  .film-studio > .film-content{padding-block:12px 24px}
}
</style>
<style scoped>
.film-top,nav,.links,button,a{display:flex;align-items:center}
.film-top{justify-content:space-between;gap:8px;height:61px;padding:0 var(--workspace-gutter);background:var(--cr-panel, #10151f);border-bottom:1px solid var(--cr-line, #283143)}
nav,.links{gap:4px}
nav{min-width:0;overflow-x:auto;scrollbar-width:none}
.links{flex:none}
button,a{gap:7px;color:var(--cr-copy, #abb9d4);padding:9px 14px;border-radius:9px;white-space:nowrap;transition:.16s}
button:hover,a:hover{color:var(--cr-blue, #ebf4ff);background:var(--cr-hover, #1a2130)}
button[aria-pressed=true],.current{background:var(--cr-active, #222d44);color:var(--cr-blue-deep, #edf5ff);font-weight:600}
button[aria-pressed=true] svg,.current svg{color:var(--cr-blue-deep, #a4ddff)}
@media(max-width:1060px){
  .film-top{padding:0 12px}
  .links span{display:none}
  button,a{padding-inline:10px}
}
@media(max-width:740px){
  .film-top{height:52px;padding:0 6px;gap:2px}
  nav svg{display:none}
  button,a{padding:8px 6px;font-size:12px}
  .links a{padding-inline:7px}
}
@media(max-width:365px){button,a{padding-inline:5px}}
</style>
