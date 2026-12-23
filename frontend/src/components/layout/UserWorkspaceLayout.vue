<template>
  <StudioShell
    :items="navItems"
    :site-name="siteName"
    :site-logo="siteLogo === DEFAULT_SITE_LOGO ? mark : siteLogo"
    :title="currentPageTitle"
    :parent="parentNavigation"
    :hide-announcement="props.hideAnnouncement"
    @logout="handleLogout"
  >
    <slot />
  </StudioShell>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import StudioShell from './StudioShell.vue'
import { resolveConfiguredNav } from '@/constants/userMenu'
import mark from '@/components/home/mark.svg'
import { DEFAULT_SITE_LOGO, resolveBrandLogo, resolveBrandName } from '@/constants/brand'
const route = useRoute()
const router = useRouter()
const props = withDefaults(defineProps<{ hideAnnouncement?: boolean }>(), {
  hideAnnouncement: false
})
const appStore = useAppStore()
const authStore = useAuthStore()

const siteName = computed(() => resolveBrandName(appStore.cachedPublicSettings?.site_name || appStore.siteName))
const siteLogo = computed(() => resolveBrandLogo(appStore.cachedPublicSettings?.site_logo || appStore.siteLogo) || DEFAULT_SITE_LOGO)

const navItems = computed(() => resolveConfiguredNav(appStore.cachedPublicSettings))

const parentNavigation = computed(() => {
  const path = route.path
  if (path.startsWith('/payment/')) {
    const isSubscriptionPayment = String(route.query.order_type || '') === 'subscription'
    if (!navItems.value.some(item => item.id === (isSubscriptionPayment ? 'subscription-plans' : 'purchase'))) return null
    return {
      to: isSubscriptionPayment ? '/subscription-plans' : '/purchase',
      label: isSubscriptionPayment ? '订阅套餐' : '充值',
      group: '支付',
    }
  }
  if (path === '/available-channels' && navItems.value.some(item => item.id === 'monitor')) {
    return { to: '/monitor', label: '渠道状态', group: '状态' }
  }
  return null
})

const currentPageTitle = computed(() => {
  if (route.path === '/profile') return '账户与安全'
  if (route.path === '/batch-image') return '批量生图'
  if (route.path.startsWith('/payment/')) return '账单中心'
  return typeof route.meta.title === 'string' ? route.meta.title : '用户工作台'
})


async function handleLogout() {
  try {
    await authStore.logout()
  } catch (error) {
    console.error('Logout error:', error)
  }
  await router.push('/login')
}

onMounted(() => {
  document.body.classList.add('user-workspace-active')
  document.body.dataset.userTheme = 'studio'
  if (!appStore.publicSettingsLoaded) {
    appStore.fetchPublicSettings()
  }
  // These two views refresh the profile as part of their own loading state.
  if (!['/dashboard', '/profile'].includes(route.path)) authStore.refreshUser().catch((error) => {
    console.warn('Failed to refresh user workspace profile:', error)
  })
})

onBeforeUnmount(() => {
  document.body.classList.remove('user-workspace-active')
  delete document.body.dataset.userTheme
})
</script>
