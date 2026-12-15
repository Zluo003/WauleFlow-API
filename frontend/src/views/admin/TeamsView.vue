<template>
  <AppLayout>
    <div class="space-y-6">
      <!-- Tab Navigation -->
      <div class="flex flex-wrap items-center justify-between gap-4 border-b border-gray-200 pb-3 dark:border-dark-700">
        <div class="flex items-center gap-2" role="tablist">
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'applications'"
            :class="[
              'inline-flex items-center gap-2 rounded-lg px-4 py-2 text-sm font-medium transition-colors',
              activeTab === 'applications'
                ? 'bg-primary-600 text-white shadow-sm'
                : 'bg-white text-gray-700 hover:bg-gray-100 dark:bg-dark-800 dark:text-gray-300 dark:hover:bg-dark-700'
            ]"
            @click="switchTab('applications')"
          >
            <Icon name="clipboard" size="sm" />
            <span>{{ t('admin.teams.tabs.applications') }}</span>
            <span
              v-if="pendingApplicationsCount > 0"
              class="rounded-full bg-amber-500/20 px-2 py-0.5 text-xs font-semibold"
              :class="activeTab === 'applications' ? 'bg-white/20 text-white' : 'text-amber-700 dark:text-amber-300'"
            >
              {{ pendingApplicationsCount }}
            </span>
          </button>

          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'teams'"
            :class="[
              'inline-flex items-center gap-2 rounded-lg px-4 py-2 text-sm font-medium transition-colors',
              activeTab === 'teams'
                ? 'bg-primary-600 text-white shadow-sm'
                : 'bg-white text-gray-700 hover:bg-gray-100 dark:bg-dark-800 dark:text-gray-300 dark:hover:bg-dark-700'
            ]"
            @click="switchTab('teams')"
          >
            <Icon name="users" size="sm" />
            <span>{{ t('admin.teams.tabs.teams') }}</span>
          </button>
        </div>

        <button
          type="button"
          class="btn btn-secondary btn-sm"
          :disabled="activeTab === 'applications' ? applicationsLoading : teamsLoading"
          @click="refreshActiveTab"
        >
          <Icon
            name="refresh"
            size="sm"
            class="mr-1.5"
            :class="(activeTab === 'applications' ? applicationsLoading : teamsLoading) ? 'animate-spin' : ''"
          />
          {{ t('common.refresh') }}
        </button>
      </div>

      <!-- Tab 1: Team Applications -->
      <div v-if="activeTab === 'applications'" class="card overflow-hidden">
        <div class="flex flex-wrap items-center gap-3 border-b border-gray-100 p-4 dark:border-dark-700">
          <div class="relative w-full sm:w-64">
            <Icon
              name="search"
              size="md"
              class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400"
            />
            <input
              v-model="appFilters.search"
              type="text"
              class="input pl-10"
              :placeholder="t('admin.teams.applications.searchPlaceholder')"
              @keyup.enter="handleAppFilterChange"
            />
          </div>

          <div class="w-full sm:w-44">
            <Select
              v-model="appFilters.status"
              :options="applicationStatusOptions"
              @change="handleAppFilterChange"
            />
          </div>

          <button type="button" class="btn btn-secondary" @click="handleAppFilterChange">
            {{ t('common.search') }}
          </button>
        </div>

        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 dark:divide-dark-700">
            <thead class="bg-gray-50 dark:bg-dark-900/50">
              <tr>
                <th class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  ID
                </th>
                <th class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  {{ t('admin.teams.applications.columns.teamName') }}
                </th>
                <th class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  {{ t('admin.teams.applications.columns.applicant') }}
                </th>
                <th class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  {{ t('admin.teams.applications.columns.reason') }}
                </th>
                <th class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  {{ t('admin.teams.applications.columns.status') }}
                </th>
                <th class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  {{ t('admin.teams.applications.columns.createdAt') }}
                </th>
                <th class="px-4 py-3 text-right text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  {{ t('common.actions') }}
                </th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-200 bg-white dark:divide-dark-700 dark:bg-dark-800">
              <tr v-if="applicationsLoading">
                <td colspan="7" class="px-4 py-10 text-center text-sm text-gray-500 dark:text-gray-400">
                  {{ t('common.loading') }}
                </td>
              </tr>
              <tr v-else-if="applications.length === 0">
                <td colspan="7" class="px-4 py-10 text-center text-sm text-gray-500 dark:text-gray-400">
                  {{ t('admin.teams.applications.empty') }}
                </td>
              </tr>
              <tr
                v-for="item in applications"
                v-else
                :key="item.id"
                class="hover:bg-gray-50/70 dark:hover:bg-dark-700/40"
              >
                <td class="whitespace-nowrap px-4 py-3 text-sm font-mono text-gray-600 dark:text-gray-300">
                  #{{ item.id }}
                </td>
                <td class="px-4 py-3 text-sm">
                  <div class="font-medium text-gray-900 dark:text-white">
                    {{ item.team_name || item.organization_name || '-' }}
                  </div>
                  <div
                    v-if="item.expected_members"
                    class="mt-0.5 text-xs text-gray-500 dark:text-gray-400"
                  >
                    {{ t('admin.teams.applications.expectedMembers', { count: item.expected_members }) }}
                  </div>
                </td>
                <td class="px-4 py-3 text-sm text-gray-700 dark:text-gray-300">
                  <div>{{ resolveApplicantDisplay(item) }}</div>
                  <div class="text-xs text-gray-500 dark:text-gray-400">
                    UID: {{ item.user_id }}
                  </div>
                </td>
                <td class="max-w-xs px-4 py-3 text-sm text-gray-600 dark:text-gray-300">
                  <div class="line-clamp-2" :title="item.reason || item.note || ''">
                    {{ item.reason || item.note || '-' }}
                  </div>
                  <div
                    v-if="item.reject_reason"
                    class="mt-1 text-xs text-red-600 dark:text-red-400"
                  >
                    {{ t('admin.teams.applications.rejectReasonPrefix') }}{{ item.reject_reason }}
                  </div>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-sm">
                  <span
                    class="inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium"
                    :class="applicationStatusClass(item.status)"
                  >
                    {{ applicationStatusLabel(item.status) }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-sm text-gray-500 dark:text-gray-400">
                  {{ formatDateTime(item.created_at) }}
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right text-sm">
                  <div v-if="item.status === 'pending'" class="inline-flex items-center gap-2">
                    <button
                      type="button"
                      class="btn btn-primary btn-sm"
                      :disabled="actionSubmitting"
                      @click="openApproveDialog(item)"
                    >
                      {{ t('admin.teams.applications.approve') }}
                    </button>
                    <button
                      type="button"
                      class="btn btn-danger btn-sm"
                      :disabled="actionSubmitting"
                      @click="openRejectDialog(item)"
                    >
                      {{ t('admin.teams.applications.reject') }}
                    </button>
                  </div>
                  <span v-else class="text-xs text-gray-400 dark:text-gray-500">
                    {{ item.reviewed_at ? formatDateTime(item.reviewed_at) : '-' }}
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <Pagination
          v-if="appPagination.total > 0"
          :total="appPagination.total"
          :page="appPagination.page"
          :page-size="appPagination.pageSize"
          @update:page="handleAppPageChange"
          @update:page-size="handleAppPageSizeChange"
        />
      </div>

      <!-- Tab 2: Teams List -->
      <div v-else class="card overflow-hidden">
        <div class="flex flex-wrap items-center gap-3 border-b border-gray-100 p-4 dark:border-dark-700">
          <div class="relative w-full sm:w-64">
            <Icon
              name="search"
              size="md"
              class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400"
            />
            <input
              v-model="teamFilters.search"
              type="text"
              class="input pl-10"
              :placeholder="t('admin.teams.list.searchPlaceholder')"
              @keyup.enter="handleTeamFilterChange"
            />
          </div>

          <div class="w-full sm:w-44">
            <Select
              v-model="teamFilters.status"
              :options="teamStatusOptions"
              @change="handleTeamFilterChange"
            />
          </div>

          <button type="button" class="btn btn-secondary" @click="handleTeamFilterChange">
            {{ t('common.search') }}
          </button>
        </div>

        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 dark:divide-dark-700">
            <thead class="bg-gray-50 dark:bg-dark-900/50">
              <tr>
                <th class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  ID
                </th>
                <th class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  {{ t('admin.teams.list.columns.name') }}
                </th>
                <th class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  {{ t('admin.teams.list.columns.owner') }}
                </th>
                <th class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  {{ t('admin.teams.list.columns.members') }}
                </th>
                <th class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  {{ t('admin.teams.list.columns.status') }}
                </th>
                <th class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  {{ t('admin.teams.list.columns.createdAt') }}
                </th>
                <th class="px-4 py-3 text-right text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">
                  {{ t('common.actions') }}
                </th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-200 bg-white dark:divide-dark-700 dark:bg-dark-800">
              <tr v-if="teamsLoading">
                <td colspan="7" class="px-4 py-10 text-center text-sm text-gray-500 dark:text-gray-400">
                  {{ t('common.loading') }}
                </td>
              </tr>
              <tr v-else-if="teams.length === 0">
                <td colspan="7" class="px-4 py-10 text-center text-sm text-gray-500 dark:text-gray-400">
                  {{ t('admin.teams.list.empty') }}
                </td>
              </tr>
              <tr
                v-for="team in teams"
                v-else
                :key="team.id"
                class="hover:bg-gray-50/70 dark:hover:bg-dark-700/40"
              >
                <td class="whitespace-nowrap px-4 py-3 text-sm font-mono text-gray-600 dark:text-gray-300">
                  #{{ team.id }}
                </td>
                <td class="px-4 py-3 text-sm font-medium text-gray-900 dark:text-white">
                  {{ team.name }}
                </td>
                <td class="px-4 py-3 text-sm text-gray-700 dark:text-gray-300">
                  <div>{{ resolveOwnerDisplay(team) }}</div>
                  <div class="text-xs text-gray-500 dark:text-gray-400">
                    UID: {{ team.owner_user_id }}
                  </div>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-sm text-gray-700 dark:text-gray-300">
                  <span class="font-medium">{{ resolveMemberCount(team) }}</span>
                  <span class="mx-1 text-gray-400">/</span>
                  <span>{{ team.max_members }}</span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-sm">
                  <span
                    class="inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium"
                    :class="teamStatusClass(team.status)"
                  >
                    {{ teamStatusLabel(team.status) }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-sm text-gray-500 dark:text-gray-400">
                  {{ formatDateTime(team.created_at) }}
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right text-sm">
                  <div class="inline-flex items-center gap-2">
                    <button
                      type="button"
                      class="btn btn-secondary btn-sm"
                      @click="openEditTeamDialog(team)"
                    >
                      {{ t('admin.teams.list.editQuota') }}
                    </button>
                    <button
                      type="button"
                      :class="[
                        'btn btn-sm',
                        isTeamActive(team.status) ? 'btn-danger' : 'btn-primary'
                      ]"
                      :disabled="actionSubmitting"
                      @click="openToggleTeamStatusDialog(team)"
                    >
                      {{
                        isTeamActive(team.status)
                          ? t('admin.teams.list.suspend')
                          : t('admin.teams.list.activate')
                      }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <Pagination
          v-if="teamPagination.total > 0"
          :total="teamPagination.total"
          :page="teamPagination.page"
          :page-size="teamPagination.pageSize"
          @update:page="handleTeamPageChange"
          @update:page-size="handleTeamPageSizeChange"
        />
      </div>
    </div>

    <!-- Approve Application Dialog -->
    <BaseDialog
      :show="showApproveDialog"
      :title="t('admin.teams.dialogs.approveTitle')"
      width="narrow"
      @close="showApproveDialog = false"
    >
      <div v-if="selectedApplication" class="space-y-4">
        <p class="text-sm text-gray-600 dark:text-gray-300">
          {{
            t('admin.teams.dialogs.approveMessage', {
              name: selectedApplication.team_name || selectedApplication.organization_name || `#${selectedApplication.id}`
            })
          }}
        </p>
        <div>
          <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.teams.dialogs.initialMaxMembers') }}
          </label>
          <input
            v-model.number="approveMaxMembers"
            type="number"
            min="1"
            max="10000"
            step="1"
            class="input"
            :placeholder="t('admin.teams.dialogs.initialMaxMembersPlaceholder')"
          />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.teams.dialogs.initialMaxMembersHint') }}
          </p>
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button
            type="button"
            class="btn btn-secondary"
            :disabled="actionSubmitting"
            @click="showApproveDialog = false"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-primary"
            :disabled="actionSubmitting"
            @click="confirmApproveApplication"
          >
            {{ actionSubmitting ? t('common.saving') : t('admin.teams.applications.approve') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Reject Application Dialog -->
    <BaseDialog
      :show="showRejectDialog"
      :title="t('admin.teams.dialogs.rejectTitle')"
      width="narrow"
      @close="showRejectDialog = false"
    >
      <div v-if="selectedApplication" class="space-y-4">
        <p class="text-sm text-gray-600 dark:text-gray-300">
          {{
            t('admin.teams.dialogs.rejectMessage', {
              name: selectedApplication.team_name || selectedApplication.organization_name || `#${selectedApplication.id}`
            })
          }}
        </p>
        <div>
          <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.teams.dialogs.rejectReasonLabel') }}
          </label>
          <textarea
            v-model="rejectReason"
            rows="3"
            class="input"
            :placeholder="t('admin.teams.dialogs.rejectReasonPlaceholder')"
          ></textarea>
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button
            type="button"
            class="btn btn-secondary"
            :disabled="actionSubmitting"
            @click="showRejectDialog = false"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-danger"
            :disabled="actionSubmitting || !rejectReason.trim()"
            @click="confirmRejectApplication"
          >
            {{ actionSubmitting ? t('common.saving') : t('admin.teams.applications.reject') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Edit Team Quota Dialog -->
    <BaseDialog
      :show="showEditTeamDialog"
      :title="t('admin.teams.dialogs.editTeamTitle')"
      width="narrow"
      @close="showEditTeamDialog = false"
    >
      <div v-if="selectedTeam" class="space-y-4">
        <div>
          <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.teams.list.columns.name') }}
          </label>
          <input
            v-model="editTeamForm.name"
            type="text"
            class="input"
          />
        </div>
        <div>
          <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.teams.dialogs.maxMembersLabel') }}
          </label>
          <input
            v-model.number="editTeamForm.max_members"
            type="number"
            min="1"
            max="10000"
            step="1"
            class="input"
          />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{
              t('admin.teams.dialogs.currentMembersHint', {
                count: resolveMemberCount(selectedTeam)
              })
            }}
          </p>
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button
            type="button"
            class="btn btn-secondary"
            :disabled="actionSubmitting"
            @click="showEditTeamDialog = false"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-primary"
            :disabled="actionSubmitting || !editTeamForm.max_members || editTeamForm.max_members < 1"
            @click="confirmEditTeam"
          >
            {{ actionSubmitting ? t('common.saving') : t('common.save') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Toggle Team Status Confirmation -->
    <ConfirmDialog
      :show="showToggleStatusDialog"
      :title="
        selectedTeam && isTeamActive(selectedTeam.status)
          ? t('admin.teams.dialogs.suspendTitle')
          : t('admin.teams.dialogs.activateTitle')
      "
      :message="
        selectedTeam
          ? isTeamActive(selectedTeam.status)
            ? t('admin.teams.dialogs.suspendMessage', { name: selectedTeam.name })
            : t('admin.teams.dialogs.activateMessage', { name: selectedTeam.name })
          : ''
      "
      :confirm-text="
        selectedTeam && isTeamActive(selectedTeam.status)
          ? t('admin.teams.list.suspend')
          : t('admin.teams.list.activate')
      "
      :danger="Boolean(selectedTeam && isTeamActive(selectedTeam.status))"
      @confirm="confirmToggleTeamStatus"
      @cancel="showToggleStatusDialog = false"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores'
import { adminAPI } from '@/api/admin'
import type { AdminTeamItem, TeamApplicationItem } from '@/api/admin/teams'

const { t } = useI18n()
const appStore = useAppStore()

type ActiveTab = 'applications' | 'teams'
const activeTab = ref<ActiveTab>('applications')

const applicationsLoading = ref(false)
const teamsLoading = ref(false)
const actionSubmitting = ref(false)

const applications = ref<TeamApplicationItem[]>([])
const teams = ref<AdminTeamItem[]>([])
const pendingApplicationsCount = ref(0)

const appFilters = reactive({
  status: 'pending',
  search: ''
})

const appPagination = reactive({
  page: 1,
  pageSize: 20,
  total: 0
})

const teamFilters = reactive({
  status: '',
  search: ''
})

const teamPagination = reactive({
  page: 1,
  pageSize: 20,
  total: 0
})

// Dialog state
const selectedApplication = ref<TeamApplicationItem | null>(null)
const showApproveDialog = ref(false)
const approveMaxMembers = ref<number | undefined>(undefined)

const showRejectDialog = ref(false)
const rejectReason = ref('')

const selectedTeam = ref<AdminTeamItem | null>(null)
const showEditTeamDialog = ref(false)
const editTeamForm = reactive({
  name: '',
  max_members: 20
})

const showToggleStatusDialog = ref(false)

const applicationStatusOptions = computed(() => [
  { value: '', label: t('admin.teams.applications.statusFilter.all') },
  { value: 'pending', label: t('admin.teams.applications.statusFilter.pending') },
  { value: 'approved', label: t('admin.teams.applications.statusFilter.approved') },
  { value: 'rejected', label: t('admin.teams.applications.statusFilter.rejected') }
])

const teamStatusOptions = computed(() => [
  { value: '', label: t('admin.teams.list.statusFilter.all') },
  { value: 'active', label: t('admin.teams.list.statusFilter.active') },
  { value: 'suspended', label: t('admin.teams.list.statusFilter.suspended') }
])

function resolveApplicantDisplay(item: TeamApplicationItem): string {
  return (
    item.user_email ||
    item.applicant?.email ||
    item.username ||
    item.applicant?.username ||
    `#${item.user_id}`
  )
}

function resolveOwnerDisplay(team: AdminTeamItem): string {
  return (
    team.owner_email ||
    team.owner?.email ||
    team.owner_username ||
    team.owner?.username ||
    `#${team.owner_user_id}`
  )
}

function resolveMemberCount(team: AdminTeamItem): number {
  return team.active_member_count ?? team.member_count ?? 0
}

function isTeamActive(status: string): boolean {
  return status.toLowerCase() === 'active'
}

function applicationStatusLabel(status: string): string {
  const normalized = status.toLowerCase()
  if (normalized === 'pending') return t('admin.teams.applications.statusFilter.pending')
  if (normalized === 'approved') return t('admin.teams.applications.statusFilter.approved')
  if (normalized === 'rejected') return t('admin.teams.applications.statusFilter.rejected')
  return status
}

function applicationStatusClass(status: string): string {
  const normalized = status.toLowerCase()
  if (normalized === 'pending') {
    return 'bg-amber-100 text-amber-800 dark:bg-amber-900/30 dark:text-amber-300'
  }
  if (normalized === 'approved') {
    return 'bg-green-100 text-green-800 dark:bg-green-900/30 dark:text-green-300'
  }
  if (normalized === 'rejected') {
    return 'bg-red-100 text-red-800 dark:bg-red-900/30 dark:text-red-300'
  }
  return 'bg-gray-100 text-gray-800 dark:bg-dark-700 dark:text-gray-300'
}

function teamStatusLabel(status: string): string {
  return isTeamActive(status)
    ? t('admin.teams.list.statusFilter.active')
    : t('admin.teams.list.statusFilter.suspended')
}

function teamStatusClass(status: string): string {
  return isTeamActive(status)
    ? 'bg-green-100 text-green-800 dark:bg-green-900/30 dark:text-green-300'
    : 'bg-red-100 text-red-800 dark:bg-red-900/30 dark:text-red-300'
}

function formatDateTime(value?: string | null): string {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString()
}

function extractErrorMessage(error: unknown, fallback: string): string {
  const err = error as { response?: { data?: { message?: string; detail?: string } }; message?: string }
  return err?.response?.data?.message || err?.response?.data?.detail || err?.message || fallback
}

async function loadApplications(): Promise<void> {
  applicationsLoading.value = true
  try {
    const res = await adminAPI.teams.listTeamApplications({
      page: appPagination.page,
      page_size: appPagination.pageSize,
      status: appFilters.status || undefined,
      search: appFilters.search || undefined
    })
    applications.value = res.items
    appPagination.total = res.total
    if (appFilters.status === 'pending' && !appFilters.search.trim()) {
      pendingApplicationsCount.value = res.total
    }
  } catch (error) {
    appStore.showError(extractErrorMessage(error, t('admin.teams.messages.loadApplicationsFailed')))
  } finally {
    applicationsLoading.value = false
  }
}

async function loadTeams(): Promise<void> {
  teamsLoading.value = true
  try {
    const res = await adminAPI.teams.listTeams({
      page: teamPagination.page,
      page_size: teamPagination.pageSize,
      status: teamFilters.status || undefined,
      search: teamFilters.search || undefined
    })
    teams.value = res.items
    teamPagination.total = res.total
  } catch (error) {
    appStore.showError(extractErrorMessage(error, t('admin.teams.messages.loadTeamsFailed')))
  } finally {
    teamsLoading.value = false
  }
}

function switchTab(tab: ActiveTab): void {
  activeTab.value = tab
  if (tab === 'applications') {
    void loadApplications()
  } else {
    void loadTeams()
  }
}

function refreshActiveTab(): void {
  if (activeTab.value === 'applications') {
    void loadApplications()
  } else {
    void loadTeams()
  }
}

function handleAppFilterChange(): void {
  appPagination.page = 1
  void loadApplications()
}

function handleAppPageChange(page: number): void {
  appPagination.page = page
  void loadApplications()
}

function handleAppPageSizeChange(pageSize: number): void {
  appPagination.pageSize = pageSize
  appPagination.page = 1
  void loadApplications()
}

function handleTeamFilterChange(): void {
  teamPagination.page = 1
  void loadTeams()
}

function handleTeamPageChange(page: number): void {
  teamPagination.page = page
  void loadTeams()
}

function handleTeamPageSizeChange(pageSize: number): void {
  teamPagination.pageSize = pageSize
  teamPagination.page = 1
  void loadTeams()
}

function openApproveDialog(item: TeamApplicationItem): void {
  selectedApplication.value = item
  approveMaxMembers.value = item.expected_members && item.expected_members > 0 ? item.expected_members : undefined
  showApproveDialog.value = true
}

async function confirmApproveApplication(): Promise<void> {
  if (!selectedApplication.value) return
  actionSubmitting.value = true
  try {
    const payload =
      typeof approveMaxMembers.value === 'number' &&
      Number.isFinite(approveMaxMembers.value) &&
      approveMaxMembers.value >= 1
        ? { max_members: Math.floor(approveMaxMembers.value) }
        : undefined
    await adminAPI.teams.approveTeamApplication(selectedApplication.value.id, payload)
    showApproveDialog.value = false
    appStore.showSuccess(t('admin.teams.messages.approveSuccess'))
    await Promise.all([loadApplications(), loadTeams()])
  } catch (error) {
    appStore.showError(extractErrorMessage(error, t('admin.teams.messages.approveFailed')))
  } finally {
    actionSubmitting.value = false
  }
}

function openRejectDialog(item: TeamApplicationItem): void {
  selectedApplication.value = item
  rejectReason.value = ''
  showRejectDialog.value = true
}

async function confirmRejectApplication(): Promise<void> {
  if (!selectedApplication.value || !rejectReason.value.trim()) return
  actionSubmitting.value = true
  try {
    await adminAPI.teams.rejectTeamApplication(selectedApplication.value.id, rejectReason.value.trim())
    showRejectDialog.value = false
    appStore.showSuccess(t('admin.teams.messages.rejectSuccess'))
    await loadApplications()
  } catch (error) {
    appStore.showError(extractErrorMessage(error, t('admin.teams.messages.rejectFailed')))
  } finally {
    actionSubmitting.value = false
  }
}

function openEditTeamDialog(team: AdminTeamItem): void {
  selectedTeam.value = team
  editTeamForm.name = team.name
  editTeamForm.max_members = team.max_members || 20
  showEditTeamDialog.value = true
}

async function confirmEditTeam(): Promise<void> {
  if (!selectedTeam.value) return
  const nextMax = Math.max(1, Math.min(10000, Math.floor(Number(editTeamForm.max_members) || 1)))
  actionSubmitting.value = true
  try {
    await adminAPI.teams.updateTeam(selectedTeam.value.id, {
      name: editTeamForm.name.trim() || undefined,
      max_members: nextMax
    })
    showEditTeamDialog.value = false
    appStore.showSuccess(t('admin.teams.messages.updateSuccess'))
    await loadTeams()
  } catch (error) {
    appStore.showError(extractErrorMessage(error, t('admin.teams.messages.updateFailed')))
  } finally {
    actionSubmitting.value = false
  }
}

function openToggleTeamStatusDialog(team: AdminTeamItem): void {
  selectedTeam.value = team
  showToggleStatusDialog.value = true
}

async function confirmToggleTeamStatus(): Promise<void> {
  if (!selectedTeam.value) return
  const nextStatus = isTeamActive(selectedTeam.value.status) ? 'suspended' : 'active'
  actionSubmitting.value = true
  try {
    await adminAPI.teams.updateTeam(selectedTeam.value.id, { status: nextStatus })
    showToggleStatusDialog.value = false
    appStore.showSuccess(
      nextStatus === 'suspended'
        ? t('admin.teams.messages.suspendSuccess')
        : t('admin.teams.messages.activateSuccess')
    )
    await loadTeams()
  } catch (error) {
    appStore.showError(extractErrorMessage(error, t('admin.teams.messages.updateFailed')))
  } finally {
    actionSubmitting.value = false
  }
}

onMounted(() => {
  void loadApplications()
})
</script>
