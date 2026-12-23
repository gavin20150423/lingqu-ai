<template>
  <section class="dispatch-panel membership" aria-label="动态分组与账号归属">
    <div class="dp-bar">
      <strong>账号归属</strong>
      <span class="dp-note">{{ groups.length }} 个分组 · {{ accounts.length }} 个账号</span>
      <span v-if="!enabled" class="dp-tag">只读</span>
      <button class="dp-btn dp-push" type="button" :disabled="busy" @click="reload">刷新</button>
      <button v-if="enabled" class="dp-btn dp-primary" type="button" :disabled="busy || failed" @click="edit()">新增分组</button>
    </div>
    <p v-if="message" class="dp-note" role="status">{{ message }}</p>
    <p v-if="failed" class="dp-alert" role="alert">分组数据读取失败，请刷新后再操作。</p>
    <p v-else-if="!data" class="dp-empty" role="status">正在读取分组与绑定…</p>
    <div v-else class="pm-layout">
      <aside class="dp-scroll">
        <div class="pm-find"><input type="search" v-model="groupQuery" aria-label="搜索分组" placeholder="搜索分组、平台或编号" /></div>
        <div class="pm-groups">
          <button type="button" :aria-pressed="!filter" @click="filter=''">全部账号<span>{{ accounts.length }}</span></button>
          <button type="button" :aria-pressed="filter==='none'" @click="filter='none'">未分组<span>{{ unassigned }}</span></button>
          <button v-for="g in visibleGroups" :key="g.id" type="button" :aria-pressed="filter===g.id" @click="filter=g.id">
            <span><b>{{ g.name }}</b><small>{{ g.platform }} · {{ g.autoAssignAccountsByRate ? '自动 ≤ '+g.autoAssignMaxRate+'×' : '手动' }}</small></span>
            <span>{{ counts.get(g.id) ?? 0 }}</span>
          </button>
          <p v-if="!visibleGroups.length" class="dp-empty">{{ groupQuery ? '没有匹配的分组' : '暂无分组' }}</p>
        </div>
      </aside>
      <div class="dp-policy pm-accounts">
        <div v-if="selected" class="dp-bar dp-block pm-summary">
          <div>
            <strong>{{ selected.name }}</strong> <span class="dp-note">#{{ selected.id }} · {{ selected.platform }}</span>
            <small>计费倍率 {{ selected.rateMultiplier }}× · {{ selected.autoAssignAccountsByRate ? '自动纳入倍率不高于 '+selected.autoAssignMaxRate+'× 的同平台账号' : '未开启自动分组' }}</small>
          </div>
          <button v-if="enabled" type="button" class="dp-btn dp-push" :disabled="busy" @click="edit(selected)">编辑分组规则</button>
        </div>
        <div class="dp-bar">
          <input type="search" v-model="query" aria-label="搜索账号" placeholder="搜索账号、平台或编号" />
          <select v-model="status" aria-label="筛选账号状态">
            <option value="">全部状态</option><option value="active">可调度</option><option value="paused">已暂停</option>
            <option value="auto">参与自动分组</option><option value="manual">仅手动分组</option>
          </select>
          <span class="dp-note dp-push">共 {{ filtered.length }} 个账号</span>
        </div>
        <div class="dp-scroll">
          <table class="dp-table">
            <thead><tr><th>调度账号</th><th>所属分组</th><th>自动分组</th><th>调度状态</th></tr></thead>
            <tbody>
              <tr v-for="a in pageRows" :key="a.id">
                <td><b class="dp-name" :title="a.name">{{ a.name }}</b><small>#{{ a.id }} · {{ a.platform }}</small></td>
                <td class="pm-members">
                  <div v-if="links.get(a.id)?.length">
                    <button v-for="b in links.get(a.id)" :key="b.group" class="dp-tag" type="button"
                      :aria-pressed="filter===b.group" :title="b.automatic ? '由分组规则自动绑定' : '手动绑定'" @click="filter=b.group">
                      {{ groupMap.get(b.group)?.name ?? '#'+b.group }} · {{ b.automatic ? '自动' : '手动' }}
                    </button>
                  </div>
                  <span v-else class="dp-note">未分组</span>
                </td>
                <td>
                  <button v-if="enabled" class="pm-toggle" type="button" role="switch" :aria-checked="a.dynamicGroupEnabled"
                    :aria-label="a.name+' 参与自动分组'" :disabled="busy" @click="toggle(a,'dynamic-group')"><i /></button>
                  <span v-else>{{ a.dynamicGroupEnabled ? '参与' : '不参与' }}</span>
                </td>
                <td><i class="dp-dot" :data-state="isEnabled(a) ? 'ok' : 'idle'" />{{ isEnabled(a) ? '已开启' : a.schedulable ? '渠道已停用' : '已暂停' }}
                  <button v-if="enabled" type="button" class="dp-link pm-change" :disabled="busy" @click="toggle(a,'scheduling')">{{ isEnabled(a) ? '暂停' : '恢复' }}</button>
                </td>
              </tr>
            </tbody>
          </table>
          <p v-if="!pageRows.length" class="dp-empty">{{ accounts.length ? '没有符合条件的账号' : '暂无调度账号' }}</p>
        </div>
        <div class="dp-bar">
          <span class="dp-note">自动分组仅调整规则绑定，手动绑定保留。</span>
          <template v-if="pages>1">
            <button class="dp-btn dp-push" type="button" :disabled="page===1" @click="page--">上一页</button>
            <span>{{ page }} / {{ pages }}</span>
            <button class="dp-btn" type="button" :disabled="page===pages" @click="page++">下一页</button>
          </template>
        </div>
      </div>
    </div>
    <BaseDialog v-if="editor" :show="true" :title="editor.group ? '编辑分组规则' : '新增分组'"
      :close-on-escape="!saving" :close-on-click-outside="false" :show-close-button="!saving" @close="editor=undefined">
      <form class="dispatch-panel" @submit.prevent="save">
        <label>分组名称<input v-model.trim="editor.name" required maxlength="100" :disabled="saving || !!editor.group" /></label>
        <label>平台<select v-model="editor.platform" :disabled="saving || !!editor.group">
          <option v-for="p in platforms" :key="p" :value="p">{{ p }}</option>
          <option v-if="!platforms.includes(editor.platform)" :value="editor.platform">{{ editor.platform }}</option>
        </select></label>
        <label class="dp-bar"><input type="checkbox" v-model="editor.auto" :disabled="saving" />按成本系数自动分组</label>
        <label v-if="editor.auto">纳入账号的倍率上限（含）<input type="number" v-model.number="editor.limit" required min="0" step="any" :disabled="saving" /></label>
        <p class="dp-note">优先使用采购成本系数，未设置时沿用账号倍率。只匹配同平台且允许自动分组的账号，排除生图分组成员。{{ editor.group ? '当前分组计费倍率 '+editor.group.rateMultiplier+'× 保持不变。' : '新分组使用默认计费倍率 1×。' }}</p>
        <p v-if="error" role="alert" class="dp-alert">{{ error }}</p>
        <div class="dp-bar">
          <button type="button" class="dp-btn dp-push" :disabled="saving" @click="editor=undefined">取消</button>
          <button type="submit" class="dp-btn dp-primary" :disabled="busy || !valid">{{ saving ? '正在保存…' : '保存' }}</button>
        </div>
      </form>
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { pilotPost, pilotPut } from './api'
import { matches, useOpsQuery } from './OpsData'
import { opsMessage } from './OpsForm'
import { usePilotAction } from './usePilotAction'
import './Dispatch.css'

interface Entry { id:string; name:string; platform:string; _revision:string }
interface Group extends Entry { autoAssignAccountsByRate:boolean; autoAssignMaxRate:number|null; rateMultiplier:number }
interface Account extends Entry { schedulable:boolean; channelEnabled?:boolean; dynamicGroupEnabled:boolean }
function isEnabled(account:Account){return account.schedulable && account.channelEnabled!==false}
interface Binding { account:string; group:string; automatic:boolean }
interface Membership { groups:Group[]; accounts:Account[]; bindings:Binding[] }
const props = defineProps<{enabled:boolean;isolated:boolean}>()
const run = usePilotAction()
const {data, read, loading, failed} = useOpsQuery<Membership>('membership')
const saving = ref(false)
const busy = computed(() => loading.value || saving.value)
const message = ref('')
const error = ref('')
const groupQuery = ref('')
const filter = ref('')
const query = ref('')
const status = ref('')
const page = ref(1)
const size = 30
const platforms = ['openai','anthropic','gemini','grok','antigravity']
const editor = ref<{group?:Group;name:string;platform:string;auto:boolean;limit:number|string}>()
const groups = computed(() => data.value?.groups || [])
const accounts = computed(() => data.value?.accounts || [])
const visibleGroups = computed(() => groups.value.filter(g => matches(groupQuery.value,g.name,g.platform,g.id)))
const groupMap = computed(() => new Map(groups.value.map(g => [g.id,g])))
const selected = computed(() => groupMap.value.get(filter.value))
const links = computed(() => {
  const result = new Map<string,Binding[]>()
  for (const b of data.value?.bindings || []) {
    const list = result.get(b.account) || []
    list.push(b)
    result.set(b.account,list)
  }
  return result
})
const counts = computed(() => {
  const result = new Map<string,number>()
  for (const b of data.value?.bindings || []) result.set(b.group,(result.get(b.group) ?? 0)+1)
  return result
})
const unassigned = computed(() => accounts.value.filter(a => !links.value.has(a.id)).length)
const filtered = computed(() => accounts.value.filter(a => {
  const member = links.value.get(a.id)
  if (filter.value === 'none' ? !!member : filter.value && !member?.some(b => b.group===filter.value)) return false
  if (status.value==='active' && !isEnabled(a) || status.value==='paused' && isEnabled(a)) return false
  if (status.value==='auto' && !a.dynamicGroupEnabled || status.value==='manual' && a.dynamicGroupEnabled) return false
  return matches(query.value,a.name,a.platform,a.id)
}))
const pages = computed(() => Math.max(1,Math.ceil(filtered.value.length/size)))
const pageRows = computed(() => filtered.value.slice((page.value-1)*size,page.value*size))
watch([query,filter,status], () => { page.value=1 })
const valid = computed(() => {
  const e = editor.value
  if (!e?.name || e.auto && (typeof e.limit!=='number' || !Number.isFinite(e.limit) || e.limit<0)) return false
  return !e.group || e.auto!==e.group.autoAssignAccountsByRate || e.auto && e.limit!==e.group.autoAssignMaxRate
})
async function reload(){
  message.value=''
  await read()
  if (data.value && filter.value!=='none' && !selected.value) filter.value=''
  page.value=Math.min(page.value,pages.value)
}
function edit(group?:Group){
  error.value=''
  editor.value={group,name:group?.name || '',platform:group?.platform || 'openai',auto:group?.autoAssignAccountsByRate || false,limit:group?.autoAssignMaxRate ?? 1}
}
async function update(action:()=>Promise<unknown>, question:string){
  if (!props.enabled || busy.value || !window.confirm(question+(props.isolated ? '仅修改本地隔离库。' : '可能改变实际调度范围。'))) return
  saving.value=true
  message.value=''
  error.value=''
  try {
    await run(action)
    editor.value=undefined
    await reload()
    message.value=failed.value ? '已保存，重新读取失败。' : '已保存并刷新账号归属。'
  } catch(e) {
    if (editor.value) error.value=opsMessage(e)
    else message.value=opsMessage(e)
  } finally { saving.value=false }
}
function save(){
  const e = editor.value
  if (!e || !valid.value) return
  const rule={autoAssignAccountsByRate:e.auto,autoAssignMaxRate:e.auto ? Number(e.limit) : null}
  const g=e.group
  if (g) void update(() => pilotPut('groups/'+g.id+'/dynamic',{_revision:g._revision,...rule}),'确认修改「'+g.name+'」的分组规则？')
  else void update(() => pilotPost('groups',{name:e.name,platform:e.platform,...rule}),'确认创建「'+e.name+'」？')
}
function toggle(a:Account,kind:'scheduling'|'dynamic-group'){
  const scheduling=kind==='scheduling'
  const enabled=scheduling ? !isEnabled(a) : !a.dynamicGroupEnabled
  const label=scheduling ? (enabled ? '恢复调度' : '暂停调度') : (enabled ? '参与自动分组' : '退出自动分组')
  void update(() => pilotPut('channels/'+a.id+'/'+kind,{_revision:a._revision,enabled}),'确认让「'+a.name+'」'+label+'？')
}
void reload()
</script>

<style scoped>
.pm-layout{display:grid;grid-template-columns:clamp(190px,21%,300px) minmax(0,1fr);align-items:start;gap:16px}
.pm-find{padding:12px;border-bottom:1px solid var(--adm-line)}
.pm-find input,form.dispatch-panel label:not(.dp-bar) :is(input,select){width:100%}
form.dispatch-panel label:not(.dp-bar) :is(input,select){display:block;margin-top:6px}
.pm-groups{max-height:65vh;overflow:auto;scrollbar-width:thin;padding:6px}
.pm-groups button{display:flex;justify-content:space-between;align-items:center;gap:8px;padding:10px 12px;width:100%;border-radius:6px;text-align:left}
.pm-groups button>span:last-child{font-variant-numeric:tabular-nums;color:var(--adm-muted)}
.pm-groups button:hover{background:var(--adm-hover)}
.pm-groups [aria-pressed=true],.pm-members [aria-pressed=true]{background:var(--adm-selected);color:var(--adm-accent)}
.pm-accounts{align-content:start}
.dispatch-panel .pm-summary{display:flex;padding:12px 14px}
.pm-members{width:45%;min-width:165px;white-space:normal}
.pm-members div{display:flex;flex-wrap:wrap;gap:5px}
.pm-members button:hover{color:var(--adm-accent)}
.pm-toggle{display:inline-flex;align-items:center;background:var(--adm-line);width:31px;height:18px;border-radius:14px;padding:3px;vertical-align:middle}
.pm-toggle i{width:12px;height:12px;background:var(--adm-muted);border-radius:50%;transition:transform .15s}
.pm-toggle[aria-checked=true]{background:var(--adm-action)}
.pm-toggle[aria-checked=true] i{transform:translateX(13px);background:var(--adm-on-action)}
.pm-change{margin-left:12px}
@media(max-width:840px){.pm-layout{grid-template-columns:minmax(0,1fr)}.pm-groups{max-height:175px}}
</style>
