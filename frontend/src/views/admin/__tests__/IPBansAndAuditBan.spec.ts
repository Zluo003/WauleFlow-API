import { defineComponent } from 'vue'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import AuditLogView from '@/views/admin/AuditLogView.vue'
import IPBansView from '@/views/admin/IPBansView.vue'

const {
  auditListMock,
  auditGetMock,
  ipBanListMock,
  ipBanCheckMock,
  ipBanCreateMock,
  ipBanRemoveMock,
  ipBanUnbanByIpMock,
  showSuccessMock,
  showErrorMock
} = vi.hoisted(() => ({
  auditListMock: vi.fn(),
  auditGetMock: vi.fn(),
  ipBanListMock: vi.fn(),
  ipBanCheckMock: vi.fn(),
  ipBanCreateMock: vi.fn(),
  ipBanRemoveMock: vi.fn(),
  ipBanUnbanByIpMock: vi.fn(),
  showSuccessMock: vi.fn(),
  showErrorMock: vi.fn()
}))

vi.mock('@/stores', () => ({
  useAppStore: () => ({
    showSuccess: showSuccessMock,
    showError: showErrorMock
  })
}))

vi.mock('@/api', () => ({
  totpAPI: {
    getStatus: vi.fn().mockResolvedValue({ enabled: true })
  }
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    audit: {
      list: auditListMock,
      get: auditGetMock,
      clear: vi.fn()
    },
    ipBans: {
      list: ipBanListMock,
      check: ipBanCheckMock,
      create: ipBanCreateMock,
      remove: ipBanRemoveMock,
      unbanByIp: ipBanUnbanByIpMock
    }
  }
}))

const AppLayoutStub = defineComponent({
  name: 'AppLayout',
  template: '<div class="app-layout-stub"><slot /></div>'
})

const RouterLinkStub = defineComponent({
  name: 'RouterLink',
  props: { to: { type: [String, Object], default: '' } },
  template: '<a><slot /></a>'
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

describe('Admin IP Ban management & AuditLogView quick ban integration', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    auditListMock.mockResolvedValue({
      items: [
        {
          id: 501,
          created_at: '2026-12-31T02:49:42Z',
          actor_email: 'attacker@example.com',
          actor_role: 'user',
          auth_method: 'jwt',
          credential_masked: 'Bearer abc****xyz',
          action: 'auth.login',
          method: 'POST',
          path: '/api/v1/auth/login',
          request_id: 'req-501',
          client_ip: '203.0.113.88',
          user_agent: 'Mozilla/5.0',
          status_code: 401,
          latency_ms: 12
        }
      ],
      total: 1,
      page: 1,
      page_size: 20
    })
    auditGetMock.mockResolvedValue({
      id: 501,
      created_at: '2026-12-31T02:49:42Z',
      actor_email: 'attacker@example.com',
      actor_role: 'user',
      auth_method: 'jwt',
      credential_masked: 'Bearer abc****xyz',
      action: 'auth.login',
      method: 'POST',
      path: '/api/v1/auth/login',
      request_id: 'req-501',
      client_ip: '203.0.113.88',
      user_agent: 'Mozilla/5.0',
      status_code: 401,
      latency_ms: 12
    })
    ipBanCheckMock.mockResolvedValue({
      ip: '203.0.113.88',
      banned: false,
      is_self: false,
      is_protected: false,
      current_client_ip: '144.34.152.51'
    })
    ipBanCreateMock.mockResolvedValue({
      id: 901,
      ip_or_cidr: '203.0.113.88',
      reason: '来源操作日志 #501（auth.login）',
      source: 'audit_log',
      source_audit_log_id: 501,
      banned_by_email: 'admin@example.com',
      created_at: '2026-12-31T03:00:00Z',
      updated_at: '2026-12-31T03:00:00Z'
    })
    ipBanRemoveMock.mockResolvedValue({
      id: 901,
      ip_or_cidr: '203.0.113.88',
      reason: 'abuse',
      source: 'audit_log',
      banned_by_email: 'admin@example.com',
      created_at: '2026-12-31T03:00:00Z',
      updated_at: '2026-12-31T03:00:00Z'
    })
    ipBanListMock.mockResolvedValue({
      items: [
        {
          id: 901,
          ip_or_cidr: '203.0.113.88',
          reason: '异常扫描',
          source: 'audit_log',
          source_audit_log_id: 501,
          banned_by_email: 'admin@example.com',
          expires_at: null,
          created_at: '2026-12-31T03:00:00Z',
          updated_at: '2026-12-31T03:00:00Z'
        },
        {
          id: 902,
          ip_or_cidr: '203.0.113.99',
          reason: '网页登录非管理员账号失败 3 次自动封禁',
          source: 'auto_login_guard',
          banned_by_email: 'system',
          expires_at: null,
          created_at: '2026-12-31T03:05:00Z',
          updated_at: '2026-12-31T03:05:00Z'
        }
      ],
      total: 2,
      page: 1,
      page_size: 20
    })
  })

  afterEach(() => {
    document.body.innerHTML = ''
    document.body.classList.remove('modal-open')
  })

  it('bans client IP directly from AuditLogView detail dialog and updates state to banned', async () => {
    const i18n = createRealI18n('zh')
    const wrapper = mount(AuditLogView, {
      attachTo: document.body,
      global: {
        plugins: [i18n],
        stubs: {
          AppLayout: AppLayoutStub,
          RouterLink: RouterLinkStub,
          Transition: TransitionPassthrough
        }
      }
    })
    await flushPromises()

    const detailBtn = wrapper.findAll('button').find((b) => b.text().includes('详情'))
    expect(detailBtn).toBeTruthy()
    await detailBtn!.trigger('click')
    await flushPromises()

    expect(ipBanCheckMock).toHaveBeenCalledWith('203.0.113.88')
    const banBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('封禁 IP')
    )
    expect(banBtn).toBeTruthy()

    banBtn!.click()
    await flushPromises()

    // 封禁成功后下一次状态检查返回 banned=true
    ipBanCheckMock.mockResolvedValueOnce({
      ip: '203.0.113.88',
      banned: true,
      matched_rule: '203.0.113.88',
      ban: {
        id: 901,
        ip_or_cidr: '203.0.113.88',
        reason: '来源操作日志 #501（auth.login）',
        source: 'audit_log',
        source_audit_log_id: 501,
        banned_by_email: 'admin@example.com',
        created_at: '2026-12-31T03:00:00Z',
        updated_at: '2026-12-31T03:00:00Z'
      },
      is_self: false,
      is_protected: false
    })

    const confirmBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('确认封禁')
    )
    expect(confirmBtn).toBeTruthy()
    confirmBtn!.click()
    await flushPromises()

    expect(ipBanCreateMock).toHaveBeenCalledWith(
      expect.objectContaining({
        ip_or_cidr: '203.0.113.88',
        duration_seconds: 0,
        source: 'audit_log',
        source_audit_log_id: 501
      })
    )
    expect(showSuccessMock).toHaveBeenCalledTimes(1)
    expect(document.body.textContent).toContain('已封禁')
    expect(document.body.textContent).toContain('取消封禁')

    wrapper.unmount()
  })

  it('protects current admin IP in AuditLogView detail dialog without showing Ban IP button', async () => {
    ipBanCheckMock.mockResolvedValueOnce({
      ip: '203.0.113.88',
      banned: false,
      is_self: true,
      is_protected: false,
      current_client_ip: '203.0.113.88'
    })
    const i18n = createRealI18n('zh')
    const wrapper = mount(AuditLogView, {
      attachTo: document.body,
      global: {
        plugins: [i18n],
        stubs: {
          AppLayout: AppLayoutStub,
          RouterLink: RouterLinkStub,
          Transition: TransitionPassthrough
        }
      }
    })
    await flushPromises()

    const detailBtn = wrapper.findAll('button').find((b) => b.text().includes('详情'))
    await detailBtn!.trigger('click')
    await flushPromises()

    expect(document.body.textContent).toContain('当前 IP')
    const banBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('封禁 IP')
    )
    expect(banBtn).toBeUndefined()

    wrapper.unmount()
  })

  it.each(['zh', 'en'] as const)('renders IPBansView and unbans an IP cleanly (%s)', async (locale) => {
    const i18n = createRealI18n(locale)
    const wrapper = mount(IPBansView, {
      attachTo: document.body,
      global: {
        plugins: [i18n],
        stubs: {
          AppLayout: AppLayoutStub,
          RouterLink: RouterLinkStub,
          Transition: TransitionPassthrough
        }
      }
    })
    await flushPromises()

    expect(wrapper.text()).toContain('203.0.113.88')
    expect(wrapper.text()).toContain('异常扫描')
    expect(wrapper.text()).toContain(locale === 'zh' ? '登录风控自动封禁' : 'Auto Login Guard')
    expect(wrapper.text()).toContain(locale === 'zh' ? '系统自动' : 'System')

    const unbanLabel = locale === 'zh' ? '取消封禁' : 'Unban'
    const unbanBtn = wrapper.findAll('button').find((b) => b.text().includes(unbanLabel))
    expect(unbanBtn).toBeTruthy()
    await unbanBtn!.trigger('click')
    await flushPromises()

    const confirmLabel = locale === 'zh' ? '确认取消封禁' : 'Confirm Unban'
    const confirmBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes(confirmLabel)
    )
    expect(confirmBtn).toBeTruthy()
    confirmBtn!.click()
    await flushPromises()

    expect(ipBanRemoveMock).toHaveBeenCalledWith(901)
    expect(showSuccessMock).toHaveBeenCalledTimes(1)
    expect(showErrorMock).not.toHaveBeenCalled()

    wrapper.unmount()
  })
})
