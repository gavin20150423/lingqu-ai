<template>
  <AppLayout>
    <div class="media-admin">
      <nav aria-label="素材库设置">
        <button type="button" :aria-pressed="!storageTab" :disabled="storageBusy" @click="switchTab(false)">
          <Icon name="database" size="sm" />等级与配额
        </button>
        <button type="button" :aria-pressed="storageTab" :disabled="saving || updating" @click="switchTab(true)">
          <Icon name="cloud" size="sm" />对象存储与防盗链
        </button>
      </nav>
      <MediaStoragePanel v-if="storageTab" :step-up="stepUp" @busy="storageBusy = $event" />
      <form v-show="!storageTab" class="panel" @submit.prevent="save">
        <header>
          <div>
            <h2>等级与配额</h2>
            <p>按已结算的模型消费累计升级，充值不计入。等级长期有效，流量额度每月重置。</p>
          </div>
          <div class="actions">
            <button type="button" :disabled="saving || loading" @click="reset">{{ dirty ? '放弃修改' : '刷新' }}</button>
            <button type="submit" class="primary" :disabled="saving || loading || updating || !dirty || !!thresholdError">{{ saving ? '保存中' : '保存设置' }}</button>
          </div>
        </header>
        <p v-if="loading" role="status">读取配额中…</p>
        <div v-if="plans.length" class="plans">
          <div class="row labels">
            <span>用户等级</span>
            <span>累计消费满</span>
            <span>存储空间</span>
            <span>月流量</span>
            <span>超额单价</span>
            <span>超额付费</span>
          </div>
          <div v-for="plan in plans" :key="plan.tier" class="row">
            <strong><i :class="plan.tier" />{{ mediaTiers[plan.tier] }}</strong>
            <label>
              <span>累计消费满</span>
              <div class="units" :class="{ 'base-threshold': plan.tier === 'normal' }">
                <input v-model.number="plan.spend" required type="number" :min="plan.tier === 'normal' ? 0 : 0.01" max="1000000000000" step="0.01" inputmode="decimal"
                  :disabled="saving || plan.tier === 'normal'" :aria-label="mediaTiers[plan.tier] + '累计消费门槛（美元）'">
                USD
              </div>
            </label>
            <label>
              <span>存储空间</span>
              <div class="units">
                <input v-model.number="plan.storage" required type="number" min="0" max="1000000" step="any" inputmode="decimal" :disabled="saving"
                  :aria-label="mediaTiers[plan.tier] + '存储空间 GB'">
                GB
              </div>
            </label>
            <label>
              <span>月流量</span>
              <div class="units">
                <input v-model.number="plan.traffic" required type="number" min="0" max="1000000" step="any" inputmode="decimal" :disabled="saving"
                  :aria-label="mediaTiers[plan.tier] + '月流量 GB'">
                GB
              </div>
            </label>
            <label>
              <span>超额单价</span>
              <div class="units">
                <input v-model.number="plan.price" required type="number" :min="plan.allow ? 0.0001 : 0" max="1000" step="0.0001" inputmode="decimal"
                  :disabled="saving" :aria-label="mediaTiers[plan.tier] + '每 GB 超额单价'">
                $/GB
              </div>
            </label>
            <label class="toggle">
              <input v-model="plan.allow" type="checkbox" :disabled="saving" :aria-label="mediaTiers[plan.tier] + '允许超额付费'">
              {{ plan.allow ? '允许开通' : '超额停止' }}
            </label>
          </div>
        </div>
        <div class="note">
          <Icon name="infoCircle" size="sm" />
          <div>
            <p>1 GB = 10 亿字节，额度填 0 表示无可用额度。超额单价最多保留 4 位小数。</p>
            <p>只有用户确认单价并设置月度封顶金额后，才会从余额扣款。调整月流量、单价、开通权限或用户等级后，相关用户需重新确认。</p>
            <p :class="{ attention: thresholdChanged }">修改消费门槛会重新计算自动等级，所有已开通超额付费的用户均需重新确认后才能继续扣款。</p>
          </div>
        </div>
        <p v-if="thresholdError" role="alert" class="error">{{ thresholdError }}</p>
        <p v-else-if="message" role="status" :class="{ error: failed }">{{ message }}</p>
      </form>
      <section v-show="!storageTab" class="panel">
        <header>
          <div>
            <h2>用户等级</h2>
            <p>指定等级后不再自动升级。选择「按消费自动」可恢复自动分级。</p>
          </div>
          <form class="actions search-form" @submit.prevent="search">
            <input v-model.trim="keyword" type="search" aria-label="查询用户" placeholder="用户 ID、邮箱或用户名" maxlength="160" :disabled="updating">
            <button type="submit" :disabled="updating || !keyword || searching">
              <Icon name="search" size="sm" />查询
            </button>
          </form>
        </header>
        <div v-if="matches.length" class="matches">
          <button v-for="match in matches" :key="match.id" type="button" :disabled="updating"
            :aria-pressed="account?.id === match.id" @click="pick(match)">
            <strong>#{{ match.id }}</strong>
            <span>{{ match.username || match.email }}</span>
            <span v-if="match.username && match.username !== match.email" class="muted">{{ match.email }}</span>
          </button>
        </div>
        <p v-if="searching" role="status">查询中…</p>
        <div v-else-if="account && usage" class="user">
          <div>
            <strong>{{ account.username || account.email }} · #{{ account.id }}</strong>
            <p v-if="account.username && account.username !== account.email">{{ account.email }}</p>
          </div>
          <div>
            <p>当前等级 · {{ usage.tier_mode === 'manual' ? '人工指定' : '按消费自动' }}</p>
            <strong>{{ mediaTiers[usage.tier] }}</strong>
          </div>
          <div>
            <p>累计模型消费</p>
            <strong>{{ usage.lifetime_spend == null ? '—' : '$' + usage.lifetime_spend.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 6 }) }}</strong>
          </div>
          <div>
            <p>存储用量</p>
            <strong>{{ formatMediaBytes(usage.storage_bytes) }} / {{ formatMediaBytes(usage.storage_limit_bytes) }}</strong>
          </div>
          <div>
            <p>{{ usage.period }} 已计入流量</p>
            <strong>{{ formatMediaBytes(usage.traffic_bytes) }} / {{ formatMediaBytes(usage.traffic_limit_bytes) }}</strong>
          </div>
          <div>
            <p>{{ usage.overage_enabled ? '超额费用 / 封顶金额' : '超额付费未开启' }}</p>
            <strong>&#36;{{ usage.overage_cost }}<template v-if="usage.overage_enabled"> / &#36;{{ usage.monthly_cap }}</template></strong>
          </div>
          <form class="actions" @submit.prevent="setTier">
            <select v-model="tier" :disabled="updating" aria-label="调整用户等级">
              <option value="auto">按消费自动</option>
              <option v-for="(name, value) in mediaTiers" :key="value" :value="value">指定为{{ name }}</option>
            </select>
            <button type="submit" class="primary" :disabled="tier === effectiveSetting || updating || saving">
              {{ updating ? '更新中' : '确认调整' }}
            </button>
          </form>
        </div>
        <p v-if="userMessage" role="status" :class="{ error: userFailed }">{{ userMessage }}</p>
      </section>
    </div>
    <TotpStepUpDialog :controller="stepUp" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, useStepUp } from '@/composables/useStepUp'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { adminMediaLibrary, formatMediaBytes, GB, mediaTiers, type MediaPlan, type MediaTier, type MediaUsage } from '@/api/mediaLibrary'
import { getById, list as listUsers } from '@/api/admin/users'
import type { AdminUser } from '@/types'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import MediaStoragePanel from './MediaStoragePanel.vue'

interface PlanInput { tier: MediaTier; spend: number; storage: number; traffic: number; price: number; allow: boolean }
const plans = ref<PlanInput[]>([])
const saved = ref<PlanInput[]>([])
const loading = ref(false)
const saving = ref(false)
const message = ref('')
const failed = ref(false)
const dirty = computed(() => JSON.stringify(plans.value) !== JSON.stringify(saved.value))
const thresholdChanged = computed(() => plans.value.some((plan, index) => plan.spend !== saved.value[index]?.spend))
const thresholdError = computed(() => {
  if (plans.value.length !== 3) return ''
  const [, vip, svip] = plans.value
  if ([vip.spend, svip.spend].some(value => !Number.isFinite(value) || value <= 0 || value > 1e12 || Number(value.toFixed(2)) !== value)) {
    return 'VIP 和 SVIP 的消费门槛须大于 0，不超过 1 万亿美元，最多保留两位小数。'
  }
  return svip.spend > vip.spend ? '' : 'SVIP 的消费门槛须高于 VIP。'
})
const route = useRoute()
const router = useRouter()
const stepUp = useStepUp()
const storageTab = computed(() => route.query.tab === 'storage')
const storageBusy = ref(false)
function switchTab(storage: boolean) {
  if (storage === storageTab.value) return
  void router.replace({ query: { ...route.query, tab: storage ? 'storage' : undefined } })
}
const keyword = ref('')
const searching = ref(false)
const updating = ref(false)
const userMessage = ref('')
const userFailed = ref(false)
const matches = ref<AdminUser[]>([])
const account = ref<AdminUser>()
const usage = ref<MediaUsage>()
const tier = ref<MediaTier | 'auto'>('auto')
const effectiveSetting = computed(() => usage.value?.tier_mode === 'manual' ? usage.value.tier : 'auto')
let pending: AbortController | undefined
function saveError(error: unknown, fallback: string) {
  if (!isStepUpBlocked(error)) return fallback
  return stepUpBlockReason(error) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN'
    ? '请登录管理员账户完成二次验证。' : '此操作要求二次验证，请先在个人资料中启用身份验证器。'
}
function populate(data: MediaPlan[]) {
  const rows = (Object.keys(mediaTiers) as MediaTier[]).map(tier => {
    const plan = data.find(item => item.tier === tier)
    if (!plan) throw new Error('未返回完整等级配置')
    return { tier, spend: tier === 'normal' ? 0 : plan.min_spend, storage: plan.storage_limit_bytes / GB, traffic: plan.traffic_limit_bytes / GB,
      price: plan.price_per_gb, allow: plan.allow_overage }
  })
  saved.value = rows
  plans.value = rows.map(item => ({ ...item }))
}
async function reset() {
  failed.value = false
  message.value = ''
  if (dirty.value) {
    plans.value = saved.value.map(item => ({ ...item }))
    return
  }
  loading.value = true
  try {
    populate(await adminMediaLibrary.plans())
  } catch {
    failed.value = true
    message.value = '无法获取等级配置，请刷新重试。'
  } finally {
    loading.value = false
  }
}
async function save() {
  if (!dirty.value || saving.value || updating.value || plans.value.length !== 3 || thresholdError.value) return
  saving.value = true
  failed.value = false
  message.value = ''
  try {
    const payload = plans.value.map(item => ({
      tier: item.tier,
      min_spend: item.spend,
      storage_limit_bytes: Math.round(item.storage * GB),
      traffic_limit_bytes: Math.round(item.traffic * GB),
      price_per_gb: item.price,
      allow_overage: item.allow,
    }))
    populate(await stepUp.run(() => adminMediaLibrary.save(payload)))
    message.value = '等级和配额已更新。'
    if (account.value) await pick(account.value)
  } catch (error) {
    if (isStepUpCancelled(error)) return
    failed.value = true
    message.value = saveError(error, '保存失败，请检查额度和单价，允许超额付费时单价必须大于 0。')
  } finally {
    saving.value = false
  }
}
function beginSearch() {
  pending?.abort()
  pending = new AbortController()
  searching.value = true
  userFailed.value = false
  userMessage.value = ''
  account.value = undefined
  usage.value = undefined
  return pending.signal
}
async function pick(user: AdminUser) {
  if (updating.value) return
  const signal = beginSearch()
  try {
    const result = await adminMediaLibrary.usage(user.id, signal)
    if (signal.aborted) return
    usage.value = result
    account.value = user
    tier.value = effectiveSetting.value
  } catch {
    if (!signal.aborted) {
      userMessage.value = '暂时无法查询此用户的用量。'
      userFailed.value = true
    }
  } finally {
    if (!signal.aborted) searching.value = false
  }
}
async function search() {
  const searchTerm = keyword.value
  if (!searchTerm || updating.value) return
  const signal = beginSearch()
  matches.value = []
  try {
    const results = /^#?\d+$/.test(searchTerm)
      ? [await getById(Number(searchTerm.replace(/^#/, '')))]
      : (await listUsers(1, 10, { search: searchTerm }, { signal })).items
    if (signal.aborted) return
    if (results.length === 1) await pick(results[0])
    else if (!results.length) userMessage.value = '未找到匹配用户。'
    else matches.value = results
  } catch {
    if (!signal.aborted) {
      userFailed.value = true
      userMessage.value = '用户不存在或暂时无法查询。'
    }
  } finally {
    if (!signal.aborted) searching.value = false
  }
}
async function setTier() {
  if (!account.value || updating.value || saving.value || tier.value === effectiveSetting.value) return
  updating.value = true
  userMessage.value = ''
  userFailed.value = false
  try {
    const id = account.value.id
    const target = tier.value
    const result = await stepUp.run(() => adminMediaLibrary.setTier(id, target))
    usage.value = result
    tier.value = effectiveSetting.value
    userMessage.value = '用户等级已更新。'
  } catch (error) {
    if (isStepUpCancelled(error)) return
    userFailed.value = true
    userMessage.value = saveError(error, '用户等级未保存，请稍后再试。')
  } finally {
    updating.value = false
  }
}
watch(() => route.query.user_id, id => {
  if (typeof id === 'string' && /^\d+$/.test(id)) {
    keyword.value = id
    void search()
  }
}, { immediate: true })
onMounted(reset)
onBeforeUnmount(() => { pending?.abort(); stepUp.onCancel() })
</script>

<style scoped>
.media-admin { color:var(--adm-text); font-size:13px; display:grid; gap:16px; grid-template-columns:minmax(0,1fr) }
nav { display:flex; align-items:center; gap:4px; border-bottom:1px solid var(--adm-line) }
nav button { padding:0 12px 10px; border:0; border-radius:0; border-bottom:2px solid transparent; background:transparent; color:var(--adm-muted) }
nav button[aria-pressed=true] { color:var(--adm-accent); border-color:currentColor; font-weight:600 }
@media (max-width:400px) { nav button { padding-inline:5px; gap:4px } }
.panel { display:grid; grid-template-columns:minmax(0,1fr); gap:16px; border:1px solid var(--adm-line); border-radius:12px; background:var(--adm-surface); padding:18px 20px }
header, .actions, .toggle, button, .note { display:flex; gap:8px; align-items:center }
header { justify-content:space-between; flex-wrap:wrap; gap:14px }
h2 { font-size:15px; font-weight:650; margin-bottom:3px }
strong { font-weight:600; overflow-wrap:anywhere }
p, .muted { color:var(--adm-muted); font-size:12px; overflow-wrap:anywhere }
input:not([type=checkbox]), .units, select, button { min-width:0; background:var(--adm-surface); color:var(--adm-text); border:1px solid var(--adm-line); font-size:13px; height:34px; border-radius:7px; padding:0 10px }
button { justify-content:center; cursor:pointer; flex-shrink:0; font-weight:520 }
button:hover:enabled { background:var(--adm-hover); color:var(--adm-accent) }
.primary, .primary:hover:enabled { background:var(--adm-action); color:var(--adm-on-action); border-color:var(--adm-action) }
button:disabled { cursor:not-allowed; opacity:.52 }
button:focus-visible, input:focus-visible, select:focus-visible { outline:2px solid var(--adm-accent); outline-offset:2px }
.row { display:grid; grid-template-columns:minmax(82px,.8fr) repeat(4,minmax(114px,1.45fr)) minmax(96px,.8fr); align-items:center; gap:16px; padding:12px 15px; border-bottom:1px solid var(--adm-line) }
.labels { font-size:12px; color:var(--adm-muted); background:var(--adm-raised); border-radius:8px 8px 0 0; padding-block:10px }
.row strong { display:flex; align-items:center; gap:8px }
.row i { height:8px; width:8px; border-radius:50%; background:var(--adm-muted); flex-shrink:0 }
.row .vip { background:#497cdd }
.row .svip { background:#ad75e6 }
.row label > span { display:none }
.units { display:flex; align-items:center; font-size:12px; color:var(--adm-muted); padding-left:0 }
.units:focus-within { border-color:var(--adm-accent) }
.units.base-threshold { background:var(--adm-raised) }
.units input[type=number] { width:100%; border:none; box-shadow:none; outline:none; background:transparent; height:100% }
.toggle { cursor:pointer; color:var(--adm-muted) }
.toggle input { accent-color:var(--adm-action) }
.note { align-items:flex-start; color:var(--adm-muted) }
.note svg { margin-top:2px; flex-shrink:0 }
.error { color:#e45a60 }
.attention { color:var(--adm-accent); font-weight:600 }
.search-form input { width:230px }
.matches { display:flex; gap:8px; flex-wrap:wrap }
.matches button { padding-block:6px; height:auto; max-width:100%; flex-wrap:wrap; justify-content:flex-start }
.matches button[aria-pressed=true] { background:var(--adm-selected); color:var(--adm-accent) }
.matches span { overflow-wrap:anywhere }
.user { display:flex; gap:20px; flex-wrap:wrap; justify-content:space-between; align-items:center; padding-top:16px; border-top:1px solid var(--adm-line) }
.user p { margin-bottom:4px }
@media (max-width:1080px) {
  .row { grid-template-columns:repeat(2,minmax(0,1fr)); gap:10px; padding-inline:0 }
  .row strong { grid-column:span 2 }
  .row.labels { display:none }
  .row label > span { display:block; color:var(--adm-muted); margin-bottom:4px; font-size:12px }
}
@media (max-width:560px) {
  .panel { padding:14px }
  .search-form, .search-form input { width:100% }
  .user { display:grid; grid-template-columns:minmax(0,1fr) minmax(0,1fr); gap:12px }
  .user > :first-child, .user > form { grid-column:span 2 }
}
</style>
