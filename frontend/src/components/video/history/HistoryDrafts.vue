<template>
  <section v-if="drafts.length" class="drafts" aria-label="本机草稿">
    <header><h2>继续创作</h2><span>本机草稿</span></header>
    <div class="items">
      <RouterLink v-for="draft in drafts" :key="draft.tab" :to="'/videos?tab='+draft.tab">
        <span class="glyph"><Icon :name="draft.icon" size="md" /></span>
        <div><strong>{{ draft.title }}</strong><p>{{ draft.note }}</p></div>
        <Icon name="arrowRight" size="sm" />
      </RouterLink>
    </div>
  </section>
</template>
<script setup lang="ts">
import { ref, onMounted } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { readDraft } from '../editor/media'
import { readShots } from '../storyboard'

const props = defineProps<{owner:number}>()
type Draft = { tab:'story'|'generate'|'edit'; icon:'clipboard'|'sparkles'|'edit'; title:string; note:string }
const drafts = ref<Draft[]>([])
onMounted(async () => {
  const owner = props.owner
  try {
    const prompt = localStorage.getItem('lingqu:video:' + owner + ':draft')?.trim()
    if (prompt) drafts.value.push({ tab:'generate', icon:'sparkles', title:'视频描述', note:prompt.slice(0,120) })
    const story = JSON.parse(localStorage.getItem('lingqu:story:v1:' + owner) || 'null')
    if (story) {
      const shots = readShots(story.shots)
      const text = shots[0]?.text || (typeof story.script === 'string' && story.script.trim())
      if (text || shots.length) drafts.value.push({ tab:'story', icon:'clipboard', title:'分镜计划',
        note:(shots.length ? shots.length + ' 个镜头 · ' : '') + (text || '待补充描述').slice(0,120) })
    }
  } catch { /* Local storage is optional. */ }
  try {
    const project = await readDraft(owner)
    if (project?.clips.length) drafts.value.push({ tab:'edit', icon:'edit', title:'剪辑工程',
      note:project.title + ' · ' + project.clips.length + ' 段素材 · ' + project.ratio })
  } catch { /* Private browsing can disable IndexedDB. */ }
})
</script>
<style scoped>
.drafts{margin-top:26px}
header,a,.glyph{display:flex;align-items:center;gap:12px}
h2{font-size:18px;font-weight:600}
header span{font-size:12px;color:var(--cr-muted, #8da1c2)}
.items{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,300px),1fr));gap:14px;margin-top:13px}
a{padding:17px 18px;background:var(--cr-panel, #121925);border:1px solid var(--cr-line, #263247);border-radius:12px;color:var(--cr-blue, #a5badb);transition:.16s}
a:hover{background:var(--cr-hover, #172133);border-color:var(--cr-line-strong, #445a7f)}
.glyph{width:38px;height:38px;justify-content:center;flex:none;border-radius:10px;background:var(--cr-inset, #22304b);color:var(--cr-blue, #b5d0ff)}
a div{flex:1;min-width:0}
strong{font-size:14px;font-weight:550;color:var(--cr-ink, #f1f5fe)}
p{margin-top:4px;overflow:hidden;white-space:nowrap;text-overflow:ellipsis;font-size:12px}
</style>
