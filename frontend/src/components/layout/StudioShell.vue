<template>
  <div class="studio-shell" :class="{ compact, chatting, expanded }" @keydown.esc="dismiss">
    <button v-if="expanded" class="studio-scrim" aria-label="关闭导航" tabindex="-1" @click="dismiss" />
    <aside id="studio-rail" class="studio-rail" :inert="mobile && !expanded">
      <div class="studio-rail-top">
        <component :is="brandTarget ? 'RouterLink' : 'span'" v-bind="brandTarget ? { to: brandTarget } : {}"
          class="studio-brand" :title="siteName" :aria-label="siteName">
          <img :src="siteLogo" alt="" /><b>{{ siteName }}</b>
        </component>
        <button ref="railToggle" type="button" class="studio-rail-toggle" :title="navLabel" :aria-label="navLabel"
          aria-controls="studio-rail" :aria-expanded="navOpen" @click="toggleNav">
          <Icon :name="mobile ? 'x' : compact ? 'chevronRight' : 'chevronLeft'" size="sm" />
          <span v-if="!mobile">{{ compact ? '展开' : '收起' }}</span>
        </button>
      </div>
      <nav aria-label="工作台导航">
        <section v-for="group in groups" :key="group.name">
          <h3>{{ group.name }}</h3>
          <RouterLink v-for="item in group.links" :key="item.path" :to="item.path"
            :title="item.label" :aria-label="item.label"
            :class="{ chosen: item.activePaths.some(p => route.path === p || route.path.startsWith(p + '/')) }"
            @click="dismiss">
            <Icon :name="item.icon" />
            <span>{{ item.label }}</span>
          </RouterLink>
        </section>
      </nav>
      <div v-if="auth.isAdmin" class="studio-foot">
        <RouterLink to="/admin/dashboard" title="切换到管理端"><Icon name="shield"/><span>切换到管理端</span></RouterLink>
      </div>
    </aside>
    <div class="studio-room">
      <StudioAnnouncementBar
        v-if="auth.user?.id"
        :key="auth.user.id"
        :user-id="auth.user.id"
        :items="news.announcements"
        :dialog-open="!!news.currentPopup"
        @open="news.openPopup($event)"
      />
      <header class="studio-header">
        <button ref="headerToggle" type="button" class="studio-icon" :aria-label="navLabel" :title="navLabel"
          aria-controls="studio-rail" :aria-expanded="navOpen" @click="toggleNav">
          <svg width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7">
            <rect x="3" y="4" width="18" height="16" rx="3"/><path d="M9 4v16" />
          </svg>
        </button>
        <span class="studio-divider"></span>
        <RouterLink v-if="parent" :to="parent.to" class="studio-back">{{ parent.label }} /</RouterLink>
        <strong>{{ heading }}</strong>
        <span style="flex:1"></span>
        <button class="studio-jump" aria-label="搜索工作台" aria-haspopup="dialog" @click="showFinder">
          <Icon name="search" size="sm"/><span>搜索页面</span><kbd>{{ shortcut }}</kbd>
        </button>
        <component :is="showBilling ? 'RouterLink' : 'span'" v-bind="showBilling ? { to: '/billing' } : {}"
          class="studio-wallet" :title="localPreview ? '预览账户余额' : showBilling ? '账单中心' : '账户余额'">
          <Icon name="creditCard" size="sm"/> ${{ Number(auth.user?.balance || 0).toFixed(2) }}
        </component>
        <ThemeButton />
        <div ref="actions" class="studio-actions">
          <button v-if="!hideAnnouncement" class="studio-icon" aria-label="公告" @click="toggle('news')">
            <Icon name="bell"/><i v-if="news.announcements.some(a => !a.read_at)"></i>
          </button>
          <button class="studio-account" aria-label="账户菜单" @click="toggle('account')">
            <b>{{ name.slice(0,1).toUpperCase() }}</b><span>{{ name }}</span><Icon name="chevronDown" size="xs"/>
          </button>
          <div v-if="popup" class="studio-flyout">
            <template v-if="popup === 'news'">
              <h4>系统公告</h4>
              <p v-if="!news.announcements.length">{{ news.loading ? '加载中…' : '暂无公告' }}</p>
              <button v-for="a in news.announcements" :key="a.id" @click="news.openPopup(a); dismiss()">{{ a.title }}</button>
            </template>
            <template v-else>
              <p>{{ auth.user?.email }}</p>
              <RouterLink to="/profile"><Icon name="user" size="sm"/>个人资料</RouterLink>
              <RouterLink v-if="showMCP" to="/settings/mcp"><Icon name="mcp" size="sm"/>MCP 连接</RouterLink>
              <RouterLink v-if="items.some(i => i.id === 'keys')" to="/keys?create=1"><Icon name="plus" size="sm"/>创建密钥</RouterLink>
              <RouterLink v-if="auth.isAdmin" to="/admin/dashboard"><Icon name="shield" size="sm"/>切换到管理端</RouterLink>
              <button @click="$emit('logout')"><Icon name="login" size="sm"/>退出登录</button>
            </template>
          </div>
        </div>
      </header>
      <main class="studio-main" :data-page="route.path" :class="{ 'studio-legacy': !chatting && route.path !== '/dashboard' }">
        <div v-if="subnav.length" class="studio-sub">
          <RouterLink v-for="link in subnav" :key="link[0]" :to="link[0]">{{ link[1] }}</RouterLink>
        </div>
        <slot/>
      </main>
    </div>
    <dialog class="studio-finder" ref="finder" aria-label="搜索工作台" @click.self="finder?.close()">
      <div @keydown.down.prevent="move(1)" @keydown.up.prevent="move(-1)">
        <label>
          <Icon name="search"/>
          <input ref="findInput" v-model="term" placeholder="搜索页面或操作" aria-label="搜索页面或操作"
            inputmode="search" autocomplete="off" @input="position=0" @keydown.enter.prevent="goToResult"/>
          <button aria-label="关闭搜索" @click="finder?.close()"><Icon name="x" size="sm"/></button>
        </label>
        <nav aria-label="搜索结果">
          <RouterLink v-for="(entry,i) in matches" :key="entry.path" :to="entry.path"
            :class="{selected:position===i}" @focus="position=i" @click="finder?.close()">
            <Icon :name="entry.icon" size="sm"/>{{ entry.label }}
            <small>{{ entry.group }}</small>
          </RouterLink>
          <p v-if="!matches.length" role="status">没有找到相关页面</p>
        </nav>
        <footer><span>↑ ↓ 选择</span><span>Enter 打开</span><span>Esc 关闭</span></footer>
      </div>
    </dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, nextTick, onMounted, onBeforeUnmount, watch } from 'vue'
import { useMediaQuery } from '@vueuse/core'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore, useAnnouncementStore } from '@/stores'
import { useAppStore } from '@/stores/app'
import Icon from '@/components/icons/Icon.vue'
import StudioAnnouncementBar from './StudioAnnouncementBar.vue'
import ThemeButton from './ThemeButton.vue'
import { localPreview } from '@/components/studio/preview'
import '@/styles/studio.css'
import '@/styles/studio-pages.css'
import '@/styles/studio-light.css'
import '@/styles/studio-creative-light.css'

type Link = { id: string; path: string; label: string; section?: string; activePaths: readonly string[]; icon: InstanceType<typeof Icon>['$props']['name'] }
const props = defineProps<{
  items: Link[]
  title: string
  siteName: string
  siteLogo: string
  parent: {to: string; label: string} | null
  hideAnnouncement?: boolean
}>()
defineEmits<{ logout: [] }>()
const auth = useAuthStore()
const app = useAppStore()
const news = useAnnouncementStore()
const route = useRoute()
const router = useRouter()
const brandTarget = computed(() => props.items.find(item => item.id === 'dashboard')?.path ?? props.items[0]?.path)
const showBilling = computed(() => props.items.some(item => item.id === 'billing'))
const showMCP = computed(() => app.cachedPublicSettings?.mcp_enabled === true)
const showOrders = computed(() => app.cachedPublicSettings?.payment_enabled !== false)
const groups = computed(() => {
  const sections = new Map<string, Link[]>()
  let last = ''
  for (const item of props.items) {
    const name = item.section || '更多服务'
    // An interleaved custom order cannot be regrouped without moving entries.
    if (last !== name && sections.has(name)) return [{ name: '工作空间', links: props.items }]
    if (!sections.has(name)) sections.set(name, [])
    sections.get(name)!.push(item)
    last = name
  }
  return Array.from(sections, ([name, links]) => ({ name, links }))
})
const subnav = computed(() => {
  if (showBilling.value && ['/billing', '/orders', '/redeem'].includes(route.path)) {
    return [['/billing','账单概览'], ['/orders','订单记录'], ['/redeem','兑换码']]
      .filter(([path]) => path !== '/orders' || showOrders.value)
  }
  return []
})
const chatting = computed(() => route.path === '/chat')
const heading = computed(() => {
  if (route.path === '/settings/mcp') return 'MCP 连接'
  if (route.path === '/available-channels') return '可用渠道'
  if (route.path === '/docs/video-api') return '视频接口文档'
  if (route.path === '/videos/history') return '历史任务'
  if (route.path === '/orders') return '订单记录'
  if (route.path === '/redeem') return '兑换码'
  const item = props.items.find(i => i.path === route.path)
  return item?.label || props.title
})
const name = computed(() => auth.user?.username || auth.user?.email.split('@')[0] || 'AI')
const creationPage = computed(() => chatting.value || ['/images', '/videos', '/videos/history', '/docs/video-api'].includes(route.path))
const preferenceKey = computed(() => creationPage.value && auth.user?.id ? 'lingqu:creation-nav:' + auth.user.id : '')
const compact = ref(false)
const mobile = useMediaQuery('(max-width: 900px)')
const expanded = ref(false)
const navOpen = computed(() => mobile.value ? expanded.value : !compact.value)
const navLabel = computed(() => navOpen.value ? (mobile.value ? '关闭侧边栏' : '收起侧边栏') : '展开侧边栏')
const railToggle = ref<HTMLButtonElement>()
const headerToggle = ref<HTMLButtonElement>()
watch([creationPage, preferenceKey], ([creation, key]) => {
  compact.value = creation
  if (!key) return
  try { compact.value = localStorage.getItem(key) !== 'open' }
  catch { /* Storage may be blocked. The toggle still works on this page. */ }
}, { immediate: true })
watch(mobile, () => { expanded.value = false })
const popup = ref('')
const actions = ref<HTMLElement>()
const shortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘ K' : 'Ctrl K'
const finder = ref<HTMLDialogElement>()
const findInput = ref<HTMLInputElement>()
const term = ref('')
const position = ref(0)
type Destination = { path:string; label:string; group:string; icon:Link['icon'] }
const matches = computed(() => {
  const pages:Destination[] = groups.value.flatMap(g => g.links.map(item => ({
    path:item.path, label:item.label, icon:item.icon, group:g.name
  })))
  const add = (id:string, path:string, label:string, icon:Link['icon']) => {
    if (props.items.some(i=>i.id===id)) pages.push({ path, label, icon, group:'快捷操作' })
  }
  add('keys','/keys?create=1','创建 API 密钥','plus')
  if (showOrders.value) add('billing','/orders','订单记录','creditCard')
  add('billing','/redeem','兑换码','gift')
  add('videos','/videos/history','视频历史任务','clock')
  add('videos','/docs/video-api','视频接口文档','book')
  add('images','/batch-image','批量生图','image')
  if (app.cachedPublicSettings?.available_channels_enabled === true) add('monitor','/available-channels','可用渠道','server')
  pages.push({path:'/profile',label:'个人资料与安全',icon:'user',group:'账户'})
  if (showMCP.value) pages.push({path:'/settings/mcp',label:'MCP 连接',icon:'mcp',group:'账户'})
  const query=term.value.trim().toLowerCase().replace(/用量分析|用量|调用明细|消耗/g,'使用记录').replace(/^key$/,'密钥')
  return pages.filter(p=>(p.label+' '+p.path+' '+p.group).toLowerCase().includes(query))
})
function showFinder(){
  dismiss()
  term.value=''
  position.value=0
  finder.value?.showModal()
  nextTick(()=>{
    findInput.value?.focus()
    finder.value?.querySelector('nav')?.scrollTo(0,0)
  })
}
function move(delta:number){
  const n=matches.value.length
  if(!n)return
  position.value=(position.value+delta+n)%n
  nextTick(()=>finder.value?.querySelector('.selected')?.scrollIntoView({block:'nearest'}))
}
function goToResult(e:KeyboardEvent){
  if (e.isComposing || e.keyCode===229) return
  const entry=matches.value[position.value]
  if(!entry)return
  finder.value?.close()
  void router.push(entry.path)
}
function keyboard(e:KeyboardEvent){
  if(!(e.ctrlKey || e.metaKey) || e.key.toLowerCase()!=='k' || e.altKey || e.isComposing) return
  if(document.querySelector('dialog[open],.modal-overlay')) return
  e.preventDefault()
  showFinder()
}
function dismiss() {
  popup.value = ''
  if (expanded.value) {
    expanded.value = false
    headerToggle.value?.focus({preventScroll:true})
  }
}
function toggle(next: string) { popup.value = popup.value === next ? '' : next }
function toggleNav() {
  if (mobile.value) {
    if (expanded.value) return dismiss()
    expanded.value = true
    nextTick(() => railToggle.value?.focus({preventScroll:true}))
    return
  }
  compact.value = !compact.value
  if (preferenceKey.value) {
    try { localStorage.setItem(preferenceKey.value, compact.value ? 'compact' : 'open') }
    catch { /* Keep the current display even if it cannot be saved. */ }
  }
}
function outside(e: Event) {
  if (!actions.value?.contains(e.target as Node)) popup.value = ''
}
let refreshNews: ReturnType<typeof setInterval>
onMounted(() => {
  refreshNews = setInterval(() => {
    if (auth.isAuthenticated && !document.hidden) void news.fetchAnnouncements()
  }, 60_000)
  document.addEventListener('pointerdown', outside)
  document.addEventListener('keydown', keyboard)
})
onBeforeUnmount(() => {
  clearInterval(refreshNews)
  document.removeEventListener('pointerdown', outside)
  document.removeEventListener('keydown', keyboard)
})
</script>
