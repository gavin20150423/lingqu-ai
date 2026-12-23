<template>
  <UserWorkspaceLayout>
    <section class="mc" aria-label="模型中心">
      <header class="mc-bar">
        <nav aria-label="模型类型" class="mc-tabs">
          <button v-for="tab in tabs" :key="tab.key" :aria-pressed="kind === tab.key" @click="kind = tab.key">
            <CenterStar v-if="tab.key === 'liked'" :on="kind === 'liked'"/>
            <Icon v-else :name="tab.icon" size="sm"/>
            {{ tab.label }}<small>{{ counts[tab.key] }}</small>
          </button>
        </nav>
        <div class="mc-tools">
          <label class="mc-search">
            <Icon name="search" size="sm"/>
            <input ref="searchBox" v-model="query" type="search" aria-label="搜索模型" placeholder="搜索模型、厂商、分组" @keydown.esc="query = ''"/>
            <kbd v-if="!query">/</kbd>
          </label>
          <button class="mc-square" aria-label="刷新模型和价格" title="刷新模型和价格" :disabled="busy" @click="refresh">
            <Icon name="refresh" :class="{ 'animate-spin': busy }" size="sm"/>
          </button>
        </div>
      </header>
      <div class="mc-filters">
        <div class="mc-brands" aria-label="厂商">
          <button :aria-pressed="!vendor" @click="vendor = ''">全部厂商</button>
          <button v-for="b in brands" :key="b.name" :aria-pressed="vendor === b.name" @click="vendor = vendor === b.name ? '' : b.name">
            <ModelIcon :model="b.id" size="16px"/>{{ b.name }}
          </button>
        </div>
        <div class="mc-pickers">
          <label class="mc-picker mc-vendor">
            <Icon name="cube" size="sm"/>
            <select v-model="vendor" aria-label="按厂商筛选">
              <option value="">全部厂商</option>
              <option v-for="b in brands" :key="b.name" :value="b.name">{{ b.name }}</option>
            </select>
            <Icon name="chevronDown" size="xs"/>
          </label>
          <label class="mc-picker">
            <Icon name="server" size="sm"/>
            <select v-model="group" aria-label="按分组筛选">
              <option :value="0">全部分组</option>
              <option v-for="g in groups" :key="g.id" :value="g.id">{{ groupLabel(g) }}</option>
            </select>
            <Icon name="chevronDown" size="xs"/>
          </label>
          <label class="mc-picker">
            <Icon name="arrowsUpDown" size="sm"/>
            <select v-model="sort" aria-label="排序">
              <option value="default">默认排序</option>
              <option v-if="hasTokens || sort === 'input'" value="input">输入价最低</option>
              <option v-if="hasTokens || sort === 'output'" value="output">输出价最低</option>
              <option value="name">按名称 A–Z</option>
            </select>
            <Icon name="chevronDown" size="xs"/>
          </label>
        </div>
      </div>
      <div class="mc-meta">
        <span aria-live="polite"><b>{{ results.length }}</b> 个模型</span>
        <span class="mc-hint">{{ hasTokens ? '价格已含当前倍率' : '按模型规格查看单价' }}<template v-if="hasMultiple"> · 同一模型可在详情切换分组</template></span>
        <button v-if="query || vendor || group || kind !== 'all' || sort !== 'default'" class="mc-link" @click="clear">清空筛选</button>
        <div class="mc-display">
          <span v-if="hasTokens">每</span>
          <div v-if="hasTokens" class="mc-segment">
            <button v-for="n in [1e3, 1e6]" :key="n" :aria-pressed="n === unit" :aria-label="n === 1e3 ? '每千 Token' : '每百万 Token'" @click="unit = n">{{ n === 1e3 ? '1K' : '1M' }}</button>
          </div>
          <span v-if="hasTokens">Token</span>
          <div class="mc-segment mc-views">
            <button :aria-pressed="!compact" aria-label="卡片视图" title="卡片视图" @click="compact = false"><Icon name="grid" size="sm"/></button>
            <button :aria-pressed="compact" aria-label="列表视图" title="列表视图" @click="compact = true"><Icon name="menu" size="sm"/></button>
          </div>
        </div>
      </div>
      <div v-if="busy" class="mc-grid" role="status" aria-label="正在加载模型">
        <div v-for="i in 6" :key="i" class="mc-skeleton"/>
      </div>
      <div v-else-if="failed || !results.length" class="mc-empty">
        <Icon :name="failed ? 'exclamationCircle' : 'cube'" size="xl"/>
        <strong>{{ failed ? '模型加载失败' : !groups.length ? '当前账号暂无可用模型' : kind === 'liked' && !favorites.length ? '还没有收藏模型' : '没有匹配的模型' }}</strong>
        <button v-if="failed || !groups.length" class="mc-link" @click="refresh">重新加载</button>
        <button v-else class="mc-link" @click="clear">查看全部模型</button>
      </div>
      <div v-else :class="compact ? 'mc-list' : 'mc-grid'">
        <article v-for="{item, quote, stat, link, period} in visible" :key="item.id" class="mc-card" :style="{ '--tone': item.color }">
          <button class="mc-hit" :aria-label="'查看 ' + item.title + ' 详情'" @click="open(item)"/>
          <CenterLogo :item="item"/>
          <button class="mc-star" :aria-label="(favorites.includes(item.id) ? '取消收藏 ' : '收藏 ') + item.title"
            :aria-pressed="favorites.includes(item.id)" @click="toggle(item.id)"><CenterStar :on="favorites.includes(item.id)"/></button>
          <div class="mc-tags">
            <span class="mc-type">{{ kinds[item.kind] }}</span>
            <span v-if="item.offer.model.context_window">{{ contextLabel(item.offer.model.context_window) }} 上下文</span>
            <span v-if="item.offer.price.tiered">{{ item.offer.price.mode === 'token' ? '阶梯计费' : '多规格' }}</span>
            <span v-if="period" :class="period === '低谷' ? 'mc-low' : 'mc-peak'">{{ period }}</span>
            <span v-if="item.offer.group.subscription_type === 'subscription'">订阅</span>
            <span class="mc-group">{{ groupLabel(item.offer.group) }}</span>
            <span v-if="item.offers.length > 1" class="mc-more">+{{ item.offers.length - 1 }} 组</span>
          </div>
          <div class="mc-quote">
            <template v-if="quote">
              <div><small>{{ quote.label }}</small><b>{{ quote.value }}</b><small v-if="!quote.output">{{ quote.suffix }}</small></div>
              <div v-if="quote.output"><small>输出</small><b>{{ quote.output }}</b></div>
            </template>
            <span v-else>暂无报价</span>
            <div v-if="!item.offer.model.video_tariffs?.length" class="mc-rate"><small>倍率</small><b>×{{ +item.offer.price.rate.toFixed(6) }}</b></div>
          </div>
          <footer class="mc-foot">
            <span v-if="item.kind === 'chat' && stat.state === 'ready'" class="mc-sample" :class="(stat.point?.success_rate ?? 0) >= .95 ? 'good' : 'warn'">
              <Icon name="chart" size="sm"/>
              24h 成功率 {{ success(stat.point?.success_rate) }}
            </span>
            <span v-else-if="item.offer.price.read != null" class="mc-sample"><Icon name="database" size="sm"/>缓存读取 {{ money(item.offer.price.read, unit) }}</span>
            <span v-else class="mc-sample"><Icon name="cube" size="sm"/>{{ item.brand }}</span>
            <span class="mc-spacer"/>
            <button @click="open(item)">详情</button>
            <RouterLink v-if="link" :to="link.to">{{ link.text }} <Icon name="arrowRight" size="xs"/></RouterLink>
            <button v-else class="mc-link" @click="open(item, true)">API 接入 <Icon name="arrowRight" size="xs"/></button>
          </footer>
        </article>
      </div>
      <div ref="sentinel" class="mc-sentinel" aria-hidden="true"/>
      <dialog ref="drawer" class="mc-drawer" aria-labelledby="mc-heading" @click.self="close" @close="selected = ''">
        <div v-if="current && chosen" class="mc-inner" :style="{ '--tone': current.color }">
          <header>
            <strong id="mc-heading">模型详情</strong>
            <button class="mc-square" aria-label="关闭详情" autofocus @click="close"><Icon name="x" size="sm"/></button>
          </header>
          <div class="mc-scroll">
            <CenterLogo :item="current" large/>
            <p class="mc-description">{{ current.brand }} · {{ kinds[current.kind] }}<template v-if="chosen.model.context_window"> · 上下文 {{ chosen.model.context_window.toLocaleString() }} Token</template></p>
            <div class="mc-groups" aria-label="报价分组">
              <button v-for="o in current.offers" :key="o.group.id" :aria-pressed="chosen.group.id === o.group.id" @click="chosenId = o.group.id">
                {{ groupLabel(o.group) }} <small v-if="!o.model.video_tariffs?.length">×{{ +o.price.rate.toFixed(6) }}</small>
              </button>
            </div>
            <div class="mc-stats" v-if="current.kind === 'chat' && chosenStat">
              <div><small>24h 成功率</small><b>{{ chosenStat.state === 'ready' ? success(chosenStat.point?.success_rate) : sampling[chosenStat.state].replace('近 24h ', '') }}</b></div>
              <div><small>平均首字</small><b>{{ latency(chosenStat.point?.ttft_ms) }}</b></div>
              <div><small>平均耗时</small><b>{{ latency(chosenStat.point?.avg_ms) }}</b></div>
            </div>
            <nav class="mc-tabs" aria-label="模型信息">
              <button :aria-pressed="!guide" @click="guide = false"><Icon name="calculator" size="sm"/>价格与估算</button>
              <button :aria-pressed="guide" @click="guide = true"><Icon name="terminal" size="sm"/>API 接入</button>
            </nav>
            <ApiGuide v-if="guide" :key="chosen.group.id" :model="chosen.model" :group="chosen.group"/>
            <PriceDetails v-else :key="chosen.group.id" :model="chosen.model" :group="chosen.group" :now="now" :unit="unit" :zone="zone"/>
          </div>
          <footer>
            <button class="mc-like" :aria-pressed="favorites.includes(current.id)" @click="toggle(current.id)">
              <CenterStar :on="favorites.includes(current.id)"/>{{ favorites.includes(current.id) ? '已收藏' : '收藏' }}
            </button>
            <RouterLink v-if="chosenLink" class="mc-go" :to="chosenLink.to">{{ chosenLink.text }} <Icon name="arrowRight" size="sm"/></RouterLink>
            <RouterLink v-else-if="menu?.keys !== false" class="mc-go" :to="{ path: '/keys', query: { create: '1', group: chosen.group.id } }">创建分组密钥 <Icon name="arrowRight" size="sm"/></RouterLink>
          </footer>
        </div>
      </dialog>
    </section>
  </UserWorkspaceLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import UserWorkspaceLayout from '@/components/layout/UserWorkspaceLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import ModelIcon from '@/components/common/ModelIcon.vue'
import CenterStar from '@/components/modelCenter/CenterStar.vue'
import CenterLogo from '@/components/modelCenter/CenterLogo.vue'
import PriceDetails from '@/components/modelCenter/PriceDetails.vue'
import ApiGuide from '@/components/modelCenter/ApiGuide.vue'
import { localPreview } from '@/components/studio/preview'
import { useModelCenter } from '@/components/modelCenter/useModelCenter'
import { contextLabel, displayPrice, groupLabel, kinds, latency, money, success, type Entry, type Offer } from '@/components/modelCenter/catalog'
import { offerWindows } from '@/components/modelCenter/prices'
import { useAppStore } from '@/stores/app'

const app = useAppStore()
const menu = computed(() => app.cachedPublicSettings?.user_menu_config?.visibility)

const { groups, busy, failed, now, zone, group, query, kind, vendor, sort, unit, compact, favorites, items,
  brands, counts, results, clear, toggle, refresh, requestSamples, sample } = useModelCenter()
const sampling = { pending: '统计中', empty: '近 24h 无样本', off: '未启用统计', failed: '统计暂不可用', ready: '' }
const categories = [
  { key: 'all', icon: 'cube', label: '全部模型' }, { key: 'chat', icon: 'chat', label: '对话' },
  { key: 'image', icon: 'image', label: '图像' }, { key: 'video', icon: 'play', label: '视频' },
  { key: 'audio', icon: 'bolt', label: '音频' }, { key: 'other', icon: 'grid', label: '其他' },
  { key: 'liked', icon: 'badge', label: '我的收藏' }
] as const
const tabs = computed(() => categories.filter(t => t.key === 'all' || t.key === 'liked' || t.key === kind.value || items.value.some(m => m.kind === t.key)))
const searchBox = ref<HTMLInputElement>()
const sentinel = ref<HTMLElement>()
const drawer = ref<HTMLDialogElement>()
const selected = ref('')
const chosenId = ref(0)
const guide = ref(false)
const current = computed(() => items.value.find(m => m.id === selected.value))
const chosen = computed(() => current.value?.offers.find(o => o.group.id === chosenId.value))
const chosenStat = computed(() => chosen.value && sample(chosen.value))
const chosenLink = computed(() => current.value && chosen.value && launch(current.value, chosen.value))
const hasTokens = computed(() => results.value.some(m => m.offer.price.input != null || m.offer.price.output != null))
const hasMultiple = computed(() => results.value.some(m => m.offers.length > 1))
function activePeriod({ model, group }: Offer) {
  if (!model.time_pricing && !group.peak_rate_enabled) return ''
  const active = offerWindows(model, group, now.value, zone.value).filter(w => w.active)
  return [...new Set(active.map(w => w.label))].join(' / ')
}

function launch(item: Entry, o: Offer) {
  if (item.kind === 'image') return menu.value?.images === false ? null : { to: '/images', text: '图像创作' }
  if (item.kind === 'video') return menu.value?.videos === false ? null : { to: '/videos?tab=generate', text: '视频创作' }
  if (item.kind !== 'chat' || menu.value?.chat === false || (localPreview && o.group.name !== '生产直连')) return null
  return { to: { path: '/chat', query: { group: o.group.id, model: item.id } }, text: '去对话' }
}

async function open(item: Entry, api = false) {
  chosenId.value = item.offer.group.id
  selected.value = item.id
  guide.value = api
  await nextTick()
  if (current.value) drawer.value?.showModal()
}
function close() { drawer.value?.close() }
function shortcut(e: KeyboardEvent) {
  if (e.key === '/' && !e.ctrlKey && !e.altKey && !e.metaKey && !drawer.value?.open &&
    !(e.target as HTMLElement)?.closest('input,textarea,select,[contenteditable]')) {
    e.preventDefault()
    searchBox.value?.focus()
  }
}
const limit = ref(36)
const visible = computed(() => results.value.slice(0, limit.value).map(item => ({
  item, quote: displayPrice(item.offer, unit.value), stat: sample(item.offer), link: launch(item, item.offer), period: activePeriod(item.offer)
})))
watch([kind, query, vendor, group, sort], () => { limit.value = 36 })
watch([results, limit, chosen], () => {
  if (selected.value && !chosen.value) close()
  const offers = results.value.slice(0, limit.value).filter(item => item.kind === 'chat').map(item => item.offer)
  if (chosen.value && current.value?.kind === 'chat') offers.unshift(chosen.value)
  requestSamples(offers)
}, { immediate: true })

let observer: IntersectionObserver | undefined
onMounted(() => {
  window.addEventListener('keydown', shortcut)
  if (sentinel.value && 'IntersectionObserver' in window) {
    observer = new IntersectionObserver(([entry]) => {
      if (entry.isIntersecting && limit.value < results.value.length) limit.value += 36
    }, { rootMargin: '600px' })
    observer.observe(sentinel.value)
  } else limit.value = Number.MAX_SAFE_INTEGER
})
onBeforeUnmount(() => {
  observer?.disconnect()
  window.removeEventListener('keydown', shortcut)
})
</script>
<style src="../../components/modelCenter/center.css"></style>
