<template>
  <BaseDialog :show="true" :title="labels[kind]" :width="kind === 'schedule' ? 'normal' : 'wide'"
    :close-on-click-outside="false" :close-on-escape="!saving" :show-close-button="!saving" @close="close">
    <form id="pilot-ops-editor" autocomplete="off" class="dispatch-panel ops-editor" @submit.prevent="submit">
      <p v-if="loading" class="dp-empty" role="status">正在读取原配置…</p>
      <template v-else-if="ready">
        <p v-if="isolated" class="dp-note">隔离预览 · 仅写入本地预览库，使用示例凭据。请勿填写真实登录信息。</p>
        <p v-else-if="kind === 'notifications'" class="dp-note">凭据和隐私字段留空时保留原值。新服务需使用服务器已授权的 HTTPS 地址。</p>
        <p v-else-if="kind === 'account'" class="dp-note">{{ id ? '凭据和隐私字段留空时保留原值。更换服务地址请新增账号。' : '支持已授权的 HTTPS 地址。内置调度开启外部查询后，也可通过 HTTP 直连公网 IP。' }}</p>
        <fieldset v-if="kind === 'account'" :disabled="saving">
          <legend>上游服务</legend>
          <div class="oe-grid">
            <label>账号名称<input v-model.trim="form.name" required maxlength="64" placeholder="便于识别的名称" /></label>
            <div class="oe-field">服务类型
              <PilotSelect :model-value="String(form.type)" aria-label="服务类型" :options="serviceTypes" :disabled="!!id || saving" @update:model-value="form.type = $event" />
            </div>
            <label>服务地址<input v-model.trim="form.base_url" type="url" :required="!id" :disabled="!!id" placeholder="https://example.com" /></label>
            <label v-if="form.type === 'newapi'">上游用户 ID<input v-model.trim="form.upstream_user_id" type="text" inputmode="numeric" pattern="[0-9]{1,19}" maxlength="19" required /></label>
            <label v-if="!isolated">{{ form.type === 'newapi' ? '用户访问令牌' : 'API 密钥' }}
              <input v-model="form.key" type="password" autocomplete="new-password" :required="!id" :placeholder="id ? '留空保留原密钥' : '仅由服务端使用'" />
            </label>
            <template v-if="form.type !== 'newapi' && !isolated">
              <label>登录邮箱<input v-model.trim="form.sub2api_email" type="email" :required="(!before.has_sub2api_email && needsLogin)" :placeholder="hint('sub2api_email')" /></label>
              <label>登录密码<input v-model="form.sub2api_password" type="password" autocomplete="new-password" :required="(!before.has_sub2api_password && needsLogin)" :placeholder="hint('sub2api_password')" /></label>
            </template>
            <label class="oe-check"><input v-model="form.enabled" type="checkbox" :disabled="!canSchedule && !before.enabled" />启用余额监控</label>
            <p v-if="!isolated && /^http:\/\//i.test(String(form.base_url))" class="oe-risk oe-wide" role="status">
              HTTP 直连仅支持公网 IP。凭据和余额数据会以明文传输，请确认目标和网络可信，优先使用 HTTPS。
            </p>
          </div>
        </fieldset>
        <fieldset v-if="kind === 'account'" :disabled="saving">
          <legend>余额与成本</legend>
          <div class="oe-grid">
            <label>余额折算汇率<input v-model.number="form.balance_exchange_rate" type="number" min="0.00000001" step="any" required /></label>
            <label>充值倍率<input v-model.number="form.recharge_multiplier" type="number" min="0.00000001" step="any" required /></label>
            <label>低余额阈值（折算后）<input v-model.number="form.threshold" type="number" min="0" step="any" required /></label>
            <label>告警冷却时间（小时）<input v-model.number="form.alert_cooldown_hours" type="number" min="1" max="8760" required /></label>
            <label class="oe-check"><input v-model="form.alert_enabled" type="checkbox" />低余额告警</label>
            <label class="oe-check"><input v-model="form.cost_sync_enabled" type="checkbox" :disabled="!canSchedule && !before.cost_sync_enabled" />参与成本核对</label>
            <label class="oe-check"><input v-model="form.cost_sync_locked" type="checkbox" />锁定成本同步</label>
          </div>
          <small>折算余额 = 原始余额 ÷ 汇率。充值倍率用于计算采购成本候选，实际价格由价格中心确认。</small>
          <small v-if="form.alert_enabled && !Number(form.threshold)" class="oe-risk" role="status">当前阈值为 0，低余额告警不会触发。请设置大于 0 的值。</small>
        </fieldset>
        <details v-if="kind === 'account'" class="oe-extra">
          <summary>联系方式与对账标识</summary>
          <fieldset :disabled="saving">
            <div class="oe-grid">
              <label>充值链接<input v-model.trim="form.recharge_url" type="url" :placeholder="hint('recharge_url')" /></label>
              <label>对账标识<input v-model.trim="form.billing_identity" :placeholder="hint('billing_identity')" /></label>
              <div class="oe-field">联系渠道
                <PilotSelect :model-value="String(form.contact_channel || '')" aria-label="联系渠道" :options="contactMethods" :disabled="saving" @update:model-value="form.contact_channel = $event" />
              </div>
              <label>联系方式<input v-model.trim="form.contact_info" :placeholder="hint('contact_info')" /></label>
              <label class="oe-wide">备注<input v-model.trim="form.remark" :placeholder="hint('remark')" /></label>
            </div>
          </fieldset>
        </details>
        <fieldset v-if="kind === 'schedule'" :disabled="saving">
          <label>余额自动刷新间隔（分钟）<input v-model.number="form.auto_refresh_minutes" type="number" min="0" max="10080" required /></label>
          <small>填 0 关闭，最多 10,080 分钟。仅刷新受监控的上游账号。内置任务运行状态和成本检查间隔可在后台任务中心查看。</small>
        </fieldset>
        <fieldset v-if="kind === 'runtime'" :disabled="saving">
          <legend>智能调度与回退</legend>
          <div class="oe-grid">
            <label class="oe-check"><input v-model="form.dispatchEnabled" type="checkbox" :disabled="isolated" />启用智能调度</label>
            <label class="oe-check"><input v-model="form.dispatchFailOpen" type="checkbox" />异常时回退原生调度</label>
            <label class="oe-check"><input v-model="form.dispatchAutoRecover" type="checkbox" />自动恢复调度</label>
            <label>OAuth 偏好<select v-model="form.dispatchOAuthPreference">
              <option value="off">关闭</option><option value="healthy_tiebreak">健康且同档时优先</option><option value="prefer_healthy">优先健康 OAuth 账号</option>
            </select></label>
            <label>选取账号超时（毫秒）<input v-model.number="form.dispatchSelectTimeoutMs" type="number" min="20" max="5000" required /></label>
            <label>连续失败回退次数<input v-model.number="form.dispatchAutoBypassFailures" type="number" min="1" max="100" required /></label>
          </div>
        </fieldset>
        <fieldset v-if="kind === 'runtime'" :disabled="saving">
          <legend>后台探测与数据保留</legend>
          <div class="oe-grid">
            <label class="oe-check"><input v-model="form.probeEnabled" type="checkbox" :disabled="isolated || (!probeAllowed && !before.probeEnabled)" />自动探测</label>
            <label v-for="[key,label,min,max] in intervals" :key="key">{{ label }}
              <input v-model.number="form[key]" type="number" :min="min" :max="max" required />
            </label>
            <label>调度数据保留时间<select v-model="form.dataRetentionDays">
              <option v-for="d in [1,3,7]" :key="d" :value="d">{{ d }} 天</option>
            </select></label>
          </div>
          <small>{{ isolated ? '本地预览关闭真实调度和探测，可保存其他参数。' : '启用探测会请求模型并可能产生费用。缩短保留时间会影响后续清理范围。' }}</small>
        </fieldset>
        <template v-if="kind === 'notifications'">
          <fieldset :disabled="saving">
            <legend>Bark</legend>
            <div class="oe-grid">
              <label class="oe-check"><input type="checkbox" v-model="form.bark_enabled" :disabled="!canSchedule && !before.bark_enabled" />启用 Bark</label>
              <label>推送地址<input type="url" v-model.trim="form.bark_server_url" :placeholder="hint('bark_server_url')" :required="!!form.bark_enabled && !before.has_bark_server_url && !isolated" /></label>
              <label v-if="!isolated">设备密钥<input type="password" autocomplete="new-password" v-model="form.bark_device_key" placeholder="留空沿用旧密钥" /></label>
              <label>通知分组<input v-model.trim="form.bark_group" /></label>
            </div>
          </fieldset>
          <fieldset :disabled="saving">
            <legend>钉钉机器人</legend>
            <div class="oe-grid">
              <label class="oe-check"><input type="checkbox" v-model="form.dingtalk_enabled" :disabled="!canSchedule && !before.dingtalk_enabled" />启用钉钉</label>
              <template v-if="!isolated">
                <label>Webhook<input type="password" autocomplete="new-password" v-model.trim="form.dingtalk_webhook" :placeholder="hint('dingtalk_webhook')" :required="!!form.dingtalk_enabled && !before.has_dingtalk_webhook" /></label>
                <label>签名密钥<input type="password" autocomplete="new-password" v-model="form.dingtalk_secret" placeholder="留空沿用旧密钥" /></label>
              </template>
            </div>
          </fieldset>
          <fieldset :disabled="saving">
            <legend>邮件</legend>
            <div class="oe-grid">
              <label class="oe-check"><input type="checkbox" v-model="form.email_enabled" :disabled="!canSchedule && !before.email_enabled" />启用邮件</label>
              <label>SMTP 主机<input v-model.trim="form.smtp_host" :required="!!form.email_enabled" placeholder="smtp.example.com" /></label>
              <label>端口<input type="number" v-model.number="form.smtp_port" min="1" max="65535" required /></label>
              <label>加密方式<select v-model="form.smtp_tls_mode">
                <option value="starttls">STARTTLS</option><option value="tls">TLS</option>
                <option v-if="before.smtp_tls_mode === 'none'" value="none" disabled>未加密（旧配置）</option>
              </select></label>
              <template v-if="!isolated">
                <label>登录名<input autocomplete="off" v-model.trim="form.smtp_username" :placeholder="hint('smtp_username')" /></label>
                <label>授权码<input type="password" autocomplete="new-password" v-model="form.smtp_password" placeholder="留空沿用旧授权码" /></label>
              </template>
              <label>发件邮箱<input type="email" v-model.trim="form.email_from" :placeholder="hint('email_from')" :required="!!form.email_enabled && !before.has_email_from" /></label>
              <label class="oe-wide">收件邮箱<input v-model.trim="form.email_recipients" :placeholder="before.has_email_recipients ? hint('email_recipients') : '多个收件邮箱用英文逗号分隔'" :required="!!form.email_enabled && !before.has_email_recipients" /></label>
            </div>
          </fieldset>
        </template>
      </template>
      <div v-if="error" class="dp-alert" role="alert">{{ error }}</div>
    </form>
    <template #footer>
      <div class="dispatch-panel"><div class="dp-bar">
        <button v-if="kind === 'account' && id" type="button" class="dp-btn oe-remove" :disabled="saving || !ready" @click="remove">删除账号</button>
        <button class="dp-btn dp-push" type="button" @click="close" :disabled="saving">关闭</button>
        <button type="submit" form="pilot-ops-editor" class="dp-btn dp-primary" :disabled="saving || !ready || !changed">{{ saving ? '处理中…' : '保存设置' }}</button>
      </div></div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { pilotDelete, pilotGet, pilotPost, pilotPut } from './api'
import { usePilotAction } from './usePilotAction'
import { opsMessage, type OpsForm, type OpsKind } from './OpsForm'
import PilotSelect from './PilotSelect.vue'
import './Dispatch.css'

const props = defineProps<{
  kind: OpsKind
  id?: string
  isolated?: boolean
  probeAllowed?: boolean
}>()
const emit = defineEmits<{close: []; saved: [notice: string]}>()
const serviceTypes = [
  { value: 'sub2api', label: 'Sub2API' },
  { value: 'newapi', label: 'New API' }
]
const contactMethods = [
  { value: '', label: '未选择' },
  { value: 'wechat', label: '微信' },
  { value: 'qq', label: 'QQ' },
  { value: 'telegram', label: 'Telegram' }
]
const labels = {
  account: props.id ? '编辑上游账号' : '新增上游账号', schedule: '余额自动刷新', notifications: '通知渠道设置',
  runtime: '调度与探测设置'
}
const intervals: [string,string,number,number][] = [
  ['probeIntervalSeconds','常规探测间隔（秒）',1,86400],['probeImageIntervalSeconds','图片探测间隔（秒）',60,86400],
  ['probeJitterSeconds','随机延迟上限（秒）',0,3600],['probeMaxConcurrentAccounts','探测并发上限',1,64],
  ['probeTimeoutSeconds','探测超时（秒）',1,300],['probeRetryCount','失败重试次数',0,5],
  ['alertMergeWindowMinutes','告警合并窗口（分钟）',0,1440]
]
const runAction = usePilotAction()
const canSchedule = computed(() => !!(props.isolated || props.probeAllowed))
const form = ref<OpsForm>({})
const before = ref<OpsForm>({})
const loading = ref(true)
const ready = ref(false)
const saving = ref(false)
const error = ref('')
const needsLogin = computed(() => form.value.type === 'sub2api' && !!form.value.cost_sync_enabled)
function hint(key: string) { return before.value['has_' + key] ? '已设置 · 留空保留' : '未设置' }
const adding = props.kind === 'account' && !props.id
const dirty = computed(() => Object.keys(form.value).some(k => form.value[k] !== before.value[k]))
const changed = computed(() => adding || dirty.value)
async function load() {
  let data: OpsForm = {}
  try {
    if (adding) {
      data = {
        type: 'sub2api', enabled:canSchedule.value, contact_channel:'', alert_enabled:false, threshold:0, alert_cooldown_hours:24,
        recharge_multiplier:1, balance_exchange_rate:1, cost_sync_enabled:false, cost_sync_locked:false,
        base_url:props.isolated ? 'https://example.invalid' : ''
      }
    } else if (props.kind === 'schedule' || props.kind === 'account') {
      const v = await pilotGet<{items:OpsForm[];_revision:string;auto_refresh_minutes:number}>('channel-balances/config')
      if (props.kind === 'account') {
        const selected = v.items.find(row => String(row.id) === props.id)
        if (!selected) throw new Error('missing')
        data = selected
      } else { data = { _revision:v._revision, auto_refresh_minutes:v.auto_refresh_minutes } }
    } else {
      data = await pilotGet<OpsForm>(props.kind === 'notifications' ? 'notification/settings' : 'runtime/settings')
    }
    before.value = { ...data }
    form.value = { ...data }
    ready.value = true
  } catch { error.value = '未能读取设置，请关闭后重试。' }
  finally { loading.value = false }
}
function close() {
  if (saving.value || (dirty.value && !window.confirm('关闭后未保存的修改将丢失，继续？'))) return
  emit('close')
}
async function act(action:()=>Promise<unknown>,notice:string) {
  if (saving.value || !ready.value) return
  saving.value = true
  error.value = ''
  try { await runAction(action); emit('saved',notice) }
  catch (e) { error.value = opsMessage(e) }
  finally { saving.value = false }
}
function remove(){
  const _revision = before.value._revision
  if (!_revision || !window.confirm('确认删除「' + before.value.name + '」的余额账号？相关监控与成本关联可能一并移除。')) return
  const path = 'channel-balances/accounts/' + props.id
  void act(() => pilotDelete(path,{_revision}),'已删除上游账号')
}
async function submit(){
  if (!ready.value || !changed.value || saving.value) return
  const patch:OpsForm = {}
  for (const [k,v] of Object.entries(form.value)) {
    if (!adding && v === before.value[k]) continue
    if (k.startsWith('has_') || (v === '' && !['contact_channel','bark_group'].includes(k))) continue
    if (props.kind === 'account' && form.value.type !== 'newapi' && k === 'upstream_user_id') continue
    if (props.kind === 'account' && form.value.type === 'newapi' && k.startsWith('sub2api_')) continue
    patch[k] = v
  }
  if (!Object.keys(patch).length) {error.value = '没有需要保存的修改。';return}
  if (adding) {
    await act(() => pilotPost('channel-balances/accounts',patch),'已新增上游账号')
    return
  }
  if (!window.confirm(props.kind === 'runtime' && !props.isolated ? '确认保存运行参数？修改可能影响实际调度、探测和数据保留。' : '确认保存「'+labels[props.kind]+'」？')) return
  patch._revision = before.value._revision
  const paths = {runtime:'runtime/config',notifications:'notification/config',schedule:'channel-balances/settings',account:'channel-balances/accounts/' + props.id}
  const path = paths[props.kind]
  await act(() => pilotPut(path,patch),'设置已保存')
}
void load()
</script>

<style scoped>
.ops-editor fieldset{min-width:0;border:1px solid var(--adm-line);padding:14px 15px 16px;border-radius:9px}
.ops-editor legend,.oe-extra summary{font-weight:600;font-size:13px}
.ops-editor legend{padding:0 5px}
.oe-extra summary{cursor:pointer;color:var(--adm-accent)}
.oe-extra fieldset{margin-top:10px}
.oe-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:12px 16px}
.ops-editor label,.ops-editor .oe-field{display:grid;gap:6px;min-width:0;font-size:12px}
.oe-risk{color:var(--dp-orange);background:color-mix(in srgb,var(--dp-orange) 8%, transparent);border-radius:6px;padding:8px 12px;font-size:12px}
.ops-editor label.oe-check{display:flex;align-items:center;gap:8px;min-height:34px;align-self:end}
.ops-editor fieldset>label+label,.ops-editor fieldset>small{margin-top:9px}
.oe-wide{grid-column:1/-1}
.dispatch-panel .dp-btn.oe-remove{color:var(--dp-red)}
@media(max-width:620px){.oe-grid{grid-template-columns:1fr}}
</style>
