<template>
  <div class="adminLoginPage">
    <header class="loginHeader">
      <RouterLink to="/" class="brandLink">
        <span class="brandMark">
          <img src="/wauleflow/logo.svg" alt="WauleFlow" class="brandLogo" />
        </span>
        <span class="brandName">WauleFlow</span>
      </RouterLink>
      <RouterLink to="/" class="backHomeLink">返回官网</RouterLink>
    </header>

    <main class="loginMain">
      <div class="loginCard">
        <div class="cardHeader">
          <span class="adminBadge">
            <span class="badgeDot" aria-hidden="true"></span>
            ADMIN ONLY
          </span>
          <h1>管理后台登录</h1>
          <p>仅限系统管理员账号登录。创作者请通过 WauleFlow 桌面客户端登录使用。</p>
        </div>

        <div v-if="errorMessage" class="alertBox error" role="alert">
          {{ errorMessage }}
        </div>
        <div v-else-if="noticeMessage" class="alertBox notice" role="status">
          {{ noticeMessage }}
        </div>

        <form class="loginForm" @submit.prevent="handleLogin">
          <div class="fieldGroup">
            <label for="admin-email">管理员邮箱</label>
            <input
              id="admin-email"
              v-model="formData.email"
              type="email"
              required
              autofocus
              autocomplete="email"
              placeholder="admin@example.com"
              :disabled="actionDisabled"
              :class="{ invalid: Boolean(errors.email) }"
            />
            <span v-if="errors.email" class="fieldError">{{ errors.email }}</span>
          </div>

          <div class="fieldGroup">
            <label for="admin-password">密码</label>
            <div class="passwordWrap">
              <input
                id="admin-password"
                v-model="formData.password"
                :type="showPassword ? 'text' : 'password'"
                required
                autocomplete="current-password"
                placeholder="请输入管理员密码"
                :disabled="actionDisabled"
                :class="{ invalid: Boolean(errors.password) }"
              />
              <button
                type="button"
                class="togglePasswordBtn"
                :disabled="actionDisabled"
                :aria-label="showPassword ? '隐藏密码' : '显示密码'"
                @click="showPassword = !showPassword"
              >
                {{ showPassword ? '隐藏' : '显示' }}
              </button>
            </div>
            <span v-if="errors.password" class="fieldError">{{ errors.password }}</span>
          </div>

          <div v-if="captchaEnabled" class="captchaWrap">
            <CaptchaChallenge
              ref="captchaRef"
              :turnstile-enabled="turnstileEnabled"
              :turnstile-site-key="turnstileSiteKey"
              :tencent-enabled="tencentCaptchaEnabled"
              :tencent-app-id="tencentCaptchaAppId"
              :tencent-region="tencentCaptchaRegion"
              :aliyun-enabled="aliyunCaptchaEnabled"
              :aliyun-scene-id="aliyunCaptchaSceneId"
              :aliyun-prefix="aliyunCaptchaPrefix"
              :aliyun-region="aliyunCaptchaRegion"
              @verify="onCaptchaVerify"
              @expire="onCaptchaExpire"
              @error="onCaptchaError"
            />
            <span v-if="errors.captcha" class="fieldError">{{ errors.captcha }}</span>
          </div>

          <button
            type="submit"
            class="submitButton"
            :disabled="actionDisabled || (turnstileEnabled && !captchaToken)"
          >
            {{ isLoading ? '正在验证管理员身份…' : '登录管理后台' }}
          </button>

          <button
            v-if="showPasskeyLogin"
            type="button"
            class="passkeyButton"
            :disabled="actionDisabled"
            @click="handlePasskeyLogin"
          >
            {{ passkeyLoading ? '正在验证通行密钥…' : '使用 Passkey 登录' }}
          </button>
        </form>

        <div class="cardFooter">
          <span>普通用户？</span>
          <RouterLink to="/download">下载 WauleFlow 客户端</RouterLink>
        </div>
      </div>
    </main>

    <footer class="loginCopyright">
      © {{ new Date().getFullYear() }} WauleFlow · 保留所有权利。
    </footer>

    <TotpLoginModal
      v-if="show2FAModal"
      ref="totpModalRef"
      :temp-token="totpTempToken"
      :user-email-masked="totpUserEmailMasked"
      @verify="handle2FAVerify"
      @cancel="handle2FACancel"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import CaptchaChallenge from '@/components/CaptchaChallenge.vue'
import TotpLoginModal from '@/components/auth/TotpLoginModal.vue'
import { getPublicSettings, isTotp2FARequired } from '@/api/auth'
import { useAppStore, useAuthStore } from '@/stores'
import type { ActionCaptchaRequestProof, TotpLoginResponse } from '@/types'
import { extractI18nErrorMessage } from '@/utils/apiError'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()
const appStore = useAppStore()

const isLoading = ref(false)
const passkeyLoading = ref(false)
const showPassword = ref(false)
const settingsLoaded = ref(false)
const errorMessage = ref('')
const noticeMessage = ref('')

// Captcha settings
const turnstileEnabled = ref(false)
const turnstileSiteKey = ref('')
const tencentCaptchaEnabled = ref(false)
const tencentCaptchaAppId = ref('')
const tencentCaptchaRegion = ref('cn')
const aliyunCaptchaEnabled = ref(false)
const aliyunCaptchaSceneId = ref('')
const aliyunCaptchaPrefix = ref('')
const aliyunCaptchaRegion = ref('cn')
const passkeyEnabled = ref(false)

const captchaRef = ref<InstanceType<typeof CaptchaChallenge> | null>(null)
const captchaToken = ref('')
const tencentCaptchaRandstr = ref('')

// 2FA state
const show2FAModal = ref(false)
const totpTempToken = ref('')
const totpUserEmailMasked = ref('')
const totpModalRef = ref<InstanceType<typeof TotpLoginModal> | null>(null)

const formData = reactive({
  email: '',
  password: ''
})

const errors = reactive({
  email: '',
  password: '',
  captcha: ''
})

const aliyunCaptchaReady = computed(
  () =>
    aliyunCaptchaEnabled.value &&
    Boolean(aliyunCaptchaSceneId.value) &&
    Boolean(aliyunCaptchaPrefix.value)
)

const actionCaptchaEnabled = computed(
  () =>
    (tencentCaptchaEnabled.value && Boolean(tencentCaptchaAppId.value)) ||
    aliyunCaptchaReady.value
)

const captchaEnabled = computed(
  () =>
    (turnstileEnabled.value && Boolean(turnstileSiteKey.value)) ||
    actionCaptchaEnabled.value
)

const actionDisabled = computed(
  () => isLoading.value || passkeyLoading.value || !settingsLoaded.value
)

const showPasskeyLogin = computed(
  () => passkeyEnabled.value && typeof window.PublicKeyCredential !== 'undefined'
)

onMounted(async () => {
  if (sessionStorage.getItem('auth_expired')) {
    sessionStorage.removeItem('auth_expired')
    noticeMessage.value = '登录会话已过期，请重新使用管理员账号登录。'
  } else if (route.query.reason === 'admin_only') {
    errorMessage.value = '当前账号无管理员权限，管理后台仅允许管理员登录。'
  }

  try {
    const settings = await getPublicSettings()
    turnstileEnabled.value = settings.turnstile_enabled === true
    turnstileSiteKey.value = settings.turnstile_site_key || ''
    tencentCaptchaEnabled.value = settings.tencent_captcha_enabled === true
    tencentCaptchaAppId.value = settings.tencent_captcha_app_id || ''
    tencentCaptchaRegion.value = settings.tencent_captcha_region || 'cn'
    aliyunCaptchaEnabled.value = settings.aliyun_captcha_enabled === true
    aliyunCaptchaSceneId.value = settings.aliyun_captcha_scene_id || ''
    aliyunCaptchaPrefix.value = settings.aliyun_captcha_prefix || ''
    aliyunCaptchaRegion.value = settings.aliyun_captcha_region || 'cn'
    passkeyEnabled.value = settings.passkey_enabled === true
  } catch (error) {
    console.error('Failed to load public settings for admin login:', error)
  } finally {
    settingsLoaded.value = true
  }
})

function onCaptchaVerify(token: string, randstr = '') {
  captchaToken.value = token
  tencentCaptchaRandstr.value = randstr
  errors.captcha = ''
}

function onCaptchaExpire() {
  captchaToken.value = ''
  tencentCaptchaRandstr.value = ''
  errors.captcha = '人机验证已过期，请重新验证'
}

function onCaptchaError() {
  captchaToken.value = ''
  tencentCaptchaRandstr.value = ''
  errors.captcha = '人机验证加载失败，请重试'
}

function resetCaptcha() {
  captchaRef.value?.reset()
  captchaToken.value = ''
  tencentCaptchaRandstr.value = ''
  errors.captcha = ''
}

async function acquireActionProof(): Promise<boolean> {
  if (!actionCaptchaEnabled.value) return true
  const proof = await captchaRef.value?.verifyAction()
  if (!proof) return false
  captchaToken.value = proof.token
  tencentCaptchaRandstr.value = proof.randstr
  return true
}

function validateForm(): boolean {
  errors.email = ''
  errors.password = ''
  errors.captcha = ''
  let valid = true

  if (!formData.email.trim()) {
    errors.email = '请输入管理员邮箱'
    valid = false
  } else if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(formData.email.trim())) {
    errors.email = '请输入有效的邮箱格式'
    valid = false
  }

  if (!formData.password) {
    errors.password = '请输入密码'
    valid = false
  } else if (formData.password.length < 6) {
    errors.password = '密码长度至少为 6 位'
    valid = false
  }

  if (turnstileEnabled.value && !captchaToken.value) {
    errors.captcha = '请先完成人机验证'
    valid = false
  }

  return valid
}

async function completeAdminLogin(): Promise<void> {
  if (!authStore.isAdmin) {
    await authStore.logout()
    errorMessage.value = '当前账号无管理员权限，管理后台仅允许管理员登录。'
    appStore.showError(errorMessage.value)
    return
  }

  appStore.showSuccess('管理员登录成功')
  const rawRedirect = typeof route.query.redirect === 'string' ? route.query.redirect : ''
  const target =
    rawRedirect.startsWith('/admin') && rawRedirect !== '/admin/login'
      ? rawRedirect
      : '/admin/dashboard'
  await router.replace(target)
}

async function handleLogin(): Promise<void> {
  errorMessage.value = ''
  noticeMessage.value = ''

  if (!validateForm()) return
  if (!(await acquireActionProof())) return

  isLoading.value = true
  try {
    const response = await authStore.login({
      email: formData.email.trim(),
      password: formData.password,
      turnstile_token:
        turnstileEnabled.value || aliyunCaptchaEnabled.value ? captchaToken.value : undefined,
      tencent_captcha_ticket: tencentCaptchaEnabled.value ? captchaToken.value : undefined,
      tencent_captcha_randstr: tencentCaptchaEnabled.value
        ? tencentCaptchaRandstr.value
        : undefined
    })

    if (isTotp2FARequired(response)) {
      const totpResponse = response as TotpLoginResponse
      totpTempToken.value = totpResponse.temp_token || ''
      totpUserEmailMasked.value = totpResponse.user_email_masked || ''
      show2FAModal.value = true
      return
    }

    await completeAdminLogin()
  } catch (error: unknown) {
    errorMessage.value = extractI18nErrorMessage(error, t, 'auth.errors', '登录失败，请检查账号和密码')
    appStore.showError(errorMessage.value)
  } finally {
    if (captchaEnabled.value) {
      resetCaptcha()
    }
    isLoading.value = false
  }
}

async function handlePasskeyLogin(): Promise<void> {
  errorMessage.value = ''
  noticeMessage.value = ''
  passkeyLoading.value = true
  try {
    let proof: ActionCaptchaRequestProof | undefined
    if (actionCaptchaEnabled.value) {
      const result = await captchaRef.value?.verifyAction()
      if (!result) return
      proof = tencentCaptchaEnabled.value
        ? {
            tencent_captcha_ticket: result.token,
            tencent_captcha_randstr: result.randstr
          }
        : { turnstile_token: result.token }
    }

    await authStore.loginWithPasskey(proof)
    await completeAdminLogin()
  } catch (error: unknown) {
    const fallback =
      error instanceof DOMException && error.name === 'NotAllowedError'
        ? '已取消 Passkey 验证'
        : 'Passkey 登录失败'
    errorMessage.value = extractI18nErrorMessage(error, t, 'auth.errors', fallback)
    appStore.showError(errorMessage.value)
  } finally {
    if (actionCaptchaEnabled.value) {
      resetCaptcha()
    }
    passkeyLoading.value = false
  }
}

async function handle2FAVerify(code: string): Promise<void> {
  totpModalRef.value?.setVerifying(true)
  try {
    await authStore.login2FA(totpTempToken.value, code)
    show2FAModal.value = false
    await completeAdminLogin()
  } catch (error: unknown) {
    const err = error as { message?: string; response?: { data?: { message?: string } } }
    const message = err.response?.data?.message || err.message || '二次验证码校验失败'
    totpModalRef.value?.setError(message)
    totpModalRef.value?.setVerifying(false)
  }
}

function handle2FACancel(): void {
  show2FAModal.value = false
  totpTempToken.value = ''
  totpUserEmailMasked.value = ''
}
</script>

<style scoped>
.adminLoginPage {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  background: #fafafa;
  color: #0e1116;
  color-scheme: light;
  font-family: 'SF Pro Display', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', -apple-system, BlinkMacSystemFont, 'Inter', system-ui, sans-serif;
  -webkit-font-smoothing: antialiased;
}

.adminLoginPage *,
.adminLoginPage *::before,
.adminLoginPage *::after {
  box-sizing: border-box;
}

.loginHeader {
  max-width: 1160px;
  width: 100%;
  margin: 0 auto;
  padding: 20px 28px;
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.brandLink {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  text-decoration: none;
  color: #0e1116;
}

.brandMark {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border-radius: 8px;
  background: #ffffff;
  border: 1px solid #e6e8ec;
}

.brandLogo {
  width: 18px;
  height: 18px;
  object-fit: contain;
}

.brandName {
  font-size: 16px;
  font-weight: 700;
  letter-spacing: -0.03em;
}

.backHomeLink {
  font-size: 13.5px;
  font-weight: 500;
  color: #555e6d;
  text-decoration: none;
  transition: color 0.16s ease;
}

.backHomeLink:hover {
  color: #0e1116;
}

.loginMain {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px 20px 64px;
}

.loginCard {
  width: min(420px, 100%);
  padding: 36px 34px 30px;
  border-radius: 20px;
  background: #ffffff;
  border: 1px solid #e7eaef;
  box-shadow: 0 20px 48px -32px rgba(14, 17, 22, 0.18), 0 4px 12px -4px rgba(14, 17, 22, 0.04);
}

.cardHeader {
  margin-bottom: 24px;
}

.adminBadge {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 4px 10px;
  border-radius: 999px;
  background: #eef8f2;
  color: #11824e;
  font-family: 'SF Mono', ui-monospace, Menlo, monospace;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.06em;
}

.badgeDot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #15a362;
}

.cardHeader h1 {
  margin: 14px 0 8px;
  font-size: 24px;
  font-weight: 700;
  letter-spacing: -0.025em;
  color: #0e1116;
}

.cardHeader p {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.6;
  color: #626b7a;
}

.alertBox {
  margin-bottom: 18px;
  padding: 11px 14px;
  border-radius: 12px;
  font-size: 13px;
  line-height: 1.55;
}

.alertBox.error {
  background: #fff5f5;
  border: 1px solid #f4c7c3;
  color: #b4342c;
}

.alertBox.notice {
  background: #fffaf0;
  border: 1px solid #f3ddb0;
  color: #936211;
}

.loginForm {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.fieldGroup {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.fieldGroup label {
  font-size: 13px;
  font-weight: 600;
  color: #242b36;
}

.fieldGroup input {
  width: 100%;
  height: 44px;
  padding: 0 14px;
  border-radius: 11px;
  border: 1px solid #dce1e9;
  background: #ffffff;
  color: #0e1116;
  font-size: 14px;
  outline: none;
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
}

.fieldGroup input:focus {
  border-color: #15a362;
  box-shadow: 0 0 0 3px rgba(21, 163, 98, 0.14);
}

.fieldGroup input.invalid {
  border-color: #dc4c41;
}

.fieldGroup input:disabled {
  background: #f5f6f8;
  color: #8892a0;
}

.passwordWrap {
  position: relative;
}

.passwordWrap input {
  padding-right: 58px;
}

.togglePasswordBtn {
  position: absolute;
  right: 10px;
  top: 50%;
  transform: translateY(-50%);
  padding: 4px 8px;
  border: 0;
  background: transparent;
  color: #6b7483;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
}

.togglePasswordBtn:hover {
  color: #0e1116;
}

.fieldError {
  font-size: 12px;
  color: #c5392f;
}

.captchaWrap {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.submitButton,
.passkeyButton {
  width: 100%;
  height: 44px;
  border-radius: 11px;
  font-size: 14px;
  font-weight: 600;
  cursor: pointer;
  transition: background-color 0.16s ease, border-color 0.16s ease, opacity 0.16s ease;
}

.submitButton {
  margin-top: 4px;
  border: 0;
  background: #0e1116;
  color: #ffffff;
}

.submitButton:hover:not(:disabled) {
  background: #222732;
}

.submitButton:disabled,
.passkeyButton:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.passkeyButton {
  border: 1px solid #dce1e9;
  background: #ffffff;
  color: #1f2530;
}

.passkeyButton:hover:not(:disabled) {
  background: #f6f7f9;
  border-color: #cbd2dd;
}

.cardFooter {
  margin-top: 24px;
  padding-top: 18px;
  border-top: 1px solid #f0f2f5;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  font-size: 13px;
  color: #6b7483;
}

.cardFooter a {
  color: #15a362;
  font-weight: 600;
  text-decoration: none;
}

.cardFooter a:hover {
  text-decoration: underline;
}

.loginCopyright {
  padding: 0 20px 28px;
  text-align: center;
  font-size: 12px;
  color: #8b94a3;
}

@media (max-width: 520px) {
  .loginCard {
    padding: 28px 22px 24px;
  }
}
</style>
