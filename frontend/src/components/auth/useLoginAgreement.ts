import { computed, onScopeDispose, ref } from 'vue'
import { useAppStore } from '@/stores'
import type { LoginAgreementDocument, PublicSettings } from '@/types'

const LOGIN_AGREEMENT_STORAGE_KEY = 'sub2api_login_agreement_consent'

function hasAcceptedLoginAgreement(revision: string): boolean {
  if (!revision) {
    return false
  }
  try {
    const raw = localStorage.getItem(LOGIN_AGREEMENT_STORAGE_KEY)
    if (!raw) {
      return false
    }
    const parsed = JSON.parse(raw) as { revision?: string }
    return parsed.revision === revision
  } catch {
    return false
  }
}

export function useLoginAgreement(rejectionMessage: () => string) {
  const appStore = useAppStore()
  let warning: string | undefined
  function clearWarning() {
    if (warning) appStore.hideToast(warning)
    warning = undefined
  }
  onScopeDispose(clearWarning)

  const loginAgreementEnabled = ref<boolean>(false)
  const loginAgreementMode = ref<'modal' | 'checkbox'>('modal')
  const loginAgreementUpdatedAt = ref<string>('')
  const loginAgreementRevision = ref<string>('')
  const loginAgreementDocuments = ref<LoginAgreementDocument[]>([])
  const agreementAccepted = ref<boolean>(false)
  const showAgreementModal = ref<boolean>(false)
  const agreementGateActive = computed(() => loginAgreementEnabled.value && !agreementAccepted.value)

  function applyLoginAgreementSettings(settings: PublicSettings): void {
    if (!settings || typeof settings !== 'object' || Array.isArray(settings)) {
      throw new Error('Invalid public settings')
    }
    const documents = Array.isArray(settings.login_agreement_documents)
      ? settings.login_agreement_documents.filter((doc) => doc.title?.trim())
      : []
    if (settings.login_agreement_enabled && !documents.length) {
      throw new Error('Agreement enabled without any readable documents')
    }
    loginAgreementDocuments.value = documents
    loginAgreementEnabled.value = settings.login_agreement_enabled === true && documents.length > 0
    loginAgreementMode.value = settings.login_agreement_mode === 'checkbox' ? 'checkbox' : 'modal'
    loginAgreementUpdatedAt.value = settings.login_agreement_updated_at || ''
    loginAgreementRevision.value =
      settings.login_agreement_revision ||
      `${loginAgreementUpdatedAt.value}:${documents.map((doc) => `${doc.id}:${doc.title}`).join('|')}`

    agreementAccepted.value = !loginAgreementEnabled.value || hasAcceptedLoginAgreement(loginAgreementRevision.value)
    showAgreementModal.value =
      loginAgreementEnabled.value && !agreementAccepted.value && loginAgreementMode.value !== 'checkbox'
  }

  function acceptLoginAgreement(): void {
    if (!loginAgreementRevision.value) return
    try {
      localStorage.setItem(LOGIN_AGREEMENT_STORAGE_KEY, JSON.stringify({
        revision: loginAgreementRevision.value,
        accepted_at: new Date().toISOString()
      }))
    } catch {
      // Private browsing may block storage. Consent then lasts only for this form.
    }
    clearWarning()
    agreementAccepted.value = true
    showAgreementModal.value = false
  }

  function rejectLoginAgreement(): void {
    try {
      localStorage.removeItem(LOGIN_AGREEMENT_STORAGE_KEY)
    } catch {
      // A storage restriction must never prevent declining the agreement.
    }
    agreementAccepted.value = false
    showAgreementModal.value = false
    clearWarning()
    warning = appStore.showWarning(rejectionMessage())
  }

  return {
    loginAgreementEnabled, loginAgreementMode, loginAgreementUpdatedAt, loginAgreementDocuments,
    agreementAccepted, showAgreementModal, agreementGateActive,
    applyLoginAgreementSettings, acceptLoginAgreement, rejectLoginAgreement
  }
}
