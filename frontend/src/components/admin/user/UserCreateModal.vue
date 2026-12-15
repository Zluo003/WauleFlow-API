<template>
  <BaseDialog
    :show="show"
    :title="t('admin.users.createUser')"
    width="normal"
    @close="$emit('close')"
  >
    <form id="create-user-form" @submit.prevent="submit" class="space-y-5">
      <div>
        <label class="input-label">{{ t('admin.users.email') }}</label>
        <input v-model="form.email" type="email" required class="input" :placeholder="t('admin.users.enterEmail')" />
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.password') }}</label>
        <div class="flex gap-2">
          <div class="relative flex-1">
            <input v-model="form.password" type="text" required class="input pr-10" :placeholder="t('admin.users.enterPassword')" />
          </div>
          <button type="button" @click="generateRandomPassword" class="btn btn-secondary px-3">
            <Icon name="refresh" size="md" />
          </button>
        </div>
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.username') }}</label>
        <input v-model="form.username" type="text" class="input" :placeholder="t('admin.users.enterUsername')" />
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.form.roleLabel') }}</label>
        <select v-model="form.role" class="input">
          <option value="user">{{ t('admin.users.roles.user') }}</option>
          <option value="admin">{{ t('admin.users.roles.admin') }}</option>
        </select>
      </div>
      <div v-if="availableExclusiveGroups.length > 0" class="space-y-2.5 rounded-xl border border-gray-200 bg-gray-50/70 p-3.5 dark:border-dark-600 dark:bg-dark-800/60">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <label class="input-label mb-0">{{ t('admin.users.exclusiveGroupsAssignLabel') }}</label>
          <div v-if="tierGroupIds.vipId || tierGroupIds.svipId" class="flex items-center gap-1.5">
            <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.users.pricingTierQuickLabel') }}:</span>
            <button
              type="button"
              class="rounded-md border px-2 py-0.5 text-xs font-medium transition-colors"
              :class="activePricingTier === 'yingzo'
                ? 'border-primary-500 bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300'
                : 'border-gray-200 bg-white text-gray-600 hover:bg-gray-100 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-300'"
              @click="applyQuickTier('yingzo')"
            >
              yingzo
            </button>
            <button
              v-if="tierGroupIds.vipId"
              type="button"
              class="rounded-md border px-2 py-0.5 text-xs font-medium transition-colors"
              :class="activePricingTier === 'vip'
                ? 'border-amber-500 bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
                : 'border-gray-200 bg-white text-gray-600 hover:bg-gray-100 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-300'"
              @click="applyQuickTier('vip')"
            >
              VIP
            </button>
            <button
              v-if="tierGroupIds.svipId"
              type="button"
              class="rounded-md border px-2 py-0.5 text-xs font-medium transition-colors"
              :class="activePricingTier === 'svip'
                ? 'border-purple-500 bg-purple-50 text-purple-700 dark:bg-purple-900/30 dark:text-purple-300'
                : 'border-gray-200 bg-white text-gray-600 hover:bg-gray-100 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-300'"
              @click="applyQuickTier('svip')"
            >
              SVIP
            </button>
          </div>
        </div>
        <div class="flex flex-wrap gap-2">
          <button
            v-for="group in availableExclusiveGroups"
            :key="group.id"
            type="button"
            class="inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors"
            :class="selectedGroupIds.includes(group.id)
              ? 'border-purple-400 bg-purple-50 text-purple-700 dark:border-purple-500 dark:bg-purple-900/30 dark:text-purple-300'
              : 'border-gray-200 bg-white text-gray-600 hover:border-gray-300 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-300'"
            @click="toggleGroup(group.id)"
          >
            <span>{{ group.name }}</span>
            <span class="text-[10px] opacity-70">{{ group.platform }}</span>
          </button>
        </div>
        <p class="input-hint mt-0">{{ t('admin.users.exclusiveGroupsAssignHint') }}</p>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
        <div>
          <label class="input-label">{{ t('admin.users.columns.balance') }}</label>
          <input v-model="form.balance" type="number" step="any" class="input" />
        </div>
        <div>
          <label class="input-label">{{ t('admin.users.columns.concurrency') }}</label>
          <input v-model.number="form.concurrency" type="number" class="input" />
        </div>
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.form.rpmLimit') }}</label>
        <input
          v-model.number="form.rpm_limit"
          type="number"
          min="0"
          step="1"
          class="input"
          :placeholder="t('admin.users.form.rpmLimitPlaceholder')"
        />
        <p class="input-hint">{{ t('admin.users.form.rpmLimitHint') }}</p>
      </div>
    </form>
    <template #footer>
      <div class="flex justify-end gap-3">
        <button @click="$emit('close')" type="button" class="btn btn-secondary">{{ t('common.cancel') }}</button>
        <button type="submit" form="create-user-form" :disabled="loading" class="btn btn-primary">
          {{ loading ? t('admin.users.creating') : t('common.create') }}
        </button>
      </div>
    </template>
  </BaseDialog>

  <!-- 创建管理员账号时后端要求 step-up 2FA，弹出 TOTP 验证后自动重试 -->
  <TotpStepUpDialog :controller="stepUp" />
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'; import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import type { AdminGroup } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useStepUp, isStepUpBlocked, isStepUpCancelled, stepUpBlockReason } from '@/composables/useStepUp'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'

const props = defineProps<{ show: boolean }>()
const emit = defineEmits(['close', 'success']); const { t } = useI18n()
const appStore = useAppStore()

const form = reactive({ email: '', password: '', username: '', notes: '', role: 'user' as 'user' | 'admin', balance: '', concurrency: 1, rpm_limit: 0 })
const availableExclusiveGroups = ref<AdminGroup[]>([])
const selectedGroupIds = ref<number[]>([])

const tierGroupIds = computed(() => {
  let vipId = 0
  let svipId = 0
  for (const g of availableExclusiveGroups.value) {
    const lower = g.name.trim().toLowerCase()
    if (lower === 'vip' && vipId === 0) vipId = g.id
    if (lower === 'svip' && svipId === 0) svipId = g.id
  }
  return { vipId, svipId }
})

const activePricingTier = computed<'yingzo' | 'vip' | 'svip'>(() => {
  if (tierGroupIds.value.svipId && selectedGroupIds.value.includes(tierGroupIds.value.svipId)) return 'svip'
  if (tierGroupIds.value.vipId && selectedGroupIds.value.includes(tierGroupIds.value.vipId)) return 'vip'
  return 'yingzo'
})

const toggleGroup = (groupId: number) => {
  if (selectedGroupIds.value.includes(groupId)) {
    selectedGroupIds.value = selectedGroupIds.value.filter((id) => id !== groupId)
  } else {
    selectedGroupIds.value = [...selectedGroupIds.value, groupId]
  }
}

const applyQuickTier = (tier: 'yingzo' | 'vip' | 'svip') => {
  const { vipId, svipId } = tierGroupIds.value
  const next = selectedGroupIds.value.filter((id) => id !== vipId && id !== svipId)
  if (tier === 'vip' && vipId > 0) next.push(vipId)
  if (tier === 'svip' && svipId > 0) next.push(svipId)
  selectedGroupIds.value = next
}

const loadExclusiveGroups = async () => {
  if (typeof adminAPI.groups?.getAll !== 'function') return
  try {
    const groups = await adminAPI.groups.getAll()
    availableExclusiveGroups.value = (groups || []).filter(
      (g) => g.status === 'active' && g.subscription_type === 'standard' && g.is_exclusive
    )
  } catch (e) {
    console.error('Failed to load exclusive groups:', e)
  }
}

const stepUp = useStepUp()
const loading = ref(false)

const submit = async () => {
  if (loading.value) return
  loading.value = true
  try {
    const { balance: rawBalance, ...rest } = { ...form }
    const balance = String(rawBalance).trim()
    const payload: typeof rest & { balance?: number; allowed_groups?: number[] } = { ...rest }
    if (balance !== '') {
      payload.balance = Number(balance)
    }
    if (selectedGroupIds.value.length > 0) {
      payload.allowed_groups = [...selectedGroupIds.value]
    }
    // 创建管理员属敏感操作：后端返回 STEP_UP_REQUIRED 时弹 TOTP 验证并重试
    await stepUp.run(() => adminAPI.users.create(payload))
    appStore.showSuccess(t('admin.users.userCreated'))
    emit('success'); emit('close')
  } catch (e: any) {
    if (isStepUpCancelled(e)) {
      // 用户主动取消二次验证：静默返回，表单保持打开。
    } else if (isStepUpBlocked(e)) {
      appStore.showError(
        stepUpBlockReason(e) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN'
          ? t('stepUp.adminApiKeyForbidden')
          : t('stepUp.notEnabled')
      )
    } else {
      appStore.showError(e?.message || t('admin.users.failedToCreate'))
    }
  } finally { loading.value = false }
}

watch(() => props.show, (v) => {
  if (v) {
    Object.assign(form, { email: '', password: '', username: '', notes: '', role: 'user', balance: '', concurrency: 1, rpm_limit: 0 })
    selectedGroupIds.value = []
    void loadExclusiveGroups()
  }
})

const generateRandomPassword = () => {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789!@#$%^&*'
  let p = ''; for (let i = 0; i < 16; i++) p += chars.charAt(Math.floor(Math.random() * chars.length))
  form.password = p
}
</script>
