<template>
  <div class="flex min-h-screen items-center justify-center bg-gray-50 px-4 py-8 dark:bg-dark-900">
    <div class="w-full max-w-md rounded-2xl border border-gray-200 bg-white p-6 shadow-sm dark:border-dark-700 dark:bg-dark-800">
      <div class="mb-5 text-center">
        <h1 class="text-xl font-semibold text-gray-900 dark:text-white">
          {{ t('auth.appCaptcha.title') }}
        </h1>
        <p class="mt-1.5 text-sm text-gray-500 dark:text-gray-400">
          {{ t('auth.appCaptcha.description') }}
        </p>
      </div>

      <div v-if="loading" class="flex flex-col items-center justify-center py-8">
        <div class="h-8 w-8 animate-spin rounded-full border-4 border-primary-500 border-t-transparent"></div>
        <p class="mt-3 text-sm text-gray-500 dark:text-gray-400">{{ t('auth.captchaLoading') }}</p>
      </div>

      <div v-else-if="verified" class="space-y-3 py-6 text-center">
        <div class="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-green-100 text-green-600 dark:bg-green-900/30 dark:text-green-400">
          <Icon name="check" size="lg" />
        </div>
        <p class="text-sm font-medium text-gray-900 dark:text-white">
          {{ t('auth.appCaptcha.verifiedHint') }}
        </p>
      </div>

      <div v-else-if="!captchaEnabled" class="space-y-3 py-6 text-center">
        <p class="text-sm text-gray-600 dark:text-gray-300">
          {{ t('auth.appCaptcha.notRequired') }}
        </p>
      </div>

      <div v-else class="space-y-4">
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
          @verify="handleVerified"
          @expire="handleExpired"
          @error="handleError"
        />

        <button
          v-if="actionCaptchaEnabled"
          type="button"
          class="btn btn-primary w-full"
          :disabled="verifying"
          @click="triggerActionCaptcha"
        >
          {{ verifying ? t('auth.captchaVerifying') : t('auth.captchaClickToVerify') }}
        </button>

        <p v-if="errorMessage" class="text-center text-sm text-red-600 dark:text-red-400">
          {{ errorMessage }}
        </p>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import CaptchaChallenge from '@/components/CaptchaChallenge.vue'
import Icon from '@/components/icons/Icon.vue'
import { getPublicSettings } from '@/api/auth'

const { t } = useI18n()
const route = useRoute()

const loading = ref(true)
const verifying = ref(false)
const verified = ref(false)
const errorMessage = ref('')

const turnstileEnabled = ref(false)
const turnstileSiteKey = ref('')
const tencentCaptchaEnabled = ref(false)
const tencentCaptchaAppId = ref('')
const tencentCaptchaRegion = ref('cn')
const aliyunCaptchaEnabled = ref(false)
const aliyunCaptchaSceneId = ref('')
const aliyunCaptchaPrefix = ref('')
const aliyunCaptchaRegion = ref('cn')

const captchaRef = ref<InstanceType<typeof CaptchaChallenge> | null>(null)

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

const activeProvider = computed(() => {
  if (turnstileEnabled.value && turnstileSiteKey.value) return 'turnstile'
  if (tencentCaptchaEnabled.value && tencentCaptchaAppId.value) return 'tencent'
  if (aliyunCaptchaReady.value) return 'aliyun'
  return 'none'
})

function notifyHost(payload: Record<string, unknown>): void {
  const message = {
    source: 'newyingzo-app-captcha',
    request_id: typeof route.query.request_id === 'string' ? route.query.request_id : '',
    ...payload
  }
  try {
    if (window.parent && window.parent !== window) {
      window.parent.postMessage(message, '*')
    }
  } catch {
    // Ignore cross-origin parent postMessage errors.
  }
  try {
    if (window.opener && window.opener !== window) {
      window.opener.postMessage(message, '*')
    }
  } catch {
    // Ignore cross-origin opener postMessage errors.
  }
}

function handleVerified(token: string, randstr = ''): void {
  errorMessage.value = ''
  verified.value = true
  notifyHost({
    type: 'newyingzo-captcha-verified',
    provider: activeProvider.value,
    token,
    randstr
  })
}

function handleExpired(): void {
  verified.value = false
  errorMessage.value = t('auth.turnstileExpired')
  notifyHost({ type: 'newyingzo-captcha-expired', provider: activeProvider.value })
}

function handleError(): void {
  verified.value = false
  errorMessage.value = t('auth.turnstileFailed')
  notifyHost({ type: 'newyingzo-captcha-error', provider: activeProvider.value })
}

async function triggerActionCaptcha(): Promise<void> {
  if (!actionCaptchaEnabled.value || verifying.value) return
  verifying.value = true
  errorMessage.value = ''
  try {
    const result = await captchaRef.value?.verifyAction()
    if (result) {
      handleVerified(result.token, result.randstr)
    }
  } catch {
    handleError()
  } finally {
    verifying.value = false
  }
}

onMounted(async () => {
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

    if (!captchaEnabled.value) {
      notifyHost({
        type: 'newyingzo-captcha-verified',
        provider: 'none',
        token: '',
        randstr: ''
      })
    }
  } catch {
    errorMessage.value = t('auth.turnstileFailed')
  } finally {
    loading.value = false
  }
})
</script>
