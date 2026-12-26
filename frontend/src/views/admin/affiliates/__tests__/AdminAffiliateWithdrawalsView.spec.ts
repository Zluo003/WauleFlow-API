import { defineComponent } from 'vue'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import type { AffiliateWithdrawRequestRecord } from '@/api/admin/affiliates'
import AdminAffiliateWithdrawalsView from '../AdminAffiliateWithdrawalsView.vue'

const {
  listWithdrawRequestsMock,
  markWithdrawRequestPaidMock,
  rejectWithdrawRequestMock,
  copyToClipboardMock,
  showSuccessMock,
  showErrorMock
} = vi.hoisted(() => ({
  listWithdrawRequestsMock: vi.fn(),
  markWithdrawRequestPaidMock: vi.fn(),
  rejectWithdrawRequestMock: vi.fn(),
  copyToClipboardMock: vi.fn(),
  showSuccessMock: vi.fn(),
  showErrorMock: vi.fn()
}))

vi.mock('@/api/admin/affiliates', () => {
  const affiliatesAPI = {
    listWithdrawRequests: listWithdrawRequestsMock,
    markWithdrawRequestPaid: markWithdrawRequestPaidMock,
    rejectWithdrawRequest: rejectWithdrawRequestMock
  }
  return {
    affiliatesAPI,
    listWithdrawRequests: listWithdrawRequestsMock,
    markWithdrawRequestPaid: markWithdrawRequestPaidMock,
    rejectWithdrawRequest: rejectWithdrawRequestMock,
    default: affiliatesAPI
  }
})

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showSuccess: showSuccessMock,
    showError: showErrorMock
  })
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copied: { value: false },
    copyToClipboard: copyToClipboardMock
  })
}))

const AppLayoutStub = defineComponent({
  name: 'AppLayout',
  template: '<main class="app-layout-stub"><slot /></main>'
})

const TablePageLayoutStub = defineComponent({
  name: 'TablePageLayout',
  template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
})

const DataTableStub = defineComponent({
  name: 'DataTable',
  props: {
    columns: { type: Array, required: true },
    data: { type: Array, required: true },
    loading: { type: Boolean, default: false }
  },
  template: `
    <table>
      <tbody>
        <tr v-for="(row, index) in data" :key="row.id ?? index" :data-test="'row-' + row.id">
          <td v-for="col in columns" :key="col.key" :data-test="'cell-' + row.id + '-' + col.key">
            <slot :name="'cell-' + col.key" :row="row" />
          </td>
        </tr>
      </tbody>
    </table>
  `
})

const TransitionPassthrough = defineComponent({
  name: 'Transition',
  inheritAttrs: false,
  setup(_, { slots }) {
    return () => slots.default?.()
  }
})

function createRealI18n(locale: 'zh' | 'en' = 'zh') {
  return createI18n({
    legacy: false,
    locale,
    fallbackLocale: 'en',
    messages: { zh, en }
  })
}

const sampleRequests: AffiliateWithdrawRequestRecord[] = [
  {
    id: 101,
    user_id: 12,
    user_email: 'alice@example.com',
    username: 'alice',
    channel: 'alipay',
    amount: 150.5,
    alipay_account: 'alice_pay@example.com',
    alipay_real_name: '张三',
    status: 'pending',
    admin_note: '',
    processed_by: null,
    processed_by_email: '',
    processed_at: null,
    ledger_id: null,
    created_at: '2026-12-26T04:00:00Z',
    updated_at: '2026-12-26T04:00:00Z'
  },
  {
    id: 102,
    user_id: 15,
    user_email: 'bob@example.com',
    username: 'bob',
    channel: 'alipay',
    amount: 200,
    alipay_account: '13800138000',
    alipay_real_name: '李四',
    status: 'paid',
    admin_note: '流水号 202612260001',
    processed_by: 1,
    processed_by_email: 'admin@example.com',
    processed_at: '2026-12-26T05:00:00Z',
    ledger_id: 9001,
    created_at: '2026-12-25T10:00:00Z',
    updated_at: '2026-12-26T05:00:00Z'
  },
  {
    id: 103,
    user_id: 18,
    user_email: 'carol@example.com',
    username: 'carol',
    channel: 'alipay',
    amount: 120,
    alipay_account: 'carol@example.com',
    alipay_real_name: '王五',
    status: 'rejected',
    admin_note: '账号与实名不符',
    processed_by: 1,
    processed_by_email: 'admin@example.com',
    processed_at: '2026-12-25T11:30:00Z',
    ledger_id: null,
    created_at: '2026-12-25T09:00:00Z',
    updated_at: '2026-12-25T11:30:00Z'
  }
]

function mountView(locale: 'zh' | 'en' = 'zh') {
  return mount(AdminAffiliateWithdrawalsView, {
    attachTo: document.body,
    global: {
      plugins: [createRealI18n(locale)],
      stubs: {
        AppLayout: AppLayoutStub,
        TablePageLayout: TablePageLayoutStub,
        DataTable: DataTableStub,
        Pagination: true,
        Transition: TransitionPassthrough
      }
    }
  })
}

describe('AdminAffiliateWithdrawalsView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listWithdrawRequestsMock.mockResolvedValue({
      items: sampleRequests,
      total: sampleRequests.length,
      page: 1,
      page_size: 20,
      pages: 1
    })
    markWithdrawRequestPaidMock.mockResolvedValue({
      ...sampleRequests[0],
      status: 'paid',
      admin_note: 'ALIPAY-8888'
    })
    rejectWithdrawRequestMock.mockResolvedValue({
      ...sampleRequests[0],
      status: 'rejected',
      admin_note: '实名信息有误'
    })
    copyToClipboardMock.mockResolvedValue(true)
  })

  afterEach(() => {
    document.body.innerHTML = ''
    document.body.classList.remove('modal-open')
  })

  it.each(['zh', 'en'] as const)(
    'loads and renders withdrawal requests with real vue-i18n and zero console warnings (%s)',
    async (locale) => {
      const warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => {})
      const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
      try {
        const wrapper = mountView(locale)
        await flushPromises()

        expect(listWithdrawRequestsMock).toHaveBeenCalledTimes(1)
        expect(wrapper.get('[data-test="cell-101-id"]').text()).toBe('#101')
        expect(wrapper.get('[data-test="cell-101-amount"]').text()).toBe('¥150.50')
        expect(wrapper.get('[data-test="cell-101-alipay_account"]').text()).toContain('alice_pay@example.com')
        expect(wrapper.get('[data-test="cell-101-alipay_real_name"]').text()).toContain('张三')
        expect(wrapper.get('[data-test="status-badge-101"]').text()).toBe(
          locale === 'zh' ? '待转账' : 'Pending'
        )
        expect(wrapper.get('[data-test="status-badge-102"]').text()).toBe(
          locale === 'zh' ? '已转账' : 'Paid'
        )
        expect(wrapper.get('[data-test="status-badge-103"]').text()).toBe(
          locale === 'zh' ? '已驳回' : 'Rejected'
        )

        // 仅 pending 记录展示操作按钮
        expect(wrapper.find('[data-test="mark-paid-btn-101"]').exists()).toBe(true)
        expect(wrapper.find('[data-test="reject-btn-101"]').exists()).toBe(true)
        expect(wrapper.find('[data-test="mark-paid-btn-102"]').exists()).toBe(false)
        expect(wrapper.find('[data-test="reject-btn-103"]').exists()).toBe(false)

        expect(errorSpy).not.toHaveBeenCalled()
        expect(warnSpy).not.toHaveBeenCalled()

        wrapper.unmount()
      } finally {
        warnSpy.mockRestore()
        errorSpy.mockRestore()
      }
    }
  )

  it('filters by status and search keyword and copies Alipay fields', async () => {
    const wrapper = mountView('zh')
    await flushPromises()

    await wrapper.get('[data-test="status-filter-pending"]').trigger('click')
    await flushPromises()
    expect(listWithdrawRequestsMock).toHaveBeenLastCalledWith(
      expect.objectContaining({ page: 1, status: 'pending' })
    )

    const searchInput = wrapper.get('[data-test="withdrawals-search-input"]')
    await searchInput.setValue('张三')
    await searchInput.trigger('keyup.enter')
    await flushPromises()
    expect(listWithdrawRequestsMock).toHaveBeenLastCalledWith(
      expect.objectContaining({ page: 1, status: 'pending', search: '张三' })
    )

    await wrapper.get('[data-test="copy-alipay-account-101"]').trigger('click')
    expect(copyToClipboardMock).toHaveBeenCalledWith('alice_pay@example.com', '已复制支付宝账号')

    await wrapper.get('[data-test="copy-alipay-real-name-101"]').trigger('click')
    expect(copyToClipboardMock).toHaveBeenCalledWith('张三', '已复制支付宝实名姓名')

    wrapper.unmount()
  })

  it('marks a pending request as paid with optional admin note and reloads list', async () => {
    const wrapper = mountView('zh')
    await flushPromises()

    await wrapper.get('[data-test="mark-paid-btn-101"]').trigger('click')
    await flushPromises()

    const dialog = document.body.querySelector('[role="dialog"]')!
    expect(dialog).not.toBeNull()
    expect(dialog.textContent).toContain('¥150.50')
    expect(dialog.textContent).toContain('alice_pay@example.com')
    expect(dialog.textContent).toContain('张三')

    const noteEl = dialog.querySelector('[data-test="mark-paid-note-input"]') as HTMLTextAreaElement
    noteEl.value = 'ALIPAY-8888'
    noteEl.dispatchEvent(new Event('input', { bubbles: true }))
    await flushPromises()

    const confirmBtn = dialog.querySelector('[data-test="confirm-mark-paid-btn"]') as HTMLButtonElement
    confirmBtn.click()
    await flushPromises()

    expect(markWithdrawRequestPaidMock).toHaveBeenCalledWith(101, { admin_note: 'ALIPAY-8888' })
    expect(showSuccessMock).toHaveBeenCalledWith('已标记申请单 #101 为已转账')
    expect(listWithdrawRequestsMock).toHaveBeenCalledTimes(2)
    expect(document.body.querySelector('[role="dialog"]')).toBeNull()

    wrapper.unmount()
  })

  it('requires rejection reason before rejecting and refunds via reject API', async () => {
    const wrapper = mountView('zh')
    await flushPromises()

    await wrapper.get('[data-test="reject-btn-101"]').trigger('click')
    await flushPromises()

    const dialog = document.body.querySelector('[role="dialog"]')!
    expect(dialog).not.toBeNull()
    expect(dialog.textContent).toContain('自动退回该用户的可提现返利余额')

    const confirmBtn = dialog.querySelector('[data-test="confirm-reject-btn"]') as HTMLButtonElement
    confirmBtn.click()
    await flushPromises()

    // 未填原因时拦截提交并展示提示
    expect(rejectWithdrawRequestMock).not.toHaveBeenCalled()
    expect(dialog.querySelector('[data-test="reject-reason-error"]')?.textContent).toContain('请填写驳回原因')

    const reasonEl = dialog.querySelector('[data-test="reject-reason-input"]') as HTMLTextAreaElement
    reasonEl.value = '实名信息有误'
    reasonEl.dispatchEvent(new Event('input', { bubbles: true }))
    await flushPromises()

    confirmBtn.click()
    await flushPromises()

    expect(rejectWithdrawRequestMock).toHaveBeenCalledWith(101, { admin_note: '实名信息有误' })
    expect(showSuccessMock).toHaveBeenCalledWith('已驳回申请单 #101，金额已退回用户可提现返利余额')
    expect(listWithdrawRequestsMock).toHaveBeenCalledTimes(2)
    expect(document.body.querySelector('[role="dialog"]')).toBeNull()

    wrapper.unmount()
  })
})
