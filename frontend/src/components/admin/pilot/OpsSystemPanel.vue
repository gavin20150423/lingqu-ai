<template>
  <div class="op-stack">
    <OpsEditor v-if="editing" :kind="editing" :probe-allowed="probeAllowed" :isolated="isolated" @close="editing=undefined" @saved="saved" />
    <p v-if="notice" role="status" class="op-notice">{{ notice }}</p>
    <template v-if="tab === 'alerts'">
      <section class="op-box">
        <div class="op-top">
          <h3>通知渠道</h3>
          <button v-if="manage" type="button" class="op-btn" @click="editing = 'notifications'">配置通知</button>
          <button v-if="manage && probeAllowed && !isolated" type="button" class="op-btn" :disabled="testing || !methods.some(m=>m.enabled)" @click="sendTest">{{ testing ? '发送中…' : '发送测试' }}</button>
          <span class="op-meta op-push">告警合并窗口 · {{ mins(runtime?.alertMergeWindowMinutes) }}</span>
        </div>
        <template v-if="alerts">
          <div class="op-list">
            <div v-for="item in methods" :key="item.name">
              <b>{{ item.name }}</b>
              <span class="op-dot" :class="{ 'op-ok': item.enabled }">{{ active(item.enabled) }}</span>
            </div>
          </div>
          <div class="op-notice op-bar">
            <span>最近推送测试 · {{ when(alerts.last_test_time) }}</span>
            <span v-if="alerts.last_test_time" :class="alerts.last_test_succeeded ? 'op-ok' : 'op-bad'">{{ alerts.last_test_succeeded ? '成功' : '失败' }}</span>
          </div>
        </template>
        <p v-else class="op-state">{{ alertsFailed ? '通知状态读取失败，请稍后刷新。' : '正在读取通知状态…' }}</p>
      </section>
      <section class="op-box">
        <div class="op-top"><h3>上游预警</h3><span class="op-meta">继承原配置</span></div>
        <div class="op-list">
          <div><span>低余额通知</span><b>{{ balances?.summary ? num(balances.summary.alert_enabled) + ' 个账号启用' : '—' }}</b></div>
          <div><span>成本变动通知</span><b>{{ costs?.settings?.alert_enabled ? num(costs.settings.alert_threshold_percent) + '%' : active(costs?.settings?.alert_enabled) }}</b></div>
          <div><span>视频涨价通知</span><b>{{ active(video?.settings?.alert_enabled) }}</b></div>
        </div>
        <p class="op-notice">账号、收件地址和密钥已隐藏。刷新状态不会发送测试通知。</p>
      </section>
    </template>

    <template v-else>
      <div class="op-metrics">
        <div><span>调度快照</span><strong :class="snapshot?.ready ? 'op-ok' : 'op-warn'">{{ snapshot?.ready ? '就绪' : snapshot?.stale ? '已过期' : snapshot ? '预热中' : '—' }}</strong>
          <small>最近刷新 · {{ when(snapshot?.refreshed_at) }}</small></div>
        <div><span>已加载分组</span><strong>{{ num(snapshot?.group_count) }}</strong>
          <small>快照时长 {{ num(snapshot?.age_seconds) }} / {{ num(snapshot?.max_age_seconds) }} 秒</small></div>
        <div><span>内存调度记录</span><strong>{{ num(diagnostics?.decisionLog?.inMemory) }}</strong><small>保留期限 · {{ num(runtime?.dataRetentionDays) }} 天</small></div>
        <div><span>记录写入失败</span><strong :class="{ 'op-bad': diagnostics?.decisionLog?.persistFailures }">{{ num(diagnostics?.decisionLog?.persistFailures) }}</strong>
          <small>最近失败 · {{ when(diagnostics?.decisionLog?.lastPersistFailureAt) }}</small></div>
      </div>
      <section class="op-box">
        <div class="op-top"><h3>调度服务参数</h3><span class="op-meta">配置状态以调度服务为准。是否接管请求还取决于网关配置。</span>
          <button v-if="manage" type="button" class="op-btn op-push" @click="editing='runtime'">调度与探测设置</button>
        </div>
        <div v-if="runtime" class="op-grid">
          <div class="op-list">
            <div><span>智能调度</span><b>{{ active(runtime.dispatchEnabled) }}</b></div>
            <div><span>异常时回退原生调度</span><b>{{ active(runtime.dispatchFailOpen) }}</b></div>
            <div><span>自动恢复</span><b>{{ active(runtime.dispatchAutoRecover) }}</b></div>
            <div><span>选取账号超时</span><b>{{ num(runtime.dispatchSelectTimeoutMs) }} ms</b></div>
          </div>
          <div class="op-list">
            <div><span>自动探测配置</span><b>{{ active(runtime.probeEnabled) }}</b></div>
            <div><span>普通 / 图片探测间隔</span><b>{{ num(runtime.probeIntervalSeconds) }} / {{ num(runtime.probeImageIntervalSeconds) }} 秒</b></div>
            <div><span>并发探测上限</span><b>{{ num(runtime.probeMaxConcurrentAccounts) }} 个账号</b></div>
            <div><span>探测超时</span><b>{{ num(runtime.probeTimeoutSeconds) }} 秒</b></div>
          </div>
        </div>
      </section>
    </template>

    <p v-if="partialFailure" role="status" class="op-warn">部分监控数据暂时无法读取，请稍后刷新。</p>
    <div class="op-bar">
      <RouterLink to="/admin/upstreams?tab=tasks">后台任务中心 ↗</RouterLink>
      <span class="op-meta">查看各任务的开关、执行结果和历史记录</span>
      <span v-if="diagnostics?.lastProbeAt" class="op-meta op-push">最新探测 · {{ when(diagnostics.lastProbeAt) }}</span>
    </div>
    <template v-if="diagnostics && tab !== 'alerts'">
      <section class="op-box">
        <div class="op-top"><h3>数据存储</h3></div>
        <div v-if="diagnostics.storage?.length" class="op-table">
          <table>
            <thead><tr><th>类别</th><th>记录数</th><th>占用空间</th></tr></thead>
            <tbody>
              <tr v-for="row in diagnostics.storage" :key="row.category">
                <td>{{ row.label || row.category }}</td><td>{{ num(row.rows) }}</td><td>{{ num(row.bytes / 1024 / 1024, 3) }} MiB</td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-else class="op-state">未记录存储信息</p>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import OpsEditor from './OpsEditor.vue'
import { pilotPost } from './api'
import { usePilotAction } from './usePilotAction'
import { opsMessage, type OpsKind } from './OpsForm'
import { active, mins, num, useOpsQuery, when, type OpsAlerts, type OpsBalances, type OpsCosts, type OpsDiagnostics, type OpsRuntime, type OpsSnapshot, type OpsVideo } from './OpsData'

const props = defineProps<{ tab: string; manage?:boolean; probeAllowed?:boolean; isolated?:boolean }>()
const editing = ref<OpsKind>()
const testing = ref(false)
const notice = ref('')
const runAction = usePilotAction()
const { data: diagnostics, read: getDiagnostics, failed: diagnosticFailed } = useOpsQuery<OpsDiagnostics>('system/diagnostics')
const { data: runtime, read: getRuntime, failed: runtimeFailed } = useOpsQuery<OpsRuntime>('runtime/config')
const { data: snapshot, read: getSnapshot, failed: snapshotFailed } = useOpsQuery<OpsSnapshot>('snapshot/status')
const { data: alerts, read: getAlerts, failed: alertsFailed } = useOpsQuery<OpsAlerts>('notification/config')
const { data: balances, read: getBalances, failed: balanceFailed } = useOpsQuery<OpsBalances>('channel-balances/overview')
const { data: costs, read: getCosts, failed: costFailed } = useOpsQuery<OpsCosts>('cost-management/overview')
const { data: video, read: getVideo, failed: videoFailed } = useOpsQuery<OpsVideo>('video-price-monitor/overview')
void getDiagnostics()
void getRuntime()
if (props.tab === 'alerts') {
  void getAlerts()
  void getBalances()
  void getCosts()
  void getVideo()
} else {
  void getSnapshot()
}
const partialFailure = computed(() => diagnosticFailed.value || runtimeFailed.value || snapshotFailed.value || balanceFailed.value || costFailed.value || videoFailed.value)
async function saved(message:string){
  const kind = editing.value
  editing.value = undefined
  notice.value = message
  if(kind === 'notifications') await getAlerts()
  else await getRuntime()
}
async function sendTest(){
  if (testing.value || !props.probeAllowed || props.isolated || !window.confirm('向所有已开启的通知渠道发送一条测试消息？')) return
  testing.value = true
  notice.value = ''
  try {
    await runAction(() => pilotPost('notification/test'))
    notice.value = '已发送测试通知'
  } catch (e) { notice.value = opsMessage(e) }
  finally { testing.value = false; await getAlerts() }
}
const methods = computed(() => [
  { name: 'Bark', enabled: alerts.value?.bark_enabled },
  { name: '钉钉', enabled: alerts.value?.dingtalk_enabled },
  { name: '邮件', enabled: alerts.value?.email_enabled }
])
</script>
