<template>
  <!-- Custom Home Content: Full Page Mode -->
  <div v-if="hasHomeContent" class="min-h-screen" :inert="loginOpen">
    <iframe
      v-if="isHomeContentUrl"
      :src="homeContent.trim()"
      class="h-screen w-full border-0"
      allowfullscreen
    ></iframe>
    <div v-else v-html="homeContent"></div>
  </div>

  <!-- Compact Home Page -->
  <div
    v-else-if="compactHomeEnabled"
    :inert="loginOpen"
    data-testid="compact-home"
    class="flex min-h-screen flex-col bg-gray-50 text-gray-900 dark:bg-dark-950 dark:text-white"
  >
    <header class="border-b border-gray-200 px-4 py-4 sm:px-6 dark:border-dark-800">
      <nav class="mx-auto flex max-w-5xl flex-wrap items-center justify-between gap-3 sm:gap-4">
        <div class="flex min-w-0 flex-1 items-center gap-3">
          <img :src="siteLogo || '/logo.svg'" alt="Logo" class="h-9 w-9 shrink-0 rounded-lg object-contain" />
          <span class="min-w-0 truncate text-base font-semibold">{{ siteName }}</span>
        </div>
        <div class="flex max-w-full shrink-0 flex-wrap items-center justify-end gap-2">
          <router-link
            v-if="canAccessModelPlaza"
            to="/model-plaza"
            class="inline-flex min-h-10 shrink-0 items-center justify-center rounded-lg px-3 py-2 text-sm font-medium text-gray-600 hover:bg-gray-100 dark:text-dark-300 dark:hover:bg-dark-800"
          >
            模型广场
          </router-link>
          <a
            v-if="docUrl"
            :href="docUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-gray-500 hover:bg-gray-100 dark:text-dark-400 dark:hover:bg-dark-800"
            :title="t('home.viewDocs')"
          >
            <Icon name="book" size="md" />
          </a>
          <button
            type="button"
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-gray-500 hover:bg-gray-100 dark:text-dark-400 dark:hover:bg-dark-800"
            :title="isDark ? t('home.switchToLight') : t('home.switchToDark')"
            :aria-label="isDark ? t('home.switchToLight') : t('home.switchToDark')"
            @click="toggleTheme"
          >
            <Icon v-if="isDark" name="sun" size="md" />
            <Icon v-else name="moon" size="md" />
          </button>
          <router-link
            :to="entryPath"
            @click.capture="openLogin($event)"
            class="inline-flex min-h-10 shrink-0 items-center justify-center rounded-lg bg-gray-900 px-4 py-2 text-sm font-medium text-white hover:bg-gray-800 dark:bg-white dark:text-gray-900 dark:hover:bg-gray-200"
          >
            {{ isAuthenticated ? t('home.dashboard') : t('home.login') }}
          </router-link>
        </div>
      </nav>
    </header>

    <main class="flex min-w-0 flex-1 items-center justify-center px-4 py-16 sm:px-6">
      <div class="min-w-0 max-w-2xl text-center">
        <img :src="siteLogo || '/logo.svg'" alt="Logo" class="mx-auto mb-6 h-20 w-20 rounded-2xl object-contain" />
        <h1 class="[overflow-wrap:anywhere] text-3xl font-bold md:text-4xl">{{ siteName }}</h1>
        <p class="mt-4 whitespace-pre-wrap [overflow-wrap:anywhere] text-base text-gray-600 dark:text-dark-300">{{ siteSubtitle }}</p>
        <router-link
          :to="entryPath"
          @click.capture="openLogin($event)"
          class="mt-8 inline-flex min-h-10 items-center justify-center rounded-lg bg-primary-600 px-5 py-2.5 text-sm font-medium text-white hover:bg-primary-700"
        >
          {{ isAuthenticated ? t('home.goToDashboard') : t('home.login') }}
        </router-link>
      </div>
    </main>

    <footer class="min-w-0 border-t border-gray-200 px-4 py-5 text-center text-sm text-gray-500 [overflow-wrap:anywhere] sm:px-6 dark:border-dark-800 dark:text-dark-400">
      &copy; {{ currentYear }} {{ siteName }}
    </footer>
  </div>

  <div v-else ref="stage" class="lingqu-home" data-testid="default-home" :lang="locale" :inert="loginOpen"
       :class="{ daylight: !isDark, showing, gallery: screen === 1, backwards, paused: !running, reduced }"
       :data-screen="screen + 1" @wheel="wheel">
    <header class="mast">
      <button type="button" class="brand" @click="home">
        <PublicImage :src="homeMark" :asset-key="homeMark === orbitMark ? 'brand/mark.svg' : undefined" width="38" height="38" alt="" />
        <strong>{{ siteName }}</strong>
      </button>
      <nav :aria-label="en ? 'Navigation' : '首页导航'">
        <ThemeButton :light-label="t('home.switchToLight')" :dark-label="t('home.switchToDark')" />
        <router-link v-if="canAccessModelPlaza" to="/model-plaza">{{ en ? 'Models' : '模型广场' }}</router-link>
        <a v-if="docUrl" :href="docUrl" rel="noopener noreferrer" target="_blank">{{ en ? 'Docs' : '文档' }}</a>
        <router-link class="login" :to="entryPath" :aria-haspopup="isAuthenticated ? undefined : 'dialog'"
                     @click.capture="openLogin($event)">{{ isAuthenticated ? t('home.dashboard') : t('home.login') }}</router-link>
      </nav>
    </header>

    <main ref="scene" class="stage" @pointerdown.capture="startSwipe" @pointerup.capture="endSwipe"
          @pointercancel.capture="swipe = undefined" @click.capture="guardClick">
      <div class="space" aria-hidden="true"></div>
      <svg class="grid-sky" viewBox="0 0 1440 900" preserveAspectRatio="none" fill="none" aria-hidden="true">
        <path v-for="i in 39" :key="'x'+i" :d="`M ${i*36} -20 Q ${720+(i*36-720)*1.36} 450 ${i*36} 920`" />
        <path v-for="i in 31" :key="'y'+i" :d="`M 0 ${450+(i-16)*47} Q 720 ${450+(i-16)*14} 1440 ${450+(i-16)*47}`" />
      </svg>

      <section class="hero" :inert="showing" :aria-hidden="showing" :aria-label="siteName">
        <ModelOrbit ref="planet" :running="running && !showing" :models="models" :selected="selected"
                    @select="choose" @hold="holding = $event" @enter="enter" />
        <div ref="sides" class="side-pair">
          <button v-for="(item, side) in pair" :key="side" type="button" class="focus-model"
                  :class="item.key" :aria-pressed="selected === item.key"
                  @click="choose(item.key)" @pointerenter="holding = true" @pointerleave="holding = false">
            <span class="landing" aria-hidden="true">
              <svg class="trail" width="1" height="1" fill="none"><path pathLength="1" /></svg>
              <span class="glyph"><ModelIcon :model="item.iconModel" size="36px" /></span>
            </span>
            <span class="company">{{ item.category }}</span>
            <strong>{{ item.name }} <Icon name="arrowRight" size="sm" /></strong>
            <span class="specialty">{{ item.desc }}</span>
          </button>
        </div>

        <div class="stage-copy" :aria-live="selected ? 'polite' : 'off'">
          <div :key="selected || slide" class="headline">
            <span class="lead">{{ focused?.category || story.lead }}</span>
            <h1 :aria-label="focused?.name || story.title">
              <span v-for="(char, i) in focused?.name || story.title" :key="i"
                    aria-hidden="true" :style="{ '--i': i }">{{ char }}</span>
            </h1>
            <p>{{ focused?.desc || story.line }}<br />{{ focused ? (en ? 'Try it in your workspace.' : '在工作台里试试这个模型。') : story.sub }}</p>
          </div>
          <div class="actions">
            <router-link class="primary" :to="focused ? entryPath : destination" :aria-haspopup="isAuthenticated ? undefined : 'dialog'"
                         @click.capture="openLogin($event, focused ? '' : story.path)">
              {{ focused ? (en ? 'Open console' : '进入控制台') : story.action }} <Icon name="arrowRight" size="sm" />
            </router-link>
            <button v-if="focused" type="button" @click="choose('')">
              {{ en ? 'Back' : '返回概览' }} <Icon name="x" size="sm" />
            </button>
            <button v-else type="button" @click="enter"><Icon name="play" size="sm" />{{ en ? 'Showreel' : '作品展映' }}</button>
          </div>
          <div class="dots" v-if="!focused">
            <button v-for="(entry, i) in stories" :key="i" type="button" :aria-label="entry.title"
                    :aria-current="slide === i ? 'true' : undefined" @click="changeStory(i)"></button>
          </div>
        </div>
      </section>

      <ArtShowcase :active="screen === 1" :index="art" :en="en" :running="running"
                   :reduced="reduced" @step="turn" @select="jump" />
      <PromptStudio v-if="studioVisited" :active="screen === 2" :index="art" :en="en"
                    :authenticated="isAuthenticated" @select="jump" @login="openLogin($event, '/images')" />
      <ModelGateway v-if="gatewayVisited" :active="screen === 3" :index="modelIndex" :models="models"
                    :en="en" :running="running" :authenticated="isAuthenticated" :base-url="apiUrl"
                    @select="modelIndex = $event" @login="openLogin($event, '/keys')" />
      <div v-if="visited" :key="String(showing)" class="portal" aria-hidden="true"><PublicImage :src="homeMark" :asset-key="homeMark === orbitMark ? 'brand/mark.svg' : undefined" alt="" /></div>
    </main>

    <nav class="chapters" :aria-label="en ? 'Sections' : '首页分屏'">
      <button v-for="(name, i) in screens" :key="i" type="button" :aria-label="name"
              :aria-current="i === screen ? 'page' : undefined" @click="go(i)">
        <span>{{ name }}</span>
      </button>
    </nav>
    <footer>
      <button v-show="screen !== 1" type="button" class="playback" @click="paused = !paused"
              :aria-label="pauseLabel" :title="pauseLabel">
        <Icon v-if="paused" name="play" size="sm" />
        <svg v-else width="18" height="18" viewBox="0 0 18 18" fill="currentColor" aria-hidden="true">
          <rect x="4" y="3" width="3" height="12" rx="1.5"/><rect x="11" y="3" width="3" height="12" rx="1.5"/>
        </svg>
      </button>
      <button v-show="!showing" type="button" class="guide" @click="enter">
        <svg width="16" height="23" viewBox="0 0 16 23" stroke="currentColor" fill="none">
          <rect x="1" y="1" width="14" height="21" rx="7" /><path d="M8 6v4" stroke-width="2" stroke-linecap="round" />
        </svg>
        <span class="desktop-tip">{{ en ? 'Drag to rotate · Scroll for the gallery' : '拖动旋转 · 下滑看作品' }}</span>
        <span class="touch-tip">{{ en ? 'Drag to rotate · Swipe up' : '拖动旋转 · 上滑看作品' }}</span>
      </button>
      <button v-if="screen === 1" type="button" class="guide browse" @click="turn(1)">
        <Icon name="chevronLeft" size="sm" />{{ en ? 'Browse the reel' : '左右滑动切换作品' }}<Icon name="chevronRight" size="sm" />
      </button>
      <button type="button" class="mode" @click="go((screen + 1) % screens.length)">
        <Icon :name="screen === 3 ? 'globe' : screen === 0 ? 'image' : 'arrowDown'" size="sm" />
        {{ screen === 3 ? (en ? 'Globe' : '返回地球') : screens[screen + 1] }}
      </button>
    </footer>
  </div>
  <Teleport to="body">
    <Transition name="signin" mode="out-in" appear>
      <RegisterView v-if="loginOpen && (registerEntry || registering)"
                    :logo="homeMark" :redirect="loginTarget" :register-entry="registerEntry"
                    @switch="registering = false" @close="closeLogin" />
      <LoginView v-else-if="loginOpen" :logo="homeMark" :redirect="loginTarget" :login-entry="loginEntry"
                 @switch="registering = true" @close="closeLogin" />
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore, useAppStore } from '@/stores'
import Icon from '@/components/icons/Icon.vue'
import ThemeButton from '@/components/layout/ThemeButton.vue'
import { isDark, toggleTheme } from '@/composables/useAppearance'
import ModelIcon from '@/components/common/ModelIcon.vue'
import { DEFAULT_SITE_LOGO, resolveBrandLogo, resolveBrandName } from '@/constants/brand'
import { sanitizeUrl } from '@/utils/url'
import ArtShowcase from '@/components/home/ArtShowcase.vue'
import PromptStudio from '@/components/home/PromptStudio.vue'
import ModelGateway from '@/components/home/ModelGateway.vue'
import ModelOrbit from '@/components/home/ModelOrbit.vue'
import { useOrbitPair } from '@/components/home/useOrbitPair'
import orbitMark from '@/components/home/mark.svg'
import PublicImage from '@/components/common/PublicImage.vue'
import { works } from '@/components/home/works'
import i18n from '@/i18n'

const LoginView = defineAsyncComponent(() => import('@/views/auth/LoginView.vue'))
const RegisterView = defineAsyncComponent(() => import('@/views/auth/RegisterView.vue'))
const props = defineProps<{ loginEntry?: boolean, registerEntry?: boolean }>()
const registering = ref(false)
const loginTarget = ref<string>()
const loginOpen = computed(() => props.loginEntry || props.registerEntry || loginTarget.value !== undefined)
let opener: HTMLElement | null = null

// Keep hrefs for new tabs and direct links. A normal click stays on this scene.
function openLogin(event: MouseEvent, target = '') {
  if (isAuthenticated.value || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
  event.preventDefault()
  opener = event.currentTarget as HTMLElement
  loginTarget.value = target
}

function closeLogin() {
  loginTarget.value = undefined
  registering.value = false
  nextTick(() => {
    opener?.focus({ preventScroll: true })
    opener = null
  })
}

const authStore = useAuthStore()
const appStore = useAppStore()
const { t } = useI18n()
const locale = computed(() => String(i18n.global.locale.value))

const siteName = computed(() => resolveBrandName(appStore.cachedPublicSettings?.site_name || appStore.siteName))
const siteSubtitle = computed(() => appStore.cachedPublicSettings?.site_subtitle || 'AI API Gateway Platform')
const siteLogo = computed(() =>
  sanitizeUrl(
    resolveBrandLogo(appStore.cachedPublicSettings?.site_logo || appStore.siteLogo) || DEFAULT_SITE_LOGO,
    { allowRelative: true, allowDataUrl: true }
  )
)
const docUrl = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.doc_url || appStore.docUrl || ''))
const homeContent = computed(() => appStore.cachedPublicSettings?.home_content || '')
const hasHomeContent = computed(() => homeContent.value.trim().length > 0)
const compactHomeEnabled = computed(() => appStore.cachedPublicSettings?.compact_home_enabled === true)
const currentYear = computed(() => new Date().getFullYear())
const isAuthenticated = computed(() => authStore.isAuthenticated)
const isAdmin = computed(() => authStore.isAdmin)
const dashboardPath = computed(() => (isAdmin.value ? '/admin/dashboard' : '/dashboard'))
const entryPath = computed(() => (isAuthenticated.value ? dashboardPath.value : '/login'))
const modelPlazaEnabled = computed(() => appStore.cachedPublicSettings?.model_plaza_enabled === true)
const modelPlazaRequiresAuth = computed(() => appStore.cachedPublicSettings?.model_plaza_require_auth === true)
const canAccessModelPlaza = computed(() => modelPlazaEnabled.value && (!modelPlazaRequiresAuth.value || isAuthenticated.value))

const homeMark = computed(() => siteLogo.value && siteLogo.value !== DEFAULT_SITE_LOGO ? siteLogo.value : orbitMark)
const isHomeContentUrl = computed(() => {
  const content = homeContent.value.trim()
  return content.startsWith('http://') || content.startsWith('https://')
})

const models = computed(() => locale.value === 'en'
  ? [
      { key: 'gpt', iconModel: 'gpt-4o', name: 'GPT', desc: 'General creation, code and reasoning', category: 'OpenAI' },
      { key: 'claude', iconModel: 'claude-3-5-sonnet', name: 'Claude', desc: 'Long context and structured tasks', category: 'Anthropic' },
      { key: 'gemini', iconModel: 'gemini-1.5-pro', name: 'Gemini', desc: 'Multimodal work and long context', category: 'Google' },
      { key: 'kimi', iconModel: 'kimi-k2', name: 'Kimi', desc: 'Chinese documents and research', category: 'Moonshot' },
      { key: 'glm', iconModel: 'glm-4-plus', name: 'GLM', desc: 'Chinese understanding and tool use', category: 'Zhipu' },
      { key: 'qwen', iconModel: 'qwen-max', name: 'Qwen', desc: 'Chinese workflows and code generation', category: 'Alibaba' },
      { key: 'deepseek', iconModel: 'deepseek-v3', name: 'DeepSeek', desc: 'Efficient reasoning and coding', category: 'DeepSeek' },
    ] as const
  : [
      { key: 'gpt', iconModel: 'gpt-4o', name: 'GPT', desc: '通用创作、代码与复杂推理', category: 'OpenAI' },
      { key: 'claude', iconModel: 'claude-3-5-sonnet', name: 'Claude', desc: '长文本理解与结构化任务', category: 'Anthropic' },
      { key: 'gemini', iconModel: 'gemini-1.5-pro', name: 'Gemini', desc: '多模态处理与超长上下文', category: 'Google' },
      { key: 'kimi', iconModel: 'kimi-k2', name: 'Kimi', desc: '中文长文档与深度研究', category: 'Moonshot' },
      { key: 'glm', iconModel: 'glm-4-plus', name: 'GLM', desc: '中文理解、推理与工具调用', category: '智谱' },
      { key: 'qwen', iconModel: 'qwen-max', name: 'Qwen', desc: '中文场景与代码生成', category: '通义千问' },
      { key: 'deepseek', iconModel: 'deepseek-v3', name: 'DeepSeek', desc: '高性价比推理与代码能力', category: 'DeepSeek' },
    ] as const)

const en = computed(() => locale.value === 'en')
const stage = ref<HTMLElement>()
const planet = ref<InstanceType<typeof ModelOrbit>>()
const slide = ref(0)
const art = ref(0)
const screens = computed(() => en.value
  ? ['Model globe', 'Showreel', 'Behind the art', 'Model API']
  : ['模型地球', '作品展映', '创作拆解', '模型接入'])
const screen = ref(0)
const scene = ref<HTMLElement>()
const showing = computed(() => screen.value !== 0)
const backwards = ref(false)
const studioVisited = ref(false)
const gatewayVisited = ref(false)
const modelIndex = ref(0)
const apiUrl = computed(() => (appStore.cachedPublicSettings?.api_base_url || window.location.origin).replace(/\/+$/, ''))
const visited = ref(false)
const selected = ref('')
const holding = ref(false)
const media = window.matchMedia('(prefers-reduced-motion: reduce)')
const reduced = ref(media.matches)
const paused = ref(media.matches)
const visible = ref(!document.hidden)
const running = computed(() => visible.value && !paused.value && !loginOpen.value)
const pauseLabel = computed(() => paused.value ? (en.value ? 'Play' : '播放动画') : (en.value ? 'Pause' : '暂停动画'))

const stories = computed(() => en.value ? [
  { lead: 'Turn words into', title: 'Imagery', line: 'From the first sketch to a finished image.', sub: 'Describe the scene, light and feeling.', action: 'Create image', path: '/images' },
  { lead: 'Set a scene', title: 'In motion', line: 'Start with a frame and direct the camera.', sub: 'Shape the action, pace and light.', action: 'Make a video', path: '/videos' },
  { lead: 'From one key to', title: 'Many AIs', line: 'Connect GPT, Claude and Gemini.', sub: 'Use the OpenAI SDK you already know.', action: 'Get API key', path: '/keys' },
  { lead: 'Bring ideas', title: 'To life', line: 'Build your story with images and video.', sub: 'Keep each shot in one workspace.', action: 'Open studio', path: '/videos?tab=story' },
] : [
  { lead: '用一句话', title: '画出想象', line: '给出场景、光线和氛围，', sub: '让脑海里的画面有了第一稿。', action: '开始绘图', path: '/images' },
  { lead: '从一帧到一幕', title: '让画面动起来', line: '从一张图起步，安排动作和运镜，', sub: '让每个镜头接着讲故事。', action: '制作视频', path: '/videos' },
  { lead: '一个 API Key', title: '调用多种模型', line: '用熟悉的 OpenAI SDK，', sub: '接入 GPT、Claude 和 Gemini。', action: '获取密钥', path: '/keys' },
  { lead: '从灵感出发', title: '创作分镜', line: '用文字构思，用图像定调，', sub: '在同一个工作台完成镜头设计。', action: '进入工作台', path: '/videos?tab=story' },
])
const story = computed(() => stories.value[slide.value])
const destination = computed(() => isAuthenticated.value ? story.value.path : '/login?redirect=' + story.value.path)
const focused = computed(() => models.value.find(model => model.key === selected.value))
const sides = ref<HTMLElement>()
const featured = useOrbitPair(sides, slide, computed(() => running.value && !showing.value && !reduced.value))
const pair = computed(() => featured.value.map(index => models.value[index]))

function choose(key: string) {
  const index = models.value.findIndex(item => item.key === key)
  if (index >= 0) modelIndex.value = index
  selected.value = selected.value === key ? '' : key
}
function changeStory(next: number) {
  selected.value = ''
  slide.value = (next + stories.value.length) % stories.value.length
}
function go(next: number) {
  if (loginOpen.value || next === screen.value || next < 0 || next >= screens.value.length) return
  const restoreFocus = scene.value?.contains(document.activeElement)
  visited.value = true
  backwards.value = next < screen.value
  if (next === 2) studioVisited.value = true
  if (next === 3) gatewayVisited.value = true
  holding.value = false
  screen.value = next
  if (restoreFocus) nextTick(() => {
    stage.value?.querySelector<HTMLButtonElement>('.chapters [aria-current]')?.focus({ preventScroll: true })
  })
}
function enter() {
  go(1)
}
function home() {
  go(0)
  modelIndex.value = 0
  art.value = 0
  changeStory(0)
  planet.value?.reset?.()
}
function jump(index: number) {
  art.value = Math.max(0, Math.min(works.length - 1, index))
}
function turn(delta: number) {
  if (screen.value === 0) changeStory(slide.value + delta)
  else if (screen.value === 3) modelIndex.value = (modelIndex.value + delta + models.value.length) % models.value.length
  else jump((art.value + delta + works.length) % works.length)
}

// Vertical gestures change sections. Horizontal gestures belong to the active exhibit.
let swipe: { x: number, y: number, id: number, page: number, slider: boolean } | undefined
let swiped = false
function guardClick(event: MouseEvent) {
  if (!swiped || !event.detail) return
  event.preventDefault()
  event.stopPropagation()
}
function startSwipe(event: PointerEvent) {
  swiped = false
  const target = event.target as HTMLElement
  // The globe handles rotation and its own upward swipe. Cover the buttons over it too.
  if ((screen.value === 0 && (event.pointerType !== 'touch' || target.closest('.orbit-stage'))) ||
      event.button !== 0 || !event.isPrimary || loginOpen.value) {
    swipe = undefined
    return
  }
  swipe = { x: event.clientX, y: event.clientY, id: event.pointerId, page: screen.value, slider: !!target.closest('.compare') }
}
function endSwipe(event: PointerEvent) {
  const start = swipe
  swipe = undefined
  if (!start || start.id !== event.pointerId || start.page !== screen.value) return
  const x = start.x - event.clientX
  const y = start.y - event.clientY
  if (Math.abs(y) > 52 && Math.abs(y) > Math.abs(x) * 1.25) {
    swiped = true
    go(screen.value + Math.sign(y))
  } else if (screen.value > 1 && !start.slider && Math.abs(x) > 52 && Math.abs(x) > Math.abs(y) * 1.25) {
    swiped = true
    turn(Math.sign(x))
  }
}

let lastTime = -Infinity
let lastDelta = 0
let lastTurn = -Infinity
let distance = 0
function wheel(event: WheelEvent) {
  if (loginOpen.value || event.ctrlKey || event.metaKey || event.shiftKey) return
  event.preventDefault()
  const { deltaX, deltaY, timeStamp } = event
  const horizontal = Math.abs(deltaX) > Math.abs(deltaY)
  const delta = (horizontal ? deltaX : deltaY) * (event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? innerHeight : 1)
  if (!delta) return
  // Ignore the decaying tail of a trackpad gesture after a turn.
  const same = timeStamp - lastTime < 165 && Math.sign(delta) === Math.sign(lastDelta)
  const tail = same && Math.abs(delta) < 55 && Math.abs(delta) <= Math.abs(lastDelta) + 2
  lastTime = timeStamp
  lastDelta = delta
  if (timeStamp - lastTurn < 510 || (tail && timeStamp - lastTurn < 1400)) return
  distance = same ? distance + delta : delta
  if (Math.abs(distance) < 16) return
  distance = 0
  if (horizontal) turn(Math.sign(delta))
  else go(screen.value + Math.sign(delta))
  lastTurn = timeStamp
}

function keys(event: KeyboardEvent) {
  if (loginOpen.value || event.altKey || event.ctrlKey || event.metaKey || event.defaultPrevented) return
  const { key } = event
  if (key === 'Escape') {
    if (showing.value) go(0)
    else choose('')
    return
  }
  if (event.target instanceof HTMLInputElement && !['PageUp', 'PageDown'].includes(key)) return
  const forward = ['ArrowRight', 'ArrowDown', 'PageDown'].includes(key)
  if (!forward && !['ArrowLeft', 'ArrowUp', 'PageUp', 'Home', 'End'].includes(key)) return
  event.preventDefault()
  if (event.repeat) return
  if (key === 'Home' || key === 'End') go(key === 'Home' ? 0 : screens.value.length - 1)
  else if (key === 'ArrowLeft' || key === 'ArrowRight') turn(forward ? 1 : -1)
  else go(screen.value + (forward ? 1 : -1))
}
function visibility() { visible.value = !document.hidden }
function motion() { reduced.value = paused.value = media.matches }

watch(stage, (element, _, clean) => {
  if (!element) return
  window.addEventListener('keydown', keys)
  media.addEventListener?.('change', motion)
  document.addEventListener('visibilitychange', visibility)
  clean(() => {
    window.removeEventListener('keydown', keys)
    media.removeEventListener?.('change', motion)
    document.removeEventListener('visibilitychange', visibility)
  })
})

const playing = computed(() => stage.value && running.value && !showing.value && !selected.value && !holding.value)
watch([playing, slide], ([active], _, clean) => {
  if (!active) return
  const id = window.setTimeout(() => changeStory(slide.value + 1), 6500)
  clean(() => window.clearTimeout(id))
})

onMounted(() => {
  authStore.checkAuth()
  if (!appStore.publicSettingsLoaded) {
    appStore.fetchPublicSettings()
  }
})
</script>

<style scoped src="./home.css"></style>
