<template>
  <Teleport to="body">
    <dialog ref="dialog" aria-labelledby="published-film-title" @cancel.prevent="emit('close')" @click.self="emit('close')">
      <main>
        <header>
          <div><h2 id="published-film-title">{{item.title}}</h2><p>{{item.original}} · {{item.author}}</p></div>
          <button aria-label="关闭原片" @click="emit('close')"><Icon name="x"/></button>
        </header>
        <PublishedFilm :item="item" :active="true" player/>
        <footer>
          <div>
            <b>{{item.model}}</b>
            <p>{{item.category}}<template v-if="inputSummary"> · {{inputSummary}}</template></p>
          </div>
          <button @click="emit('open')"><Icon name="grid" size="sm"/>查看工作流</button>
          <button class="use" @click="emit('remix')"><Icon name="sparkles" size="sm"/>做同款</button>
        </footer>
        <div v-if="item.inputs.length" class="inputs">
          <a v-for="file in item.inputs" :key="file.name" :href="file.url" rel="noopener noreferrer" target="_blank">{{file.name}} <Icon name="externalLink" size="xs"/></a>
        </div>
      </main>
    </dialog>
  </Teleport>
</template>
<script setup lang="ts">
import {ref,computed,onMounted,onBeforeUnmount} from 'vue'
import Icon from '@/components/icons/Icon.vue'
import PublishedFilm from './PublishedFilm.vue'
import type {PublishedExample} from './published'
const props=defineProps<{item:PublishedExample}>()
const inputSummary=computed(()=>{
  const {inputs,remix}=props.item
  if(inputs.length)return inputs.length+' 份输入素材'
  return remix.mode==='t2v'?'文本输入':''
})
const emit=defineEmits<{close:[];open:[];remix:[]}>()
const dialog=ref<HTMLDialogElement>()
onMounted(()=>dialog.value?.showModal())
onBeforeUnmount(()=>dialog.value?.close())
</script>
<style scoped>
dialog{width:min(960px,95vw);background:var(--cr-panel, #101623);color:var(--cr-ink, #eef5ff);border-radius:17px;border:1px solid var(--cr-line, #333e52);max-height:94dvh;margin:auto;padding:0;overflow:auto}
dialog::backdrop{background:var(--cr-backdrop, #020611da);backdrop-filter:blur(9px)}
header,footer,button,a,.inputs{display:flex;align-items:center;gap:8px}
header,footer,.inputs{padding:16px 22px;gap:16px;flex-wrap:wrap;justify-content:space-between;font-size:13px}
header div,footer div{margin-right:auto}
header div{width:calc(100% - 42px)}
h2{font-size:18px;font-weight:600}
p{font-size:12px;color:var(--cr-muted, #a0acc3);margin-top:4px}
a{color:var(--cr-blue, #b6cdff);overflow-wrap:anywhere}
a:hover{color:var(--cr-blue, white)}
.use{background:var(--cr-primary, #c4d3ff);color:var(--cr-on-primary, #0e1726);border-radius:9px;padding:10px 13px;font-weight:600}
.inputs{border-top:1px solid var(--cr-control-line, #2b3547);justify-content:flex-start;gap:12px;font-size:12px}
.inputs a{display:block;max-width:100%}
.inputs svg{display:inline}
@media(max-width:620px){footer div{width:100%}.use{width:100%;justify-content:center}.player{aspect-ratio:1}}
</style>
