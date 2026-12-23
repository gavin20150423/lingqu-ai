<template>
  <UserWorkspaceLayout hide-announcement>
    <MediaBrowser v-if="auth.user" :key="auth.user.id" :open-id="openId" @opened="clearTarget" />
  </UserWorkspaceLayout>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import UserWorkspaceLayout from '@/components/layout/UserWorkspaceLayout.vue'
import MediaBrowser from '@/components/media/MediaBrowser.vue'
const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const openId = computed(() => typeof route.query.asset === 'string' ? route.query.asset : '')
function clearTarget() {
  void router.replace({ query: { ...route.query, asset: undefined } })
}
</script>
