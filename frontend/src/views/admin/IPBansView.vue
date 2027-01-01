<template>
  <AppLayout>
    <TablePageLayout>
      <!-- Filters & Scope Notice -->
      <template #filters>
        <div class="space-y-4">
          <div
            class="flex items-start gap-2.5 rounded-xl border border-amber-200/80 bg-amber-50/70 px-4 py-3 text-xs leading-relaxed text-amber-900 dark:border-amber-800/50 dark:bg-amber-950/30 dark:text-amber-200"
          >
            <Icon name="infoCircle" size="sm" class="mt-0.5 shrink-0 text-amber-600 dark:text-amber-400" />
            <span>{{ t('admin.ipBans.scopeNotice') }}</span>
          </div>

          <div class="card p-4 sm:p-6">
            <div class="flex flex-wrap items-end justify-between gap-4">
              <div class="flex flex-1 flex-wrap items-end gap-4">
                <div class="w-full sm:w-auto sm:min-w-[280px]">
                  <label class="input-label">{{ t('admin.ipBans.filters.q') }}</label>
                  <div class="relative">
                    <Icon
                      name="search"
                      size="md"
                      class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400"
                    />
                    <input
                      v-model.trim="query"
                      type="text"
                      class="input pl-10"
                      :placeholder="t('admin.ipBans.filters.qPlaceholder')"
                      @keyup.enter="search"
                    />
                  </div>
                </div>
              </div>

              <div class="flex w-full flex-wrap items-center justify-end gap-3 sm:w-auto">
                <button type="button" class="btn btn-secondary" :disabled="loading" @click="search">
                  <Icon name="refresh" size="sm" class="mr-1.5" />
                  {{ t('common.refresh') }}
                </button>
                <button type="button" class="btn btn-danger" @click="openCreateDialog">
                  <Icon name="plus" size="sm" class="mr-1.5" />
                  {{ t('admin.ipBans.addBan') }}
                </button>
              </div>
            </div>
          </div>
        </div>
      </template>

      <!-- Table -->
      <template #table>
        <DataTable :columns="columns" :data="items" :loading="loading" row-key="id">
          <template #cell-ip_or_cidr="{ value }">
            <span class="whitespace-nowrap font-mono text-sm font-semibold text-gray-900 dark:text-white">
              {{ value }}
            </span>
          </template>

          <template #cell-status="{ row }">
            <div class="flex flex-col gap-1">
              <span :class="statusBadgeClass(row)">
                <span class="h-1.5 w-1.5 rounded-full" :class="statusDotClass(row)"></span>
                {{ statusLabel(row) }}
              </span>
              <span v-if="row.expires_at" class="text-xs text-gray-400">
                {{ t('admin.ipBans.status.expiresAt', { time: formatTime(row.expires_at) }) }}
              </span>
            </div>
          </template>

          <template #cell-reason="{ value }">
            <span class="block max-w-xs break-words text-sm text-gray-700 dark:text-gray-300">
              {{ value || '—' }}
            </span>
          </template>

          <template #cell-source="{ row }">
            <span
              class="inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium"
              :class="sourceBadgeClass(row)"
            >
              {{ sourceLabel(row) }}
            </span>
          </template>

          <template #cell-banned_by_email="{ value }">
            <span class="text-sm text-gray-600 dark:text-gray-300">{{ operatorLabel(value) }}</span>
          </template>

          <template #cell-created_at="{ value }">
            <span class="whitespace-nowrap text-sm text-gray-500 dark:text-gray-400">
              {{ formatTime(value) }}
            </span>
          </template>

          <template #cell-actions="{ row }">
            <button
              type="button"
              class="inline-flex items-center gap-1 font-medium text-emerald-600 transition-colors hover:text-emerald-700 dark:text-emerald-400 dark:hover:text-emerald-300"
              @click="openUnbanConfirm(row)"
            >
              <Icon name="checkCircle" size="sm" />
              {{ t('admin.ipBans.actions.unban') }}
            </button>
          </template>

          <template #empty>
            <div class="flex flex-col items-center py-8">
              <Icon name="xCircle" size="xl" class="mb-4 h-12 w-12 text-gray-300 dark:text-dark-600" />
              <p class="text-sm font-medium text-gray-500 dark:text-gray-400">{{ t('admin.ipBans.empty') }}</p>
            </div>
          </template>
        </DataTable>
      </template>

      <!-- Pagination -->
      <template #pagination>
        <Pagination
          v-if="total > 0"
          :total="total"
          :page="page"
          :page-size="pageSize"
          @update:page="onPageChange"
          @update:pageSize="onPageSizeChange"
        />
      </template>
    </TablePageLayout>

    <!-- Create IP Ban Dialog -->
    <BaseDialog
      :show="createVisible"
      :title="t('admin.ipBans.createDialog.title')"
      width="narrow"
      @close="closeCreateDialog"
    >
      <div class="space-y-4 py-2">
        <div>
          <label class="input-label">{{ t('admin.ipBans.createDialog.ipLabel') }}</label>
          <input
            v-model.trim="createForm.ip_or_cidr"
            type="text"
            class="input font-mono"
            :placeholder="t('admin.ipBans.createDialog.ipPlaceholder')"
            @keyup.enter="submitCreate"
          />
          <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.ipBans.createDialog.ipHint') }}
          </p>
        </div>

        <div>
          <label class="input-label">{{ t('admin.ipBans.createDialog.durationLabel') }}</label>
          <Select v-model="createForm.duration_seconds" :options="durationOptions" />
        </div>

        <div>
          <label class="input-label">{{ t('admin.ipBans.createDialog.reasonLabel') }}</label>
          <textarea
            v-model.trim="createForm.reason"
            rows="3"
            maxlength="500"
            class="input"
            :placeholder="t('admin.ipBans.createDialog.reasonPlaceholder')"
          />
        </div>
      </div>

      <template #footer>
        <button type="button" class="btn btn-secondary" :disabled="submitting" @click="closeCreateDialog">
          {{ t('common.cancel') }}
        </button>
        <button
          type="button"
          class="btn btn-danger"
          :disabled="submitting || !createForm.ip_or_cidr"
          @click="submitCreate"
        >
          {{ submitting ? t('admin.ipBans.createDialog.submitting') : t('admin.ipBans.createDialog.confirm') }}
        </button>
      </template>
    </BaseDialog>

    <!-- Unban Confirm Dialog -->
    <ConfirmDialog
      :show="unbanConfirmVisible"
      :title="t('admin.ipBans.unbanConfirm.title')"
      :message="t('admin.ipBans.unbanConfirm.message', { ip: pendingUnban?.ip_or_cidr || '' })"
      :confirm-text="t('admin.ipBans.unbanConfirm.confirm')"
      :cancel-text="t('common.cancel')"
      @confirm="confirmUnban"
      @cancel="cancelUnban"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI, type IPBanRecord } from '@/api/admin'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import type { Column } from '@/components/common/types'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores'

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const items = ref<IPBanRecord[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const query = ref('')

const columns = computed<Column[]>(() => [
  { key: 'ip_or_cidr', label: t('admin.ipBans.columns.ipOrCidr') },
  { key: 'status', label: t('admin.ipBans.columns.status') },
  { key: 'reason', label: t('admin.ipBans.columns.reason') },
  { key: 'source', label: t('admin.ipBans.columns.source') },
  { key: 'banned_by_email', label: t('admin.ipBans.columns.operator') },
  { key: 'created_at', label: t('admin.ipBans.columns.createdAt') },
  { key: 'actions', label: t('common.actions') }
])

const durationOptions = computed(() => [
  { value: 0, label: t('admin.ipBans.duration.permanent') },
  { value: 3600, label: t('admin.ipBans.duration.1h') },
  { value: 86400, label: t('admin.ipBans.duration.24h') },
  { value: 7 * 86400, label: t('admin.ipBans.duration.7d') },
  { value: 30 * 86400, label: t('admin.ipBans.duration.30d') }
])

async function fetchList() {
  loading.value = true
  try {
    const res = await adminAPI.ipBans.list({
      page: page.value,
      page_size: pageSize.value,
      q: query.value || undefined
    })
    items.value = res.items || []
    total.value = res.total || 0
  } catch (err: any) {
    appStore.showError(err?.message || t('admin.ipBans.loadFailed'))
  } finally {
    loading.value = false
  }
}

function search() {
  page.value = 1
  fetchList()
}

function onPageChange(p: number) {
  page.value = p
  fetchList()
}

function onPageSizeChange(ps: number) {
  pageSize.value = ps
  page.value = 1
  fetchList()
}

// Create dialog
const createVisible = ref(false)
const submitting = ref(false)
const createForm = reactive({
  ip_or_cidr: '',
  duration_seconds: 0,
  reason: ''
})

function openCreateDialog() {
  createForm.ip_or_cidr = ''
  createForm.duration_seconds = 0
  createForm.reason = ''
  createVisible.value = true
}

function closeCreateDialog() {
  if (submitting.value) return
  createVisible.value = false
}

async function submitCreate() {
  if (!createForm.ip_or_cidr || submitting.value) return
  submitting.value = true
  try {
    const saved = await adminAPI.ipBans.create({
      ip_or_cidr: createForm.ip_or_cidr,
      duration_seconds: Number(createForm.duration_seconds) || 0,
      reason: createForm.reason,
      source: 'manual'
    })
    createVisible.value = false
    appStore.showSuccess(t('admin.ipBans.createDialog.success', { ip: saved.ip_or_cidr }))
    search()
  } catch (err: any) {
    appStore.showError(err?.message || t('admin.ipBans.createDialog.failed'))
  } finally {
    submitting.value = false
  }
}

// Unban confirm
const unbanConfirmVisible = ref(false)
const pendingUnban = ref<IPBanRecord | null>(null)
const unbanning = ref(false)

function openUnbanConfirm(row: IPBanRecord) {
  pendingUnban.value = row
  unbanConfirmVisible.value = true
}

function cancelUnban() {
  if (unbanning.value) return
  unbanConfirmVisible.value = false
  pendingUnban.value = null
}

async function confirmUnban() {
  if (!pendingUnban.value || unbanning.value) return
  const target = pendingUnban.value
  unbanning.value = true
  try {
    await adminAPI.ipBans.remove(target.id)
    unbanConfirmVisible.value = false
    pendingUnban.value = null
    appStore.showSuccess(t('admin.ipBans.unbanConfirm.success', { ip: target.ip_or_cidr }))
    fetchList()
  } catch (err: any) {
    appStore.showError(err?.message || t('admin.ipBans.unbanConfirm.failed'))
  } finally {
    unbanning.value = false
  }
}

function isExpired(row: IPBanRecord): boolean {
  if (!row.expires_at) return false
  const tms = new Date(row.expires_at).getTime()
  return Number.isFinite(tms) && tms <= Date.now()
}

function statusLabel(row: IPBanRecord): string {
  if (isExpired(row)) return t('admin.ipBans.status.expired')
  if (row.expires_at) return t('admin.ipBans.status.temporary')
  return t('admin.ipBans.status.permanent')
}

function statusBadgeClass(row: IPBanRecord): string {
  const base = 'inline-flex w-fit items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-semibold '
  if (isExpired(row)) return base + 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
  if (row.expires_at) return base + 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
  return base + 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
}

function statusDotClass(row: IPBanRecord): string {
  if (isExpired(row)) return 'bg-gray-400'
  if (row.expires_at) return 'bg-amber-500'
  return 'bg-red-500'
}

function sourceBadgeClass(row: IPBanRecord): string {
  if (row.source === 'auto_login_guard') {
    return 'bg-orange-100 text-orange-700 dark:bg-orange-900/30 dark:text-orange-300'
  }
  if (row.source === 'audit_log') {
    return 'bg-sky-100 text-sky-700 dark:bg-sky-900/30 dark:text-sky-300'
  }
  return 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-gray-300'
}

function sourceLabel(row: IPBanRecord): string {
  if (row.source === 'auto_login_guard') {
    return t('admin.ipBans.source.autoLoginGuard')
  }
  if (row.source === 'audit_log') {
    if (row.source_audit_log_id) {
      return t('admin.ipBans.source.auditLogWithId', { id: row.source_audit_log_id })
    }
    return t('admin.ipBans.source.auditLog')
  }
  return t('admin.ipBans.source.manual')
}

function operatorLabel(email: string): string {
  if (!email) return '—'
  if (email === 'system') return t('admin.ipBans.operator.system')
  return email
}

function formatTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString()
}

onMounted(fetchList)
</script>
