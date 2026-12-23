<template>
  <div v-if="!result && !error" class="loading" role="status"><Icon name="refresh" class="animate-spin" size="sm" />正在读取视频任务…</div>
  <template v-else>
    <div v-if="error" class="warning" role="alert">
      <Icon name="exclamationCircle" size="sm" />
      {{ result ? '未能更新任务，正在显示上次读取的记录。' : '暂时无法读取视频任务，请检查网络并重试。' }}
      <button :disabled="busy" @click="reload()">重新加载</button>
    </div>
    <HistoryStart v-if="empty" />
    <section v-else-if="result" ref="library" aria-label="视频任务" class="library">
      <div class="tools">
        <h1>生成记录</h1>
        <span v-if="result.counts.active" class="live"><i />进度自动更新</span>
        <div class="controls">
          <label><Icon name="search" size="sm" />
            <input v-model="search" type="search" maxlength="256" aria-label="搜索模型或任务编号" placeholder="搜索模型或任务编号" @keydown.enter="applySearch" />
          </label>
          <button title="刷新任务" aria-label="刷新任务" :disabled="busy" @click="reload()">
            <Icon name="refresh" size="sm" :class="{'animate-spin':busy}" />
          </button>
          <RouterLink class="create" to="/videos?tab=generate"><Icon name="plus" size="sm" />创建视频</RouterLink>
        </div>
      </div>
      <nav aria-label="任务状态筛选">
        <button v-for="item in filters" :key="item.id" :aria-pressed="filter===item.id" @click="changeFilter(item.id)">
          {{ item.name }} <span>{{ result.counts[item.id] }}</span>
        </button>
        <button v-if="keyId" class="scope" @click="clearFilters">仅此密钥 #{{keyId}} <Icon name="x" size="xs" /></button>
        <button v-else-if="query" class="scope" @click="clearFilters">清除搜索 <Icon name="x" size="xs" /></button>
      </nav>
      <p v-if="hasOutputs" class="storage-note">
        <Icon name="infoCircle" size="sm"/>
        <span><strong>成片保留24小时</strong><template v-if="canStillSave">，请尽快保存到素材库</template>。在历史任务中播放、下载不计素材流量。未保存的成片不占个人空间，素材库按空间和流量规则计量。</span>
      </p>
      <div v-if="!result.data.length || changing" class="loading">
        <Icon name="search" size="md" /> {{ busy ? '正在查找任务…' : '没有符合条件的任务' }}
        <button v-if="!busy" @click="clearFilters">查看全部任务</button>
      </div>
      <div v-else class="body" :class="{inspecting:!!selected}">
        <div class="tasks" :class="{'with-actions':hasActions}" :aria-busy="busy">
          <div class="labels" aria-hidden="true">
            <span>模型与任务编号</span><span>规格</span><span>创建时间</span><span>费用</span><span>状态</span>
            <span v-if="hasActions" class="action-label">个人素材库</span>
          </div>
          <template v-for="job in result.data" :key="job.job_id">
            <div class="task-row" :class="{'has-save':hasAction(job)}">
              <button class="task" :aria-expanded="job.job_id===chosenId" :aria-label="job.model+' '+job.job_id+' '+taskStatus[job.status]+(job.status==='completed'?' '+expiryLabel(job):'')" @click="choose(job)">
                <div class="model">
                  <span class="symbol" :class="job.status">
                    <Icon :name="symbol(job)" size="md" :class="{'animate-spin':inProgress(job.status)&&job.accessible}" />
                  </span>
                  <div>
                    <strong>{{job.model}}</strong><small :title="job.job_id">{{shortId(job.job_id)}}</small>
                    <span v-if="job.status==='completed'" class="expires" :class="{expired:isExpired(job)}">{{ expiryLabel(job) }}</span>
                  </div>
                </div>
                <div class="spec">{{job.resolution}} <small>{{job.duration}} 秒 · {{job.aspect_ratio}}</small></div>
                <time :datetime="job.created_at">{{jobTime(job.created_at)}}</time>
                <div class="cost">{{formatAmount(job)}}<small>{{settlement(job)}}</small></div>
                <div class="status" :class="job.status"><i />{{taskStatus[job.status]}}</div>
                <Icon class="chevron" name="chevronRight" size="xs" />
              </button>
              <div v-if="hasAction(job)" class="quick-save">
                <RouterLink v-if="job.library_asset_id" :to="{path:'/media-library',query:{asset:job.library_asset_id}}" title="在素材库中查看">
                  <Icon name="checkCircle" size="sm"/>已保存
                </RouterLink>
                <button v-else :disabled="saving.has(job.job_id)" :aria-busy="saving.has(job.job_id)" @click="saveToLibrary(job)">
                  <Icon :name="saving.has(job.job_id)?'refresh':'grid'" :class="{'animate-spin':saving.has(job.job_id)}" size="sm"/>
                  {{saving.has(job.job_id)?'正在保存…':'保存到素材库'}}
                </button>
              </div>
            </div>
            <TaskInspector v-if="narrow && chosenId===job.job_id" :job="job" :expired="isExpired(job)" :saving="saving.has(job.job_id)" @expire="expire" @save="saveToLibrary" @close="chosenId=''" @changed="reload()" />
          </template>
          <footer v-if="pages>1">
            <span>共 {{result.counts[filter]}} 条</span>
            <button aria-label="上一页" :disabled="busy || page===1" @click="turn(page-1,true)"><Icon name="chevronLeft" size="sm" /></button>
            {{ page }} / {{ pages }}
            <button aria-label="下一页" :disabled="busy || page>=pages" @click="turn(page+1,true)"><Icon name="chevronRight" size="sm" /></button>
          </footer>
        </div>
        <TaskInspector v-if="!narrow && selected" :key="selected.job_id" :job="selected" :expired="isExpired(selected)" :saving="saving.has(selected.job_id)" @expire="expire" @save="saveToLibrary" @close="chosenId=''" @changed="reload()" />
      </div>
    </section>
  </template>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useMediaQuery } from '@vueuse/core'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores'
import { mediaLibrary } from '@/api/mediaLibrary'
import { submittedPrompt } from '../generator/referenceText'
import { videoHistory, videoExpiresAt, type HistoryFilter, type HistoryJob, type HistoryPage } from '@/api/videoHistory'
import Icon from '@/components/icons/Icon.vue'
import TaskInspector from './TaskInspector.vue'
import HistoryStart from './HistoryStart.vue'
import { expiryTime, formatAmount, inProgress, jobTime, settlement, taskStatus } from './taskDisplay'

const route = useRoute()
const router = useRouter()
const app = useAppStore()
const auth = useAuthStore()
const narrow = useMediaQuery('(max-width: 1000px)')
const filters = [
  {id:'all',name:'全部'}, {id:'active',name:'处理中'}, {id:'completed',name:'已完成'},
  {id:'failed',name:'失败'}, {id:'canceled',name:'已取消'},
] as const
const pageSize = 16
const page = ref(1)
const library = ref<HTMLElement>()
const result = shallowRef<HistoryPage>()
const changing = ref(false)
const error = ref(false)
const busy = ref(false)
const keyId = ref<number>()
const filter = ref<HistoryFilter>('all')
const search = ref('')
const query = ref('')
const chosenId = ref('')
const selected = computed(() => result.value?.data.find(job => job.job_id === chosenId.value))
const hasOutputs = computed(() => !!result.value?.data.some(job=>job.status==='completed'))
const now = ref(Date.now())
const unavailable = ref(new Set<string>())
const hasActions = computed(() => !!result.value?.data.some(hasAction))
const canStillSave = computed(() => !!result.value?.data.some(job=>hasAction(job) && !job.library_asset_id))
const saving = ref(new Set<string>())
// A poll that started before a save completed can still return an older snapshot.
const savedDuringLoad = new Map<string,string>()
const pages = computed(() => Math.max(1, Math.ceil((result.value?.counts[filter.value] || 0) / pageSize)))
const empty = computed(() => result.value?.counts.all===0 && !query.value && !keyId.value && filter.value==='all' && !error.value && !changing.value)
let request: AbortController | undefined
let timer: number | undefined
let debounce: number | undefined
let expiryTimer: number | undefined
let disposed=false

function expire(job: HistoryJob) {
  unavailable.value.add(job.job_id)
}
function isExpired(job: HistoryJob) {
  return job.status==='completed' && (unavailable.value.has(job.job_id) || videoExpiresAt(job)<=now.value)
}
function expiryLabel(job: HistoryJob) {
  const expiry=videoExpiresAt(job)
  if(!expiry)return '成片暂不可用'
  return expiryTime(expiry,true)+(isExpired(job)?' 已过期':' 到期')
}
function hasAction(job: HistoryJob) {
  return job.status==='completed' && (!!job.library_asset_id || (job.accessible && !isExpired(job)))
}
// Only wake the list at the next expiry. This never refreshes a playing video.
function scheduleExpiry() {
  window.clearTimeout(expiryTimer)
  now.value=Date.now()
  let next=Infinity
  for(const job of result.value?.data || []) {
    if(job.status!=='completed')continue
    const expiry=videoExpiresAt(job)
    if(expiry>now.value)next=Math.min(next,expiry)
  }
  if(Number.isFinite(next))expiryTimer=window.setTimeout(scheduleExpiry,Math.min(next-now.value,2147483647))
}
watch(result,scheduleExpiry,{flush:'sync'})
async function saveToLibrary(job: HistoryJob) {
  const owner=auth.user?.id
  const {job_id,key_id,model}=job
  if (!owner || !job.accessible || job.status!=='completed' || job.library_asset_id || saving.value.has(job_id)) return
  if (isExpired(job) || videoExpiresAt(job)<=Date.now()){scheduleExpiry();return}
  saving.value.add(job_id)
  try {
    const item=await mediaLibrary.fromVideo({
      job_id,key_id,prompt:submittedPrompt(owner,job_id),
      name:model.replace(/[/\\]/g,'-').slice(0,110)+'-'+job_id.slice(-8)+'.mp4',
    })
    if(disposed || auth.user?.id!==owner)return
    if(busy.value)savedDuringLoad.set(job_id,item.id)
    if(result.value)result.value={
      ...result.value,
      data:result.value.data.map(row=>row.job_id===job_id?{...row,library_asset_id:item.id}:row),
    }
    app.showSuccess('视频已保存到素材库')
  } catch (error) {
    if(disposed || auth.user?.id!==owner)return
    if ((error as {status?:number})?.status===410) {
      expire(job)
      app.showError('成片已过期，无法保存到素材库。')
    } else app.showError('保存失败，请检查成片是否过期及素材库剩余空间。')
  } finally {
    saving.value.delete(job_id)
  }
}

function shortId(id: string) {
  return id.length > 21 ? id.slice(0,10) + '…' + id.slice(-8) : id
}
function symbol(job: HistoryJob) {
  if (!job.accessible) return 'lock'
  if (isExpired(job)) return 'clock'
  if (job.status==='completed') return 'play'
  if (job.status==='failed') return 'exclamationCircle'
  return inProgress(job.status) ? 'refresh' : 'ban'
}

function choose(job: HistoryJob) {
  chosenId.value = chosenId.value===job.job_id ? '' : job.job_id
}
function changeFilter(status: HistoryFilter) {
  if (filter.value===status) return
  filter.value = status
  turn(1)
}
function turn(value: number, scroll=false) {
  if (scroll) library.value?.scrollIntoView?.({block:'start'})
  page.value = value
  void reload(true)
}
function clearFilters() {
  if (route.query.key_id || route.query.job_id) {
    void router.replace({path:'/videos/history'})
    return
  }
  reset()
}
function reset() {
  const id = route.query.key_id
  const job = route.query.job_id
  keyId.value = typeof id === 'string' && /^[1-9]\d*$/.test(id) && Number.isSafeInteger(Number(id)) ? Number(id) : undefined
  search.value = query.value = typeof job === 'string' && /^[\w.:-]{1,256}$/.test(job) ? job : ''
  filter.value = 'all'
  turn(1)
}
function applySearch() {
  window.clearTimeout(debounce)
  if (query.value === search.value.trim()) return
  query.value = search.value.trim()
  turn(1)
}
watch(search, () => {
  window.clearTimeout(debounce)
  if (query.value !== search.value.trim()) debounce = window.setTimeout(applySearch, 300)
})
watch([() => route.query.job_id, () => route.query.key_id], reset, { immediate:true })

// Read the account snapshot once per tick. Refresh only the inspected active
// job via the workbench instead of sending one provider request for every row.
async function reload(resetSelection=false) {
  window.clearTimeout(timer)
  request?.abort()
  savedDuringLoad.clear()
  request = new AbortController()
  const { signal } = request
  busy.value = true
  changing.value = resetSelection
  if (resetSelection) {
    chosenId.value = ''
  }
  try {
    const job = selected.value
    if (job?.accessible && inProgress(job.status)) {
      await videoHistory.refresh(job, signal).catch(() => undefined)
      if (signal.aborted) return
    }
    const next = await videoHistory.list({
      page:page.value, page_size:pageSize, status:filter.value, key_id:keyId.value, q:query.value || undefined,
    }, signal)
    if (signal.aborted) return
    error.value = false
    const last = Math.max(1, Math.ceil(next.counts[filter.value] / pageSize))
    if (page.value > last) { turn(last); return }
    const initial = resetSelection || !result.value
    result.value = savedDuringLoad.size ? {...next,data:next.data.map(row=>{
      const id=savedDuringLoad.get(row.job_id)
      return id && !row.library_asset_id ? {...row,library_asset_id:id}:row
    })} : next
    if (initial || (chosenId.value && !selected.value)) {
      const target = next.data.find(row => row.job_id===route.query.job_id)
      chosenId.value = target?.job_id || (!narrow.value ? next.data[0]?.job_id : '') || ''
    }
  } catch {
    if (!signal.aborted) {
      if (resetSelection) result.value = undefined
      error.value = true
    }
  } finally {
    if (!signal.aborted) {
      busy.value = false
      changing.value = false
      if (!document.hidden && result.value?.counts.active) timer = window.setTimeout(() => reload(), error.value ? 15000 : 6500)
    }
  }
}
function visibility() {
  scheduleExpiry()
  window.clearTimeout(timer)
  if (!document.hidden && !busy.value) void reload()
}
onMounted(() => document.addEventListener('visibilitychange',visibility))
onBeforeUnmount(() => {
  disposed=true
  window.clearTimeout(expiryTimer)
  request?.abort()
  window.clearTimeout(debounce)
  window.clearTimeout(timer)
  document.removeEventListener('visibilitychange',visibility)
})
</script>
<style scoped src="./library.css"></style>
