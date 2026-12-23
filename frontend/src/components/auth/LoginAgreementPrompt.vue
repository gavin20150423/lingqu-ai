<template>
  <div
    v-if="mode === 'checkbox' && documents.length > 0"
    class="agreement-check"
  >
    <div class="flex items-start gap-2">
      <input
        id="login-agreement-consent"
        type="checkbox"
        :checked="accepted"
        class="mt-[2px] h-4 w-4 flex-shrink-0 cursor-pointer rounded"
        :disabled="busy"
        @change="handleCheckboxChange"
      />
      <div class="min-w-0 flex-1">
        <p class="text-[13px] leading-5 text-gray-600 dark:text-dark-300">
          <label
            for="login-agreement-consent"
            class="mr-1 cursor-pointer"
          >
            {{ t('legal.loginAgreementPrompt.checkboxPrefix') }}
          </label>
          <span v-for="(doc, index) in documents" :key="doc.id || doc.title" class="agreement-doc">
            <RouterLink
              :to="documentRoute(doc)"
              target="_blank"
              rel="noopener noreferrer"
              class="font-medium underline-offset-4 transition hover:underline"
            >
              {{ doc.title }}
            </RouterLink>
            <span v-if="index < documents.length - 1">{{ t('legal.loginAgreementPrompt.documentSeparator') }}</span>
          </span>
        </p>
      </div>
    </div>
  </div>

  <div
    v-else-if="!accepted && documents.length > 0"
    class="agreement-notice rounded-xl border p-3 text-sm"
  >
    <div class="flex items-start gap-3">
      <Icon name="shield" size="sm" class="mt-0.5 flex-shrink-0 text-primary-600 dark:text-primary-300" />
      <div class="min-w-0 flex-1">
        <p class="font-medium">{{ t('legal.loginAgreementPrompt.noticeTitle') }}</p>
        <p class="mt-1 text-primary-700 dark:text-primary-200/80">
          {{ t('legal.loginAgreementPrompt.noticeDescription') }}
        </p>
      </div>
      <button
        type="button"
        class="flex-shrink-0 rounded-lg px-3 py-2 text-xs font-medium"
        @click="emit('open')"
      >
        {{ t('legal.loginAgreementPrompt.viewTerms') }}
      </button>
    </div>
  </div>

  <Teleport to="body">
    <Transition name="agreement-fade">
      <div v-if="dialogVisible" class="agreement-overlay">
        <section ref="panel" class="agreement-panel" role="dialog" aria-modal="true"
                 aria-labelledby="agreement-title" aria-describedby="agreement-description"
                 tabindex="-1" @keydown.esc.prevent.stop="emit('reject')" @keydown.tab="trapTab">
          <div class="flex items-center gap-3">
            <span class="agreement-shield"><Icon name="shield" size="lg" /></span>
            <h2 id="agreement-title">{{ t('legal.loginAgreementPrompt.dialogTitle') }}</h2>
          </div>
          <p id="agreement-description">
            {{ t('legal.loginAgreementPrompt.dialogDescription', {
              date: updatedAt || t('legal.loginAgreementPrompt.recently')
            }) }}
          </p>
          <nav :aria-label="t('legal.loginAgreementPrompt.relatedDocuments')">
            <RouterLink
              v-for="(doc, index) in documents" :key="doc.id || doc.title"
              :to="documentRoute(doc)" target="_blank" rel="noopener noreferrer"
            >
              <Icon :name="documentIcon(index, doc.title)" size="md" />
              <span>{{ doc.title }}</span>
              <Icon name="externalLink" size="sm" />
            </RouterLink>
          </nav>
          <div class="agreement-actions">
            <button type="button" @click="emit('reject')">{{ t('legal.loginAgreementPrompt.reject') }}</button>
            <button type="button" class="agree" @click="emit('accept')">{{ t('legal.loginAgreementPrompt.accept') }}</button>
          </div>
        </section>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { LoginAgreementDocument } from '@/types'

const { t } = useI18n()

const props = withDefaults(defineProps<{
  accepted: boolean
  busy?: boolean
  documents: LoginAgreementDocument[]
  mode: 'modal' | 'checkbox' | string
  updatedAt?: string
  visible: boolean
}>(), {
  updatedAt: ''
})

const emit = defineEmits<{
  accept: []
  reject: []
  open: []
}>()

const dialogVisible = computed(() => props.visible && documents.value.length > 0)
const documents = computed(() => props.documents.filter((doc) => doc.title.trim()))
const updatedAt = computed(() => props.updatedAt || '')
const accepted = computed(() => props.accepted)
const mode = computed(() => props.mode === 'checkbox' ? 'checkbox' : 'modal')

const panel = ref<HTMLElement>()
watch(panel, element => element?.focus({ preventScroll: true }), { flush: 'post' })

function trapTab(event: KeyboardEvent) {
  const controls = panel.value?.querySelectorAll<HTMLElement>('a[href], button')
  if (!controls?.length) return
  const first = controls[0]
  const last = controls[controls.length - 1]
  if (event.target === panel.value || event.target === (event.shiftKey ? first : last)) {
    event.preventDefault()
    const target = event.shiftKey ? last : first
    target.focus()
  }
}

function documentRoute(doc: LoginAgreementDocument) {
  return {
    name: 'LegalDocument',
    params: {
      documentId: doc.id || doc.title,
    },
  }
}

function handleCheckboxChange(event: Event): void {
  const checked = (event.target as HTMLInputElement).checked
  if (checked) {
    emit('accept')
  } else {
    emit('reject')
  }
}

function documentIcon(index: number, title: string): 'document' | 'shield' | 'globe' | 'cog' {
  const normalizedTitle = title.toLowerCase()
  if (
    normalizedTitle.includes('policy') ||
    normalizedTitle.includes('privacy') ||
    title.includes('政策') ||
    title.includes('隐私')
  ) {
    return 'shield'
  }
  if (
    normalizedTitle.includes('country') ||
    normalizedTitle.includes('region') ||
    title.includes('国家') ||
    title.includes('地区')
  ) {
    return 'globe'
  }
  if (index === 3) {
    return 'cog'
  }
  return 'document'
}
</script>

<style scoped>
.agreement-doc { display: inline-block; max-width: 100%; }
.agreement-check p { text-wrap: balance; }
.agreement-check input { accent-color: #98dcff; }
.agreement-check { padding: 3px 0; overflow-wrap: anywhere; }
.agreement-check input:focus-visible { outline: 2px solid #98dcff; outline-offset: 3px; }
.agreement-check label, .agreement-check p, .agreement-notice p { color: #b9cadd; }
.agreement-check a, .agreement-notice svg { color: #a6e7ff; }
.agreement-notice { background: #79cfff0c; border-color: #79cfff30; }
.agreement-notice button { color: #a6e7ff; background: #79cfff16; }
.agreement-overlay {
  position: fixed;
  inset: 0;
  z-index: 140;
  display: grid;
  place-items: center;
  padding: 16px;
  background: #02091599;
  backdrop-filter: blur(9px);
  overscroll-behavior: contain;
}
.agreement-panel {
  width: min(100%, 464px);
  max-height: calc(100dvh - 32px);
  overflow: auto;
  overscroll-behavior: contain;
  padding: clamp(21px, 5vw, 32px);
  color: #eff9ff;
  background: radial-gradient(ellipse at 8% 0%, #16415899, transparent 58%), #0c1727;
  border: 1px solid #93dcff45;
  border-radius: 24px;
  box-shadow: inset 0 1px #bcecff12, 0 24px 100px #020918a8;
  outline: none;
}
.agreement-panel h2 { font-size: 21px; font-weight: 650; }
.agreement-shield {
  display: grid;
  place-items: center;
  height: 42px;
  width: 42px;
  color: #a6e7ff;
  border: 1px solid #a6e7ff42;
  border-radius: 14px;
  background: #86e2ff12;
}
.agreement-panel p { margin: 16px 0 20px; color: #b3c9dc; font-size: 14px; line-height: 1.75; }
.agreement-panel nav { display: grid; gap: 9px; }
.agreement-panel a, .agreement-actions button {
  font-size: 14px;
  font-weight: 550;
  background: #93cfff08;
  border: 1px solid #a3d3fb33;
  border-radius: 12px;
  transition: background .2s, border-color .2s;
}
.agreement-panel a { display: flex; align-items: center; padding: 14px 16px; gap: 12px; }
.agreement-panel a span { flex: 1; overflow-wrap: anywhere; }
.agreement-panel a svg { color: #9fdffc; }
.agreement-actions { display: grid; grid-template-columns: 2fr 3fr; margin-top: 26px; gap: 12px; }
.agreement-actions button { min-height: 46px; padding: 9px; color: #d7ebf9; }
.agreement-panel a:hover, .agreement-actions button:hover { background: #a6e7ff12; border-color: #a6e7ff70; }
.agreement-actions .agree, .agreement-actions .agree:hover {
  background: linear-gradient(115deg, #e3faff, #a9e9ff 66%, #b5d3ff);
  color: #081726;
}
.agreement-actions .agree:hover { box-shadow: 0 0 20px #79cfff30; }
.agreement-panel :is(button,a):focus-visible { outline: 2px solid #a6e7ff; outline-offset: 2px; }
html:not(.dark) .agreement-check input { accent-color:#315dcc; outline-color:#315dcc }
html:not(.dark) :is(.agreement-check label,.agreement-check p,.agreement-notice p,.agreement-panel p) { color:#455a76 }
html:not(.dark) :is(.agreement-check a,.agreement-notice svg,.agreement-panel a svg) { color:#2659c3 }
html:not(.dark) .agreement-notice { background:#f0f6ff; border-color:#c8daf5 }
html:not(.dark) :is(.agreement-notice button,.agreement-shield) { background:#e1edff; color:#2659c3; border-color:#bed5ff }
html:not(.dark) .agreement-overlay { background:#1a2e4f55 }
html:not(.dark) .agreement-panel {
  background:#fff;
  border-color:#dce4f0;
  box-shadow:0 20px 70px #1a376733;
  color:#182438;
}
html:not(.dark) :is(.agreement-panel a,.agreement-actions button) { background:#f7f9fc; color:#273e61; border-color:#dce4f0 }
html:not(.dark) :is(.agreement-panel a,.agreement-actions button):hover { background:#edf3ff; border-color:#b2caec }
html:not(.dark) .agreement-actions .agree { background:#315dcc; color:white; border-color:transparent }
html:not(.dark) .agreement-actions .agree:hover { background:#254fb8 }
html:not(.dark) .agreement-panel :is(button,a):focus-visible { outline-color:#315dcc }
.agreement-fade-enter-active,
.agreement-fade-leave-active {
  transition: opacity 0.18s ease;
}

.agreement-fade-enter-from,
.agreement-fade-leave-to {
  opacity: 0;
}

.agreement-fade-enter-active > section,
.agreement-fade-leave-active > section {
  transition: transform 0.18s ease, opacity 0.18s ease;
}

.agreement-fade-enter-from > section,
.agreement-fade-leave-to > section {
  opacity: 0;
  transform: translateY(8px) scale(0.98);
}
@media (prefers-reduced-motion: reduce) {
  .agreement-overlay, .agreement-overlay > section { transition: none; }
}
</style>
