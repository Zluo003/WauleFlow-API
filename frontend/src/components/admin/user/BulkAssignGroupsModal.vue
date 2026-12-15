<template>
  <BaseDialog
    :show="show"
    :title="t('admin.users.bulkGroups.title')"
    width="normal"
    @close="emit('close')"
  >
    <div class="space-y-5">
      <p class="text-sm font-medium text-gray-700 dark:text-gray-300">
        {{ t('admin.users.bulkGroups.selectedCount', { count: selectedIds.length }) }}
      </p>

      <!-- Quick pricing tier presets -->
      <div
        v-if="tierGroupIds.vipId || tierGroupIds.svipId"
        class="rounded-xl border border-gray-200 bg-gray-50/70 p-3.5 dark:border-dark-600 dark:bg-dark-800/60"
      >
        <div class="mb-2 text-xs font-medium text-gray-600 dark:text-gray-400">
          {{ t('admin.users.bulkGroups.tierQuickTitle') }}
        </div>
        <div class="flex flex-wrap gap-2">
          <button
            type="button"
            class="rounded-lg border px-3 py-1.5 text-xs font-medium transition-colors"
            :class="mode === 'replace' && selectedGroupIds.length === 0
              ? 'border-primary-500 bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300'
              : 'border-gray-200 bg-white text-gray-700 hover:bg-gray-100 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-300'"
            @click="applyTierPreset('yingzo')"
          >
            默认 (yingzo)
          </button>
          <button
            v-if="tierGroupIds.vipId"
            type="button"
            class="rounded-lg border px-3 py-1.5 text-xs font-medium transition-colors"
            :class="mode === 'replace' && selectedGroupIds.length === 1 && selectedGroupIds[0] === tierGroupIds.vipId
              ? 'border-amber-500 bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
              : 'border-gray-200 bg-white text-gray-700 hover:bg-gray-100 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-300'"
            @click="applyTierPreset('vip')"
          >
            VIP
          </button>
          <button
            v-if="tierGroupIds.svipId"
            type="button"
            class="rounded-lg border px-3 py-1.5 text-xs font-medium transition-colors"
            :class="mode === 'replace' && selectedGroupIds.length === 1 && selectedGroupIds[0] === tierGroupIds.svipId
              ? 'border-purple-500 bg-purple-50 text-purple-700 dark:bg-purple-900/30 dark:text-purple-300'
              : 'border-gray-200 bg-white text-gray-700 hover:bg-gray-100 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-300'"
            @click="applyTierPreset('svip')"
          >
            SVIP
          </button>
        </div>
      </div>

      <!-- Mode selector -->
      <div class="space-y-2">
        <label class="input-label mb-0">{{ t('admin.users.bulkGroups.modeLabel') }}</label>
        <div class="space-y-1.5">
          <label
            v-for="opt in modeOptions"
            :key="opt.value"
            class="flex cursor-pointer items-center gap-2.5 rounded-lg border px-3 py-2 text-sm transition-colors"
            :class="mode === opt.value
              ? 'border-primary-400 bg-primary-50/50 text-gray-900 dark:border-primary-500 dark:bg-primary-900/20 dark:text-white'
              : 'border-gray-200 text-gray-700 hover:border-gray-300 dark:border-dark-600 dark:text-gray-300'"
          >
            <input
              v-model="mode"
              type="radio"
              :value="opt.value"
              class="h-4 w-4 text-primary-600 focus:ring-primary-500"
            />
            <span>{{ opt.label }}</span>
          </label>
        </div>
      </div>

      <!-- Exclusive groups checklist -->
      <div class="space-y-2">
        <label class="input-label mb-0">{{ t('admin.users.exclusiveGroups') }}</label>
        <div v-if="loadingGroups" class="flex justify-center py-6">
          <svg class="h-6 w-6 animate-spin text-primary-500" fill="none" viewBox="0 0 24 24">
            <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
            <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z" />
          </svg>
        </div>
        <div v-else-if="exclusiveGroups.length > 0" class="max-h-56 space-y-2 overflow-y-auto pr-1">
          <label
            v-for="group in exclusiveGroups"
            :key="group.id"
            class="flex cursor-pointer items-center gap-3 rounded-lg border px-3 py-2.5 transition-colors"
            :class="selectedGroupIds.includes(group.id)
              ? 'border-purple-400 bg-purple-50/60 dark:border-purple-500 dark:bg-purple-900/20'
              : 'border-gray-200 hover:border-gray-300 dark:border-dark-600 dark:hover:border-dark-500'"
          >
            <input
              type="checkbox"
              :checked="selectedGroupIds.includes(group.id)"
              class="h-4 w-4 rounded border-gray-300 text-purple-600 focus:ring-purple-500"
              @change="toggleGroup(group.id)"
            />
            <span class="font-medium text-gray-900 dark:text-white">{{ group.name }}</span>
            <span class="text-xs text-gray-400">{{ group.platform }}</span>
            <span class="ml-auto text-xs text-gray-500 dark:text-gray-400">{{ group.rate_multiplier }}x</span>
          </label>
        </div>
        <div v-else class="rounded-lg border border-dashed border-gray-200 py-6 text-center text-sm text-gray-400 dark:border-dark-600">
          {{ t('common.noGroupsAvailable') }}
        </div>
        <p v-if="needsSelection" class="text-xs text-amber-600 dark:text-amber-400">
          {{ t('admin.users.bulkGroups.selectAtLeastOne') }}
        </p>
      </div>
    </div>

    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" class="btn btn-secondary" :disabled="submitting" @click="emit('close')">
          {{ t('common.cancel') }}
        </button>
        <button
          type="button"
          class="btn btn-primary"
          :disabled="!canSubmit"
          @click="handleSubmit"
        >
          {{ submitting ? t('admin.users.bulkGroups.applying') : t('admin.users.bulkGroups.apply') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import type { AdminGroup } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'

type AssignMode = 'add' | 'replace' | 'remove'

const props = defineProps<{
  show: boolean
  selectedIds: number[]
  allGroups?: AdminGroup[]
}>()

const emit = defineEmits<{
  close: []
  success: []
}>()

const { t } = useI18n()
const appStore = useAppStore()

const mode = ref<AssignMode>('add')
const selectedGroupIds = ref<number[]>([])
const fetchedGroups = ref<AdminGroup[]>([])
const loadingGroups = ref(false)
const submitting = ref(false)

const modeOptions = computed(() => [
  { value: 'add' as AssignMode, label: t('admin.users.bulkGroups.modeAdd') },
  { value: 'replace' as AssignMode, label: t('admin.users.bulkGroups.modeReplace') },
  { value: 'remove' as AssignMode, label: t('admin.users.bulkGroups.modeRemove') }
])

const exclusiveGroups = computed(() => {
  const source = props.allGroups && props.allGroups.length > 0 ? props.allGroups : fetchedGroups.value
  return source.filter(
    (g) => g.status === 'active' && g.subscription_type === 'standard' && g.is_exclusive
  )
})

const exclusiveGroupIdSet = computed(() => new Set(exclusiveGroups.value.map((g) => g.id)))

const tierGroupIds = computed(() => {
  let vipId = 0
  let svipId = 0
  for (const g of exclusiveGroups.value) {
    const lower = g.name.trim().toLowerCase()
    if (lower === 'vip' && vipId === 0) vipId = g.id
    if (lower === 'svip' && svipId === 0) svipId = g.id
  }
  return { vipId, svipId }
})

const needsSelection = computed(() => mode.value !== 'replace' && selectedGroupIds.value.length === 0)
const canSubmit = computed(
  () => props.selectedIds.length > 0 && !needsSelection.value && !submitting.value && !loadingGroups.value
)

const toggleGroup = (groupId: number) => {
  if (selectedGroupIds.value.includes(groupId)) {
    selectedGroupIds.value = selectedGroupIds.value.filter((id) => id !== groupId)
  } else {
    selectedGroupIds.value = [...selectedGroupIds.value, groupId]
  }
}

const applyTierPreset = (tier: 'yingzo' | 'vip' | 'svip') => {
  mode.value = 'replace'
  if (tier === 'vip' && tierGroupIds.value.vipId > 0) {
    selectedGroupIds.value = [tierGroupIds.value.vipId]
  } else if (tier === 'svip' && tierGroupIds.value.svipId > 0) {
    selectedGroupIds.value = [tierGroupIds.value.svipId]
  } else {
    selectedGroupIds.value = []
  }
}

const ensureGroupsLoaded = async () => {
  if (props.allGroups && props.allGroups.length > 0) return
  if (typeof adminAPI.groups?.getAll !== 'function') return
  loadingGroups.value = true
  try {
    fetchedGroups.value = await adminAPI.groups.getAll()
  } catch (e) {
    console.error('Failed to load groups for bulk assign:', e)
  } finally {
    loadingGroups.value = false
  }
}

watch(
  () => props.show,
  (visible) => {
    if (visible) {
      mode.value = 'add'
      selectedGroupIds.value = []
      void ensureGroupsLoaded()
    }
  }
)

const handleSubmit = async () => {
  if (!canSubmit.value) return
  submitting.value = true
  const selectedSet = new Set(selectedGroupIds.value)
  let successCount = 0
  let failCount = 0

  try {
    for (const userId of props.selectedIds) {
      try {
        const user = await adminAPI.users.getById(userId)
        const current = user.allowed_groups || []
        const preservedOtherIds = current.filter((gid) => !exclusiveGroupIdSet.value.has(gid))
        const currentExclusive = current.filter((gid) => exclusiveGroupIdSet.value.has(gid))

        let nextExclusive: number[]
        if (mode.value === 'add') {
          nextExclusive = Array.from(new Set([...currentExclusive, ...selectedGroupIds.value]))
        } else if (mode.value === 'remove') {
          nextExclusive = currentExclusive.filter((gid) => !selectedSet.has(gid))
        } else {
          nextExclusive = [...selectedGroupIds.value]
        }

        const nextAllowedGroups = Array.from(new Set([...preservedOtherIds, ...nextExclusive]))
        await adminAPI.users.update(userId, { allowed_groups: nextAllowedGroups })
        successCount++
      } catch (err) {
        failCount++
        console.error(`Failed to update groups for user ${userId}:`, err)
      }
    }

    if (successCount > 0) {
      appStore.showSuccess(t('admin.users.bulkGroups.success', { count: successCount }))
      emit('success')
    }
    if (failCount > 0) {
      appStore.showError(t('admin.users.bulkGroups.failed', { count: failCount }))
    }
    if (failCount === 0) {
      emit('close')
    }
  } finally {
    submitting.value = false
  }
}
</script>
