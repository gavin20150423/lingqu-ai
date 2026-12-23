<template>
  <UserWorkspaceLayout>
    <div v-if="!isChannelMonitorRouteEnabled()">
      <ServiceSummary
        state="unavailable"
        title="服务监控暂未开放"
        description="当前无法查看检测结果。你仍可查询账户可用的模型和自己的调用记录。"
      />
      <MonitorNextSteps />
    </div>
    <ChannelStatusV1View v-else-if="isChannelMonitorV1Mode()" />
    <ChannelStatusV2View v-else />
  </UserWorkspaceLayout>
</template>

<script setup lang="ts">
import ServiceSummary from '@/components/user/monitor/ServiceSummary.vue'
import MonitorNextSteps from '@/components/user/monitor/MonitorNextSteps.vue'
import UserWorkspaceLayout from '@/components/layout/UserWorkspaceLayout.vue'
import { isChannelMonitorRouteEnabled, isChannelMonitorV1Mode } from '@/utils/featureFlags'
import ChannelStatusV1View from './ChannelStatusV1View.vue'
import ChannelStatusV2View from './ChannelStatusV2View.vue'
</script>
