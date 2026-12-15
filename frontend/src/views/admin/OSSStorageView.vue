<template>
  <AppLayout>
    <div class="mx-auto max-w-5xl space-y-6">
      <div v-if="loading" class="flex items-center justify-center py-16">
        <div class="h-8 w-8 animate-spin rounded-full border-b-2 border-primary-600"></div>
      </div>

      <form v-else class="space-y-6" @submit.prevent="handleSave">
        <!-- Enable Master Toggle -->
        <div class="card p-6">
          <div class="flex flex-wrap items-center justify-between gap-4">
            <div>
              <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
                {{ t('admin.storage.oss.title') }}
              </h2>
              <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                {{ t('admin.storage.oss.subtitle') }}
              </p>
            </div>
            <div class="flex items-center gap-3">
              <span class="text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ form.enabled ? t('common.enabled') : t('common.disabled') }}
              </span>
              <Toggle v-model="form.enabled" />
            </div>
          </div>
        </div>

        <!-- Basic Credentials & Bucket -->
        <div class="card">
          <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
            <h3 class="text-base font-semibold text-gray-900 dark:text-white">
              {{ t('admin.storage.oss.sections.credentials') }}
            </h3>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.storage.oss.sections.credentialsHint') }}
            </p>
          </div>

          <div class="grid grid-cols-1 gap-5 p-6 md:grid-cols-2">
            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.storage.oss.fields.region') }}
              </label>
              <input
                v-model="form.region"
                type="text"
                class="input font-mono text-sm"
                :placeholder="t('admin.storage.oss.placeholders.region')"
              />
            </div>

            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.storage.oss.fields.bucket') }}
              </label>
              <input
                v-model="form.bucket"
                type="text"
                class="input font-mono text-sm"
                :placeholder="t('admin.storage.oss.placeholders.bucket')"
              />
            </div>

            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.storage.oss.fields.accessKeyId') }}
              </label>
              <input
                v-model="form.access_key_id"
                type="text"
                autocomplete="off"
                class="input font-mono text-sm"
                :placeholder="t('admin.storage.oss.placeholders.accessKeyId')"
              />
            </div>

            <div>
              <div class="mb-1.5 flex items-center justify-between gap-2">
                <label class="block text-sm font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.storage.oss.fields.accessKeySecret') }}
                </label>
                <span
                  v-if="secretConfigured"
                  class="inline-flex items-center rounded-full bg-green-100 px-2 py-0.5 text-xs font-medium text-green-700 dark:bg-green-900/30 dark:text-green-300"
                >
                  {{
                    maskedSecret
                      ? t('admin.storage.oss.secretConfiguredMasked', { masked: maskedSecret })
                      : t('admin.storage.oss.secretConfigured')
                  }}
                </span>
              </div>
              <div class="relative">
                <input
                  v-model="form.access_key_secret"
                  :type="showSecret ? 'text' : 'password'"
                  autocomplete="new-password"
                  class="input pr-10 font-mono text-sm"
                  :placeholder="
                    secretConfigured
                      ? t('admin.storage.oss.placeholders.accessKeySecretKeep')
                      : t('admin.storage.oss.placeholders.accessKeySecret')
                  "
                />
                <button
                  type="button"
                  class="absolute inset-y-0 right-0 flex items-center pr-3 text-gray-400 hover:text-gray-600 dark:hover:text-gray-200"
                  @click="showSecret = !showSecret"
                >
                  <Icon :name="showSecret ? 'eyeOff' : 'eye'" size="sm" />
                </button>
              </div>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.storage.oss.hints.accessKeySecret') }}
              </p>
            </div>
          </div>
        </div>

        <!-- Endpoints & Acceleration Switches -->
        <div class="card">
          <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
            <h3 class="text-base font-semibold text-gray-900 dark:text-white">
              {{ t('admin.storage.oss.sections.acceleration') }}
            </h3>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.storage.oss.sections.accelerationHint') }}
            </p>
          </div>

          <div class="space-y-5 p-6">
            <div class="grid grid-cols-1 gap-5 md:grid-cols-3">
              <div>
                <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.storage.oss.fields.endpoint') }}
                </label>
                <input
                  v-model="form.endpoint"
                  type="text"
                  class="input font-mono text-sm"
                  :placeholder="t('admin.storage.oss.placeholders.endpoint')"
                />
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                  {{ t('admin.storage.oss.hints.endpoint') }}
                </p>
              </div>

              <div>
                <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.storage.oss.fields.internalEndpoint') }}
                </label>
                <input
                  v-model="form.internal_endpoint"
                  type="text"
                  class="input font-mono text-sm"
                  :placeholder="t('admin.storage.oss.placeholders.internalEndpoint')"
                />
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                  {{ t('admin.storage.oss.hints.internalEndpoint') }}
                </p>
              </div>

              <div>
                <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.storage.oss.fields.accelerateEndpoint') }}
                </label>
                <input
                  v-model="form.accelerate_endpoint"
                  type="text"
                  class="input font-mono text-sm"
                  :placeholder="t('admin.storage.oss.placeholders.accelerateEndpoint')"
                />
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                  {{ t('admin.storage.oss.hints.accelerateEndpoint') }}
                </p>
              </div>
            </div>

            <div class="grid grid-cols-1 gap-4 border-t border-gray-100 pt-5 dark:border-dark-700 md:grid-cols-2">
              <div class="flex items-center justify-between gap-4 rounded-lg border border-gray-200 p-4 dark:border-dark-600">
                <div>
                  <h4 class="text-sm font-medium text-gray-900 dark:text-white">
                    {{ t('admin.storage.oss.fields.uplinkAccelerate') }}
                  </h4>
                  <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                    {{ t('admin.storage.oss.hints.uplinkAccelerate') }}
                  </p>
                </div>
                <Toggle v-model="form.uplink_accelerate_enabled" />
              </div>

              <div class="flex items-center justify-between gap-4 rounded-lg border border-gray-200 p-4 dark:border-dark-600">
                <div>
                  <h4 class="text-sm font-medium text-gray-900 dark:text-white">
                    {{ t('admin.storage.oss.fields.downlinkAccelerate') }}
                  </h4>
                  <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                    {{ t('admin.storage.oss.hints.downlinkAccelerate') }}
                  </p>
                </div>
                <Toggle v-model="form.downlink_accelerate_enabled" />
              </div>
            </div>
          </div>
        </div>

        <!-- Presign TTL & Upload Limits -->
        <div class="card">
          <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
            <h3 class="text-base font-semibold text-gray-900 dark:text-white">
              {{ t('admin.storage.oss.sections.limits') }}
            </h3>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.storage.oss.sections.limitsHint') }}
            </p>
          </div>

          <div class="grid grid-cols-1 gap-5 p-6 md:grid-cols-3">
            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.storage.oss.fields.presignPutExpiry') }}
              </label>
              <input
                v-model.number="form.presign_put_expiry_seconds"
                type="number"
                min="60"
                max="86400"
                step="1"
                class="input"
              />
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.storage.oss.hints.presignPutExpiry') }}
              </p>
            </div>

            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.storage.oss.fields.presignGetExpiry') }}
              </label>
              <input
                v-model.number="form.presign_get_expiry_seconds"
                type="number"
                min="60"
                max="86400"
                step="1"
                class="input"
              />
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.storage.oss.hints.presignGetExpiry') }}
              </p>
            </div>

            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.storage.oss.fields.relayPresignGetExpiry') }}
              </label>
              <input
                v-model.number="form.relay_presign_get_expiry_seconds"
                type="number"
                min="60"
                max="3600"
                step="1"
                class="input"
              />
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.storage.oss.hints.relayPresignGetExpiry') }}
              </p>
            </div>

            <div class="md:col-span-1">
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.storage.oss.fields.maxUploadBytes') }}
              </label>
              <input
                v-model.number="form.max_upload_bytes"
                type="number"
                min="0"
                step="1"
                class="input font-mono text-sm"
              />
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ formatBytesReadable(form.max_upload_bytes, true) }}
              </p>
              <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.storage.oss.hints.maxUploadBytes') }}
              </p>
            </div>

            <div class="md:col-span-1">
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.storage.oss.fields.multipartThresholdBytes') }}
              </label>
              <input
                v-model.number="form.multipart_threshold_bytes"
                type="number"
                min="1048576"
                step="1"
                class="input font-mono text-sm"
              />
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ formatBytesReadable(form.multipart_threshold_bytes) }}
              </p>
            </div>
          </div>
        </div>

        <!-- Action Bar -->
        <div class="flex flex-wrap items-center justify-end gap-3">
          <button
            type="button"
            class="btn btn-secondary"
            :disabled="testing || saving"
            @click="handleTestConnection"
          >
            <Icon name="sync" size="sm" class="mr-1.5" :class="testing ? 'animate-spin' : ''" />
            {{ testing ? t('admin.storage.oss.actions.testing') : t('admin.storage.oss.actions.test') }}
          </button>

          <button
            type="submit"
            class="btn btn-primary"
            :disabled="saving || testing"
          >
            {{ saving ? t('common.saving') : t('admin.storage.oss.actions.save') }}
          </button>
        </div>

        <!-- 3-Stage Connectivity Probe Results -->
        <div class="card">
          <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-6 py-4 dark:border-dark-700">
            <div>
              <h3 class="text-base font-semibold text-gray-900 dark:text-white">
                {{ t('admin.storage.oss.probe.title') }}
              </h3>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.storage.oss.probe.description') }}
              </p>
            </div>
            <span
              v-if="testResult"
              class="inline-flex items-center rounded-full px-3 py-1 text-xs font-semibold"
              :class="
                testResult.ok
                  ? 'bg-green-100 text-green-800 dark:bg-green-900/30 dark:text-green-300'
                  : 'bg-red-100 text-red-800 dark:bg-red-900/30 dark:text-red-300'
              "
            >
              {{
                testResult.ok
                  ? t('admin.storage.oss.probe.overallPassed')
                  : t('admin.storage.oss.probe.overallFailed')
              }}
            </span>
          </div>

          <div class="grid grid-cols-1 gap-4 p-6 md:grid-cols-3">
            <div
              v-for="stage in probeStages"
              :key="stage.key"
              class="rounded-xl border border-gray-200 p-4 dark:border-dark-600"
            >
              <div class="flex items-center justify-between gap-2">
                <span class="text-sm font-semibold text-gray-900 dark:text-white">
                  {{ stage.title }}
                </span>
                <span
                  class="inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium"
                  :class="channelBadgeClass(stage.result?.status)"
                >
                  {{ channelStatusLabel(stage.result?.status) }}
                </span>
              </div>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ stage.description }}
              </p>

              <div v-if="stage.result" class="mt-3 space-y-1.5 border-t border-gray-100 pt-3 text-xs dark:border-dark-700">
                <div v-if="stage.result.endpoint" class="break-all font-mono text-gray-600 dark:text-gray-300">
                  {{ stage.result.endpoint }}
                </div>
                <div v-if="typeof stage.result.latency_ms === 'number'" class="text-gray-500 dark:text-gray-400">
                  {{ t('admin.storage.oss.probe.latency', { ms: stage.result.latency_ms }) }}
                </div>
                <div
                  v-if="stage.result.message"
                  :class="
                    stage.result.status === 'error'
                      ? 'text-red-600 dark:text-red-400'
                      : 'text-gray-600 dark:text-gray-300'
                  "
                >
                  {{ stage.result.message }}
                </div>
              </div>
              <div v-else class="mt-3 border-t border-gray-100 pt-3 text-xs text-gray-400 dark:border-dark-700 dark:text-gray-500">
                {{ t('admin.storage.oss.probe.notRunYet') }}
              </div>
            </div>
          </div>
        </div>

        <!-- Console Recommended CORS & Lifecycle Rules -->
        <div class="card">
          <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
            <h3 class="text-base font-semibold text-gray-900 dark:text-white">
              {{ t('admin.storage.oss.recommendations.title') }}
            </h3>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.storage.oss.recommendations.description') }}
            </p>
          </div>

          <div class="space-y-5 p-6">
            <!-- Zero-Delete Safety Banner -->
            <div class="flex items-start gap-3 rounded-lg border border-amber-200 bg-amber-50 p-4 dark:border-amber-800/70 dark:bg-amber-900/20">
              <Icon name="exclamationTriangle" size="md" class="mt-0.5 flex-shrink-0 text-amber-500" />
              <div class="text-xs leading-relaxed text-amber-800 dark:text-amber-200">
                <p class="font-semibold">{{ t('admin.storage.oss.recommendations.zeroDeleteTitle') }}</p>
                <p class="mt-1">{{ t('admin.storage.oss.recommendations.zeroDeleteBody') }}</p>
              </div>
            </div>

            <div class="grid grid-cols-1 gap-5 lg:grid-cols-2">
              <!-- CORS Config Card -->
              <div class="flex flex-col rounded-xl border border-gray-200 dark:border-dark-600">
                <div class="flex items-center justify-between border-b border-gray-100 px-4 py-3 dark:border-dark-700">
                  <div>
                    <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
                      {{ t('admin.storage.oss.recommendations.corsTitle') }}
                    </h4>
                    <p class="text-xs text-gray-500 dark:text-gray-400">
                      {{ t('admin.storage.oss.recommendations.corsHint') }}
                    </p>
                  </div>
                  <button
                    type="button"
                    class="btn btn-secondary btn-sm"
                    @click="copySnippet(recommendedCorsJson, 'cors')"
                  >
                    <Icon name="copy" size="xs" class="mr-1" />
                    {{ t('common.copy') }}
                  </button>
                </div>
                <pre class="flex-1 overflow-x-auto bg-gray-950 p-4 text-xs leading-relaxed text-gray-100"><code>{{ recommendedCorsJson }}</code></pre>
              </div>

              <!-- Lifecycle Config Card -->
              <div class="flex flex-col rounded-xl border border-gray-200 dark:border-dark-600">
                <div class="flex items-center justify-between border-b border-gray-100 px-4 py-3 dark:border-dark-700">
                  <div>
                    <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
                      {{ t('admin.storage.oss.recommendations.lifecycleTitle') }}
                    </h4>
                    <p class="text-xs text-gray-500 dark:text-gray-400">
                      {{ t('admin.storage.oss.recommendations.lifecycleHint') }}
                    </p>
                  </div>
                  <button
                    type="button"
                    class="btn btn-secondary btn-sm"
                    @click="copySnippet(recommendedLifecycleJson, 'lifecycle')"
                  >
                    <Icon name="copy" size="xs" class="mr-1" />
                    {{ t('common.copy') }}
                  </button>
                </div>
                <pre class="flex-1 overflow-x-auto bg-gray-950 p-4 text-xs leading-relaxed text-gray-100"><code>{{ recommendedLifecycleJson }}</code></pre>
              </div>
            </div>
          </div>
        </div>
      </form>
    </div>

    <TotpStepUpDialog :controller="ossStepUp" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { isStepUpCancelled, useStepUp } from '@/composables/useStepUp'
import { useAppStore } from '@/stores'
import { adminAPI } from '@/api/admin'
import {
  defaultAliyunOSSStorageConfig,
  type AliyunOSSStorageConfig,
  type AliyunOSSTestResponse,
  type OSSChannelKey,
  type OSSChannelStatus,
  type UpdateAliyunOSSStorageRequest
} from '@/api/admin/storage'

const { t } = useI18n()
const appStore = useAppStore()
const ossStepUp = useStepUp()

const loading = ref(true)
const saving = ref(false)
const testing = ref(false)
const showSecret = ref(false)
const secretConfigured = ref(false)
const maskedSecret = ref('')
const testResult = ref<AliyunOSSTestResponse | null>(null)

const form = reactive<AliyunOSSStorageConfig>(defaultAliyunOSSStorageConfig())

const recommendedCorsJson = JSON.stringify(
  [
    {
      AllowedOrigin: ['*'],
      AllowedMethod: ['GET', 'PUT', 'POST', 'HEAD'],
      AllowedHeader: ['*'],
      ExposeHeader: ['ETag', 'x-oss-request-id', 'Content-Length'],
      MaxAgeSeconds: 3600
    }
  ],
  null,
  2
)

const recommendedLifecycleJson = JSON.stringify(
  {
    Rules: [
      {
        ID: 'expire-transit-inputs-1d',
        Prefix: 'transit/inputs/',
        Status: 'Enabled',
        Expiration: { Days: 1 },
        AbortMultipartUpload: { DaysAfterInitiation: 1 }
      },
      {
        ID: 'expire-transit-outputs-7d',
        Prefix: 'transit/outputs/',
        Status: 'Enabled',
        Expiration: { Days: 7 },
        AbortMultipartUpload: { DaysAfterInitiation: 1 }
      },
      {
        ID: 'expire-transit-relay-1d',
        Prefix: 'transit/relay/',
        Status: 'Enabled',
        Expiration: { Days: 1 },
        AbortMultipartUpload: { DaysAfterInitiation: 1 }
      }
    ]
  },
  null,
  2
)

const probeStages = computed(() => {
  const keys: Array<{ key: OSSChannelKey; title: string; description: string }> = [
    {
      key: 'server',
      title: t('admin.storage.oss.probe.serverTitle'),
      description: t('admin.storage.oss.probe.serverDesc')
    },
    {
      key: 'uplink',
      title: t('admin.storage.oss.probe.uplinkTitle'),
      description: t('admin.storage.oss.probe.uplinkDesc')
    },
    {
      key: 'downlink',
      title: t('admin.storage.oss.probe.downlinkTitle'),
      description: t('admin.storage.oss.probe.downlinkDesc')
    }
  ]

  return keys.map((stage) => ({
    ...stage,
    result: testResult.value?.channels?.[stage.key] ?? null
  }))
})

function formatBytesReadable(bytes: number, allowUnlimited = false): string {
  const num = Number(bytes)
  if (!Number.isFinite(num) || num <= 0) {
    return allowUnlimited ? t('admin.storage.oss.hints.unlimitedSize') : '0.0 MB'
  }
  if (num >= 1024 * 1024 * 1024 * 1024) {
    return `${(num / (1024 * 1024 * 1024 * 1024)).toFixed(2)} TB`
  }
  if (num >= 1024 * 1024 * 1024) {
    return `${(num / (1024 * 1024 * 1024)).toFixed(2)} GB`
  }
  return `${(num / (1024 * 1024)).toFixed(1)} MB`
}

function channelStatusLabel(status?: OSSChannelStatus): string {
  if (status === 'ok') return t('admin.storage.oss.probe.statusOk')
  if (status === 'error') return t('admin.storage.oss.probe.statusError')
  if (status === 'skipped') return t('admin.storage.oss.probe.statusSkipped')
  return t('admin.storage.oss.probe.statusIdle')
}

function channelBadgeClass(status?: OSSChannelStatus): string {
  if (status === 'ok') {
    return 'bg-green-100 text-green-800 dark:bg-green-900/30 dark:text-green-300'
  }
  if (status === 'error') {
    return 'bg-red-100 text-red-800 dark:bg-red-900/30 dark:text-red-300'
  }
  if (status === 'skipped') {
    return 'bg-amber-100 text-amber-800 dark:bg-amber-900/30 dark:text-amber-300'
  }
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-400'
}

function applyConfigToForm(cfg: AliyunOSSStorageConfig): void {
  form.enabled = cfg.enabled
  form.region = cfg.region
  form.bucket = cfg.bucket
  form.access_key_id = cfg.access_key_id
  form.access_key_secret = ''
  form.endpoint = cfg.endpoint
  form.internal_endpoint = cfg.internal_endpoint
  form.accelerate_endpoint = cfg.accelerate_endpoint
  form.uplink_accelerate_enabled = cfg.uplink_accelerate_enabled
  form.downlink_accelerate_enabled = cfg.downlink_accelerate_enabled
  form.presign_put_expiry_seconds = cfg.presign_put_expiry_seconds
  form.presign_get_expiry_seconds = cfg.presign_get_expiry_seconds
  form.relay_presign_get_expiry_seconds = cfg.relay_presign_get_expiry_seconds
  form.max_upload_bytes = cfg.max_upload_bytes
  form.multipart_threshold_bytes = cfg.multipart_threshold_bytes
  secretConfigured.value = Boolean(cfg.secret_configured)
  maskedSecret.value = cfg.masked_access_key_secret || ''
}

function buildPayload(): UpdateAliyunOSSStorageRequest {
  const rawMaxUploadBytes = Number(form.max_upload_bytes)
  const maxUploadBytes =
    Number.isFinite(rawMaxUploadBytes) && rawMaxUploadBytes > 0
      ? Math.floor(rawMaxUploadBytes)
      : 0
  const payload: UpdateAliyunOSSStorageRequest = {
    enabled: form.enabled,
    region: form.region.trim(),
    bucket: form.bucket.trim(),
    access_key_id: form.access_key_id.trim(),
    endpoint: form.endpoint.trim(),
    internal_endpoint: form.internal_endpoint.trim(),
    accelerate_endpoint: form.accelerate_endpoint.trim(),
    uplink_accelerate_enabled: form.uplink_accelerate_enabled,
    downlink_accelerate_enabled: form.downlink_accelerate_enabled,
    presign_put_expiry_seconds: Math.max(60, Math.floor(Number(form.presign_put_expiry_seconds) || 900)),
    presign_get_expiry_seconds: Math.max(60, Math.floor(Number(form.presign_get_expiry_seconds) || 3600)),
    relay_presign_get_expiry_seconds: Math.max(
      60,
      Math.floor(Number(form.relay_presign_get_expiry_seconds) || 600)
    ),
    max_upload_bytes: maxUploadBytes,
    multipart_threshold_bytes: Math.max(
      1048576,
      Math.floor(Number(form.multipart_threshold_bytes) || 20971520)
    )
  }
  if (form.access_key_secret.trim()) {
    payload.access_key_secret = form.access_key_secret.trim()
  }
  return payload
}

function extractErrorMessage(error: unknown, fallback: string): string {
  const err = error as { response?: { data?: { message?: string; detail?: string } }; message?: string }
  return err?.response?.data?.message || err?.response?.data?.detail || err?.message || fallback
}

async function loadConfig(): Promise<void> {
  loading.value = true
  try {
    const cfg = await adminAPI.storage.getOSSConfig()
    applyConfigToForm(cfg)
  } catch (error) {
    appStore.showError(extractErrorMessage(error, t('admin.storage.oss.messages.loadFailed')))
  } finally {
    loading.value = false
  }
}

async function handleSave(): Promise<void> {
  saving.value = true
  try {
    const payload = buildPayload()
    const updated = await ossStepUp.run(() => adminAPI.storage.updateOSSConfig(payload))
    applyConfigToForm(updated)
    appStore.showSuccess(t('admin.storage.oss.messages.saveSuccess'))
  } catch (error) {
    if (isStepUpCancelled(error)) return
    appStore.showError(extractErrorMessage(error, t('admin.storage.oss.messages.saveFailed')))
  } finally {
    saving.value = false
  }
}

async function handleTestConnection(): Promise<void> {
  testing.value = true
  try {
    const res = await adminAPI.storage.testOSSConnection(buildPayload())
    testResult.value = res
    if (res.ok) {
      appStore.showSuccess(res.message || t('admin.storage.oss.messages.testSuccess'))
    } else {
      appStore.showWarning(res.message || t('admin.storage.oss.messages.testPartialFailed'))
    }
  } catch (error) {
    appStore.showError(extractErrorMessage(error, t('admin.storage.oss.messages.testFailed')))
  } finally {
    testing.value = false
  }
}

async function copySnippet(text: string, kind: 'cors' | 'lifecycle'): Promise<void> {
  try {
    await navigator.clipboard.writeText(text)
    appStore.showSuccess(
      kind === 'cors'
        ? t('admin.storage.oss.messages.corsCopied')
        : t('admin.storage.oss.messages.lifecycleCopied')
    )
  } catch {
    appStore.showError(t('admin.storage.oss.messages.copyFailed'))
  }
}

onMounted(() => {
  void loadConfig()
})
</script>
