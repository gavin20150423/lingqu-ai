<template>
  <BaseDialog :show="true" :title="plan ? '编辑巡检计划' : '新建巡检计划'"
              width="wide" :show-close-button="!busy" @close="close">
    <form id="quality-form" class="form-grid" @submit.prevent="save">
      <details class="prompt">
        <summary>鹈鹕骑车 · SVG 动画 <span>查看固定提示词</span></summary>
        <p>创建一个 SVG，绘制一只鹈鹕骑自行车的 2D 动画。使用 SVG 内嵌的 SMIL 或 CSS 动画，让车轮转动、双脚随踏板蹬动。只返回完整、可独立播放的 SVG，不使用 HTML、JavaScript 或外部资源。你不需要任何测试。</p>
      </details>
      <p v-if="loading" role="status">正在读取可用分组和密钥…</p>
      <p v-else-if="loadError" role="alert">{{ loadError }} <button type="button" @click="load">重试</button></p>
      <p v-else-if="!configured" class="note" role="status">请先在 V2 监控配置中开启监控，再配置检测计划。</p>
      <p v-else-if="initialGroup && !groups.some(g => g.value === initialGroup?.id)" class="note" role="status">
        「{{ initialGroup.name }}」暂无可用计费密钥，或已移出 V2 监控范围。请核对分组并
        <RouterLink to="/keys">创建密钥</RouterLink> 后重试。
      </p>
      <p v-else-if="!groups.length" class="note" role="status">
        当前没有可用密钥。请在 V2 配置中启用目标平台和分组，再为该分组
        <RouterLink to="/keys">创建有效 API 密钥</RouterLink>。
      </p>
      <template v-else>
        <div class="fields generation">
          <div>
            <label for="quality-group">监控分组</label>
            <Select id="quality-group" :model-value="settings.group_id" :options="groups" aria-label="监控分组"
                    :disabled="busy" placeholder="选择分组" @update:model-value="selectGroup" />
          </div>
          <div>
            <label for="quality-key">我的计费密钥</label>
            <Select id="quality-key" v-model="settings.api_key_id" :options="keyOptions" aria-label="我的计费密钥"
                    :disabled="busy || !keyOptions.length" placeholder="选择密钥" />
          </div>
          <QualityModelPicker v-model="settings.model" field-id="quality-model" label="检测模型"
                              :selected="selected" :owner="owner" :suggestions="models" :busy="busy" />
        </div>
        <small v-if="plan && !selected">原密钥或分组已不可用，请重新选择。</small>
        <p v-if="existingGroup" class="note participation" role="status">
          {{ participating ? '该分组已参加巡检，沿用已有设置。' : '该分组未参加巡检，保存后可在列表上方勾选。' }}
        </p>
        <label v-else class="participation" for="quality-participate">
          <input id="quality-participate" v-model="participate" type="checkbox" :disabled="busy" />
          <span>将该分组加入巡检<small>此设置适用于本人在该分组下的所有计划。</small></span>
        </label>
        <small v-if="settings.model.length > 160" role="alert">模型 ID 过长，请输入 160 个字符以内的 ID。</small>
        <small v-else-if="duplicate" role="alert">该分组已有此模型的巡检计划，请编辑原计划。</small>
        <small v-else-if="identityChanged" role="alert">更换监控分组、检测模型或生成密钥将清除巡检记录，重新建立基线。</small>
        <div class="option">
          <div>视觉评审
            <small v-if="judgeEnabled">发送首帧和六帧拼图。可选本人任意对话分组，建议使用独立渠道和支持多图输入的模型。</small>
            <small v-else>仅保存作品，不评分。开启后按实际调用额外计费。</small>
          </div>
          <Toggle v-model="judgeEnabled" :disabled="busy" aria-label="视觉评审" />
        </div>
        <template v-if="judgeEnabled">
          <div class="fields review">
            <div>
              <label for="quality-judge-key">评审密钥</label>
              <Select id="quality-judge-key" v-model="settings.judge_key_id" :options="judgeKeyOptions"
                      aria-label="评审密钥" :disabled="busy || !judgeKeyOptions.length" placeholder="选择密钥" />
            </div>
            <QualityModelPicker v-model="settings.judge_model" field-id="quality-judge-model" label="评审模型"
                                :selected="judgeKey" :owner="owner" :suggestions="judgeSuggestions" :busy="busy" />
          </div>
          <small v-if="!judgeKeyOptions.length" role="alert">没有可用于评审的对话密钥。</small>
          <small v-else-if="settings.judge_key_id && !judgeKey" role="alert">原评审密钥已不可用，请重新选择。</small>
          <small v-else-if="(settings.judge_model?.length || 0) > 160" role="alert">评审模型 ID 长度不能超过 160 个字符。</small>
          <small v-else-if="judgeKey && judgeKey.group === selected?.group" class="note">评审与生成使用相同分组。上游波动可能影响两次请求。</small>
        </template>
        <small v-if="scaleChanged && !identityChanged" class="note">调整评审配置后会重新建立基线，保留最近 12 次巡检记录。</small>
        <div class="cadence">
          <label for="quality-minutes">检测间隔（分钟）
            <input id="quality-minutes" v-model.number="settings.interval_minutes" type="number" class="input"
                   :disabled="busy" min="30" max="10080" step="1" required />
          </label>
          <div class="presets">
            <button v-for="n in [30,60,360,1440]" :key="n" type="button" :aria-pressed="settings.interval_minutes === n"
                    :disabled="busy" @click="settings.interval_minutes = n">{{ cadence(n) }}</button>
          </div>
        </div>
        <small v-if="!validInterval" role="alert">请输入 30 至 10,080 之间的整数。</small>
        <div class="option">
          <div>定时检测
            <small v-if="!participating">仅保留设置，分组参加巡检后才生效</small>
            <small v-else-if="settings.enabled">{{ validInterval ? '每 ' + cadence(settings.interval_minutes) + ' 检测一次' : '请设置有效间隔' }}</small>
            <small v-else>关闭时仍可手动检测</small>
          </div>
          <Toggle v-model="settings.enabled" :disabled="busy" aria-label="定时检测" />
        </div>
        <div class="option">
          <div>在用户端展示<small>{{ unlisted ? '模型未纳入该平台的 V2 展示范围，仅可私有巡检。' : '仅向有分组权限的用户展示作品及可用的评审结果' }}</small></div>
          <Toggle v-model="settings.published" :disabled="busy || unlisted" aria-label="在用户端展示" />
        </div>
        <label v-if="scheduleActive" class="consent">
          <input v-model="confirmed" type="checkbox" required :disabled="busy" />
          <span>我确认按此频率检测。{{ estimatedCalls }}{{ judgeEnabled ? visionCost : generateCost }}{{ usageNote }}</span>
        </label>
        <small v-else-if="participating" class="note">{{ judgeEnabled ? visionCost : generateCost }}手动检测前会单独确认费用。</small>
        <small v-else class="note">未参加巡检的分组不会发起定时或手动检测。</small>
        <p v-if="failure" role="alert">{{ failure }}</p>
      </template>
    </form>
    <template #footer>
      <div class="buttons">
        <button class="btn btn-secondary" type="button" :disabled="busy" @click="close">取消</button>
        <button form="quality-form" class="btn btn-primary" type="submit" :disabled="!canSave">
          {{ busy ? '保存中…' : scheduleActive ? '保存并启用' : '保存计划' }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import { keysAPI } from '@/api/keys'
import { usableKey } from '@/api/workspaceKeys'
import { getConfig, type MonitorConfig } from '@/api/channelMonitorV2'
import { getAvailable } from '@/api/channels'
import { saveQualityPlan, type PlanSettings, type QualityPlan } from '@/api/monitorQuality'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import BaseDialog from '@/components/common/BaseDialog.vue'
import QualityModelPicker from './QualityModelPicker.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import { extractApiErrorMessage } from '@/utils/apiError'
import { cadence, generateCost, usageNote, visionCost } from './qualityFormat'

const props = defineProps<{ plan: QualityPlan | null; plans: QualityPlan[]; initialGroup?: { id:number; name:string } | null }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const auth = useAuthStore()
const app = useAppStore()
const plan = props.plan
const owner = auth.user?.id
const settings = reactive<PlanSettings>({
  group_id: plan?.group_id ?? 0,
  api_key_id: plan?.api_key_id ?? 0,
  model: plan?.model ?? '',
  judge_key_id: plan?.judge_key_id,
  judge_model: plan?.judge_model,
  interval_minutes: plan?.interval_minutes ?? 360,
  enabled: plan?.enabled ?? false,
  published: plan?.published ?? false,
})
const judgeEnabled = ref(!!plan?.judge_key_id || !!plan?.judge_model)
const loading = ref(true)
const configured = ref(false)
const loadError = ref('')
const busy = ref(false)
const failure = ref('')
const confirmed = ref(false)
const participate = ref(false)
const existingGroup = computed(() => props.plans.find(p => p.can_edit && p.group_id === settings.group_id) ??
  (plan?.group_id === settings.group_id ? plan : undefined))
const participating = computed(() => existingGroup.value ? !!existingGroup.value.participating : participate.value)
const scheduleActive = computed(() => settings.enabled && participating.value)
const request = new AbortController()
const keys = shallowRef<{ id:number; name:string; group:number; label:string; platform:string }[]>([])
const platforms = shallowRef<MonitorConfig['platforms']>([])
const suggestions = shallowRef(new Map<number, string[]>())
const judgeKeys = shallowRef<typeof keys.value>([])
const judgeKeyOptions = computed(() => judgeKeys.value.map(k => ({
  value:k.id,
  label:k.label + ' · ' + (k.name || '密钥 #' + k.id) + (k.id === settings.api_key_id ? '（检测密钥）' : ''),
})))
const judgeKey = computed(() => judgeKeys.value.find(k => k.id === settings.judge_key_id))
const judgeSuggestions = computed(() => judgeKey.value ? [...new Set(suggestions.value.get(judgeKey.value.group) || [])] : [])
const judgeValid = computed(() => !judgeEnabled.value || (!!judgeKey.value && !!settings.judge_model && settings.judge_model.length <= 160))
const scaleChanged = computed(() => !!plan && ((plan.judge_key_id || 0) !== (settings.judge_key_id || 0) ||
  (plan.judge_model || '') !== (settings.judge_model || '')))

const groups = computed(() => Array.from(new Map(keys.value.map(k => [k.group, {
  value:k.group, label:k.label, description:k.platform + ' #' + k.group,
}])).values()))
const keyOptions = computed(() => keys.value.filter(k => k.group === settings.group_id).map(k => ({
  value:k.id, label:k.name || '密钥 #' + k.id,
})))
const selected = computed(() => keys.value.find(k => k.group === settings.group_id && k.id === settings.api_key_id))
const allowed = computed(() => platforms.value.find(p => p.platform.toLowerCase() === selected.value?.platform)?.models || [])
const models = computed(() => [...new Set([...allowed.value, ...(suggestions.value.get(settings.group_id) || [])])])
const unlisted = computed(() => !!settings.model && allowed.value.length > 0 && !allowed.value.includes(settings.model))
const validInterval = computed(() => Number.isInteger(settings.interval_minutes) && settings.interval_minutes >= 30 && settings.interval_minutes <= 10080)
const duplicate = computed(() => props.plans.some(row => row.id !== plan?.id && row.group_id === settings.group_id && row.model === settings.model))
const identityChanged = computed(() => plan && (plan.group_id !== settings.group_id || plan.api_key_id !== settings.api_key_id || plan.model !== settings.model))
const estimatedCalls = computed(() => validInterval.value ? '按 30 天估算约 ' + Math.ceil(43200 / settings.interval_minutes) + ' 轮。' : '')
const canSave = computed(() => !busy.value && !loading.value && configured.value && !loadError.value && !!selected.value && judgeValid.value &&
  owner === auth.user?.id && !!settings.model && settings.model.length <= 160 && validInterval.value && !duplicate.value &&
  (!scheduleActive.value || confirmed.value) && (!settings.published || !unlisted.value))

watch([settings, participating, judgeEnabled], () => { confirmed.value = false; failure.value = '' })
watch(unlisted, flag => { if (flag) settings.published = false })
watch([() => settings.group_id, () => settings.api_key_id, () => auth.user?.id], () => { settings.model = '' }, { flush:'sync' })
watch(judgeEnabled, enabled => {
  if (!enabled) {
    settings.judge_key_id = 0
    settings.judge_model = ''
  }
})
watch(() => settings.judge_key_id, () => { settings.judge_model = '' }, { flush:'sync' })

function selectGroup(value: string | number | boolean | null) {
  if (typeof value !== 'number' || value === settings.group_id) return
  participate.value = false
  settings.group_id = value
  settings.api_key_id = keyOptions.value[0]?.value ?? 0
}

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    if (!owner) throw new Error('无法确认当前用户')
    const [data, config] = await Promise.all([
      keysAPI.listAll(100, { status:'active' }, { signal:request.signal }), getConfig(),
    ])
    if (request.signal.aborted || auth.user?.id !== owner) return
    configured.value = config.enabled
    if (!config.enabled) return
    platforms.value = config.platforms || []
    // Retain only display labels and IDs. A plan never carries the raw key.
    const available = data.flatMap(k => {
      const group = k.group
      if (!group || group.id !== k.group_id || !usableKey(k, owner)) return []
      const platform = group.platform.toLowerCase()
      return [{ id:k.id, name:k.name?.includes(k.key) || /^sk-/i.test(k.name) ? '' : k.name, group:group.id, label:group.name, platform }]
    })
    keys.value = available.filter(k => (!config.group_ids?.length || config.group_ids.includes(k.group)) &&
      platforms.value.some(p => p.enabled && p.platform.toLowerCase() === k.platform))
    // The participation switch controls generation, not access to an independent reviewer.
    judgeKeys.value = available.filter(k => k.platform !== 'xiaoapi')
    if (!plan && props.initialGroup) {
      if (groups.value.some(g => g.value === props.initialGroup?.id)) {
        selectGroup(props.initialGroup.id)
        participate.value = true
      }
    } else if (!plan && groups.value.length) selectGroup(groups.value[0].value)
    if (app.cachedPublicSettings?.available_channels_enabled !== false) {
      // Optional suggestions. Keep the manual model input available even when the catalog is offline.
      void getAvailable({ signal:request.signal }).then(channels => {
        if (request.signal.aborted) return
        const map = new Map<number, string[]>()
        for (const channel of channels) for (const section of channel.platforms) {
          for (const g of section.groups) map.set(g.id, [...(map.get(g.id) || []), ...section.supported_models.map(m => m.name)])
        }
        suggestions.value = map
      }).catch(() => {})
    }
  } catch {
    if (!request.signal.aborted) loadError.value = '无法读取密钥或监控配置。'
  } finally {
    loading.value = false
  }
}

function close() {
  if (!busy.value) emit('close')
}
async function save() {
  if (!canSave.value) return
  busy.value = true
  failure.value = ''
  try {
    const payload = { ...settings }
    if (!existingGroup.value) payload.participate = participate.value
    await saveQualityPlan(plan?.id ?? null, payload, scheduleActive.value && confirmed.value)
    emit('saved')
  } catch (err) {
    failure.value = extractApiErrorMessage(err, '保存失败，请确认分组及密钥仍然有效。')
  } finally {
    busy.value = false
  }
}
onMounted(load)
onBeforeUnmount(() => {
  request.abort()
})
</script>

<style scoped>
.form-grid { display:grid; gap:14px; grid-template-columns:minmax(0,1fr); color:var(--adm-text); font-size:13px }
.form-grid :is(label,.fields > div:not(.model-field)) { min-width:0; display:grid; gap:6px; font-weight:550 }
.fields { display:grid; gap:10px; grid-template-columns:repeat(2,minmax(0,1fr)) }
.form-grid .input { font-size:13px; width:100% }
.prompt summary { cursor:pointer; color:var(--adm-text); font-weight:550 }
.prompt summary span { margin-left:6px; font-size:12px; color:var(--adm-accent); font-weight:400 }
.prompt p { margin-top:6px; color:var(--adm-muted); font-size:12px; line-height:1.65 }
.fields.generation { grid-template-columns:1fr 1fr 1.25fr }
.fields > div:not(.model-field) { grid-template-rows:22px auto; align-content:start }
.fields label { align-items:center }
.fields { align-items:start }
@media(max-width:740px) {
  .fields.generation { grid-template-columns:repeat(2,minmax(0,1fr)) }
  .fields.generation > :last-child { grid-column:1/-1 }
}
small,.note { font-size:12px; line-height:1.65; display:block; color:var(--adm-muted); font-weight:400 }
a, [role=alert] button { color:var(--adm-accent); text-decoration:underline }
.buttons,.cadence,.presets,.option { display:flex; align-items:center; flex-wrap:wrap; gap:8px }
.buttons { justify-content:end }
.cadence { align-items:end }
.cadence label { flex:1; min-width:130px }
.presets { gap:4px }
.presets button { padding:7px 8px; border-radius:7px; font-size:12px; background:var(--adm-raised); color:var(--adm-muted) }
.presets button[aria-pressed=true] { background:var(--adm-selected); color:var(--adm-accent) }
.option { justify-content:space-between; border-top:1px solid var(--adm-line); padding-top:12px; font-weight:550 }
.option div { flex:1 }
.participation { background:var(--adm-raised); padding:10px 12px; border-radius:8px }
.form-grid label.consent,.form-grid label.participation { display:flex; align-items:start; gap:8px; cursor:pointer; font-weight:500; line-height:1.6 }
.consent input,.participation input { flex:none; margin-top:3px; accent-color:var(--adm-action) }
[role=alert] { color:#bc334b }
.dark [role=alert] { color:#ff91a3 }
@media(max-width:500px) { .fields,.fields.generation { grid-template-columns:1fr } }
</style>
