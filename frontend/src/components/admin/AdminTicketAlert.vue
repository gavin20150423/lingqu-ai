<template>
  <aside class="ticket-alert" role="status" aria-live="polite" @mouseenter="tickets.pauseNoticeDismissal"
    @mouseleave="tickets.scheduleNoticeDismissal" @focusin="tickets.pauseNoticeDismissal"
    @focusout="tickets.scheduleNoticeDismissal">
    <span class="ticket-icon"><Icon name="chat" size="md" /></span>
    <div>
      <strong>{{ t('admin.conversations.alertTitle') }}</strong>
      <span class="ticket-count">{{ t('admin.conversations.unreadCount', { count: tickets.adminUnreadCount }) }}</span>
      <RouterLink :to="{ path: '/admin/conversations', query: { unread: '1' } }" @click="tickets.dismissAdminNotice">
        {{ t('admin.conversations.alertAction') }} <Icon name="arrowRight" size="xs" />
      </RouterLink>
    </div>
    <button type="button" :aria-label="t('common.close')" @click="tickets.dismissAdminNotice">
      <Icon name="x" size="sm" />
    </button>
  </aside>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import { useConversationNotificationStore } from '@/stores/conversationNotifications'

const { t } = useI18n()
const tickets = useConversationNotificationStore()
</script>

<style scoped>
.ticket-alert {
  position: fixed;
  z-index: 35;
  top: calc(var(--adm-header) + 10px);
  right: var(--adm-gutter);
  width: min(340px, calc(100vw - 2 * var(--adm-gutter)));
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 14px;
  color: var(--adm-text);
  background: var(--adm-surface);
  border: 1px solid var(--adm-line);
  border-radius: 12px;
  box-shadow: 0 10px 32px #0002;
}
.ticket-icon, button {
  display: grid;
  place-items: center;
  flex: 0 0 32px;
  height: 32px;
  border-radius: 8px;
}
.ticket-icon, button:hover { color: var(--adm-accent); background: var(--adm-selected) }
.ticket-count { display: inline-block; margin-left: 9px; font-size: 12px; color: var(--adm-muted) }
a { display: flex; align-items: center; gap: 4px; width: fit-content; margin-top: 6px; font-size: 13px; color: var(--adm-accent) }
a:hover { text-decoration: underline }
button { margin: -6px -6px 0 auto; color: var(--adm-muted) }
@media (prefers-reduced-motion: no-preference) {
  .ticket-alert { animation: appear .16s ease-out }
  @keyframes appear { from { opacity: 0; transform: translateY(-5px) } }
}
</style>
