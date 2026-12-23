<template>
  <form class="storage" aria-label="火山引擎 TOS" autocomplete="off" @submit.prevent="submit('save')">
    <header class="toolbar">
      <div class="row">
        <h2>火山引擎 TOS</h2>
        <span v-if="current" class="state" :class="{ active: current.enabled }">
          {{ current.enabled ? '直连已启用' : '直连未启用' }}
        </span>
      </div>
      <div class="row buttons">
        <button type="button" :disabled="busy" @click="reload">
          <Icon name="refresh" size="sm" />{{ dirty ? '放弃修改' : '刷新' }}
        </button>
        <button type="button" :disabled="busy || !current?.ready" @click="submit('test')">
          {{ action === 'test' ? '测试中…' : '测试连接' }}
        </button>
        <button type="submit" class="primary" :disabled="busy || !current?.ready || !dirty">
          {{ action === 'save' ? '保存中…' : form.enabled ? '验证并启用' : current?.enabled ? '保存并停用' : '保存配置' }}
        </button>
      </div>
    </header>
    <p v-if="action === 'load'" role="status">正在读取存储配置…</p>
    <p v-if="message" :role="failed ? 'alert' : 'status'" class="notice" :class="{ failed }">{{ message }}</p>
    <template v-if="current">
      <dl class="metrics">
        <div><dt>本地素材</dt><dd>{{ count(current.local_count) }}<small>份</small></dd></div>
        <div><dt>TOS 素材</dt><dd>{{ count(current.tos_count) }}<small>份</small></dd></div>
        <div><dt>今日签发</dt><dd>{{ count(current.issued_today) }}<small>次</small></dd></div>
        <div><dt>今日拦截</dt><dd :class="{ warning: current.blocked_today > 0 }">{{ count(current.blocked_today) }}<small>次</small></dd></div>
      </dl>
      <p v-if="!current.ready" class="notice failed" role="alert">请先让运维人员为服务端配置固定的加密密钥 TOTP_ENCRYPTION_KEY。配置完成前无法填写或保存存储凭据。</p>
      <p v-else-if="current.source === 'environment' && current.has_credentials" class="notice">
        已检测到服务端的 TOS 配置。请补充允许访问的站点，测试通过并启用后，用户才能直连读取。
      </p>
      <fieldset :disabled="busy || !current.ready">
        <section>
          <div class="row heading">
            <h3><Icon name="cloud" size="sm" />存储桶</h3>
            <label class="toggle">
              <input v-model="form.enabled" type="checkbox" role="switch" aria-label="启用 TOS 直连">启用 TOS 直连
            </label>
          </div>
          <p>启用后新增素材存入私有桶。播放和下载原件由浏览器直接读取，已有本地文件继续通过站内访问。</p>
          <p v-if="current.enabled && !form.enabled" class="warning">停用后，新文件将存入本地，已有的 TOS 文件暂停签发访问权限。已签发的凭证在到期前仍可使用。</p>
          <div class="fields">
            <label>桶名称
              <input v-model.trim="form.bucket" type="text" maxlength="63" spellcheck="false" placeholder="例如 lingqu-private" :readonly="current.locked">
            </label>
            <label>地域 ID
              <input v-model.trim="form.region" type="text" maxlength="48" spellcheck="false" placeholder="cn-beijing" :readonly="current.locked">
            </label>
          </div>
          <p v-if="current.locked">已有素材绑定此存储位置，桶名称与地域已锁定。</p>
          <label class="toggle">
            <input v-model="form.internal" type="checkbox">服务端使用同地域内网
          </label>
          <p>仅在服务器可访问该地域内网时勾选。浏览器始终连接公网端点。</p>
          <div class="separator" />
          <div class="row heading">
            <h3><Icon name="key" size="sm" />访问凭据</h3>
            <span class="state">{{ reuse ? current.env_credentials ? '环境变量' : '已配置' : '需要填写' }}</span>
          </div>
          <div class="fields">
            <label>Access Key ID
              <input ref="keyInput" type="password" autocomplete="new-password" spellcheck="false" :placeholder="reuse ? '留空沿用原凭据' : '输入 Access Key ID'" @input="credentialsChanged">
            </label>
            <label>Secret Access Key
              <input ref="secretInput" type="password" autocomplete="new-password" spellcheck="false" :placeholder="reuse ? '留空沿用原凭据' : '输入 Secret Access Key'" @input="credentialsChanged">
            </label>
          </div>
          <p>请使用仅能读写和删除桶内 media/* 对象的专用子账号。凭据保存后不回显，更换时请同时填写两项。</p>
        </section>
        <section>
          <h3><Icon name="shield" size="sm" />防盗链与访问保护</h3>
          <div>
            <div class="row heading">
              <label for="storage-origins">允许访问的站点</label>
              <button type="button" class="link" :disabled="!canAddSite" @click="addSite">添加当前站点</button>
            </div>
            <textarea id="storage-origins" v-model="origins" rows="3" maxlength="1800" placeholder="https://example.com" spellcheck="false" />
            <p>每行一个完整来源，最多 6 个。使用 HTTPS，不带路径和通配符。本机调试可使用 HTTP。</p>
          </div>
          <div class="fields">
            <label v-for="limit in limits" :key="limit.key">{{ limit.label }}
              <span class="unit">
                <input v-model.number="form[limit.key]" type="number" :min="limit.min" :max="limit.max" step="1" inputmode="numeric"
                  :aria-label="limit.label" :placeholder="limit.min + ' – ' + limit.max">
                {{ limit.unit }}
              </span>
            </label>
          </div>
          <p>每日保护上限按每次签发的文件大小累计，包括免费重试。它与用户月度扣量分开计算。达到上限后暂停签发。</p>
          <p>短期凭证可在有效期内重复使用，签发次数无法反映实际下载次数。建议同时在云端设置流量告警。</p>
        </section>
      </fieldset>
      <aside>
        <h3><Icon name="infoCircle" size="sm" />连接前请在火山控制台完成</h3>
        <ol>
          <li>新建私有桶，关闭公共读写。核对桶名和地域 ID，给专用账号授予 GetObject、PutObject、DeleteObject 权限。</li>
          <li>在桶的跨域规则中逐一添加上方站点，允许 GET、HEAD 方法和 If-Match 请求头。请勿将来源设为 *。</li>
          <li>点击「测试连接」验证读写、私有访问和跨域规则。测试会写入并删除临时文件。勾选直连，点击「验证并启用」使配置生效。</li>
        </ol>
      </aside>
    </template>
  </form>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { adminMediaStorage, siteOrigin, type StorageInput, type StorageStatus } from '@/api/admin/mediaStorage'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, type StepUpController } from '@/composables/useStepUp'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ stepUp: StepUpController }>()
const emit = defineEmits<{ busy: [active: boolean] }>()
const limits = [
  { key: 'ttl_seconds', label: '凭证有效期', unit: '秒', min: 30, max: 300 },
  { key: 'user_daily_gb', label: '每用户每日保护上限', unit: 'GB', min: 1, max: 10000 },
  { key: 'user_per_minute', label: '每用户签发频率', unit: '次/分钟', min: 1, max: 120 },
  { key: 'ip_per_minute', label: '每 IP 签发频率', unit: '次/分钟', min: 1, max: 1000 },
] as const
const current = ref<StorageStatus>()
const origins = ref('')
const site = siteOrigin(window.location.origin)
const keyInput = ref<HTMLInputElement>()
const secretInput = ref<HTMLInputElement>()
const changedCredentials = ref(false)
const action = ref<'load' | 'test' | 'save' | ''>('')
const busy = computed(() => !!action.value)
const message = ref('')
const failed = ref(false)
const controller = new AbortController()

function fields(value?: StorageStatus) {
  return {
    bucket: value?.bucket || '', region: value?.region || 'cn-beijing', internal: value?.internal ?? false,
    enabled: value?.enabled ?? false, revision: value?.revision ?? 0, ttl_seconds: value?.ttl_seconds ?? 120,
    user_per_minute: value?.user_per_minute ?? 12, ip_per_minute: value?.ip_per_minute ?? 60, user_daily_gb: value?.user_daily_gb ?? 20,
  }
}
const form = ref(fields())
const sources = computed(() => origins.value.split(/\r?\n/).map(row => row.trim()).filter(Boolean))
const canAddSite = computed(() => site && sources.value.length < 6 && !sources.value.map(siteOrigin).includes(site))
const reuse = computed(() => current.value?.has_credentials && form.value.bucket === current.value.bucket && form.value.region === current.value.region)
const dirty = computed(() => !!current.value && (changedCredentials.value ||
  JSON.stringify(fields(current.value)) !== JSON.stringify(form.value) ||
  origins.value !== (current.value.origins || []).join('\n')))

const count = (n: number) => (n || 0).toLocaleString('zh-CN')
function addSite() {
  if (canAddSite.value) origins.value = [...sources.value, site].join('\n')
}
function credentialsChanged() {
  changedCredentials.value = !!(keyInput.value?.value || secretInput.value?.value)
  message.value = ''
}
function clearCredentials() {
  if (keyInput.value) keyInput.value.value = ''
  if (secretInput.value) secretInput.value.value = ''
  changedCredentials.value = false
}
function restore(status: StorageStatus) {
  current.value = status
  form.value = fields(status)
  origins.value = (status.origins || []).join('\n')
  clearCredentials()
}
function errorMessage(error: unknown) {
  if (isStepUpBlocked(error)) return stepUpBlockReason(error) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN'
    ? '请登录管理员账户完成二次验证。' : '请先在个人资料中启用身份验证器。'
  const { status, message } = (error || {}) as { status?: number; message?: string }
  if (status === 409) return '存储配置或绑定状态已变化，请刷新后再试。'
  if (status === 429) return '请求过于频繁，请稍后再试。'
  if (status && typeof message === 'string' && /[\u4e00-\u9fa5]/.test(message) && message.length <= 180 &&
    !/(?:https?|<|>|[?&=]|[a-z0-9/+_-]{20,})/i.test(message) &&
    ![keyInput.value?.value, secretInput.value?.value].some(value => value && message.includes(value))) return message
  return '操作未完成，请检查地域、权限、跨域规则和网络后重试。'
}
function validationError(input: StorageInput) {
  if (!/^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$/.test(input.bucket)) return '请填写有效桶名，长度 3 至 63 位，使用小写字母、数字和连字符。'
  if (!/^[a-z]{2}-[a-z0-9]+(?:-[a-z0-9]+)*$/.test(input.region)) return '请填写地域 ID，例如 cn-beijing。'
  if ((!reuse.value || input.access_key_id || input.secret_access_key) && (!input.access_key_id || !input.secret_access_key)) {
    return '请同时填写 Access Key ID 和 Secret Access Key。'
  }
  if (!input.origins.length || input.origins.length > 6 || input.origins.includes('')) return '请填写 1 至 6 个有效的站点来源。'
  if (new Set(input.origins).size !== input.origins.length) return '站点来源重复，请删除重复项。'
  for (const { key, label, min, max } of limits) {
    if (!Number.isInteger(input[key]) || input[key] < min || input[key] > max) return `${label}须为 ${min} 至 ${max} 的整数。`
  }
  return ''
}
watch([form, origins], () => { message.value = '' }, { deep: true, flush: 'sync' })
watch(busy, value => emit('busy', value))
async function reload() {
  if (busy.value) return
  message.value = ''
  if (current.value && dirty.value) {
    restore(current.value)
    return
  }
  action.value = 'load'
  failed.value = false
  try {
    restore(await adminMediaStorage.status(controller.signal))
  } catch {
    failed.value = true
    message.value = '无法读取存储配置，请刷新重试。'
  } finally {
    action.value = ''
  }
}
async function submit(mode: 'test' | 'save') {
  if (!current.value?.ready || busy.value || (mode === 'save' && !dirty.value)) return
  const input: StorageInput = {
    ...form.value, origins: sources.value.map(siteOrigin),
    access_key_id: keyInput.value?.value.trim() || '', secret_access_key: secretInput.value?.value.trim() || '',
  }
  message.value = validationError(input)
  failed.value = !!message.value
  if (failed.value) return
  action.value = mode
  try {
    if (mode === 'test') {
      const result = await props.stepUp.run(() => adminMediaStorage.test(input, controller.signal))
      if (!result?.ok) throw new Error()
      message.value = '连接测试通过，当前配置尚未变更。'
    } else {
      const saved = await props.stepUp.run(() => adminMediaStorage.save(input, controller.signal))
      restore(saved)
      message.value = saved.enabled ? '存储配置已生效，新增素材将保存到 TOS。' : '配置已保存，新增素材将保存到本地。'
    }
  } catch (error) {
    if (isStepUpCancelled(error) || controller.signal.aborted) return
    failed.value = true
    message.value = errorMessage(error)
  } finally {
    action.value = ''
  }
}
onMounted(reload)
onBeforeUnmount(() => {
  clearCredentials()
  controller.abort()
  props.stepUp.onCancel()
  emit('busy', false)
})
</script>

<style scoped>
.storage { display:grid; grid-template-columns:minmax(0,1fr); gap:14px }
.row, .toolbar, .toggle, h3, button, .unit { display:flex; align-items:center; gap:8px }
.toolbar, .row { flex-wrap:wrap }
.toolbar, .heading { justify-content:space-between }
h2, h3 { font-weight:650; font-size:15px }
h3 svg { color:var(--adm-accent) }
.state { display:inline-flex; align-items:center; color:var(--adm-muted); gap:6px; border:1px solid var(--adm-line); border-radius:6px; padding:3px 7px; font-size:12px }
.state::before { content:''; width:6px; height:6px; border-radius:50%; background:currentColor }
.state.active { color:var(--adm-accent); background:var(--adm-selected); border-color:transparent }
fieldset, .metrics, .fields { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:14px; min-width:0 }
.metrics, section, aside { border:1px solid var(--adm-line); border-radius:12px; background:var(--adm-surface); padding:16px 20px }
.metrics { grid-template-columns:repeat(4,minmax(0,1fr)); gap:0; padding:14px 0 }
.metrics div { padding-inline:20px }
.metrics div + div { border-left:1px solid var(--adm-line) }
dd { font-size:19px; font-weight:630; overflow-wrap:anywhere }
small { font-weight:400; margin-left:6px }
dt, small, p, ol, .unit { font-size:12px; color:var(--adm-muted); overflow-wrap:anywhere }
section { display:flex; flex-direction:column; gap:12px; min-width:0 }
.separator { border-top:1px solid var(--adm-line); margin-block:4px }
.fields label { min-width:0 }
button, input:not([type=checkbox]), textarea, .unit { background:var(--adm-surface); color:var(--adm-text); border:1px solid var(--adm-line); border-radius:7px; padding:0 10px; height:34px; min-width:0; font-size:13px }
button { font-weight:530; cursor:pointer; justify-content:center }
button:hover:enabled { background:var(--adm-hover); color:var(--adm-accent) }
button.primary, button.primary:hover:enabled { color:var(--adm-on-action); background:var(--adm-action); border-color:var(--adm-action) }
button.link { color:var(--adm-accent); border:0; font-size:12px; height:22px; padding:0 4px }
input:not([type=checkbox]), textarea, .unit { display:block; width:100%; margin-top:5px }
.fields .unit { display:flex; padding-left:0; white-space:nowrap; color:var(--adm-muted); font-size:12px }
.unit input[type=number] { margin:0; height:100%; border:0; background:transparent; box-shadow:none; outline:none }
textarea { resize:vertical; height:auto; padding-block:7px; margin-bottom:6px }
.toggle { cursor:pointer }
.toggle input { accent-color:var(--adm-action) }
:is(button,input,textarea):disabled { cursor:not-allowed; opacity:.55 }
input[readonly] { background:var(--adm-raised); color:var(--adm-muted) }
button:focus-visible, input:focus-visible, textarea:focus-visible, .unit:focus-within { outline:2px solid var(--adm-accent); outline-offset:1px }
.notice { border-radius:8px; padding:10px 12px; background:var(--adm-selected); color:var(--adm-accent) }
.warning, .failed { color:color-mix(in srgb, #de534d 78%, var(--adm-text)) }
.failed { background:color-mix(in srgb, currentColor 8%, var(--adm-surface)) }
aside h3 { font-size:13px }
ol { list-style:decimal; padding-left:1.2rem; margin-top:8px; line-height:1.9 }
@media (max-width:1100px) {
  fieldset { grid-template-columns:minmax(0,1fr) }
}
@media (max-width:600px) {
  .metrics { grid-template-columns:repeat(2,minmax(0,1fr)); row-gap:12px }
  .metrics div:nth-child(3) { border-left:0 }
  .metrics div, section, aside { padding-inline:13px }
  .fields { grid-template-columns:minmax(0,1fr) }
  .buttons { gap:6px }
  button { padding-inline:8px }
}
</style>
