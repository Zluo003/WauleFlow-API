import { defineComponent } from 'vue'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import type { AdminGroup } from '@/types'
import {
  DEFAULT_AUDIO_ADAPTERS,
  DEFAULT_AUDIO_MODELS,
  DEFAULT_IMAGE_MODELS,
  DEFAULT_MEDIA_ADAPTERS,
  DEFAULT_VIDEO_MODELS,
  type MediaAccount,
  type MediaAccountsCatalogResponse
} from '@/api/admin/mediaAccounts'
import VideoAccountsView from '@/views/admin/VideoAccountsView.vue'

const {
  getCatalogMock,
  listAccountsMock,
  createAccountMock,
  getAllGroupsMock,
  showSuccessMock,
  showErrorMock,
  showWarningMock,
  routerPushMock
} = vi.hoisted(() => ({
  getCatalogMock: vi.fn(),
  listAccountsMock: vi.fn(),
  createAccountMock: vi.fn(),
  getAllGroupsMock: vi.fn(),
  showSuccessMock: vi.fn(),
  showErrorMock: vi.fn(),
  showWarningMock: vi.fn(),
  routerPushMock: vi.fn()
}))

const authState = vi.hoisted(() => ({ isSimpleMode: false }))

vi.mock('vue-router', () => ({
  useRoute: () => ({
    meta: { modality: 'image' },
    query: {}
  }),
  useRouter: () => ({
    push: routerPushMock
  })
}))

vi.mock('@/stores', () => ({
  useAuthStore: () => authState
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showSuccess: showSuccessMock,
    showError: showErrorMock,
    showWarning: showWarningMock,
    cachedPublicSettings: null
  })
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    groups: {
      getAll: getAllGroupsMock
    }
  }
}))

vi.mock('@/api/admin/mediaAccounts', async () => {
  const actual = await vi.importActual<typeof import('@/api/admin/mediaAccounts')>(
    '@/api/admin/mediaAccounts'
  )
  return {
    ...actual,
    mediaAccountsAPI: {
      ...actual.mediaAccountsAPI,
      getCatalog: getCatalogMock,
      list: listAccountsMock,
      create: createAccountMock
    }
  }
})

// 与后端 GetImageAdminCatalogItems 一致的 4 个图片适配器目录（含 openai_images 与 midjourney_discord）
const imageCatalogFixture: MediaAccountsCatalogResponse = {
  adapters: [
    {
      type: 'maitoken',
      modality: 'image',
      name: 'MaiToken（Seedream 官方生图协议）',
      description: 'Seedream 生图协议',
      default_base_url: 'https://api.mai-token.com',
      default_models: ['seedream-5.5'],
      recommended_models: ['seedream-5.5']
    },
    {
      type: 'openai_images',
      modality: 'image',
      name: 'OpenAI 标准生图协议',
      description: '标准 /v1/images/generations 协议',
      default_base_url: 'https://api.openai.com',
      default_models: ['seedream-5.5'],
      recommended_models: ['seedream-5.5']
    },
    {
      type: 'oairegbox',
      modality: 'image',
      name: 'Oairegbox（Muse 生图协议）',
      description: 'Muse 生图协议',
      default_base_url: 'https://api.oairegbox.cc',
      default_models: ['muse-image-2.0'],
      recommended_models: ['muse-image-2.0']
    },
    {
      type: 'midjourney_discord',
      modality: 'image',
      name: 'Midjourney (Discord)',
      description: '原生 Discord Gateway + Interactions v9 协议直连 Midjourney V9',
      default_base_url: '',
      default_models: ['midjourney-v9'],
      recommended_models: ['midjourney-v9']
    }
  ],
  models: DEFAULT_IMAGE_MODELS,
  video_adapters: DEFAULT_MEDIA_ADAPTERS,
  video_models: DEFAULT_VIDEO_MODELS,
  image_adapters: [
    {
      type: 'maitoken',
      modality: 'image',
      name: 'MaiToken（Seedream 官方生图协议）',
      description: 'Seedream 生图协议',
      default_base_url: 'https://api.mai-token.com',
      default_models: ['seedream-5.5'],
      recommended_models: ['seedream-5.5']
    },
    {
      type: 'openai_images',
      modality: 'image',
      name: 'OpenAI 标准生图协议',
      description: '标准 /v1/images/generations 协议',
      default_base_url: 'https://api.openai.com',
      default_models: ['seedream-5.5'],
      recommended_models: ['seedream-5.5']
    },
    {
      type: 'oairegbox',
      modality: 'image',
      name: 'Oairegbox（Muse 生图协议）',
      description: 'Muse 生图协议',
      default_base_url: 'https://api.oairegbox.cc',
      default_models: ['muse-image-2.0'],
      recommended_models: ['muse-image-2.0']
    },
    {
      type: 'midjourney_discord',
      modality: 'image',
      name: 'Midjourney (Discord)',
      description: '原生 Discord Gateway + Interactions v9 协议直连 Midjourney V9',
      default_base_url: '',
      default_models: ['midjourney-v9'],
      recommended_models: ['midjourney-v9']
    }
  ],
  image_models: DEFAULT_IMAGE_MODELS,
  audio_adapters: DEFAULT_AUDIO_ADAPTERS,
  audio_models: DEFAULT_AUDIO_MODELS
}

const sampleGroups: AdminGroup[] = [
  {
    id: 101,
    name: 'mj-downstream',
    description: 'Midjourney 下游专用组',
    platform: 'midjourney',
    rate_multiplier: 1,
    is_exclusive: false,
    status: 'active',
    subscription_type: 'standard',
    account_count: 1
  } as AdminGroup,
  {
    id: 102,
    name: 'yingzo',
    description: '默认聚合分组',
    platform: 'composite',
    rate_multiplier: 1,
    is_exclusive: false,
    status: 'active',
    subscription_type: 'standard',
    account_count: 3
  } as AdminGroup,
  {
    id: 103,
    name: 'claude-only',
    description: 'Anthropic 文本组',
    platform: 'anthropic',
    rate_multiplier: 1,
    is_exclusive: false,
    status: 'active',
    subscription_type: 'standard',
    account_count: 2
  } as AdminGroup
]

const AppLayoutStub = defineComponent({
  name: 'AppLayout',
  template: '<div class="app-layout-stub"><slot /></div>'
})

// jsdom 不派发 CSS transitionend，透传 Transition 子节点以确保 BaseDialog 离开时同步卸载
const TransitionPassthrough = defineComponent({
  name: 'Transition',
  inheritAttrs: false,
  setup(_, { slots }) {
    return () => slots.default?.()
  }
})

function createRealI18n(locale: 'zh' | 'en') {
  return createI18n({
    legacy: false,
    locale,
    fallbackLocale: 'en',
    messages: { zh, en }
  })
}

describe('VideoAccountsView image accounts & Midjourney modal with real vue-i18n', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    authState.isSimpleMode = false
    getCatalogMock.mockResolvedValue(imageCatalogFixture)
    getAllGroupsMock.mockResolvedValue(sampleGroups)
    listAccountsMock.mockResolvedValue({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
      model_coverage: []
    })
    createAccountMock.mockImplementation(async (payload) => ({
      id: 99,
      ...payload,
      api_key_configured: true,
      api_key_masked: 'MTIz...xyz',
      active_tasks: 0,
      pricing_override: {},
      temp_unschedulable_until: null,
      temp_unschedulable_reason: '',
      last_used_at: null,
      last_error: '',
      groups: [{ id: 101, name: 'mj-downstream', platform: 'midjourney' }],
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString()
    }) as MediaAccount)
  })

  afterEach(() => {
    document.body.innerHTML = ''
    document.body.classList.remove('modal-open')
  })

  it.each(['zh', 'en'] as const)(
    'opens modal on Add Image Account, switches all adapters including midjourney_discord, binds group and submits (%s)',
    async (locale) => {
      const warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => {})
      const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
      try {
        const i18n = createRealI18n(locale)
        const wrapper = mount(VideoAccountsView, {
          attachTo: document.body,
          global: {
            plugins: [i18n],
            stubs: {
              AppLayout: AppLayoutStub,
              Transition: TransitionPassthrough
            }
          }
        })

        await flushPromises()

        // 点击「添加图片账号」按钮打开弹窗
        const addLabel = locale === 'zh' ? '添加图片账号' : 'Add Image Account'
        const addBtn = wrapper
          .findAll('button')
          .find((btn) => btn.text().includes(addLabel))
        expect(addBtn).toBeTruthy()
        await addBtn!.trigger('click')
        await flushPromises()

        // 断言 BaseDialog 已通过 Teleport 渲染到 body 且标题正确
        const dialog = document.body.querySelector('[role="dialog"]')
        expect(dialog).not.toBeNull()
        expect(dialog!.textContent).toContain(addLabel)

        // 依次点击全部 4 个适配器卡片，确认无任何 vue-i18n SyntaxError 或运行时报错
        const adapterButtons = Array.from(dialog!.querySelectorAll('button')).filter((btn) =>
          ['MaiToken', 'OpenAI', 'Oairegbox', 'Midjourney (Discord)'].some((kw) =>
            btn.textContent?.includes(kw)
          )
        )
        expect(adapterButtons.length).toBeGreaterThanOrEqual(4)
        for (const btn of adapterButtons) {
          btn.click()
          await flushPromises()
        }

        // 选中 Midjourney (Discord) 后验证精简表单字段与占位符
        const mjBtn = Array.from(dialog!.querySelectorAll('button')).find((btn) =>
          btn.textContent?.includes('Midjourney (Discord)')
        )
        expect(mjBtn).toBeTruthy()
        mjBtn!.click()
        await flushPromises()

        // 不应渲染 Base URL (type="url") 输入框
        expect(dialog!.querySelector('input[type="url"]')).toBeNull()

        // 代理输入框占位符应正确渲染出 @ 而非抛出 vue-i18n SyntaxError: 10
        const expectedProxyPlaceholder =
          locale === 'zh'
            ? 'http://127.0.0.1:7890 或 socks5://user:pass@host:port'
            : 'http://127.0.0.1:7890 or socks5://user:pass@host:port'
        const proxyInput = dialog!.querySelector(
          `input[placeholder="${expectedProxyPlaceholder}"]`
        ) as HTMLInputElement | null
        expect(proxyInput).not.toBeNull()

        // 分组选择器应展示 midjourney 与 composite 分组，且排除 anthropic 分组
        expect(dialog!.textContent).toContain('mj-downstream')
        expect(dialog!.textContent).toContain('yingzo')
        expect(dialog!.textContent).not.toContain('claude-only')

        // 勾选 midjourney 分组（id=101）
        const mjGroupCheckbox = dialog!.querySelector(
          'input[type="checkbox"][value="101"]'
        ) as HTMLInputElement | null
        expect(mjGroupCheckbox).not.toBeNull()
        mjGroupCheckbox!.checked = true
        mjGroupCheckbox!.dispatchEvent(new Event('change', { bubbles: true }))
        await flushPromises()

        // 填写名称、Token、Server ID、Channel ID、代理地址
        const nameInput = dialog!.querySelector(
          `input[placeholder="${locale === 'zh' ? '例如：MJ-Discord 主号 01' : 'e.g. MJ-Discord Primary 01'}"]`
        ) as HTMLInputElement
        const tokenInput = dialog!.querySelector('input[type="password"]') as HTMLInputElement
        const numericInputs = dialog!.querySelectorAll('input[inputmode="numeric"]')
        expect(numericInputs.length).toBe(2)
        const serverInput = numericInputs[0] as HTMLInputElement
        const channelInput = numericInputs[1] as HTMLInputElement

        for (const [el, val] of [
          [nameInput, 'MJ-Pool-01'],
          [tokenInput, 'discord-secret-token-value'],
          [serverInput, '112233445566778899'],
          [channelInput, '998877665544332211'],
          [proxyInput!, 'socks5://127.0.0.1:1080']
        ] as const) {
          el.value = val
          el.dispatchEvent(new Event('input', { bubbles: true }))
        }
        await flushPromises()

        // 提交表单
        const form = dialog!.querySelector('#video-account-form') as HTMLFormElement
        form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
        await flushPromises()

        expect(createAccountMock).toHaveBeenCalledTimes(1)
        expect(createAccountMock).toHaveBeenCalledWith(
          expect.objectContaining({
            name: 'MJ-Pool-01',
            modality: 'image',
            adapter_type: 'midjourney_discord',
            base_url: '',
            api_key: 'discord-secret-token-value',
            concurrency_limit: 3,
            output_storage_rule: 'follow_global',
            group_ids: [101],
            extra: {
              server_id: '112233445566778899',
              channel_id: '998877665544332211',
              proxy_url: 'socks5://127.0.0.1:1080'
            },
            supported_models: [
              expect.objectContaining({
                logical_model: 'midjourney-v9',
                enabled: true
              })
            ]
          })
        )
        expect(showSuccessMock).toHaveBeenCalledTimes(1)
        expect(showErrorMock).not.toHaveBeenCalled()
        expect(document.body.querySelector('[role="dialog"]')).toBeNull()

        // 再次点击「添加图片账号」应能正常重新打开弹窗（回归校验状态未卡死）
        await addBtn!.trigger('click')
        await flushPromises()
        expect(document.body.querySelector('[role="dialog"]')).not.toBeNull()

        // 全流程零 vue-i18n 编译错误、零 missing key 警告、零控制台报错
        expect(errorSpy).not.toHaveBeenCalled()
        expect(warnSpy).not.toHaveBeenCalled()

        wrapper.unmount()
      } finally {
        warnSpy.mockRestore()
        errorSpy.mockRestore()
      }
    }
  )
})
