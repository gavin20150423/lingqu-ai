<template>
  <div class="agent-hub" :class="{ inspecting: mobileDetail || editing }" @keydown.esc="escape">
    <header class="hub-header">
      <div class="hub-title">
        <button v-if="mobileDetail || editing" class="small-action back" :aria-label="editing?'取消编辑':'返回智能体列表'" @click="back"><Icon name="arrowLeft"/></button>
        <span class="title-art"><Icon name="cube" size="lg"/></span>
        <h2 id="agent-title"><span :class="{ 'library-label': editing }">智能体库</span><span v-if="editing" class="mobile-label">{{ editorTitle }}</span></h2>
      </div>
      <div class="search-wrap" :class="{ inactive: editing }">
        <Icon name="search" size="sm"/>
        <input ref="search" v-model="query" type="text" :disabled="editing" placeholder="搜索智能体、任务或关键词" aria-label="搜索智能体"
          aria-keyshortcuts="ArrowDown ArrowUp Enter" @keydown="navigate($event,true)"/>
        <button v-if="query" class="small-action" aria-label="清空搜索" @click="query=''"><Icon name="x" size="xs"/></button>
      </div>
      <button class="create" :disabled="editing" aria-label="新建智能体" @click="edit('new')"><Icon name="plus" size="sm"/>新建智能体</button>
      <button class="small-action dismiss" aria-label="关闭智能体库" @click="$emit('close')"><Icon name="x"/></button>
    </header>
    <div class="hub-body">
      <nav aria-label="智能体分类" :inert="editing || undefined">
        <button v-for="entry in filters" :key="entry.id" :class="{active:filter===entry.id}" :aria-pressed="filter===entry.id" @click="setFilter(entry.id)">
          <svg v-if="entry.id==='收藏'" viewBox="0 0 24 24" class="star" aria-hidden="true"><path :d="star"/></svg>
          <Icon v-else :name="entry.icon" size="sm"/>{{ entry.label }}<small>{{ entry.count }}</small>
        </button>
        <p>按场景浏览</p>
        <button v-for="category in categories" :key="category" :class="{active:filter===category}" :aria-pressed="filter===category" @click="setFilter(category)">
          <Icon :name="categoryTheme[category].icon" size="sm"/>{{ category }}
        </button>
      </nav>
      <div class="directory" :inert="editing || undefined">
        <div class="list-title">
          <b>{{ query.trim()?'搜索结果':filter==='全部'?'全部智能体':filter==='自定义'?'我的智能体':filter==='收藏'?'我的收藏':filter }}</b>
          <span aria-live="polite">{{ matches.length }} 个</span>
        </div>
        <div ref="list" class="agent-list" @keydown="navigate($event,false)">
          <div v-for="card in matches" :key="card.id" class="agent-row" :class="{picked:selection?.id===card.id}" :style="theme(card)">
            <button class="pick-agent" :tabindex="selection?.id===card.id?0:-1" aria-keyshortcuts="ArrowDown ArrowUp"
              :aria-pressed="selection?.id===card.id" @click="pick(card)">
              <span class="symbol"><Icon :name="card.icon"/></span>
              <span class="row-info"><span class="row-name"><b>{{ card.name }}</b><small v-if="isActive(card)">使用中</small></span><small>{{ card.summary }}</small></span>
            </button>
            <button v-if="card.id!=='current'" class="small-action favorite" :tabindex="selection?.id===card.id?0:-1"
              :aria-pressed="liked(card)" :aria-label="(liked(card)?'取消收藏':'收藏')+card.name" :title="liked(card)?'取消收藏':'收藏'" @click="toggleFavorite(card)">
              <svg viewBox="0 0 24 24" class="star" aria-hidden="true"><path :d="star"/></svg>
            </button>
          </div>
          <div v-if="!matches.length" class="empty">
            <Icon :name="query?'search':'sparkles'" size="xl"/>
            <b>{{ query?'没有匹配的智能体':filter==='收藏'?'还没有收藏':'还没有自定义智能体' }}</b>
            <p>{{ query?'换个关键词，或在全部分类中查找。':filter==='收藏'?'点击名称右侧的星标，常用角色就会出现在这里。':'可以新建一个角色，或把喜欢的预设存为自己的版本。' }}</p>
            <button class="secondary" @click="setFilter('全部');query=''">浏览全部</button>
          </div>
        </div>
      </div>
      <section v-if="editing" class="editor">
        <div class="editor-body">
          <h3>{{ editorTitle }}</h3>
          <label for="agent-name">名称<small>{{ form.name.length }} / 24</small></label>
          <input id="agent-name" ref="nameInput" v-model="form.name" maxlength="24" placeholder="例如，品牌内容编辑" @input="error=''"/>
          <label for="instruction">系统提示词<small>{{ form.prompt.length.toLocaleString() }} / 5,000</small></label>
          <textarea id="instruction" v-model="form.prompt" maxlength="5000" placeholder="描述这个角色擅长什么、如何处理任务、回答应遵循哪些格式和限制。" @input="error=''"/>
          <p v-if="error" role="alert" class="error">{{ error }}</p>
          <p v-else>保存后可在「我的智能体」中复用。仅在当前浏览器保存，按账号和密钥区分。</p>
        </div>
        <div class="hub-footer">
          <button class="secondary" @click="cancelEdit">取消</button>
          <button class="text-action" @click="submit(false)">仅本次使用</button>
          <button class="primary" @click="submit(true)">保存并应用</button>
        </div>
      </section>
      <section v-else-if="selection" :key="selection.id" class="preview" :style="theme(selection)">
        <div class="detail-scroll">
          <div class="agent-hero">
            <div class="hero-header">
              <span class="symbol large"><Icon :name="selection.icon" size="xl"/></span>
              <span class="category">{{ selection.category }}</span>
              <button v-if="selection.category==='自定义' && !snapshot" class="small-action" title="删除智能体" aria-label="删除智能体" @click="deleting=true"><Icon name="trash" size="sm"/></button>
            </div>
            <h3 aria-live="polite">{{ selection.name }}</h3>
            <p>{{ selection.category==='自定义' ? (snapshot?'当前会话保留的提示词':'我的智能体') : selection.summary }}</p>
          </div>
          <div class="detail-content">
            <div class="section-heading">
              <h4>系统提示词</h4>
              <button class="text-action" title="复制提示词" @click="copyPrompt"><Icon :name="copied?'check':'copy'" size="sm"/>{{ copied?'已复制':'复制' }}</button>
              <button class="text-action" @click="edit(selection.category==='自定义' && !snapshot?'update':'copy')"><Icon name="edit" size="sm"/>{{ selection.category==='自定义' && !snapshot?'编辑':'创建副本' }}</button>
            </div>
            <p class="instruction">{{ selection.prompt }}</p>
            <template v-if="selection.example">
              <h4>试着这样问</h4>
              <button class="example" title="应用智能体并将示例填入输入框" @click="apply(selection,selection.example)">
                <Icon name="chatBubble" size="sm"/><span>{{ selection.example }}</span><Icon name="arrowRight" size="sm"/>
              </button>
            </template>
          </div>
        </div>
        <div v-if="deleting" class="hub-footer delete-confirm">
          <b>从我的智能体中删除？</b>
          <button class="secondary" @click="deleting=false">取消</button>
          <button class="danger" @click="remove">确认删除</button>
        </div>
        <div v-else class="hub-footer">
          <button v-if="active.prompt" class="text-action" @click="apply({name:'',prompt:''})">停用智能体</button>
          <button ref="applyButton" class="primary" @click="apply(selection)">{{ isActive(selection)?'继续对话':'应用到当前对话' }}<Icon name="arrowRight" size="sm"/></button>
        </div>
      </section>
      <div v-else class="empty panel-empty"><Icon name="cube" size="xl"/>选择智能体以预览提示词</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { categories, type SavedAgent } from './agents/types'
import { presets, customCard, categoryTheme, findAgents, nameError, type AgentCard, type Filter } from './agents/catalog'

const props=defineProps<{
  agents:SavedAgent[]
  favorites:string[]
  active:SavedAgent
}>()
const emit=defineEmits<{
  close:[]
  apply:[agent:SavedAgent, example?:string]
  library:[agents:SavedAgent[],favorites:string[]]
}>()
const {copyToClipboard,copied}=useClipboard()
const star='M12 3l2.8 5.72 6.3.92-4.55 4.45 1.08 6.27L12 17.4l-5.63 2.96 1.08-6.27L2.9 9.64l6.3-.92L12 3Z'
const theme=(card:AgentCard)=>({'--tint':categoryTheme[card.category].color})
const filter=ref<Filter>('全部')
const query=ref('')
const search=ref<HTMLInputElement>()
const applyButton=ref<HTMLButtonElement>()
const isMobile=()=>window.matchMedia?.('(max-width: 760px)').matches
const mobileDetail=ref(false)
const list=ref<HTMLElement>()
const nameInput=ref<HTMLInputElement>()
const deleting=ref(false)
const editor=ref<'new'|'update'|'copy'>()
const editing=computed(()=>!!editor.value)
const editorTitle=computed(()=>editor.value==='update'?'编辑智能体':editor.value==='copy'?'创建副本':'新建智能体')
const form=ref<SavedAgent>({name:'',prompt:''})
const error=ref('')
const isActive=(card:AgentCard)=>props.active.prompt===card.prompt && props.active.name===card.name
const cards=computed(()=>[...presets,...props.agents.map(customCard)])
const savedActive=computed(()=>cards.value.find(isActive))
// Old or one-off instructions are snapshots. Opening the library must not
// overwrite them even if a preset with the same name was later changed.
const currentCopy=computed<AgentCard|undefined>(()=>props.active.prompt && !savedActive.value
  ? {...customCard(props.active),id:'current',summary:'仅当前会话使用'} : undefined)
const liked=(card:AgentCard)=>props.favorites.includes(card.id)
const filters=computed(()=>[
  {id:'全部',label:'全部智能体',icon:'grid',count:cards.value.length + (currentCopy.value ? 1 : 0)},
  {id:'收藏',label:'我的收藏',icon:'badge',count:cards.value.filter(liked).length},
  {id:'自定义',label:'我的智能体',icon:'user',count:props.agents.length}
] as const)
const selectedId=ref(savedActive.value?.id || currentCopy.value?.id || '')
const matches=computed(()=>{
  const entries=findAgents(cards.value,filter.value,query.value,props.favorites)
  if(!query.value.trim() && filter.value==='全部'){
    if(currentCopy.value)return [currentCopy.value,...entries]
    const index=entries.findIndex(isActive)
    if(index>0)entries.unshift(...entries.splice(index,1))
  }
  return entries
})
const selection=computed(()=>matches.value.find(item=>item.id===selectedId.value) ?? matches.value[0])
const snapshot=computed(()=>selection.value?.id==='current')
onMounted(()=>{
  if(!isMobile())search.value?.focus({preventScroll:true})
})
watch([query,filter],()=>{
  selectedId.value=''
  deleting.value=false
  mobileDetail.value=false
  list.value?.scrollTo?.({top:0})
})
watch(()=>selection.value?.id,()=>{deleting.value=false;copied.value=false})
function setFilter(value:Filter){
  filter.value=value
  query.value=''
}
function pick(card:AgentCard){
  selectedId.value=card.id
  mobileDetail.value=true
  deleting.value=false
}
function navigate(event:KeyboardEvent,fromSearch:boolean){
  if(event.isComposing || !selection.value || event.altKey || event.ctrlKey || event.metaKey)return
  if(fromSearch && event.key==='Enter'){
    event.preventDefault()
    pick(selection.value)
    nextTick(()=>applyButton.value?.focus({preventScroll:true}))
    return
  }
  if(event.key!=='ArrowDown' && event.key!=='ArrowUp')return
  event.preventDefault()
  const index=matches.value.indexOf(selection.value)
  const next=matches.value[index+(event.key==='ArrowDown'?1:-1)]
  if(!next)return
  selectedId.value=next.id
  nextTick(()=>{
    const row=list.value?.querySelector<HTMLButtonElement>('.picked .pick-agent')
    row?.scrollIntoView?.({block:'nearest'})
    if(!fromSearch)row?.focus({preventScroll:true})
  })
}
function toggleFavorite(card:AgentCard){
  const favorites=liked(card) ? props.favorites.filter(id=>id!==card.id) : [...props.favorites,card.id]
  emit('library',props.agents,favorites)
}
function edit(action:NonNullable<typeof editor.value>){
  const card=selection.value
  form.value=action==='new' || !card ? {name:'',prompt:''} : {
    name:action==='update'?card.name:card.name.slice(0,20)+' 副本',
    prompt:card.prompt
  }
  deleting.value=false
  error.value=''
  editor.value=action
  nextTick(()=>{nameInput.value?.focus();nameInput.value?.select()})
}
function cancelEdit(){
  editor.value=undefined
  error.value=''
}
function back(){
  if(editing.value)cancelEdit()
  else mobileDetail.value=false
  deleting.value=false
}
function escape(event:KeyboardEvent){
  if(!editing.value && !deleting.value && !(mobileDetail.value && isMobile()))return
  event.preventDefault()
  event.stopPropagation()
  if(deleting.value)deleting.value=false
  else back()
}
function apply(agent:SavedAgent,example?:string){
  emit('apply',{name:agent.name,prompt:agent.prompt},example)
}
function submit(save:boolean){
  const name=form.value.name.trim()
  const prompt=form.value.prompt.trim()
  const updating=editor.value==='update'?selection.value:undefined
  if(!prompt){error.value='请输入系统提示词';return}
  if(!save){apply({name:name || '自定义',prompt});return}
  error.value=nameError(name,cards.value,updating?.id)
  if(error.value)return
  const agent={name,prompt}
  const saved=updating?props.agents.map(a=>a.name===updating.name?agent:a):[agent,...props.agents]
  const stars=props.favorites.map(id=>id===updating?.id?customCard(agent).id:id)
  emit('library',saved,stars)
  apply(agent)
}
function remove(){
  const card=selection.value
  if(card?.category!=='自定义'||snapshot.value)return
  emit('library',props.agents.filter(a=>a.name!==card.name),props.favorites.filter(id=>id!==card.id))
  if(isActive(card))apply({name:'',prompt:''})
  else back()
}
function copyPrompt(){
  if(selection.value)void copyToClipboard(selection.value.prompt,'已复制系统提示词')
}
</script>

<style scoped>
.agent-hub {
  --rule:var(--cr-line, #293141); --muted:var(--cr-muted, #94a2bb); --copy:var(--cr-copy, #c7d0e2); --glow:var(--cr-teal, #91dbff);
  display:flex; flex-direction:column; color:var(--cr-ink, #eff4ff); background:var(--cr-panel, #11151f); height:min(724px,90dvh);
  font-size:13px; line-height:1.55; text-align:left; min-height:0;
}
button,input,textarea { font:inherit; color:inherit }
button { display:inline-flex; align-items:center; justify-content:center; cursor:pointer; gap:7px; transition:color .15s,background .15s,border-color .15s }
button:disabled { opacity:.5; cursor:default }
button:focus-visible,.search-wrap:focus-within { outline:2px solid var(--cr-focus, #7daef7); outline-offset:-2px }
svg { flex:none }
.hub-header,.hub-title,.search-wrap,.list-title,.row-name,.section-heading,.hero-header,.hub-footer,.editor label { display:flex; align-items:center }
.hub-header { flex:none; gap:16px; border-bottom:1px solid var(--rule); padding:17px 21px 17px 23px; background:var(--cr-panel-soft, #141924) }
.hub-title { gap:10px; white-space:nowrap; flex:1 }
.hub-title h2 { margin:0; font-size:19px; letter-spacing:.3px; font-weight:650 }
.title-art { display:grid; place-items:center; color:var(--cr-blue, #9cd6ff) }
.search-wrap { gap:8px; width:min(320px,35%); padding:0 12px; height:37px; border-radius:10px; border:1px solid var(--cr-control-line, #303749); background:var(--cr-panel, #0e131d); color:var(--cr-muted, #8b9ab5) }
.search-wrap input { padding:0; background:none; min-width:0; flex:1; border:none; outline:0; box-shadow:none; color:var(--cr-ink, #e3eaff); font-size:13px }
input::placeholder,textarea::placeholder { color:var(--cr-subtle, #8290a9) }
.small-action { flex:none; width:30px; height:30px; border-radius:8px; color:var(--muted) }
.small-action:hover { background:var(--cr-hover, #ffffff0e); color:var(--cr-blue, white) }
.back,.mobile-label { display:none }
.create,.secondary,.danger { min-height:36px; padding:0 13px; border:1px solid var(--cr-line, #333e54); color:var(--copy); border-radius:10px; white-space:nowrap }
.create { background:var(--cr-active, #202e49); color:var(--cr-blue-deep, #bbd6ff); border-color:var(--cr-active-line, #374d75); font-weight:550 }
.create:enabled:hover,.secondary:hover { background:var(--cr-active, #263953); border-color:var(--cr-active-line, #50698b); color:var(--cr-blue-deep, #fff) }
.hub-body { flex:1; min-height:0; display:grid; grid-template-columns:174px minmax(285px,1fr) minmax(365px,1.17fr) }
nav,.agent-list,.detail-scroll,.editor-body { min-height:0; overflow-y:auto; overscroll-behavior:contain; scrollbar-width:thin; scrollbar-color:var(--cr-scroll, #364157) transparent }
nav { padding:17px 12px; background:var(--cr-panel-soft, #0e121c); border-right:1px solid var(--rule) }
nav button { justify-content:flex-start; gap:10px; width:100%; font-size:13px; height:38px; padding:0 11px; margin:1px 0; border-radius:9px; color:var(--cr-copy, #afbbd2); white-space:nowrap }
nav button:hover { color:var(--cr-blue, #f4f7ff); background:var(--cr-hover, #191f2c) }
nav button.active { background:var(--cr-active, #1f304d); color:var(--cr-blue-deep, #bcdaff); font-weight:580 }
nav small { font-variant-numeric:tabular-nums; margin-left:auto; font-size:11px; color:var(--cr-subtle, #97a8c4) }
nav p { margin:15px 10px 8px; padding-top:18px; border-top:1px solid var(--rule); font-size:11px; color:var(--cr-muted, #8190a9) }
.star { fill:none; stroke:currentColor; stroke-width:1.7; stroke-linejoin:round; width:16px; height:16px }
.directory,.preview,.editor { display:flex; flex-direction:column; min-width:0; min-height:0 }
.directory { background:var(--cr-panel-soft, #131923); border-right:1px solid var(--rule) }
.list-title { gap:9px; padding:19px 22px 10px; flex:none }
.list-title b { font-size:14px; font-weight:600 }
.list-title span { color:var(--cr-muted, #97a8c4); font-size:12px }
.agent-list { padding:0 11px 15px; flex:1 }
.agent-row { position:relative; border:1px solid transparent; margin:3px 0; border-radius:12px; transition:background-color .15s }
.agent-row:hover { background:var(--cr-hover, #1b2333) }
.agent-row.picked { background:color-mix(in srgb,var(--tint) 10%,var(--cr-panel, #131923)); border-color:color-mix(in srgb,var(--tint) 38%,var(--cr-active-line, #151d2b)) }
.pick-agent { text-align:left; display:flex; justify-content:flex-start; gap:12px; width:100%; padding:13px 37px 13px 11px; border-radius:11px; min-height:73px }
.symbol { flex:none; display:grid; place-items:center; height:39px; width:39px; background:color-mix(in srgb,var(--tint) 11%,var(--cr-panel, #151a28)); border:1px solid color-mix(in srgb,var(--tint) 17%,var(--cr-panel, #171d2b)); border-radius:12px; color:color-mix(in srgb, var(--tint) var(--cr-tint-weight, 100%), #12274c)}
.row-info { flex:1; min-width:0 }
.row-name { gap:6px; margin-bottom:4px }
.row-name b,.row-info>small { display:block; text-overflow:ellipsis; white-space:nowrap; overflow:hidden }
.row-name b { color:var(--cr-ink, #ecf2ff); font-weight:600; font-size:14px }
.row-name small { color:var(--cr-teal, #86deca); font-size:10px; white-space:nowrap }
.row-info>small { font-size:12px; color:var(--cr-muted, #9facc4) }
.favorite { position:absolute; right:6px; top:9px; color:var(--cr-subtle, #697992) }
.favorite[aria-pressed=true],.favorite:hover { color:var(--cr-warn, #ffca73) }
.favorite[aria-pressed=true] .star { fill:var(--cr-warn, #ffca73) }
.empty { min-height:210px; text-align:center; display:flex; align-items:center; justify-content:center; flex-direction:column; padding:18px; color:var(--muted); gap:13px }
.empty b { color:var(--copy); font-size:14px }
.empty p { max-width:210px; line-height:1.8 }
.detail-scroll { flex:1 }
.preview { animation:reveal .17s ease-out }
@keyframes reveal { from{ opacity:.7; transform:translateY(2px) } }
.agent-hero { position:relative; isolation:isolate; padding:26px 27px 22px; background:radial-gradient(ellipse 94% 120% at 100% 0%,color-mix(in srgb,var(--tint) 16%,transparent),transparent),linear-gradient(145deg,var(--cr-panel-soft, #171f30),var(--cr-panel-soft, #141a27)); border-bottom:1px solid var(--cr-line, #ffffff0d); overflow:hidden }
.agent-hero:before,.agent-hero:after { content:''; position:absolute; z-index:-1; pointer-events:none }
.agent-hero:before { inset:0; background:radial-gradient(color-mix(in srgb,var(--tint) 32%,transparent) .8px,transparent 1px) 0 0/14px 14px; mask-image:linear-gradient(230deg,#000,transparent 57%) }
.agent-hero:after { height:195px; width:195px; border-radius:50%; right:-45px; top:-115px; border:1px solid color-mix(in srgb,var(--tint) 24%,transparent); box-shadow:0 0 0 21px #b3ceff06,0 0 0 22px #b3ceff12,0 0 0 49px #b3ceff05,0 0 0 50px #b3ceff0d }
.hero-header { gap:14px }
.symbol.large { width:55px; height:55px; border-radius:17px; box-shadow:inset 0 1px 2px var(--cr-line, #ffffff0e),0 6px 20px var(--cr-shadow, #05091336) }
.category { color:color-mix(in srgb, var(--tint) var(--cr-tint-weight, 100%), #12274c); font-size:12px; font-weight:550; letter-spacing:.5px }
.hero-header button { margin-left:auto; color:var(--cr-copy, #bdc6da) }
.agent-hero h3,.editor h3 { font-size:23px; font-weight:650; margin:13px 0 5px; overflow-wrap:anywhere }
.agent-hero p,.editor-body p { color:var(--cr-copy, #aebbd1); line-height:1.75 }
.detail-content,.editor-body { padding:21px 26px }
.section-heading { min-height:26px; gap:15px }
h4 { font-weight:600; font-size:14px; margin:0 auto 0 0 }
.text-action { color:var(--cr-blue, #9fb1cf); white-space:nowrap; gap:5px; font-size:12px; min-height:30px }
.text-action:hover { color:var(--cr-blue, #c5e7ff) }
.instruction { margin:10px 0 22px; line-height:1.9; color:var(--copy); white-space:pre-wrap; overflow-wrap:anywhere; font-size:13px }
.example { margin-top:10px; color:var(--cr-copy, #bed0ec); align-items:flex-start; background:var(--cr-panel, #192131); border:1px solid var(--cr-line, #2a374c); border-radius:12px; width:100%; text-align:left; line-height:1.75; gap:10px; padding:12px 13px; font-size:13px }
.example span { flex:1 }
.example svg { margin-top:3px; color:color-mix(in srgb, var(--tint) var(--cr-tint-weight, 100%), #12274c)}
.example:hover { border-color:var(--tint) }
.hub-footer { flex:none; gap:12px; min-height:75px; padding:15px 25px; border-top:1px solid var(--rule); background:var(--cr-panel-soft, #141924) }
.primary { min-height:40px; margin-left:auto; padding:0 17px; border-radius:11px; background:linear-gradient(110deg,var(--cr-primary, #8ee5ff),var(--cr-primary-end, #9cafff)); font-weight:650; gap:12px; color:var(--cr-on-primary, #0d1b32); white-space:nowrap }
.primary:hover { filter:brightness(1.08) }
.delete-confirm b { margin-right:auto; font-weight:500 }
.danger { color:var(--cr-bad, #ffc0bb); background:var(--cr-bad-soft, #41232c); border-color:var(--cr-bad-line, #743443) }
.danger:hover { background:var(--cr-bad-soft, #612c34) }
.editor-body { display:flex; flex:1; flex-direction:column; gap:12px }
.editor h3 { margin:0; font-size:19px }
.editor-body label { font-size:13px; font-weight:550; justify-content:space-between }
.editor-body small { font-size:11px; color:var(--muted); font-weight:400 }
.editor-body input,.editor-body textarea { display:block; color:var(--copy); width:100%; border:1px solid var(--cr-control-line, #313e55); border-radius:10px; padding:10px 12px; background:var(--cr-panel-soft, #0d111b); outline:none; box-shadow:none; font-size:14px }
.editor-body input:focus,.editor-body textarea:focus { border-color:var(--cr-focus, #749ee4) }
.editor-body textarea { line-height:1.8; resize:none; flex:1; min-height:130px }
.editor-body p { font-size:12px }
.editor-body p.error { color:var(--cr-bad, #ffae99) }
[inert],.inactive { opacity:.5 }
@media(max-width:1000px){
  .hub-body { grid-template-columns:151px minmax(238px,1fr) minmax(326px,1.25fr) }
  nav { padding-inline:8px }
  nav button { gap:6px; padding-inline:8px }
  .pick-agent { padding-inline:8px 32px; gap:9px }
  .agent-hero,.detail-content,.editor-body { padding-inline:19px }
  .hub-footer { padding-inline:14px; gap:10px }
  .primary { padding-inline:12px }
}
@media(max-width:760px){
  .agent-hub { height:93dvh }
  .hub-header { flex-wrap:wrap; gap:11px; padding:14px }
  .hub-title { gap:7px }
  .hub-title h2 { font-size:17px }
  .create { min-height:33px; padding:0 9px; font-size:12px }
  .search-wrap { width:100%; order:3; height:38px }
  .search-wrap input,.editor-body input,.editor-body textarea { font-size:16px }
  .hub-body { display:flex; flex-direction:column }
  nav { display:flex; overflow:auto; gap:7px; flex:none; padding:12px; border:none; scrollbar-width:none }
  nav button { width:auto; height:33px; border:1px solid var(--rule); gap:6px; font-size:12px }
  nav button.active { border-color:var(--cr-active-line, #425d87) }
  nav p,nav button small,nav button svg,.preview,.editor h3,.panel-empty { display:none }
  .directory { flex:1; border-right:0 }
  .agent-list { padding-inline:9px }
  .list-title { padding:13px 17px 5px }
  .pick-agent { min-height:66px }
  .inspecting .search-wrap,.inspecting .create,.inspecting .directory,.inspecting nav { display:none }
  .inspecting .preview,.inspecting .editor { display:flex; flex:1 }
  .inspecting .title-art,.library-label { display:none }
  .back,.mobile-label { display:inline-flex }
  .agent-hero { padding-block:18px }
  .editor-body { gap:10px }
  .hub-footer { min-height:62px; padding:11px 13px }
  .hub-footer button { font-size:12px; min-height:37px }
}
@media(max-width:355px){
  .hub-footer { gap:6px; padding-inline:9px }
  .primary,.secondary,.danger { padding:0 8px }
  .hub-header { gap:6px; padding-inline:10px }
  .editor-body,.detail-content { padding-inline:14px }
}
@media(prefers-reduced-motion:reduce){.preview { animation:none } button { transition:none }}
</style>
