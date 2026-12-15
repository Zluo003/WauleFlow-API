<template>
  <BaseDialog
    :show="show"
    :title="group ? t('admin.groups.assignUsersTitle', { name: group.name }) : t('admin.groups.assignUsers')"
    width="wide"
    @close="handleClose"
  >
    <div v-if="group" class="space-y-4">
      <!-- Group info header -->
      <div class="flex flex-wrap items-center gap-3 rounded-lg bg-gray-50 px-4 py-2.5 text-sm dark:bg-dark-700">
        <span class="inline-flex items-center gap-1.5 text-gray-700 dark:text-gray-200">
          <PlatformIcon :platform="group.platform" size="sm" />
          <span>{{ group.platform }}</span>
        </span>
        <span class="text-gray-400">|</span>
        <span class="font-medium text-gray-900 dark:text-white">{{ group.name }}</span>
        <span :class="['badge', group.is_exclusive ? 'badge-primary' : 'badge-gray']">
          {{ group.is_exclusive ? t('admin.groups.exclusive') : t('admin.groups.public') }}
        </span>
        <span class="text-gray-400">|</span>
        <span class="text-gray-600 dark:text-gray-400">
          {{ t('admin.groups.columns.rateMultiplier') }}: {{ group.rate_multiplier }}x
        </span>
      </div>

      <!-- Public group info banner -->
      <div
        v-if="!group.is_exclusive"
        class="rounded-lg border border-blue-200 bg-blue-50 px-4 py-3 text-sm text-blue-700 dark:border-blue-800/60 dark:bg-blue-900/20 dark:text-blue-300"
      >
        {{ t('admin.groups.assignUsersPublicHint') }}
      </div>

      <!-- Search and add users (for exclusive groups) -->
      <div v-if="group.is_exclusive" class="rounded-lg border border-gray-200 p-3.5 dark:border-dark-600">
        <div class="relative">
          <input
            v-model="searchQuery"
            type="text"
            autocomplete="off"
            class="input w-full"
            :placeholder="t('admin.groups.assignUsersSearchPlaceholder')"
            @input="handleSearchInput"
          />
        </div>

        <div v-if="searching" class="mt-2 text-xs text-gray-400">
          {{ t('common.loading') }}
        </div>
        <div
          v-else-if="searchQuery.trim() && searchResults.length === 0"
          class="mt-2 text-xs text-gray-400"
        >
          {{ t('admin.users.noUsers') }}
        </div>
        <div
          v-else-if="searchResults.length > 0"
          class="mt-2 max-h-48 divide-y divide-gray-100 overflow-y-auto rounded-lg border border-gray-200 dark:divide-dark-600 dark:border-dark-600"
        >
          <div
            v-for="user in searchResults"
            :key="user.id"
            class="flex items-center justify-between gap-3 px-3 py-2 text-sm hover:bg-gray-50 dark:hover:bg-dark-700/60"
          >
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2">
                <span class="text-xs text-gray-400">#{{ user.id }}</span>
                <span class="truncate font-medium text-gray-900 dark:text-white">{{ user.email }}</span>
                <span v-if="user.username" class="truncate text-xs text-gray-500 dark:text-gray-400">
                  ({{ user.username }})
                </span>
              </div>
            </div>
            <span
              v-if="isUserAssigned(user)"
              class="shrink-0 rounded-full bg-emerald-50 px-2.5 py-0.5 text-xs font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
            >
              {{ t('admin.groups.assignUsersAlreadyIn') }}
            </span>
            <button
              v-else
              type="button"
              class="btn btn-primary shrink-0 px-3 py-1 text-xs"
              :disabled="busyUserIds.has(user.id)"
              @click="handleAddUser(user)"
            >
              {{ t('admin.groups.assignUsersAdd') }}
            </button>
          </div>
        </div>
      </div>

      <!-- Assigned users list -->
      <div>
        <div class="mb-2 flex items-center justify-between">
          <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.groups.assignUsersCurrentTitle', { total: pagination.total }) }}
          </h4>
        </div>

        <div v-if="loading" class="flex justify-center py-8">
          <svg class="h-6 w-6 animate-spin text-primary-500" fill="none" viewBox="0 0 24 24">
            <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
            <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z" />
          </svg>
        </div>

        <div
          v-else-if="assignedUsers.length === 0"
          class="rounded-lg border border-dashed border-gray-200 py-8 text-center text-sm text-gray-400 dark:border-dark-600"
        >
          {{ t('admin.groups.assignUsersEmpty') }}
        </div>

        <div
          v-else
          class="max-h-72 divide-y divide-gray-100 overflow-y-auto rounded-lg border border-gray-200 dark:divide-dark-600 dark:border-dark-600"
        >
          <div
            v-for="user in assignedUsers"
            :key="user.id"
            class="flex items-center justify-between gap-3 px-3.5 py-2.5 text-sm"
          >
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-xs text-gray-400">#{{ user.id }}</span>
                <span class="truncate font-medium text-gray-900 dark:text-white">{{ user.email }}</span>
                <span v-if="user.username" class="truncate text-xs text-gray-500 dark:text-gray-400">
                  {{ user.username }}
                </span>
                <span :class="['badge text-[10px]', user.role === 'admin' ? 'badge-purple' : 'badge-gray']">
                  {{ t('admin.users.roles.' + user.role) }}
                </span>
              </div>
            </div>
            <button
              v-if="group.is_exclusive"
              type="button"
              class="shrink-0 rounded-lg border border-red-200 bg-red-50 px-2.5 py-1 text-xs font-medium text-red-600 transition-colors hover:bg-red-100 disabled:opacity-50 dark:border-red-800/60 dark:bg-red-900/20 dark:text-red-400 dark:hover:bg-red-900/40"
              :disabled="busyUserIds.has(user.id)"
              @click="handleRemoveUser(user)"
            >
              {{ t('admin.groups.assignUsersRemove') }}
            </button>
          </div>
        </div>

        <div v-if="pagination.total > pagination.page_size" class="mt-3">
          <Pagination
            :page="pagination.page"
            :total="pagination.total"
            :page-size="pagination.page_size"
            @update:page="handlePageChange"
          />
        </div>
      </div>
    </div>

    <template #footer>
      <div class="flex justify-end">
        <button type="button" class="btn btn-secondary" @click="handleClose">
          {{ t('common.close') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { AdminGroup, AdminUser } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Pagination from '@/components/common/Pagination.vue'

const props = defineProps<{
  show: boolean
  group: AdminGroup | null
}>()

const emit = defineEmits<{
  close: []
  success: []
}>()

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const assignedUsers = ref<AdminUser[]>([])
const pagination = reactive({
  page: 1,
  page_size: 20,
  total: 0
})

const searchQuery = ref('')
const searching = ref(false)
const searchResults = ref<AdminUser[]>([])
const busyUserIds = reactive<Set<number>>(new Set())
let searchTimer: ReturnType<typeof setTimeout> | null = null

const isUserAssigned = (user: AdminUser) => {
  if (!props.group) return false
  if (user.allowed_groups?.includes(props.group.id)) return true
  return assignedUsers.value.some((u) => u.id === user.id)
}

const loadAssignedUsers = async () => {
  if (!props.group) return
  if (typeof adminAPI.users?.list !== 'function') return
  loading.value = true
  try {
    const res = await adminAPI.users.list(pagination.page, pagination.page_size, {
      allowed_group_id: props.group.id,
      include_subscriptions: false
    })
    assignedUsers.value = res.items || []
    pagination.total = res.total || 0
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
  } finally {
    loading.value = false
  }
}

const runSearch = async () => {
  const q = searchQuery.value.trim()
  if (!q) {
    searchResults.value = []
    return
  }
  if (typeof adminAPI.users?.list !== 'function') return
  searching.value = true
  try {
    const res = await adminAPI.users.list(1, 20, {
      search: q,
      include_subscriptions: false
    })
    searchResults.value = res.items || []
  } catch (error) {
    console.error('Failed to search users:', error)
  } finally {
    searching.value = false
  }
}

const handleSearchInput = () => {
  if (searchTimer) clearTimeout(searchTimer)
  if (!searchQuery.value.trim()) {
    searchResults.value = []
    return
  }
  searchTimer = setTimeout(() => {
    void runSearch()
  }, 250)
}

const handleAddUser = async (user: AdminUser) => {
  if (!props.group) return
  busyUserIds.add(user.id)
  try {
    const fresh = await adminAPI.users.getById(user.id)
    const nextAllowed = Array.from(new Set([...(fresh.allowed_groups || []), props.group.id]))
    await adminAPI.users.update(user.id, { allowed_groups: nextAllowed })
    user.allowed_groups = nextAllowed
    appStore.showSuccess(
      t('admin.groups.assignUsersAdded', { email: user.email, group: props.group.name })
    )
    emit('success')
    await loadAssignedUsers()
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
  } finally {
    busyUserIds.delete(user.id)
  }
}

const handleRemoveUser = async (user: AdminUser) => {
  if (!props.group) return
  busyUserIds.add(user.id)
  try {
    const fresh = await adminAPI.users.getById(user.id)
    const nextAllowed = (fresh.allowed_groups || []).filter((id) => id !== props.group!.id)
    await adminAPI.users.update(user.id, { allowed_groups: nextAllowed })
    const searchHit = searchResults.value.find((u) => u.id === user.id)
    if (searchHit) {
      searchHit.allowed_groups = nextAllowed
    }
    appStore.showSuccess(
      t('admin.groups.assignUsersRemoved', { email: user.email, group: props.group.name })
    )
    emit('success')
    if (assignedUsers.value.length === 1 && pagination.page > 1) {
      pagination.page -= 1
    }
    await loadAssignedUsers()
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
  } finally {
    busyUserIds.delete(user.id)
  }
}

const handlePageChange = (page: number) => {
  pagination.page = page
  void loadAssignedUsers()
}

const handleClose = () => {
  if (searchTimer) {
    clearTimeout(searchTimer)
    searchTimer = null
  }
  emit('close')
}

watch(
  () => [props.show, props.group?.id] as const,
  ([visible]) => {
    if (visible && props.group) {
      pagination.page = 1
      searchQuery.value = ''
      searchResults.value = []
      void loadAssignedUsers()
    }
  }
)
</script>
