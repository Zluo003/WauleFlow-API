<template>
  <AppLayout>
    <TablePageLayout>
      <template #filters>
        <div class="flex flex-wrap items-center gap-3">
          <!-- 状态分段筛选 -->
          <div
            class="inline-flex rounded-xl border border-gray-200/80 bg-gray-100/90 p-1 dark:border-dark-700 dark:bg-dark-900/60"
            role="tablist"
          >
            <button
              v-for="tab in statusTabs"
              :key="tab.value || 'all'"
              type="button"
              role="tab"
              :aria-selected="filters.status === tab.value"
              :data-test="`status-filter-${tab.value || 'all'}`"
              class="rounded-lg px-3 py-1.5 text-xs font-medium transition-all"
              :class="
                filters.status === tab.value
                  ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-400'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
              "
              @click="selectStatus(tab.value)"
            >
              {{ tab.label }}
            </button>
          </div>

          <!-- 关键词搜索（用户邮箱、昵称、支付宝账号、实名姓名） -->
          <div class="relative w-full md:w-80">
            <Icon name="search" size="md" class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" />
            <input
              v-model="filters.search"
              type="text"
              class="input pl-10"
              data-test="withdrawals-search-input"
              :placeholder="t('admin.affiliates.withdrawRequests.searchPlaceholder')"
              @input="debounceLoad"
              @keyup.enter="reloadFromFirstPage"
            />
          </div>

          <!-- 申请日期范围 -->
          <input
            v-model="filters.start_at"
            type="date"
            class="input w-full sm:w-44"
            :title="t('admin.affiliates.records.startAt')"
            @change="reloadFromFirstPage"
          />
          <input
            v-model="filters.end_at"
            type="date"
            class="input w-full sm:w-44"
            :title="t('admin.affiliates.records.endAt')"
            @change="reloadFromFirstPage"
          />

          <button
            type="button"
            class="btn btn-secondary px-2 md:px-3"
            data-test="withdrawals-refresh-btn"
            :disabled="loading"
            :title="t('common.refresh')"
            @click="loadRequests"
          >
            <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
          </button>
        </div>
      </template>

      <template #table>
        <DataTable :columns="columns" :data="requests" :loading="loading" row-key="id">
          <template #empty>
            <div class="flex flex-col items-center py-6">
              <Icon name="inbox" size="xl" class="mb-3 h-10 w-10 text-gray-400 dark:text-dark-500" />
              <p class="text-sm font-medium text-gray-900 dark:text-gray-100">
                {{ t('admin.affiliates.withdrawRequests.emptyTitle') }}
              </p>
              <p class="mt-1 text-xs text-gray-500 dark:text-dark-400">
                {{ t('admin.affiliates.withdrawRequests.emptyDescription') }}
              </p>
            </div>
          </template>

          <template #cell-id="{ row }">
            <span class="font-mono text-sm font-medium text-gray-900 dark:text-white">
              #{{ row.id }}
            </span>
          </template>

          <template #cell-user="{ row }">
            <div class="space-y-0.5">
              <div class="font-mono text-xs text-gray-500 dark:text-dark-400">#{{ row.user_id }}</div>
              <div class="max-w-52 truncate text-sm font-medium text-gray-900 dark:text-white">
                {{ row.user_email || '-' }}
              </div>
              <div class="max-w-52 truncate text-xs text-gray-500 dark:text-dark-400">
                {{ row.username || '-' }}
              </div>
            </div>
          </template>

          <template #cell-amount="{ row }">
            <span class="font-mono text-sm font-semibold text-emerald-600 dark:text-emerald-400">
              {{ formatCny(row.amount) }}
            </span>
          </template>

          <template #cell-alipay_account="{ row }">
            <div class="inline-flex max-w-56 items-center gap-1.5">
              <span class="truncate font-mono text-sm text-gray-900 dark:text-white" :title="row.alipay_account">
                {{ row.alipay_account || '-' }}
              </span>
              <button
                v-if="row.alipay_account"
                type="button"
                class="shrink-0 rounded-md p-1 text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-700 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                :data-test="`copy-alipay-account-${row.id}`"
                :title="t('admin.affiliates.withdrawRequests.copyAlipayAccount')"
                :aria-label="t('admin.affiliates.withdrawRequests.copyAlipayAccount')"
                @click="copyAlipayAccount(row.alipay_account)"
              >
                <Icon name="copy" size="xs" />
              </button>
            </div>
          </template>

          <template #cell-alipay_real_name="{ row }">
            <div class="inline-flex max-w-44 items-center gap-1.5">
              <span class="truncate text-sm text-gray-900 dark:text-white" :title="row.alipay_real_name">
                {{ row.alipay_real_name || '-' }}
              </span>
              <button
                v-if="row.alipay_real_name"
                type="button"
                class="shrink-0 rounded-md p-1 text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-700 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                :data-test="`copy-alipay-real-name-${row.id}`"
                :title="t('admin.affiliates.withdrawRequests.copyAlipayRealName')"
                :aria-label="t('admin.affiliates.withdrawRequests.copyAlipayRealName')"
                @click="copyAlipayRealName(row.alipay_real_name)"
              >
                <Icon name="copy" size="xs" />
              </button>
            </div>
          </template>

          <template #cell-status="{ row }">
            <span
              class="inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium whitespace-nowrap"
              :class="statusBadgeClass(row.status)"
              :data-test="`status-badge-${row.id}`"
            >
              {{ statusLabel(row.status) }}
            </span>
          </template>

          <template #cell-admin_note="{ row }">
            <div class="max-w-56 space-y-0.5">
              <div
                v-if="row.admin_note"
                class="break-words text-sm text-gray-700 dark:text-gray-200"
                :title="row.admin_note"
              >
                {{ row.admin_note }}
              </div>
              <span v-else class="text-sm text-gray-400 dark:text-dark-500">-</span>
              <div
                v-if="row.processed_by_email"
                class="truncate text-xs text-gray-400 dark:text-dark-400"
                :title="row.processed_by_email"
              >
                {{ t('admin.affiliates.withdrawRequests.processedBy', { email: row.processed_by_email }) }}
              </div>
            </div>
          </template>

          <template #cell-timestamps="{ row }">
            <div class="space-y-0.5 whitespace-nowrap text-xs">
              <div class="text-gray-700 dark:text-gray-300">
                <span class="text-gray-400 dark:text-dark-400">{{ t('admin.affiliates.withdrawRequests.appliedAt') }}：</span>
                <span>{{ formatDateTime(row.created_at) }}</span>
              </div>
              <div class="text-gray-500 dark:text-dark-400">
                <span class="text-gray-400 dark:text-dark-500">{{ t('admin.affiliates.withdrawRequests.processedAt') }}：</span>
                <span>{{ formatDateTime(row.processed_at) }}</span>
              </div>
            </div>
          </template>

          <template #cell-actions="{ row }">
            <div v-if="row.status === 'pending'" class="inline-flex items-center gap-2 whitespace-nowrap">
              <button
                type="button"
                class="btn btn-primary btn-sm"
                :data-test="`mark-paid-btn-${row.id}`"
                @click="openMarkPaidDialog(row)"
              >
                {{ t('admin.affiliates.withdrawRequests.actions.markPaid') }}
              </button>
              <button
                type="button"
                class="inline-flex items-center rounded-lg border border-rose-200 bg-rose-50 px-2.5 py-1 text-xs font-medium text-rose-700 transition-colors hover:bg-rose-100 dark:border-rose-800/60 dark:bg-rose-900/20 dark:text-rose-300 dark:hover:bg-rose-900/40"
                :data-test="`reject-btn-${row.id}`"
                @click="openRejectDialog(row)"
              >
                {{ t('admin.affiliates.withdrawRequests.actions.reject') }}
              </button>
            </div>
            <span v-else class="text-xs text-gray-400 dark:text-dark-500">
              {{ t('admin.affiliates.withdrawRequests.processedText') }}
            </span>
          </template>
        </DataTable>
      </template>

      <template #pagination>
        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          @update:page="handlePageChange"
          @update:pageSize="handlePageSizeChange"
        />
      </template>
    </TablePageLayout>

    <!-- 标记已转账确认弹窗 -->
    <BaseDialog
      :show="markPaidDialogOpen"
      :title="t('admin.affiliates.withdrawRequests.markPaidDialog.title')"
      width="normal"
      @close="closeMarkPaidDialog"
    >
      <div v-if="activeRequest" class="space-y-4">
        <p class="text-sm leading-relaxed text-gray-600 dark:text-gray-300">
          {{ t('admin.affiliates.withdrawRequests.markPaidDialog.confirmHint') }}
        </p>

        <div class="space-y-2.5 rounded-xl border border-gray-200 bg-gray-50 p-4 text-sm dark:border-dark-700 dark:bg-dark-800/80">
          <div class="flex items-center justify-between gap-2">
            <span class="text-gray-500 dark:text-dark-400">{{ t('admin.affiliates.withdrawRequests.columns.id') }}</span>
            <span class="font-mono font-medium text-gray-900 dark:text-white">#{{ activeRequest.id }}</span>
          </div>
          <div class="flex items-center justify-between gap-2">
            <span class="text-gray-500 dark:text-dark-400">{{ t('admin.affiliates.withdrawRequests.columns.user') }}</span>
            <span class="truncate text-right font-medium text-gray-900 dark:text-white">
              {{ activeRequest.user_email || activeRequest.username || `#${activeRequest.user_id}` }}
            </span>
          </div>
          <div class="flex items-center justify-between gap-2">
            <span class="text-gray-500 dark:text-dark-400">{{ t('admin.affiliates.withdrawRequests.columns.amount') }}</span>
            <span class="font-mono text-base font-bold text-emerald-600 dark:text-emerald-400">
              {{ formatCny(activeRequest.amount) }}
            </span>
          </div>
          <div class="flex items-center justify-between gap-2">
            <span class="text-gray-500 dark:text-dark-400">{{ t('admin.affiliates.withdrawRequests.columns.alipayAccount') }}</span>
            <div class="inline-flex items-center gap-1.5">
              <span class="font-mono font-medium text-gray-900 dark:text-white">{{ activeRequest.alipay_account }}</span>
              <button
                type="button"
                class="rounded p-1 text-gray-400 hover:bg-gray-200/70 hover:text-gray-700 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                :title="t('admin.affiliates.withdrawRequests.copyAlipayAccount')"
                @click="copyAlipayAccount(activeRequest.alipay_account)"
              >
                <Icon name="copy" size="xs" />
              </button>
            </div>
          </div>
          <div class="flex items-center justify-between gap-2">
            <span class="text-gray-500 dark:text-dark-400">{{ t('admin.affiliates.withdrawRequests.columns.alipayRealName') }}</span>
            <div class="inline-flex items-center gap-1.5">
              <span class="font-medium text-gray-900 dark:text-white">{{ activeRequest.alipay_real_name }}</span>
              <button
                type="button"
                class="rounded p-1 text-gray-400 hover:bg-gray-200/70 hover:text-gray-700 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                :title="t('admin.affiliates.withdrawRequests.copyAlipayRealName')"
                @click="copyAlipayRealName(activeRequest.alipay_real_name)"
              >
                <Icon name="copy" size="xs" />
              </button>
            </div>
          </div>
        </div>

        <div>
          <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300" for="mark-paid-note">
            {{ t('admin.affiliates.withdrawRequests.markPaidDialog.noteLabel') }}
          </label>
          <textarea
            id="mark-paid-note"
            v-model="markPaidNote"
            rows="3"
            maxlength="500"
            class="input text-sm"
            data-test="mark-paid-note-input"
            :placeholder="t('admin.affiliates.withdrawRequests.markPaidDialog.notePlaceholder')"
          />
        </div>
      </div>

      <template #footer>
        <div class="flex items-center justify-end gap-2.5">
          <button type="button" class="btn btn-secondary" :disabled="submitting" @click="closeMarkPaidDialog">
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-primary"
            data-test="confirm-mark-paid-btn"
            :disabled="submitting"
            @click="submitMarkPaid"
          >
            {{
              submitting
                ? t('admin.affiliates.withdrawRequests.markPaidDialog.submitting')
                : t('admin.affiliates.withdrawRequests.markPaidDialog.submit')
            }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- 驳回申请确认弹窗 -->
    <BaseDialog
      :show="rejectDialogOpen"
      :title="t('admin.affiliates.withdrawRequests.rejectDialog.title')"
      width="normal"
      @close="closeRejectDialog"
    >
      <div v-if="activeRequest" class="space-y-4">
        <div class="rounded-xl border border-amber-200 bg-amber-50/80 px-3.5 py-3 text-xs leading-relaxed text-amber-800 dark:border-amber-800/60 dark:bg-amber-950/30 dark:text-amber-200">
          {{
            t('admin.affiliates.withdrawRequests.rejectDialog.refundNotice', {
              amount: formatCny(activeRequest.amount)
            })
          }}
        </div>

        <div class="space-y-2 rounded-xl border border-gray-200 bg-gray-50 p-3.5 text-sm dark:border-dark-700 dark:bg-dark-800/80">
          <div class="flex items-center justify-between gap-2">
            <span class="text-gray-500 dark:text-dark-400">{{ t('admin.affiliates.withdrawRequests.columns.id') }}</span>
            <span class="font-mono font-medium text-gray-900 dark:text-white">#{{ activeRequest.id }}</span>
          </div>
          <div class="flex items-center justify-between gap-2">
            <span class="text-gray-500 dark:text-dark-400">{{ t('admin.affiliates.withdrawRequests.columns.user') }}</span>
            <span class="truncate text-right font-medium text-gray-900 dark:text-white">
              {{ activeRequest.user_email || activeRequest.username || `#${activeRequest.user_id}` }}
            </span>
          </div>
          <div class="flex items-center justify-between gap-2">
            <span class="text-gray-500 dark:text-dark-400">{{ t('admin.affiliates.withdrawRequests.columns.alipayAccount') }}</span>
            <span class="font-mono text-gray-900 dark:text-white">
              {{ activeRequest.alipay_account }}（{{ activeRequest.alipay_real_name }}）
            </span>
          </div>
        </div>

        <div>
          <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300" for="reject-reason-input">
            {{ t('admin.affiliates.withdrawRequests.rejectDialog.reasonLabel') }}
            <span class="text-red-500">*</span>
          </label>
          <textarea
            id="reject-reason-input"
            v-model="rejectReason"
            rows="3"
            maxlength="500"
            class="input text-sm"
            data-test="reject-reason-input"
            :placeholder="t('admin.affiliates.withdrawRequests.rejectDialog.reasonPlaceholder')"
            @input="rejectReasonError = ''"
          />
          <p v-if="rejectReasonError" class="mt-1 text-xs text-rose-600 dark:text-rose-400" data-test="reject-reason-error">
            {{ rejectReasonError }}
          </p>
        </div>
      </div>

      <template #footer>
        <div class="flex items-center justify-end gap-2.5">
          <button type="button" class="btn btn-secondary" :disabled="submitting" @click="closeRejectDialog">
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-danger"
            data-test="confirm-reject-btn"
            :disabled="submitting"
            @click="submitReject"
          >
            {{
              submitting
                ? t('admin.affiliates.withdrawRequests.rejectDialog.submitting')
                : t('admin.affiliates.withdrawRequests.rejectDialog.submit')
            }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Column } from '@/components/common/types'
import { useAppStore } from '@/stores/app'
import { useClipboard } from '@/composables/useClipboard'
import {
  affiliatesAPI,
  type AffiliateWithdrawRequestRecord,
  type AffiliateWithdrawRequestStatus
} from '@/api/admin/affiliates'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatDateTime as formatDisplayDateTime } from '@/utils/format'

type StatusFilter = '' | AffiliateWithdrawRequestStatus

const { t } = useI18n()
const appStore = useAppStore()
const { copyToClipboard } = useClipboard()

const loading = ref(false)
const submitting = ref(false)
const requests = ref<AffiliateWithdrawRequestRecord[]>([])
const filters = reactive<{
  status: StatusFilter
  search: string
  start_at: string
  end_at: string
}>({
  status: '',
  search: '',
  start_at: '',
  end_at: ''
})
const pagination = reactive({
  page: 1,
  page_size: 20,
  total: 0
})

const activeRequest = ref<AffiliateWithdrawRequestRecord | null>(null)
const markPaidDialogOpen = ref(false)
const markPaidNote = ref('')
const rejectDialogOpen = ref(false)
const rejectReason = ref('')
const rejectReasonError = ref('')

let debounceTimer: ReturnType<typeof setTimeout> | null = null
let requestVersion = 0

const statusTabs = computed<Array<{ value: StatusFilter; label: string }>>(() => [
  { value: '', label: t('admin.affiliates.withdrawRequests.statuses.all') },
  { value: 'pending', label: t('admin.affiliates.withdrawRequests.statuses.pending') },
  { value: 'paid', label: t('admin.affiliates.withdrawRequests.statuses.paid') },
  { value: 'rejected', label: t('admin.affiliates.withdrawRequests.statuses.rejected') }
])

const columns = computed<Column[]>(() => [
  { key: 'id', label: t('admin.affiliates.withdrawRequests.columns.id') },
  { key: 'user', label: t('admin.affiliates.withdrawRequests.columns.user') },
  { key: 'amount', label: t('admin.affiliates.withdrawRequests.columns.amount') },
  { key: 'alipay_account', label: t('admin.affiliates.withdrawRequests.columns.alipayAccount') },
  { key: 'alipay_real_name', label: t('admin.affiliates.withdrawRequests.columns.alipayRealName') },
  { key: 'status', label: t('admin.affiliates.withdrawRequests.columns.status') },
  { key: 'admin_note', label: t('admin.affiliates.withdrawRequests.columns.note') },
  { key: 'timestamps', label: t('admin.affiliates.withdrawRequests.columns.timestamps') },
  { key: 'actions', label: t('admin.affiliates.withdrawRequests.columns.actions') }
])

function userTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone
  } catch {
    return 'UTC'
  }
}

function formatCny(value: number | null | undefined): string {
  const amount = Number(value || 0)
  return `¥${Number.isFinite(amount) ? amount.toFixed(2) : '0.00'}`
}

function formatDateTime(value: string | null | undefined): string {
  return value ? formatDisplayDateTime(value) : '-'
}

function statusLabel(status: AffiliateWithdrawRequestStatus | string): string {
  if (status === 'pending') return t('admin.affiliates.withdrawRequests.statuses.pending')
  if (status === 'paid') return t('admin.affiliates.withdrawRequests.statuses.paid')
  if (status === 'rejected') return t('admin.affiliates.withdrawRequests.statuses.rejected')
  return status
}

function statusBadgeClass(status: AffiliateWithdrawRequestStatus | string): string {
  if (status === 'pending') {
    return 'bg-amber-50 text-amber-700 ring-1 ring-inset ring-amber-200 dark:bg-amber-900/30 dark:text-amber-300 dark:ring-amber-800/60'
  }
  if (status === 'paid') {
    return 'bg-emerald-50 text-emerald-700 ring-1 ring-inset ring-emerald-200 dark:bg-emerald-900/30 dark:text-emerald-300 dark:ring-emerald-800/60'
  }
  if (status === 'rejected') {
    return 'bg-rose-50 text-rose-700 ring-1 ring-inset ring-rose-200 dark:bg-rose-900/30 dark:text-rose-300 dark:ring-rose-800/60'
  }
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
}

async function loadRequests() {
  const version = ++requestVersion
  loading.value = true
  try {
    const res = await affiliatesAPI.listWithdrawRequests({
      page: pagination.page,
      page_size: pagination.page_size,
      status: filters.status,
      search: filters.search.trim() || undefined,
      start_at: filters.start_at || undefined,
      end_at: filters.end_at || undefined,
      timezone: userTimezone()
    })
    if (version !== requestVersion) return
    requests.value = Array.isArray(res?.items) ? res.items : []
    pagination.total = typeof res?.total === 'number' ? res.total : 0
  } catch (error) {
    if (version !== requestVersion) return
    appStore.showError(
      extractI18nErrorMessage(error, t, 'admin.affiliates.errors', t('admin.affiliates.errors.loadFailed'))
    )
  } finally {
    if (version === requestVersion) {
      loading.value = false
    }
  }
}

function selectStatus(status: StatusFilter) {
  if (filters.status === status) return
  filters.status = status
  reloadFromFirstPage()
}

function debounceLoad() {
  if (debounceTimer) clearTimeout(debounceTimer)
  debounceTimer = setTimeout(() => reloadFromFirstPage(), 300)
}

function reloadFromFirstPage() {
  pagination.page = 1
  void loadRequests()
}

function handlePageChange(page: number) {
  pagination.page = page
  void loadRequests()
}

function handlePageSizeChange(size: number) {
  pagination.page_size = size
  pagination.page = 1
  void loadRequests()
}

function copyAlipayAccount(account: string) {
  void copyToClipboard(account, t('admin.affiliates.withdrawRequests.copiedAlipayAccount'))
}

function copyAlipayRealName(realName: string) {
  void copyToClipboard(realName, t('admin.affiliates.withdrawRequests.copiedAlipayRealName'))
}

function openMarkPaidDialog(row: AffiliateWithdrawRequestRecord) {
  activeRequest.value = row
  markPaidNote.value = ''
  markPaidDialogOpen.value = true
}

function closeMarkPaidDialog() {
  if (submitting.value) return
  markPaidDialogOpen.value = false
  activeRequest.value = null
  markPaidNote.value = ''
}

async function submitMarkPaid() {
  if (!activeRequest.value || submitting.value) return
  const target = activeRequest.value
  submitting.value = true
  try {
    await affiliatesAPI.markWithdrawRequestPaid(target.id, {
      admin_note: markPaidNote.value.trim()
    })
    appStore.showSuccess(
      t('admin.affiliates.withdrawRequests.markPaidDialog.success', { id: target.id })
    )
    markPaidDialogOpen.value = false
    activeRequest.value = null
    markPaidNote.value = ''
    await loadRequests()
  } catch (error) {
    appStore.showError(extractI18nErrorMessage(error, t, 'admin.affiliates.errors', t('common.error')))
  } finally {
    submitting.value = false
  }
}

function openRejectDialog(row: AffiliateWithdrawRequestRecord) {
  activeRequest.value = row
  rejectReason.value = ''
  rejectReasonError.value = ''
  rejectDialogOpen.value = true
}

function closeRejectDialog() {
  if (submitting.value) return
  rejectDialogOpen.value = false
  activeRequest.value = null
  rejectReason.value = ''
  rejectReasonError.value = ''
}

async function submitReject() {
  if (!activeRequest.value || submitting.value) return
  const reason = rejectReason.value.trim()
  if (!reason) {
    rejectReasonError.value = t('admin.affiliates.withdrawRequests.rejectDialog.reasonRequired')
    return
  }

  const target = activeRequest.value
  submitting.value = true
  try {
    await affiliatesAPI.rejectWithdrawRequest(target.id, {
      admin_note: reason
    })
    appStore.showSuccess(
      t('admin.affiliates.withdrawRequests.rejectDialog.success', { id: target.id })
    )
    rejectDialogOpen.value = false
    activeRequest.value = null
    rejectReason.value = ''
    rejectReasonError.value = ''
    await loadRequests()
  } catch (error) {
    appStore.showError(extractI18nErrorMessage(error, t, 'admin.affiliates.errors', t('common.error')))
  } finally {
    submitting.value = false
  }
}

onMounted(() => {
  void loadRequests()
})

onBeforeUnmount(() => {
  if (debounceTimer) clearTimeout(debounceTimer)
})
</script>
