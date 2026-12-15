<template>
  <div ref="overlay" class="signin-overlay dark" @click.self="dismiss">
    <section ref="panel" class="signin-panel" aria-modal="true" role="dialog" aria-labelledby="signin-heading"
             tabindex="-1" :inert="blocked">
      <button v-if="!locked" :disabled="busy" type="button" class="signin-close" :aria-label="t('common.close')" @click="dismiss">
        <Icon name="x" size="md" />
      </button>
      <div class="auth-form__heading">
        <div class="signin-mark" aria-hidden="true">
          <i></i>
          <img :src="logo || orbitMark" width="52" height="52" alt="" />
        </div>
        <h2 id="signin-heading" class="auth-form__title">
          {{ title }}
        </h2>
      </div>
      <div v-if="failed" class="settings-error" role="alert">
        <p>{{ t('auth.settingsUnavailable') }}</p>
        <button type="button" class="auth-link" @click="emit('retry')">{{ t('common.tryAgain') }}</button>
      </div>
      <slot v-else />
      <p v-if="alternative" class="signin-register">
        {{ alternative === 'register' ? t('auth.dontHaveAccount') : t('auth.alreadyHaveAccount') }}
        <router-link
          :to="{ path: '/' + alternative, query: router.currentRoute?.value.query }"
          replace
          class="auth-link"
          @click.capture="switchForm"
        >
          {{ alternative === 'register' ? t('auth.signUp') : t('auth.signIn') }}
        </router-link>
      </p>
    </section>
    <slot name="extra" />
  </div>
</template>

<script setup lang="ts">
import { ref, watch, onMounted, onBeforeUnmount } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import orbitMark from '@/components/home/mark.svg'

const { t } = useI18n()
const router = useRouter()
const props = defineProps<{
  logo?: string
  title: string
  alternative?: 'login' | 'register'
  direct?: boolean
  busy: boolean
  blocked: boolean
  ready: boolean
  failed: boolean
  locked?: boolean
}>()
const emit = defineEmits<{ close: [], switch: [], retry: [] }>()
const overlay = ref<HTMLElement>()
const panel = ref<HTMLElement>()

function dismiss() {
  if (props.busy || props.blocked || props.locked) return
  if (props.direct) router.replace('/home')
  else emit('close')
}

function switchForm(event: MouseEvent) {
  if (props.busy) {
    event.preventDefault()
    return
  }
  // Direct links retain query parameters. From the home stage keep the URL and opener.
  if (props.direct || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
  event.preventDefault()
  emit('switch')
}

function onKey(event: KeyboardEvent) {
  if (event.defaultPrevented || event.isComposing || (props.blocked && event.key === 'Escape')) return
  if (event.target instanceof Node && event.target !== document.body && !overlay.value?.contains(event.target)) return
  if (event.key === 'Escape') {
    dismiss()
    return
  }
  if (event.key !== 'Tab' || !overlay.value) return
  const controls = Array.from(overlay.value.querySelectorAll<HTMLElement>(
    'a[href], button:enabled, input:enabled:not([tabindex="-1"]), iframe, [tabindex="0"]'
  )).filter(el => !el.closest('[inert]') && el.getClientRects().length)
  const start = controls[0]
  const end = controls[controls.length - 1]
  if (!start || !end) return
  if (event.target === document.body || event.target === panel.value || event.target === (event.shiftKey ? start : end)) {
    event.preventDefault()
    const target = event.shiftKey ? end : start
    target.focus()
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKey)
  panel.value?.focus({ preventScroll: true })
})
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))

watch(() => props.ready, ready => {
  if (ready && !props.blocked && document.activeElement === panel.value && window.matchMedia?.('(pointer: fine)').matches) {
    panel.value?.querySelector<HTMLInputElement>('#email:enabled')?.focus({ preventScroll: true })
  }
}, { flush: 'post' })

// Restore focus when a nested dialog closes, a step changes, or a disabled submit control loses it.
watch([() => props.busy, () => props.blocked, () => props.failed, () => props.title],
  ([busy, blocked, failed, title], [, wasBlocked, , previousTitle]) => {
    if (busy || blocked || !panel.value) return
    const stepChanged = title !== previousTitle
    if (!wasBlocked && !stepChanged && !failed && document.activeElement !== document.body) return
    if (stepChanged && overlay.value) overlay.value.scrollTop = 0
    const selector = wasBlocked || stepChanged
      ? '.agreement-notice button, #email:enabled, #code'
      : '.settings-error button, input.input-error, #code, #password:enabled'
    const focusTarget = panel.value.querySelector<HTMLElement>(selector) || panel.value
    focusTarget.focus({ preventScroll: true })
  }, { flush: 'post' })
</script>

<style scoped src="./login.css"></style>
