<template>
  <AuthDialog
    :logo="logo"
    :title="t('auth.loginHeading', { siteName })"
    :alternative="!backendModeEnabled && publicSettingsLoaded && registrationEnabled ? 'register' : undefined"
    :direct="loginEntry"
    :locked="loginEntry && appStore.backendModeEnabled"
    :busy="isLoading || passkeyLoading"
    :blocked="show2FAModal || showAgreementModal"
    :ready="publicSettingsLoaded"
    :failed="settingsFailed"
    @close="emit('close')"
    @switch="emit('switch')"
    @retry="loadSettings"
  >
    <form @submit.prevent="handleLogin" class="auth-form__fields" @input="errorMessage = ''">
      <LoginAgreementPrompt
        v-if="loginAgreementEnabled"
        :busy="isLoading || passkeyLoading"
        :accepted="agreementAccepted"
        :documents="loginAgreementDocuments"
        :mode="loginAgreementMode"
        :updated-at="loginAgreementUpdatedAt"
        :visible="showAgreementModal"
        @accept="acceptLoginAgreement"
        @reject="rejectLoginAgreement"
        @open="showAgreementModal = true"
      />

      <div class="auth-field">
        <label for="email" class="input-label">
          {{ t('auth.emailLabel') }}
        </label>
        <div class="relative">
          <div class="auth-field__icon pointer-events-none absolute inset-y-0 left-0 flex items-center pl-3.5">
            <Icon name="mail" size="md" />
          </div>
          <input
            id="email"
            v-model="formData.email"
            type="email"
            required
            autocomplete="email"
            :disabled="authActionDisabled"
            class="input pl-11"
            :class="{ 'input-error': errors.email }"
            :placeholder="t('auth.emailPlaceholder')"
          />
        </div>
      </div>

      <div class="auth-field">
        <div class="password-label">
          <label for="password" class="input-label">{{ t('auth.passwordLabel') }}</label>
          <router-link v-if="passwordResetEnabled && !backendModeEnabled" to="/forgot-password" class="auth-link">
            {{ t('auth.forgotPassword') }}
          </router-link>
        </div>
        <div class="relative">
          <div class="auth-field__icon pointer-events-none absolute inset-y-0 left-0 flex items-center pl-3.5">
            <Icon name="lock" size="md" />
          </div>
          <input
            id="password"
            v-model="formData.password"
            :type="showPassword ? 'text' : 'password'"
            required
            autocomplete="current-password"
            :disabled="authActionDisabled"
            class="input pl-11 pr-11"
            :class="{ 'input-error': errors.password }"
            :placeholder="t('auth.passwordPlaceholder')"
          />
          <button
            type="button"
            @click="showPassword = !showPassword"
            :aria-label="showPassword ? t('auth.hidePassword') : t('auth.showPassword')"
            :aria-pressed="showPassword"
            :disabled="authActionDisabled"
            class="auth-field__action absolute inset-y-0 right-0 z-10 flex items-center pr-3.5 transition-colors"
          >
            <Icon v-if="showPassword" name="eyeOff" size="md" />
            <Icon v-else name="eye" size="md" />
          </button>
        </div>
      </div>

      <div v-if="captchaEnabled">
        <TurnstileWidget
          ref="turnstileRef"
          :turnstile-enabled="turnstileEnabled"
          :turnstile-site-key="turnstileSiteKey"
          :tencent-enabled="tencentCaptchaEnabled"
          :tencent-app-id="tencentCaptchaAppId"
          :tencent-region="tencentCaptchaRegion"
          :aliyun-enabled="aliyunCaptchaEnabled"
          :aliyun-scene-id="aliyunCaptchaSceneId"
          :aliyun-prefix="aliyunCaptchaPrefix"
          :aliyun-region="aliyunCaptchaRegion"
          @verify="onTurnstileVerify"
          @expire="onTurnstileExpire"
          @error="onTurnstileError"
        />
      </div>

      <p v-if="errorMessage" role="alert" class="signin-error">{{ errorMessage }}</p>
      <button
        type="submit"
        :disabled="authActionDisabled || (turnstileEnabled && !turnstileToken)"
        class="btn btn-primary w-full"
      >
        <svg
          v-if="isLoading"
          class="-ml-1 mr-2 h-4 w-4 animate-spin text-white"
          fill="none"
          viewBox="0 0 24 24"
        >
          <circle
            class="opacity-25"
            cx="12"
            cy="12"
            r="10"
            stroke="currentColor"
            stroke-width="4"
          ></circle>
          <path
            class="opacity-75"
            fill="currentColor"
            d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
          ></path>
        </svg>
        {{ isLoading ? t('auth.signingIn') : t('auth.signIn') }}
        <Icon v-if="!isLoading" name="arrowRight" size="md" aria-hidden="true" />
      </button>

      <div v-if="showPasskeyLogin || showOAuthLogin" class="auth-form__alternatives">
        <div class="flex items-center gap-3">
          <div class="auth-form__rule h-px flex-1"></div>
          <span class="auth-form__or text-xs">
            {{ t('auth.oauthOrContinue') }}
          </span>
          <div class="auth-form__rule h-px flex-1"></div>
        </div>

        <button
          v-if="showPasskeyLogin"
          type="button"
          class="btn btn-secondary w-full"
          :disabled="authActionDisabled"
          @click="handlePasskeyLogin"
        >
          <Icon name="key" size="md" class="mr-2" />
          {{ passkeyLoading ? t('auth.passkeySigningIn') : t('auth.passkeySignIn') }}
        </button>

        <EmailOAuthButtons
          :disabled="authActionDisabled"
          :github-enabled="githubOAuthEnabled"
          :google-enabled="googleOAuthEnabled"
          :show-divider="false"
          @start="handleOAuthStart"
        />

        <LinuxDoOAuthSection
          v-if="linuxdoOAuthEnabled"
          :disabled="authActionDisabled"
          :show-divider="false"
          @start="handleOAuthStart"
        />
        <DingTalkOAuthSection
          v-if="dingtalkOAuthEnabled"
          :disabled="authActionDisabled"
          :show-divider="false"
          @start="handleOAuthStart"
        />
        <WechatOAuthSection
          v-if="wechatOAuthEnabled"
          :disabled="authActionDisabled"
          :show-divider="false"
          @start="handleOAuthStart"
        />
        <OidcOAuthSection
          v-if="oidcOAuthEnabled"
          :disabled="authActionDisabled"
          :provider-name="oidcOAuthProviderName"
          :show-divider="false"
          @start="handleOAuthStart"
        />
      </div>
    </form>
    <template #extra>
      <TotpLoginModal
        v-if="show2FAModal"
        ref="totpModalRef"
        :temp-token="totpTempToken"
        :user-email-masked="totpUserEmailMasked"
        @verify="handle2FAVerify"
        @cancel="handle2FACancel"
      />
    </template>
  </AuthDialog>
</template>

<script setup lang="ts">
import { computed, ref, reactive, onMounted, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AuthDialog from './AuthDialog.vue'
import { useLoginAgreement } from '@/components/auth/useLoginAgreement'
import LinuxDoOAuthSection from '@/components/auth/LinuxDoOAuthSection.vue'
import DingTalkOAuthSection from '@/components/auth/DingTalkOAuthSection.vue'
import OidcOAuthSection from '@/components/auth/OidcOAuthSection.vue'
import WechatOAuthSection from '@/components/auth/WechatOAuthSection.vue'
import EmailOAuthButtons from '@/components/auth/EmailOAuthButtons.vue'
import LoginAgreementPrompt from '@/components/auth/LoginAgreementPrompt.vue'
import TotpLoginModal from '@/components/auth/TotpLoginModal.vue'
import Icon from '@/components/icons/Icon.vue'
import TurnstileWidget from '@/components/CaptchaChallenge.vue'
import { useAuthStore, useAppStore } from '@/stores'
import { resolveBrandName } from '@/constants/brand'
import {
  buildOAuthLoginStartURL,
  getPublicSettings,
  isTotp2FARequired,
  isWeChatWebOAuthEnabled,
  startOAuthLogin,
  type OAuthLoginStart
} from '@/api/auth'
import type {
  ActionCaptchaRequestProof,
  TotpLoginResponse
} from '@/types'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { clearAllAffiliateReferralCodes } from '@/utils/oauthAffiliate'

const props = defineProps<{ logo?: string, redirect?: string, loginEntry?: boolean }>()
const emit = defineEmits<{ close: [], switch: [] }>()
const { t } = useI18n()

// ==================== Router & Stores ====================

const router = useRouter()
const authStore = useAuthStore()
const appStore = useAppStore()

const siteName = ref(resolveBrandName(appStore.cachedPublicSettings?.site_name || appStore.siteName))

// ==================== State ====================

const isLoading = ref<boolean>(false)
const passkeyLoading = ref<boolean>(false)
const errorMessage = ref<string>('')
const showPassword = ref<boolean>(false)
const publicSettingsLoaded = ref<boolean>(false)

// Public settings
const registrationEnabled = ref<boolean>(false)
const turnstileEnabled = ref<boolean>(false)
const turnstileSiteKey = ref<string>('')
const tencentCaptchaEnabled = ref<boolean>(false)
const tencentCaptchaAppId = ref<string>('')
const tencentCaptchaRegion = ref<string>('cn')
const aliyunCaptchaEnabled = ref<boolean>(false)
const aliyunCaptchaSceneId = ref<string>('')
const aliyunCaptchaPrefix = ref<string>('')
const aliyunCaptchaRegion = ref<string>('cn')
const linuxdoOAuthEnabled = ref<boolean>(false)
const dingtalkOAuthEnabled = ref<boolean>(false)
const wechatOAuthEnabled = ref<boolean>(false)
const backendModeEnabled = ref<boolean>(false)
const oidcOAuthEnabled = ref<boolean>(false)
const oidcOAuthProviderName = ref<string>('OIDC')
const githubOAuthEnabled = ref<boolean>(false)
const googleOAuthEnabled = ref<boolean>(false)
const passwordResetEnabled = ref<boolean>(false)
const passkeyEnabled = ref<boolean>(false)
const settingsFailed = ref(false)
const {
  loginAgreementEnabled, loginAgreementMode, loginAgreementUpdatedAt, loginAgreementDocuments,
  agreementAccepted, showAgreementModal, agreementGateActive,
  applyLoginAgreementSettings, acceptLoginAgreement, rejectLoginAgreement
} = useLoginAgreement(() => t('legal.loginAgreementPrompt.loginRejectedWarning'))

// Turnstile
const turnstileRef = ref<InstanceType<typeof TurnstileWidget> | null>(null)
const turnstileToken = ref<string>('')
const tencentCaptchaRandstr = ref<string>('')
const aliyunCaptchaReady = computed(
  () =>
    aliyunCaptchaEnabled.value &&
    Boolean(aliyunCaptchaSceneId.value) &&
    Boolean(aliyunCaptchaPrefix.value)
)
// 动作触发式验证码（腾讯/阿里云）：提交、OAuth 启动、passkey 时弹窗验证
const actionCaptchaEnabled = computed(
  () =>
    (tencentCaptchaEnabled.value && Boolean(tencentCaptchaAppId.value)) ||
    aliyunCaptchaReady.value
)
const captchaEnabled = computed(
  () =>
    (turnstileEnabled.value && Boolean(turnstileSiteKey.value)) || actionCaptchaEnabled.value
)

// 2FA state
const show2FAModal = ref<boolean>(false)
const totpTempToken = ref<string>('')
const totpUserEmailMasked = ref<string>('')
const totpModalRef = ref<InstanceType<typeof TotpLoginModal> | null>(null)

const formData = reactive({
  email: '',
  password: ''
})

const errors = reactive({
  email: '',
  password: '',
  turnstile: ''
})

const validationToastMessage = computed(
  () => errors.email || errors.password || errors.turnstile || ''
)

const authActionDisabled = computed(
  () => isLoading.value || passkeyLoading.value || !publicSettingsLoaded.value || agreementGateActive.value
)

const showPasskeyLogin = computed(
  () => passkeyEnabled.value && typeof window.PublicKeyCredential !== 'undefined'
)

const showOAuthLogin = computed(
  () =>
    !backendModeEnabled.value &&
    (linuxdoOAuthEnabled.value ||
      dingtalkOAuthEnabled.value ||
      wechatOAuthEnabled.value ||
      oidcOAuthEnabled.value ||
      githubOAuthEnabled.value ||
      googleOAuthEnabled.value)
)

watch(validationToastMessage, (value, previousValue) => {
  if (value && value !== previousValue) {
    appStore.showError(value)
  }
})

// ==================== Lifecycle ====================

onMounted(() => {
  const expiredFlag = sessionStorage.getItem('auth_expired')
  if (expiredFlag) {
    sessionStorage.removeItem('auth_expired')
    const message = t('auth.reloginRequired')
    errorMessage.value = message
  }
  void loadSettings()
})

async function loadSettings() {
  settingsFailed.value = false

  try {
    const settings = await getPublicSettings()
    registrationEnabled.value = settings.registration_enabled === true
    siteName.value = resolveBrandName(settings.site_name)
    turnstileEnabled.value = settings.turnstile_enabled
    turnstileSiteKey.value = settings.turnstile_site_key || ''
    tencentCaptchaEnabled.value = settings.tencent_captcha_enabled === true
    tencentCaptchaAppId.value = settings.tencent_captcha_app_id || ''
    tencentCaptchaRegion.value = settings.tencent_captcha_region || 'cn'
    aliyunCaptchaEnabled.value = settings.aliyun_captcha_enabled === true
    aliyunCaptchaSceneId.value = settings.aliyun_captcha_scene_id || ''
    aliyunCaptchaPrefix.value = settings.aliyun_captcha_prefix || ''
    aliyunCaptchaRegion.value = settings.aliyun_captcha_region || 'cn'
    linuxdoOAuthEnabled.value = settings.linuxdo_oauth_enabled
    dingtalkOAuthEnabled.value = settings.dingtalk_oauth_enabled ?? false
    wechatOAuthEnabled.value = isWeChatWebOAuthEnabled(settings)
    backendModeEnabled.value = settings.backend_mode_enabled
    oidcOAuthEnabled.value = settings.oidc_oauth_enabled
    oidcOAuthProviderName.value = settings.oidc_oauth_provider_name || 'OIDC'
    githubOAuthEnabled.value = settings.github_oauth_enabled
    googleOAuthEnabled.value = settings.google_oauth_enabled
    passwordResetEnabled.value = settings.password_reset_enabled
    passkeyEnabled.value = settings.passkey_enabled === true
    applyLoginAgreementSettings(settings)
    publicSettingsLoaded.value = true
  } catch {
    settingsFailed.value = true
  }
}

// ==================== Turnstile Handlers ====================

function onTurnstileVerify(token: string, randstr = ''): void {
  turnstileToken.value = token
  tencentCaptchaRandstr.value = randstr
  errors.turnstile = ''
}

function onTurnstileExpire(): void {
  turnstileToken.value = ''
  tencentCaptchaRandstr.value = ''
  errors.turnstile = t('auth.turnstileExpired')
}

function onTurnstileError(): void {
  turnstileToken.value = ''
  tencentCaptchaRandstr.value = ''
  errors.turnstile = t('auth.turnstileFailed')
}

function resetCaptchaProof(): void {
  turnstileRef.value?.reset()
  turnstileToken.value = ''
  tencentCaptchaRandstr.value = ''
  errors.turnstile = ''
}

async function acquireActionProof(): Promise<boolean> {
  if (!actionCaptchaEnabled.value) return true

  const proof = await turnstileRef.value?.verifyAction()
  if (!proof) return false

  turnstileToken.value = proof.token
  tencentCaptchaRandstr.value = proof.randstr
  return true
}

// ==================== Validation ====================

function validateForm(): boolean {
  // Reset errors
  errors.email = ''
  errors.password = ''
  errors.turnstile = ''

  let isValid = true

  if (agreementGateActive.value) {
    appStore.showWarning(t('legal.loginAgreementPrompt.loginRequiredWarning'))
    if (loginAgreementMode.value !== 'checkbox') {
      showAgreementModal.value = true
    }
    return false
  }

  // Email validation
  if (!formData.email.trim()) {
    errors.email = t('auth.emailRequired')
    isValid = false
  } else if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(formData.email)) {
    errors.email = t('auth.invalidEmail')
    isValid = false
  }

  // Password validation
  if (!formData.password) {
    errors.password = t('auth.passwordRequired')
    isValid = false
  } else if (formData.password.length < 6) {
    errors.password = t('auth.passwordMinLength')
    isValid = false
  }

  // Turnstile validation
  if (turnstileEnabled.value && !turnstileToken.value) {
    errors.turnstile = t('auth.completeVerification')
    isValid = false
  }

  return isValid
}

function resolvePostLoginRedirect(): string {
  const redirect = props.redirect ?? router.currentRoute.value.query.redirect
  if (typeof redirect === 'string' && redirect.trim()) {
    if (!authStore.isAdmin || redirect.startsWith('/admin')) {
      return redirect
    }
  }
  return authStore.isAdmin ? '/admin/dashboard' : '/dashboard'
}

// ==================== Form Handlers ====================

async function handleLogin(): Promise<void> {
  if (isLoading.value || passkeyLoading.value || !publicSettingsLoaded.value) return
  // Clear previous error
  errorMessage.value = ''

  // Validate form
  if (!validateForm()) {
    return
  }

  isLoading.value = true

  try {
    if (!(await acquireActionProof())) return
    // Call auth store login（阿里云 captchaVerifyParam 复用 turnstile_token 字段）
    const response = await authStore.login({
      email: formData.email,
      password: formData.password,
      turnstile_token:
        turnstileEnabled.value || aliyunCaptchaEnabled.value ? turnstileToken.value : undefined,
      tencent_captcha_ticket: tencentCaptchaEnabled.value ? turnstileToken.value : undefined,
      tencent_captcha_randstr: tencentCaptchaEnabled.value
        ? tencentCaptchaRandstr.value
        : undefined
    })

    // Check if 2FA is required
    if (isTotp2FARequired(response)) {
      const totpResponse = response as TotpLoginResponse
      totpTempToken.value = totpResponse.temp_token || ''
      totpUserEmailMasked.value = totpResponse.user_email_masked || ''
      show2FAModal.value = true
      isLoading.value = false
      return
    }

    // Show success toast
    clearAllAffiliateReferralCodes()
    appStore.showSuccess(t('auth.loginSuccess'))

    await router.push(resolvePostLoginRedirect())
  } catch (error: unknown) {
    errorMessage.value = extractI18nErrorMessage(error, t, 'auth.errors', t('auth.loginFailed'))
  } finally {
    if (captchaEnabled.value) {
      resetCaptchaProof()
    }
    isLoading.value = false
  }
}

async function handlePasskeyLogin(): Promise<void> {
  if (!publicSettingsLoaded.value || isLoading.value || passkeyLoading.value) return
  if (agreementGateActive.value) {
    appStore.showWarning(t('legal.loginAgreementPrompt.loginRequiredWarning'))
    if (loginAgreementMode.value !== 'checkbox') {
      showAgreementModal.value = true
    }
    return
  }

  errorMessage.value = ''
  passkeyLoading.value = true
  try {
    let proof: ActionCaptchaRequestProof | undefined
    if (actionCaptchaEnabled.value) {
      const result = await turnstileRef.value?.verifyAction()
      if (!result) return
      proof = tencentCaptchaEnabled.value
        ? {
            tencent_captcha_ticket: result.token,
            tencent_captcha_randstr: result.randstr
          }
        : { turnstile_token: result.token }
    }

    await authStore.loginWithPasskey(proof)
    clearAllAffiliateReferralCodes()
    appStore.showSuccess(t('auth.loginSuccess'))
    await router.push(resolvePostLoginRedirect())
  } catch (error: unknown) {
    const fallback = error instanceof DOMException && error.name === 'NotAllowedError'
      ? t('auth.passkeyCancelled')
      : t('auth.passkeyFailed')
    errorMessage.value = extractI18nErrorMessage(error, t, 'auth.errors', fallback)
  } finally {
    if (actionCaptchaEnabled.value) {
      resetCaptchaProof()
    }
    passkeyLoading.value = false
  }
}

async function handleOAuthStart(request: OAuthLoginStart): Promise<void> {
  if (authActionDisabled.value) return
  errorMessage.value = ''

  if (props.redirect !== undefined) {
    request = { ...request, params: { ...request.params, redirect: props.redirect || '/dashboard' } }
  }
  if (!actionCaptchaEnabled.value) {
    window.location.href = buildOAuthLoginStartURL(request)
    return
  }

  isLoading.value = true
  try {
    const proof = await turnstileRef.value?.verifyAction()
    if (!proof) return

    const result = await startOAuthLogin(
      request,
      tencentCaptchaEnabled.value
        ? {
            tencent_captcha_ticket: proof.token,
            tencent_captcha_randstr: proof.randstr
          }
        : { turnstile_token: proof.token }
    )
    window.location.href = result.authorize_url
  } catch (error: unknown) {
    errorMessage.value = extractI18nErrorMessage(
      error,
      t,
      'auth.errors',
      t('auth.turnstileFailed')
    )
  } finally {
    resetCaptchaProof()
    isLoading.value = false
  }
}

// ==================== 2FA Handlers ====================

async function handle2FAVerify(code: string): Promise<void> {
  if (totpModalRef.value) {
    totpModalRef.value.setVerifying(true)
  }

  try {
    await authStore.login2FA(totpTempToken.value, code)

    // Close modal and show success
    show2FAModal.value = false
    clearAllAffiliateReferralCodes()
    appStore.showSuccess(t('auth.loginSuccess'))

    await router.push(resolvePostLoginRedirect())
  } catch (error: unknown) {
    const err = error as { message?: string; response?: { data?: { message?: string } } }
    const message = err.response?.data?.message || err.message || t('profile.totp.loginFailed')

    if (totpModalRef.value) {
      totpModalRef.value.setError(message)
      totpModalRef.value.setVerifying(false)
    }
  }
}

function handle2FACancel(): void {
  show2FAModal.value = false
  totpTempToken.value = ''
  totpUserEmailMasked.value = ''
}
</script>
