<template>
  <section class="flow-home" ref="root">
    <input hidden type="file" ref="picker" accept=".json,application/json" @change="importFile"/>
    <div v-if="warning || error" class="problem" role="alert">
      <Icon name="exclamationCircle" size="sm"/>{{error || warning}}<button v-if="error" aria-label="关闭" @click="error=''"><Icon name="x" size="sm"/></button>
    </div>
    <template v-if="page==='discover'">
      <section v-if="section==='灵感推荐' && !search" class="feature" aria-label="精选视频">
        <PublishedFilm :item="feature" :key="feature.id" :active="active&&!viewing&&!remixing" hero
          :paused="heroPaused" @advance="cycle(1)" @blocked="heroPaused=true" @progress="updateProgress"/>
        <div class="hero-copy">
          <span class="overline"><span class="bar-icon"><i/><i/><i/></span>开源案例 <em/> {{feature.author}}</span>
          <h1>{{feature.title}}</h1>
          <p>{{feature.model}} · {{feature.category}} · {{feature.outputInfo.seconds.toFixed(1)}} 秒</p>
          <div class="hero-actions">
            <button class="button white" @click="startRemix(feature)"><Icon name="sparkles" size="sm"/>做同款</button>
            <button class="button glass" @click="viewing=feature"><Icon name="play" size="sm"/>播放原片</button>
          </div>
        </div>
        <div class="pages" ref="pages"><button v-for="(item,i) in featured" :key="item.id" :aria-label="item.title" :aria-current="i===slide" @click="slide=i"><i/></button></div>
        <div class="arrows">
          <button type="button" :aria-label="heroPaused?'继续自动播放':'暂停自动播放'" @click="heroPaused=!heroPaused">
            <Icon v-if="heroPaused" name="play" size="sm"/>
            <svg v-else width="14" height="14" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
              <rect x="4" y="2.5" width="2.5" height="11" rx="1"/><rect x="9.5" y="2.5" width="2.5" height="11" rx="1"/>
            </svg>
          </button>
          <button aria-label="上一个推荐" @click="cycle(-1)"><Icon name="chevronLeft" size="sm"/></button>
          <button aria-label="下一个推荐" @click="cycle(1)"><Icon name="chevronRight" size="sm"/></button>
        </div>
      </section>

      <div class="discovery-tabs">
        <nav aria-label="工作流资源">
          <button v-for="t in sections" :key="t.name" :aria-pressed="section===t.name" @click="go(t.name)">
            <Icon :name="t.icon" size="sm" aria-hidden="true"/>{{t.name}}
            <small v-if="t.name==='我的工作流' && saved.length">{{saved.length}}</small>
          </button>
        </nav>
        <div class="commands">
          <button v-if="section==='技巧库'" class="button" @click="editCue()"><Icon name="plus" size="sm"/>新建技巧</button>
          <button v-else class="button" @click="picker?.click()"><Icon name="upload" size="sm"/>导入</button>
          <button v-if="!samplePreview" class="button accent" @click="director='new'"><Icon name="sparkles" size="sm"/>AI 分镜导演</button>
        </div>
      </div>
      <ComfyLibrary v-if="visitedComfy" v-show="section==='工作流'" ref="comfy" :example="example" @browse="go('灵感推荐')" :current-ratio="plan.ratio"
        :visible="active&&section==='工作流'&&!remixing" @remix="startRemix" @save-text="storeText" @use="useOpenSource"/>
      <template v-if="section!=='工作流'">
        <div class="filters">
          <div class="chips" v-if="section!=='我的工作流'">
            <button v-for="label in categories" :key="label" :aria-pressed="label===category" @click="category=label">{{label}}</button>
          </div>
          <button v-else class="button" @click="blank"><Icon name="plus" size="sm"/>新建工作流</button>
          <label class="searchbox"><Icon name="search" size="sm"/>
            <input type="search" aria-label="搜索工作流" placeholder="搜索灵感、风格、镜头…" v-model.trim="search"/>
          </label>
        </div>
        <div v-if="section==='我的工作流'" class="deck">
          <article v-for="row in myList" :key="row.id" class="tile">
            <button class="poster" @click="openSaved(row)">
              <PublicImage v-if="imageOf(row.data.shots[0])" :src="imageOf(row.data.shots[0])" alt=""/><Icon v-else name="grid" size="lg"/>
              <small>{{row.data.shots.length}} 镜 · {{secondsOf(row.data.shots)}}s</small>
            </button>
            <div class="title-line"><button @click="openSaved(row)">{{row.data.name}}</button>
              <button class="round" aria-label="导出模板" @click="download(row.data)"><Icon name="download" size="sm"/></button>
              <button class="round" aria-label="删除模板" @click="remove(row)"><Icon name="trash" size="sm"/></button>
            </div>
          </article>
          <div v-if="!myList.length" class="empty">{{search?'未找到该模板':'将常用镜头、风格和字幕保存为模板，下次可以直接调用。'}}<button class="button" @click="go('灵感推荐')">浏览灵感</button></div>
        </div>
        <template v-else>
          <div v-if="section==='灵感推荐'" class="collection">
            <strong aria-live="polite">{{catalog.length}} 部作品</strong>
            <span>点开原片查看作者和工作流，做同款可替换素材。</span>
            <select v-model="source" aria-label="按来源筛选">
              <option value="">全部来源</option>
              <option v-for="repo in sources" :key="repo" :value="repo">{{repo}}</option>
            </select>
          </div>
          <div v-if="catalog.length" class="deck">
            <article v-for="item in catalog" :key="item.id" class="tile">
              <button class="poster" :aria-label="'播放原片 '+item.title" @click="viewing=item"
                @pointerenter="hover=$event.pointerType==='mouse'?item.id:''" @pointerleave="hover=''" @blur="hover=''">
                <PublishedFilm :item="item" :active="active&&!viewing&&!remixing" :hover="hover===item.id"/>
                <small>{{item.category}} · {{item.outputInfo.seconds.toFixed(1)}}s</small>
                <span class="use"><Icon name="play" size="sm"/>播放原片</span>
              </button>
              <button class="like" :aria-pressed="likes.includes(item.id)" :aria-label="'收藏'+item.title" @click="favorite(item.id)">
                <BookmarkIcon/>
              </button>
              <div class="title-line">
                <button @click="openExample(item)">{{item.title}}</button>
                <button class="remix" :aria-label="'做同款 '+item.title" @click="startRemix(item)"><Icon name="sparkles" size="xs"/>做同款</button>
              </div>
              <p>{{item.author}}<span/>{{item.model}}</p>
            </article>
          </div>
          <p v-if="section==='技巧库'&&!cueList.length&&!search&&category==='全部'" class="provenance">打开下方作者的工作流，在原节点文本或正向提示词旁点「存为技巧」，即可保存自己的版本。</p>
          <div v-if="cueList.length" class="deck cues">
            <article v-for="item in cueList" :key="item.title" class="tile">
              <div class="cue-head">
                <Icon name="lightbulb" size="lg"/>
                <div><small>{{item.category}}{{custom.includes(item)?' · 自定义':''}}</small><h3>{{item.title}}</h3></div>
                <button class="like" :aria-label="'收藏'+item.title" :aria-pressed="likes.includes(item.title)" @click="favorite(item.title)"><BookmarkIcon/></button>
              </div>
              <p>{{item.cue}}</p><button v-if="exampleById(item.sourceId)" class="origin" @click="openExample(exampleById(item.sourceId))">查看来源 · {{exampleById(item.sourceId)?.author}} ↗</button>
              <small>{{item.tip}}</small>
              <div class="commands">
                <button v-if="custom.includes(item)" class="button" aria-label="删除技巧" title="删除技巧" @click="removeCue(item.title)"><Icon name="trash" size="xs"/></button>
                <button class="button" :aria-label="custom.includes(item)?'编辑技巧':'另存技巧'" :title="custom.includes(item)?'编辑技巧':'另存技巧'" @click="editCue(item)"><Icon name="edit" size="xs"/></button>
                <button class="button" aria-label="复制提示词" title="复制提示词" @click="copy(item.cue)"><Icon name="copy" size="xs"/></button>
                <button class="button soft" @click="addCue(item.cue)">加入镜头 {{Math.max(1,shotIndex+1)}} <Icon name="plus" size="xs"/></button>
              </div>
            </article>
          </div>
          <div v-if="section==='技巧库'&&category==='全部'&&!search" class="source-choices">
            <h3>从作者的工作流提取技巧</h3>
            <button v-for="row in published" :key="row.id" @click="openExample(row)">
              <Icon name="grid" size="sm"/><strong>{{row.title}}</strong><span>{{row.author}}</span><Icon name="arrowRight" size="sm"/>
            </button>
          </div>
          <div v-else-if="!catalog.length&&!cueList.length" class="empty">{{section==='我的收藏'&&!likes.length?'点击卡片上的收藏图标，保存工作流和拍摄技巧。':'没有找到符合条件的内容'}}<button class="button" @click="go('灵感推荐')">浏览全部灵感</button></div>
        </template>
      </template>
    </template>

    <template v-else>
      <header class="plan-head">
        <button class="button" @click="go('灵感推荐')"><Icon name="arrowLeft" size="sm"/>模板</button>
        <input class="plan-name" aria-label="工作流名称" v-model="plan.name" maxlength="64" placeholder="工作流名称"/>
        <small class="saved">{{status || (dirty?'本机草稿':own?'已保存':'模板副本')}}</small>
        <div class="commands">
          <button class="button" @click="blank"><Icon name="plus" size="sm"/>新建</button>
          <button class="button" @click="picker?.click()"><Icon name="upload" size="sm"/>导入</button>
          <button class="button" @click="download(plan)"><Icon name="download" size="sm"/>导出</button>
          <button v-if="own" class="button" @click="savePlan(true)">另存为</button>
          <button class="button soft" @click="savePlan(false)">{{own?'保存修改':'保存模板'}}</button>
        </div>
      </header>
      <div class="bench">
        <div class="canvas-area">
          <div class="canvas-top">
            <button :aria-pressed="selected==='start'" @click="selected='start'"><Icon name="cog" size="sm"/>全局设置</button>
            <button v-if="!samplePreview" @click="director='current'"><Icon name="sparkles" size="sm"/>AI 分镜导演</button>
            <button @click="append()" :disabled="plan.shots.length>=maxShots"><Icon name="plus" size="sm"/>镜头</button>
          </div>
          <div class="map-area"><NodeMap :nodes="nodes" :selected="selected" @select="selected=$event"/></div>
          <div class="sequence">
            <div class="seq-title"><b>镜头顺序</b><small>{{plan.shots.length}} 镜 · {{secondsOf(plan.shots)}} 秒 · {{plan.ratio}}</small>
              <button @click="preview()"><Icon name="play" size="sm"/>分镜预览</button>
            </div>
            <div class="strip">
              <button v-for="(frame,i) in plan.shots" :key="frame.id" draggable="true" :aria-label="'镜头 '+(i+1)" :aria-pressed="selected===frame.id"
                @dragstart="dragIndex=i" @dragover.prevent @drop.prevent="drop(i)" @dragend="dragIndex=-1" @click="selected=frame.id">
                <PublicImage v-if="imageOf(frame)" :src="imageOf(frame)" alt=""/><Icon v-else name="grid" size="sm"/><b>{{i+1}}</b><small>{{frame.seconds}}s</small>
              </button>
            </div>
          </div>
        </div>
        <aside class="inspector">
          <template v-if="selected==='start'">
            <h2><Icon name="cog" size="sm"/>全局设置<small>应用于全部镜头</small></h2>
            <label>主体 <span>替换描述中的 {主体}</span><input v-model="plan.subject" maxlength="300" placeholder="人物、产品或场景"/></label>
            <label>视觉风格 <span>追加到每个镜头</span><textarea v-model="plan.style" maxlength="500" rows="3" placeholder="色调、光线、材质、镜头语言…"/></label>
            <label>画面比例</label>
            <div class="ratio-set"><button v-for="r in ratios" :key="r" @click="plan.ratio=r" :aria-pressed="plan.ratio===r">{{r}}</button></div>
            <p v-if="plan.requirements" class="tip">{{plan.requirements}}</p>
            <p class="tip" v-else><Icon name="lightbulb" size="sm"/>逐镜设置画面与字幕，拖动下方缩略图可以调整剪辑顺序。</p>
            <button class="button soft" @click="selected=plan.shots[0].id">编辑第一个镜头 <Icon name="arrowRight" size="sm"/></button>
          </template>
          <template v-else-if="shot">
            <h2>镜头 {{shotIndex+1}}
              <button title="前移镜头" :disabled="shotIndex===0" @click="move(-1)"><Icon name="arrowLeft" size="sm"/></button>
              <button title="后移镜头" :disabled="shotIndex===plan.shots.length-1" @click="move(1)"><Icon name="arrowRight" size="sm"/></button>
              <button title="复制镜头" :disabled="plan.shots.length>=maxShots" @click="append(shot)"><Icon name="copy" size="sm"/></button>
              <button title="删除镜头" :disabled="plan.shots.length===1" @click="removeShot"><Icon name="trash" size="sm"/></button>
            </h2>
            <div v-if="shotSource" class="source-info">
              <b>{{shotSource.title}} · {{shotSource.author}}</b>
              <div class="commands"><button @click="viewing=shotSource">查看原片</button><button @click="openExample(shotSource)">原工作流 ↗</button></div>
            </div>
            <p v-if="shot.requirements||plan.requirements" class="tip">{{shot.requirements||plan.requirements}}</p>
            <div>
              <button class="link" @click="addCue('{主体}')">插入主体</button>
              <button class="link" :disabled="!shot.text.trim()" @click="editCue(undefined,shot)">存为技巧</button>
              <label for="frame-description">画面描述</label>
              <textarea id="frame-description" v-model="shot.text" rows="4" :maxlength="maxPrompt" placeholder="主体在做什么，镜头从哪里到哪里…"/>
            </div>
            <details v-if="cues.length" class="tech"><summary>添加拍摄技巧</summary>
              <div class="chips"><button v-for="item in cues" :key="item.title" :title="item.cue" @click="addCue(item.cue)">{{item.title}}</button></div>
            </details>
            <label>字幕 / 旁白<input v-model="shot.caption" maxlength="180" placeholder="可选，随试剪带入时间线"/></label>
            <div class="pair">
              <label>时长（秒）<input type="number" min="1" max="30" :value="shot.seconds" @change="setSeconds($event,shot)"/></label>
              <label>试剪动效<select v-model="shot.motion"><option v-for="(label,key) in motions" :key="key" :value="key">{{label}}</option></select></label>
            </div>
            <label>试剪配图 <span>仅使用自己的作品</span></label>
            <button class="button" @click="loadArt()"><Icon name="image" size="sm"/>从我的图像作品选择</button>
            <div v-if="artOpen" class="stills">
              <small v-if="!arts.length">{{artMessage}}</small>
              <button v-for="art in arts" :key="art.id" :aria-pressed="art.id===shot.art" @click="shot.art=art.id;artOpen=false"><img :src="art.url" :alt="art.prompt"/></button>
            </div>
            <button class="button soft" @click="toGenerator">发送此镜头到视频生成 <Icon name="arrowRight" size="sm"/></button>
          </template>
          <template v-else>
            <h2><Icon name="checkCircle" size="sm"/>输出工作流</h2>
            <p class="tip">分镜表接收全局风格、运镜、逐镜描述和时长。试剪会将配图、动效和字幕添加到当前时间线，图片可在镜头设置里更换。</p>
            <p v-if="plan.requirements">{{plan.requirements}}</p>
            <button v-for="(item,i) in plan.shots" :key="item.id" class="out-row" @click="selected=item.id"><small>{{i+1}} · {{item.seconds}}s</small>{{item.caption||item.text||'空镜头'}} </button>
          </template>
        </aside>
      </div>
      <footer class="output">
        <small>试剪使用自己的配图和字幕。作者原片仅供参考。</small>
        <div class="commands">
          <button class="button" @click="showTable"><Icon name="grid" size="sm"/>追加到分镜表</button>
          <button class="button accent" :disabled="building" @click="toEditor"><Icon name="play" size="sm"/>{{building?'正在准备素材…':'一键试剪'}}</button>
        </div>
      </footer>
    </template>

    <dialog ref="cueDialog" class="cue-dialog" aria-labelledby="cue-heading" @click.self="cueDialog?.close()">
      <form class="inspector" @submit.prevent="commitCue">
        <h2 id="cue-heading"><Icon name="lightbulb" size="sm"/>{{previousCue?'编辑技巧':'新建技巧'}}
          <button type="button" aria-label="关闭技巧" @click="cueDialog?.close()"><Icon name="x" size="sm"/></button>
        </h2>
        <label>技巧名称<input v-model="cueDraft.title" required maxlength="32" autofocus placeholder="例如，穿过雨幕的跟拍"/></label>
        <div class="chips"><button v-for="name in cueCategories" :key="name" type="button" :aria-pressed="cueDraft.category===name" @click="cueDraft.category=name">{{name}}</button></div>
        <label>提示词 <span>{{cueDraft.cue.length}} / 12000</span>
          <textarea v-model="cueDraft.cue" required maxlength="12000" rows="5" placeholder="描述可复用的镜头技巧，用 {主体} 指代工作流中的主体。"/>
        </label>
        <label>使用建议<input v-model="cueDraft.tip" maxlength="180" placeholder="可选，适合哪些镜头或场景"/></label>
        <p v-if="cueError" class="problem" role="alert">{{cueError}}</p>
        <button class="button accent" type="submit">保存到技巧库</button>
      </form>
    </dialog>
    <DirectorPanel v-if="director" :owner="owner" :initial="director==='new'?'':plan.subject||plan.name" :style-hint="director==='new'?'':plan.style" :ratio="director==='new'?'16:9':plan.ratio" @close="director=null" @apply="applyDirector"/>
    <PublishedDialog v-if="viewing" :item="viewing" @close="viewing=undefined" @open="openExample(viewing)" @remix="startRemix(viewing)"/>
    <RemixDialog v-if="remixing" :key="remixing.id" :item="remixing" :owner="owner" @close="dismissRemix" @created="onCreated"/>
    <ReelPreview v-if="reel" :plan="reel" :image-of="imageOf" @close="reel=undefined" @use="openReel"/>
    <div v-if="toast" role="status" class="flow-toast">{{toast}}</div>
  </section>
</template>

<script setup lang="ts">
import { ref, shallowRef, watch, computed, nextTick, onBeforeUnmount, defineAsyncComponent } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useVideoPreview } from '../videoPreview'
import { gallery, type Artwork } from '@/api/imageWorkshop'
import Icon from '@/components/icons/Icon.vue'
import { maxPrompt, maxShots, readShots, shotPrompt } from '../storyboard'
import { published, featured, exampleById, type PublishedExample } from './published'
import PublishedFilm from './PublishedFilm.vue'
import PublicImage from '@/components/common/PublicImage.vue'
import { fetchArtwork } from '@/utils/publicMedia'
import PublishedDialog from './PublishedDialog.vue'
import { usePlans, cueCategories, type Cue } from './usePlans'
import { cleanPlan, coverURL, frame, fromRows, format, graph, motions, prompts, ratios, secondsOf, share, uid, type Handoff, type Plan, type Frame, type Row } from './plan'
import NodeMap from './NodeMap.vue'
import ComfyLibrary from './ComfyLibrary.vue'
import BookmarkIcon from './BookmarkIcon.vue'
import ReelPreview from './ReelPreview.vue'
const DirectorPanel=defineAsyncComponent(()=>import('./DirectorPanel.vue'))
const RemixDialog=defineAsyncComponent(()=>import('./RemixDialog.vue'))
const props=defineProps<{owner:number;page:'discover'|'flow';active:boolean}>()
const route=useRoute()
const samplePreview=useVideoPreview()
const router=useRouter()
type Prepared=Pick<Frame,'motion'|'seconds'|'caption'>&{blob:Blob;name:string}
const emit=defineEmits<{
  show:[page:'discover'|'flow'|'comfy'|'tips'|'favorites'|'mine',example?:string]
  story:[rows:Row[]]
  generate:[text:string,seconds:number,ratio:string,note:string]
  edit:[sequence:Prepared[],ratio:string]
}>()
const {plan,saved,own,likes,status,dirty,warning,selected,shot,replace,save,remove,favorite,cues,custom,saveCue,removeCue}=usePlans(props.owner)
const sections=[
  {id:'discover',name:'灵感推荐',icon:'sparkles'},{id:'comfy',name:'工作流',icon:'workflow'},
  {id:'tips',name:'技巧库',icon:'lightbulb'},{id:'favorites',name:'我的收藏',icon:'badge'},{id:'mine',name:'我的工作流',icon:'grid'}
] as const
const section=ref('灵感推荐')
const slide=ref(0)
const search=ref('')
const category=ref('全部')
const visitedComfy=ref(false)
const feature=computed(()=>featured[slide.value])
const example=shallowRef<PublishedExample>()
const viewing=shallowRef<PublishedExample>()
const remixing=shallowRef<PublishedExample>()
const source=ref('')
const sources=[...new Set(published.map(row=>row.repoName))]
function startRemix(item:PublishedExample){
  viewing.value=undefined
  void router.replace({query:{...route.query,remix:item.id}})
}
function dismissRemix(){
  void router.replace({query:{...route.query,remix:undefined}})
}
function onCreated(id:string,keyId:number){
  void router.replace({path:'/videos/history',query:{job_id:id,key_id:keyId}})
}
watch(()=>[props.active,route.query.remix] as const,([active,id])=>{
  remixing.value=active && typeof id==='string'?exampleById(id):undefined
},{immediate:true})
const shotSource=computed(()=>exampleById(shot.value?.sourceId))
const hover=ref('')
const heroPaused=ref(!!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ||
  !!(navigator as Navigator & {connection?:{saveData:boolean}}).connection?.saveData)
const pages=ref<HTMLDivElement>()
function updateProgress(fraction:number){
  pages.value?.style.setProperty('--played',String(fraction))
}
watch(slide,()=>updateProgress(0))
const cycle=(delta:number)=>{slide.value=(slide.value+delta+featured.length)%featured.length}
const root=ref<HTMLElement>()
const comfy=ref<InstanceType<typeof ComfyLibrary>>()
const picker=ref<HTMLInputElement>()
const director=ref<'new'|'current'|null>(null)
const reel=ref<Plan>()
const cueDialog=ref<HTMLDialogElement>()
const previousCue=ref<string>()
const cueError=ref('')
const cueDraft=ref<Cue>({title:'',category:'运镜',cover:'source',cue:'',tip:''})
const error=ref('')
const toast=ref('')
let toastTimer:number
let disposed=false
const building=ref(false)
const dragIndex=ref(-1)
const shotIndex=computed(()=>plan.value.shots.findIndex(row=>row.id===selected.value))
const arts=shallowRef<(Artwork&{url:string})[]>([])
const artOpen=ref(false)
const artMessage=ref('')
const categories=computed(()=>['全部',...new Set([
  ...section.value!=='技巧库'?published.map(r=>r.category):[],
  ...section.value!=='灵感推荐'?cueCategories:[]
])])
function matches(...terms:string[]){return terms.join(' ').toLowerCase().includes(search.value.toLowerCase())}
const catalog=computed(()=>{
  if(section.value==='技巧库')return []
  return published.filter(row=>(section.value!=='我的收藏'||likes.value.includes(row.id)) &&
    (!source.value || row.repoName===source.value) &&
    (category.value==='全部'||category.value===row.category) && matches(row.title,row.original,row.model,row.category,row.author,row.repoName))
})
watch([section,category,source,search,()=>props.active,viewing,remixing],()=>{
  hover.value=''
})
const cueList=computed(()=>section.value==='灵感推荐'?[]:cues.value.filter(row=>
  (section.value!=='我的收藏'||likes.value.includes(row.title)) && (category.value==='全部'||category.value===row.category) && matches(row.title,row.category,row.cue,row.tip)))
const myList=computed(()=>saved.value.filter(r=>matches(r.data.name,r.data.subject,r.data.style)))
const imageOf=(row:Frame)=>arts.value.find(item=>item.id===row.art)?.url||coverURL(row.cover)
const nodes=computed(()=>graph(plan.value,imageOf))
function top(){
  nextTick(()=>root.value?.closest('.film-studio')?.scrollIntoView({block:'start'}))
}
function fail(e:unknown){
  error.value=e instanceof Error && e.name==='Error'?e.message:'暂时无法处理，请稍后重试。'
  top()
}
function flash(text:string){
  clearTimeout(toastTimer)
  toast.value=text
  toastTimer=window.setTimeout(()=>{toast.value=''},2400)
}
function storeText(text:string,sourceId?:string){
  const row=exampleById(sourceId)
  editCue(undefined,{...frame(text),sourceId:row?.id})
  if(row){
    cueDraft.value.title=row.title
    cueDraft.value.tip=row.author+' · '+row.original
  }
}
function editCue(item?:Cue,frame?:Frame){
  previousCue.value=item&&custom.value.includes(item)?item.title:undefined
  cueError.value=''
  cueDraft.value=item?{...item,title:previousCue.value||item.title+' 副本'}:
    {title:'',category:'运镜',cover:frame?.cover||'source',sourceId:frame?.sourceId,cue:frame?.text||'',tip:''}
  cueDialog.value?.showModal()
}
function commitCue(){
  try{
    saveCue(cueDraft.value,previousCue.value)
    cueDialog.value?.close()
    category.value='全部'
    search.value=''
    flash('已保存到本机技巧库')
  }catch(e){cueError.value=e instanceof Error?e.message:'无法保存技巧。'}
}
function activate(tab:string){
  source.value=''
  category.value='全部'
  search.value=''
  section.value=tab
  error.value=''
  if(tab==='工作流')visitedComfy.value=true
}
function go(tab:string){
  activate(tab)
  emit('show',sections.find(t=>t.name===tab)?.id||'discover')
}
function openExample(item?:PublishedExample){
  if(!item)return
  viewing.value=undefined
  example.value=item
  emit('show','comfy',item.id)
}
watch([()=>route.query.tab,()=>route.query.example],([id,key])=>{
  if(id==='comfy'&&key)example.value=exampleById(key)
  const tab=sections.find(t=>t.id===(id||'discover'))
  if(tab)activate(tab.name)
},{immediate:true})
function showFlow(){
  error.value=''
  if(props.page!=='flow')emit('show','flow')
  else top()
}
function replaceWith(data:Plan,id?:string,asDraft=false) {
  try{
    if(!replace(data,id,asDraft))return false
    showFlow()
    if(plan.value.shots.some(row=>row.art))void loadArt(false)
    return true
  }catch(e){fail(e);return false}
}
function openSaved(item:{id:string;data:Plan}){replaceWith(item.data,item.id)}

function blank(){
  replaceWith({name:'未命名工作流',subject:'',requirements:'',ratio:'16:9',style:'',shots:[frame('')]})
}
function missingArt(){
  const i=plan.value.shots.findIndex(row=>!imageOf(row))
  if(i<0)return false
  selected.value=plan.value.shots[i].id
  flash('请先为镜头 '+(i+1)+' 选择自己的试剪配图')
  return true
}
function preview(){if(!missingArt())reel.value=plan.value}
function openReel(){reel.value=undefined}
function reuse(rows:Row[]){
  try{
    const data=fromRows(rows,'我的分镜 · '+new Date().toLocaleDateString('zh-CN'),rows[0]?.ratio)
    if(replaceWith(data))savePlan(false)
  }catch(e){fail(e)}
}
defineExpose({reuse,go})
function applyDirector(rows:Row[],ratio:string){
  try{
    const next=fromRows(rows,rows[0].caption?.slice(0,48)||'导演分镜',ratio)
    if(!replaceWith(next,undefined,true))return
    director.value=null
    selected.value=plan.value.shots[0].id
    flash('已载入分镜。可为每个镜头选择试剪配图。')
  }catch(e){fail(e)}
}
function useOpenSource(input:Handoff,appendMode=false){
  try{
    const next=fromRows([{text:input.prompt,seconds:input.seconds,requirements:input.requirements,sourceId:input.sourceId}],input.title,input.ratio,input.cover)
    if(appendMode && !(plan.value.shots.length===1&&!dirty.value&&!own.value&&!plan.value.shots[0].text)){
      if(plan.value.shots.length>=maxShots)throw Error('当前工作流已有 50 个镜头，请先整理镜头。')
      const frame=next.shots[0]
      plan.value.shots.push(frame)
      selected.value=frame.id
      showFlow()
      flash('已加入镜头 '+plan.value.shots.length+'，沿用 '+plan.value.ratio+' 画幅和全局风格')
      return
    }
    if(replaceWith(next,undefined,true))selected.value=plan.value.shots[0].id
  }catch(e){fail(e)}
}
function savePlan(copy:boolean){
  error.value=''
  try{save(copy)}catch(e){fail(e)}
}
function download(data:Plan){
  try{
    if(data.shots.some(s=>s.art)&&!confirm('导出的 JSON 只包含描述、参数与示例配图编号，不包含本机的私人图片。继续导出吗？'))return
    const url=URL.createObjectURL(new Blob([share(data)],{type:'application/json'}))
    const a=document.createElement('a')
    a.href=url
    a.download=(data.name||'工作流')+'.json'
    a.click()
    setTimeout(()=>URL.revokeObjectURL(url),3000)
  }catch(e){fail(e)}
}
async function importFile(e:Event){
  const el=e.target as HTMLInputElement
  const file=el.files?.[0]
  el.value=''
  if(!file)return
  try{
    if(file.size>2*1024*1024)throw Error('请选择 2 MB 以内的工作流文件。')
    const data=JSON.parse((await file.text()).replace(/^\uFEFF/,''))
    if(disposed)return
    if(data?.format===format){replaceWith(cleanPlan(data.plan),undefined,true);return}
    if(Array.isArray(data)){reuse(readShots(data).map(row=>({...row,text:shotPrompt(row)})));return}
    go('工作流')
    await nextTick()
    if(!disposed)await comfy.value?.openFile(file)
  }catch(e){fail(e instanceof SyntaxError?Error('请选择有效的 JSON 文件。'):e)}
}
async function copy(text:string){
  try{await navigator.clipboard.writeText(text);flash('已复制提示词')}catch{fail(Error('浏览器未授权剪贴板，可选中文字手动复制。'))}
}
function addCue(cue:string){
  const dest=shot.value||plan.value.shots[0]
  const next=dest.text.trim()+(dest.text.trim()?' ':'')+cue
  if(next.length>maxPrompt){fail(Error('加入后将超过描述长度上限。'));return}
  dest.text=next
  selected.value=dest.id
  showFlow()
  flash('已加入镜头 '+(shotIndex.value+1))
}
function append(base?:Frame){
  if(plan.value.shots.length>=maxShots)return
  const next=base?{...base,id:uid()}:frame('',shot.value?.cover||plan.value.shots[0].cover)
  plan.value.shots.splice(base?shotIndex.value+1:plan.value.shots.length,0,next)
  selected.value=next.id
}
function removeShot(){
  if(!shot.value || plan.value.shots.length<=1)return
  if(shot.value.text && !confirm('移除所选镜头？'))return
  const i=shotIndex.value
  plan.value.shots.splice(i,1)
  selected.value=plan.value.shots[Math.max(0,i-1)].id
}
function move(delta:number){dragIndex.value=shotIndex.value;drop(shotIndex.value+delta)}
function drop(i:number){
  const from=dragIndex.value
  const rows=plan.value.shots
  if(from<0 || from>=rows.length || i<0 || i>=rows.length)return
  rows.splice(i,0,rows.splice(from,1)[0])
  selected.value=rows[i].id
  dragIndex.value=-1
}
function setSeconds(e:Event,item:Frame){
  const input=e.target as HTMLInputElement
  item.seconds=Math.min(30,Math.max(1,Math.round(input.valueAsNumber||item.seconds)))
  input.value=String(item.seconds)
}
async function loadArt(open=true){
  if(open && artOpen.value){artOpen.value=false;return}
  artOpen.value=open
  artMessage.value='正在读取作品…'
  try{
    const items=await gallery(props.owner)
    if(disposed)return
    const old=arts.value
    arts.value=items.filter(item=>item.owner===props.owner).map(item=>({...item,url:URL.createObjectURL(item.blob)}))
    old.forEach(item=>URL.revokeObjectURL(item.url))
    artMessage.value='本机还没有图像作品。'
    if(plan.value.shots.some(s=>s.art&&!arts.value.some(item=>item.id===s.art)))fail(Error('部分本机作品已不存在，请为这些镜头重新选图。'))
  }catch{artMessage.value='无法读取本机作品。'}
}
function showTable(){
  try{
    error.value=''
    const data=plan.value
    emit('story',prompts(data).map((row,i)=>({...row,caption:data.shots[i].caption,
      ratio:data.ratio,sourceId:data.shots[i].sourceId,requirements:data.shots[i].requirements||data.requirements})))
  }catch(e){fail(e)}
}
function toGenerator(){
  if(!shot.value)return
  try{
    const data=prompts({...plan.value,shots:[shot.value]})[0]
    emit('generate',data.text,data.seconds,plan.value.ratio,shot.value.requirements||plan.value.requirements)
  }catch(e){fail(e)}
}
async function toEditor(){
  if(building.value||missingArt())return
  building.value=true
  error.value=''
  try{
    const rows:Prepared[]=[]
    const data=cleanPlan(plan.value,true)
    const memo=new Map<string,Blob>()
    for(const row of data.shots){
      if(disposed||!props.active||props.page!=='flow')return
      let blob:Blob|undefined
      if(row.art)blob=arts.value.find(art=>art.id===row.art)?.blob
      else{
        if(!coverURL(row.cover))throw Error('请先选择试剪配图。')
        if(!memo.has(row.cover)){
          const resp=await fetchArtwork(coverURL(row.cover))
          if(!resp.ok)throw Error('无法读取配图。')
          memo.set(row.cover,await resp.blob())
        }
        blob=memo.get(row.cover)
      }
      if(!blob)throw Error('请为镜头 '+(rows.length+1)+' 重新选择配图。')
      rows.push({blob,name:(row.caption||data.name||'镜头')+' '+(rows.length+1),seconds:row.seconds,motion:row.motion,caption:row.caption})
    }
    if(!disposed&&props.active&&props.page==='flow')emit('edit',rows,data.ratio)
  }catch(e){fail(e)}
  finally{building.value=false}
}
watch(selected,()=>{
  artOpen.value=false
  error.value=''
  nextTick(()=>root.value?.querySelector('.strip [aria-pressed=true]')?.scrollIntoView({inline:'nearest',block:'nearest'}))
})
if(plan.value.shots.some(row=>row.art))void loadArt(false)
onBeforeUnmount(()=>{
  disposed=true
  clearTimeout(toastTimer)
  arts.value.forEach(item=>URL.revokeObjectURL(item.url))
})
</script>
<style scoped src="./workflow.css" lang="css"></style>
