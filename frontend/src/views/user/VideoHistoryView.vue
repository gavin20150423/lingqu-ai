<template>
  <UserWorkspaceLayout hide-announcement>
    <div v-if="owner" :key="owner" class="film-studio">
      <VideoWorkspaceNav active="history" />
      <main class="film-content">
        <TaskLibrary />
        <HistoryDrafts :owner="owner" />
      </main>
    </div>
  </UserWorkspaceLayout>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useAuthStore } from '@/stores'
import UserWorkspaceLayout from '@/components/layout/UserWorkspaceLayout.vue'
import VideoWorkspaceNav from '@/components/video/VideoWorkspaceTabs.vue'
import TaskLibrary from '@/components/video/history/TaskLibrary.vue'
import HistoryDrafts from '@/components/video/history/HistoryDrafts.vue'

const auth = useAuthStore()
const owner = computed(() => auth.user?.id)
</script>
