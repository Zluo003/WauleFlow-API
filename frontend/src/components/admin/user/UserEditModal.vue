<template>
  <BaseDialog
    :show="show"
    :title="t('admin.users.editUser')"
    width="normal"
    @close="$emit('close')"
  >
    <form v-if="user" id="edit-user-form" @submit.prevent="handleUpdateUser" class="space-y-5">
      <div>
        <label class="input-label">{{ t('admin.users.email') }}</label>
        <input v-model="form.email" type="email" class="input" />
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.password') }}</label>
        <div class="flex gap-2">
          <div class="relative flex-1">
            <input v-model="form.password" type="text" class="input pr-10" :placeholder="t('admin.users.enterNewPassword')" />
            <button v-if="form.password" type="button" @click="copyPassword" class="absolute right-2 top-1/2 -translate-y-1/2 rounded-lg p-1 transition-colors hover:bg-gray-100 dark:hover:bg-dark-700" :class="passwordCopied ? 'text-green-500' : 'text-gray-400'">
              <svg v-if="passwordCopied" class="h-4 w-4" fill="none" stroke="currentColor" viewBox="0 0 24 24" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" /></svg>
              <svg v-else class="h-4 w-4" fill="none" stroke="currentColor" viewBox="0 0 24 24" stroke-width="1.5"><path stroke-linecap="round" stroke-linejoin="round" d="M15.666 3.888A2.25 2.25 0 0013.5 2.25h-3c-1.03 0-1.9.693-2.166 1.638m7.332 0c.055.194.084.4.084.612v0a.75.75 0 01-.75.75H9a.75.75 0 01-.75-.75v0c0-.212.03-.418.084-.612m7.332 0c.646.049 1.288.11 1.927.184 1.1.128 1.907 1.077 1.907 2.185V19.5a2.25 2.25 0 01-2.25 2.25H6.75A2.25 2.25 0 014.5 19.5V6.257c0-1.108.806-2.057 1.907-2.185a48.208 48.208 0 011.927-.184" /></svg>
            </button>
          </div>
          <button type="button" @click="generatePassword" class="btn btn-secondary px-3">
            <Icon name="refresh" size="md" />
          </button>
        </div>
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.username') }}</label>
        <input v-model="form.username" type="text" class="input" />
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.form.roleLabel') }}</label>
        <Select
          v-model="form.role"
          :options="roleOptions"
          :searchable="false"
        />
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
            :class="selectedExclusiveGroupIds.includes(group.id)
              ? 'border-purple-400 bg-purple-50 text-purple-700 dark:border-purple-500 dark:bg-purple-900/30 dark:text-purple-300'
              : 'border-gray-200 bg-white text-gray-600 hover:border-gray-300 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-300'"
            @click="toggleExclusiveGroup(group.id)"
          >
            <span>{{ group.name }}</span>
            <span class="text-[10px] opacity-70">{{ group.platform }}</span>
          </button>
        </div>
        <p class="input-hint mt-0">{{ t('admin.users.exclusiveGroupsAssignHint') }}</p>
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.notes') }}</label>
        <textarea v-model="form.notes" rows="3" class="input"></textarea>
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.columns.concurrency') }}</label>
        <input
          v-model.number="form.concurrency"
          type="number"
          min="0"
          step="1"
          class="input"
          :placeholder="t('admin.users.form.concurrencyPlaceholder')"
          data-test="concurrency-input"
        />
        <p class="input-hint">{{ t('admin.users.form.concurrencyHint') }}</p>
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
      <UserAttributeForm v-model="form.customAttributes" :user-id="user?.id" />
    </form>
    <template #footer>
      <div class="flex justify-end gap-3">
        <button @click="$emit('close')" type="button" class="btn btn-secondary">{{ t('common.cancel') }}</button>
        <button type="submit" form="edit-user-form" :disabled="submitting" class="btn btn-primary">
          {{ submitting ? t('admin.users.updating') : t('common.update') }}
        </button>
      </div>
    </template>
  </BaseDialog>

  <!-- 角色提升为管理员时后端要求 step-up 2FA，弹出 TOTP 验证后自动重试 -->
  <TotpStepUpDialog :controller="stepUp" />
</template>

<script setup lang="ts">
import { computed, ref, reactive, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useClipboard } from '@/composables/useClipboard'
import { adminAPI } from '@/api/admin'
import type { AdminGroup, AdminUser, UserAttributeValuesMap } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import UserAttributeForm from '@/components/user/UserAttributeForm.vue'
import Icon from '@/components/icons/Icon.vue'
import { useStepUp, isStepUpBlocked, isStepUpCancelled, stepUpBlockReason } from '@/composables/useStepUp'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'

const props = defineProps<{ show: boolean, user: AdminUser | null }>()
const emit = defineEmits(['close', 'success'])
const { t } = useI18n(); const appStore = useAppStore(); const { copyToClipboard } = useClipboard()

const submitting = ref(false); const passwordCopied = ref(false)
const availableExclusiveGroups = ref<AdminGroup[]>([])
const selectedExclusiveGroupIds = ref<number[]>([])
const groupsModified = ref(false)

const exclusiveGroupIdSet = computed(() => new Set(availableExclusiveGroups.value.map((g) => g.id)))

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
  if (tierGroupIds.value.svipId && selectedExclusiveGroupIds.value.includes(tierGroupIds.value.svipId)) return 'svip'
  if (tierGroupIds.value.vipId && selectedExclusiveGroupIds.value.includes(tierGroupIds.value.vipId)) return 'vip'
  return 'yingzo'
})

const syncSelectedExclusiveGroups = () => {
  const allowed = props.user?.allowed_groups || []
  selectedExclusiveGroupIds.value = allowed.filter((id) => exclusiveGroupIdSet.value.has(id))
}

const loadExclusiveGroups = async () => {
  if (typeof adminAPI.groups?.getAll !== 'function') return
  try {
    const groups = await adminAPI.groups.getAll()
    availableExclusiveGroups.value = (groups || []).filter(
      (g) => g.status === 'active' && g.subscription_type === 'standard' && g.is_exclusive
    )
    if (!groupsModified.value) {
      syncSelectedExclusiveGroups()
    }
  } catch (e) {
    console.error('Failed to load exclusive groups:', e)
  }
}

const toggleExclusiveGroup = (groupId: number) => {
  groupsModified.value = true
  if (selectedExclusiveGroupIds.value.includes(groupId)) {
    selectedExclusiveGroupIds.value = selectedExclusiveGroupIds.value.filter((id) => id !== groupId)
  } else {
    selectedExclusiveGroupIds.value = [...selectedExclusiveGroupIds.value, groupId]
  }
}

const applyQuickTier = (tier: 'yingzo' | 'vip' | 'svip') => {
  const { vipId, svipId } = tierGroupIds.value
  groupsModified.value = true
  const next = selectedExclusiveGroupIds.value.filter((id) => id !== vipId && id !== svipId)
  if (tier === 'vip' && vipId > 0) next.push(vipId)
  if (tier === 'svip' && svipId > 0) next.push(svipId)
  selectedExclusiveGroupIds.value = next
}

const roleOptions = computed(() => [
  { value: 'user', label: t('admin.users.roles.user') },
  { value: 'admin', label: t('admin.users.roles.admin') }
])
const form = reactive({
  email: '',
  password: '',
  username: '',
  notes: '',
  role: 'user' as AdminUser['role'],
  concurrency: 1,
  rpm_limit: 0,
  customAttributes: {} as UserAttributeValuesMap
})

watch(() => props.user, (u) => {
  if (u) {
    Object.assign(form, { email: u.email, password: '', username: u.username || '', notes: u.notes || '', role: u.role || 'user', concurrency: u.concurrency, rpm_limit: u.rpm_limit ?? 0, customAttributes: {} })
    passwordCopied.value = false
    groupsModified.value = false
    syncSelectedExclusiveGroups()
  }
}, { immediate: true })

watch(() => props.show, (visible) => {
  if (visible) {
    groupsModified.value = false
    syncSelectedExclusiveGroups()
    void loadExclusiveGroups()
  }
}, { immediate: true })

const generatePassword = () => {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789!@#$%^&*'
  let p = ''; for (let i = 0; i < 16; i++) p += chars.charAt(Math.floor(Math.random() * chars.length))
  form.password = p
}
const copyPassword = async () => {
  if (form.password && await copyToClipboard(form.password, t('admin.users.passwordCopied'))) {
    passwordCopied.value = true; setTimeout(() => passwordCopied.value = false, 2000)
  }
}
const stepUp = useStepUp()

const handleUpdateUser = async () => {
  if (!props.user) return
  if (!form.email.trim()) {
    appStore.showError(t('admin.users.emailRequired'))
    return
  }
  // 0 = 不限制，与网关 (AcquireUserSlot: maxConcurrency <= 0) 和批量改限额一致
  if (!Number.isInteger(form.concurrency) || form.concurrency < 0) {
    appStore.showError(t('admin.users.concurrencyNonNegative'))
    return
  }
  const userId = props.user.id
  submitting.value = true
  try {
    const data: any = { email: form.email, username: form.username, notes: form.notes, role: form.role, concurrency: form.concurrency, rpm_limit: form.rpm_limit }
    if (form.password.trim()) data.password = form.password.trim()
    if (groupsModified.value) {
      const preservedOtherIds = (props.user.allowed_groups || []).filter((id) => !exclusiveGroupIdSet.value.has(id))
      data.allowed_groups = Array.from(new Set([...preservedOtherIds, ...selectedExclusiveGroupIds.value]))
    }
    // 提升为管理员属敏感操作：后端返回 STEP_UP_REQUIRED 时弹 TOTP 验证并重试
    await stepUp.run(() => adminAPI.users.update(userId, data))
    if (Object.keys(form.customAttributes).length > 0) await adminAPI.userAttributes.updateUserAttributeValues(userId, form.customAttributes)
    appStore.showSuccess(t('admin.users.userUpdated'))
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
      appStore.showError(e?.message || t('admin.users.failedToUpdate'))
    }
  } finally { submitting.value = false }
}
</script>
