<template>
  <div class="min-h-screen" :class="adminView ? ['admin-console', { 'is-compact': sidebarCollapsed }] : 'legacy-layout bg-[#f5f7fb] text-gray-900'">
    <!-- Sidebar -->
    <AppSidebar :admin-view="adminView" />

    <!-- Main Content Area -->
    <div
      class="app-room relative min-h-screen min-w-0 transition-all duration-300"
      :inert="adminView && appStore.mobileOpen"
      :class="[sidebarCollapsed ? 'lg:ml-[72px]' : 'lg:ml-64']"
    >
      <!-- Header -->
      <AppHeader />
      <AdminTicketAlert v-if="adminView && tickets.adminNoticeVisible" />
      <AdminPriceAlert v-if="adminView && authStore.user?.id" :admin-id="authStore.user.id" />

      <!-- Main Content -->
      <main class="app-content w-full min-w-0 max-w-none p-4 md:p-6 lg:p-8">
        <slot />
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import '@/styles/onboarding.css'
import '@/styles/admin-console.css'
import { computed, onMounted, onBeforeUnmount, provide, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useAppStore } from '@/stores'
import { useAuthStore } from '@/stores/auth'
import { useConversationNotificationStore } from '@/stores/conversationNotifications'
import AdminTicketAlert from '@/components/admin/AdminTicketAlert.vue'
import AdminPriceAlert from '@/components/admin/AdminPriceAlert.vue'
import { useOnboardingTour } from '@/composables/useOnboardingTour'
import { useOnboardingStore } from '@/stores/onboarding'
import AppSidebar from './AppSidebar.vue'
import AppHeader from './AppHeader.vue'

const appStore = useAppStore()
const authStore = useAuthStore()
const sidebarCollapsed = computed(() => appStore.sidebarCollapsed)
const route = useRoute()
const isAdmin = computed(() => authStore.user?.role === 'admin')

const adminView = computed(() => isAdmin.value && route.path.startsWith('/admin/'))
const tickets = useConversationNotificationStore()
provide('adminTicketUnread', computed(() => adminView.value ? tickets.adminUnreadCount : 0))
watch(
  () => adminView.value ? authStore.user?.id : undefined,
  (id) => {
    if (id) tickets.openAdminInbox(id)
    else tickets.closeAdminInbox()
  },
  { immediate: true, flush: 'sync' }
)
onBeforeUnmount(() => {
  if (adminView.value) tickets.stopPolling('admin')
  else tickets.closeAdminInbox()
})

// Teleported controls share the admin palette on the document root.
if (adminView.value) {
  const root = document.documentElement
  root.classList.add('admin-workspace')
  onBeforeUnmount(() => {
    root.classList.remove('admin-workspace')
    appStore.setMobileOpen(false)
  })
}

const { replayTour } = useOnboardingTour({
  storageKey: isAdmin.value ? 'admin_guide' : 'user_guide',
  autoStart: false
})

const onboardingStore = useOnboardingStore()

onMounted(() => {
  onboardingStore.setReplayCallback(replayTour)
})

defineExpose({ replayTour })
</script>

<style scoped>
.legacy-layout :deep(.card) {
  background: rgba(255, 255, 255, 0.96);
  border-color: rgb(226 232 240);
  border-radius: 1rem;
  box-shadow: 0 10px 28px rgba(15, 23, 42, 0.06);
}

.legacy-layout :deep(.card-hover:hover) {
  transform: translateY(-1px);
  border-color: rgb(203 213 225);
  box-shadow: 0 14px 34px rgba(15, 23, 42, 0.08);
}

.legacy-layout :deep(.glass),
.legacy-layout :deep(.glass-card),
.legacy-layout :deep(.dropdown),
.legacy-layout :deep(.modal-content),
.legacy-layout :deep(.dialog-container),
.legacy-layout :deep(.select-dropdown-portal),
.legacy-layout :deep(.date-picker-dropdown) {
  border-color: rgb(226 232 240);
  box-shadow: 0 14px 36px rgba(15, 23, 42, 0.08);
}

.legacy-layout :deep(.btn-primary) {
  box-shadow: 0 8px 18px rgba(240, 68, 56, 0.16);
}

.legacy-layout :deep(.btn-secondary) {
  box-shadow: 0 4px 12px rgba(15, 23, 42, 0.05);
}

.legacy-layout :deep(.table-container) {
  border-color: rgb(226 232 240);
}
</style>
