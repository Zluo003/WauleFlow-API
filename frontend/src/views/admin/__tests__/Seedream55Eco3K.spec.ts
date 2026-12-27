import { defineComponent } from 'vue'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import {
  DEFAULT_IMAGE_ADAPTERS,
  DEFAULT_IMAGE_MODELS,
  defaultCatalogForModality,
  type MediaAccount
} from '@/api/admin/mediaAccounts'
import type { YingzoAdminPricingResponse, YingzoPricingConfig } from '@/api/admin/yingzoPricing'
import VideoAccountModal from '@/components/admin/account/VideoAccountModal.vue'
import VideoAccountsView from '@/views/admin/VideoAccountsView.vue'
import YingzoPricingView from '@/views/admin/YingzoPricingView.vue'

const {
  getCatalogMock,
  listAccountsMock,
  createAccountMock,
  updateAccountMock,
  getAllGroupsMock,
  getPricingConfigMock,
  updatePricingConfigMock,
  showSuccessMock,
  showErrorMock,
  showWarningMock,
  routerPushMock
} = vi.hoisted(() => ({
  getCatalogMock: vi.fn(),
  listAccountsMock: vi.fn(),
  createAccountMock: vi.fn(),
  updateAccountMock: vi.fn(),
  getAllGroupsMock: vi.fn(),
  getPricingConfigMock: vi.fn(),
  updatePricingConfigMock: vi.fn(),
  showSuccessMock: vi.fn(),
  showErrorMock: vi.fn(),
  showWarningMock: vi.fn(),
  routerPushMock: vi.fn()
}))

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
  useAuthStore: () => ({ isSimpleMode: false })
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
    },
    yingzoPricing: {
      getConfig: getPricingConfigMock,
      updateConfig: updatePricingConfigMock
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
      create: createAccountMock,
      update: updateAccountMock
    }
  }
})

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

function buildPricingResponse(): YingzoAdminPricingResponse {
  const config: YingzoPricingConfig = {
    version: 1,
    currency: 'CNY',
    tiers: {
      yingzo: {
        llm: { default_multiplier: 1, model_multipliers: {} },
        images: {
          'seedream-5.5': {
            resolution_prices: {
              '1K': 0.25,
              '2K': 0.45,
              '3K': 0.65
            },
            ref_image_price: 0.05,
            free_ref_images: 0
          },
          // 模拟存量兜底 * 配置尚未写入 3K，验证前端渲染自动回退 0.7 且折扣填充补齐 3K（不为 0）
          '*': {
            resolution_prices: {
              '1K': 0.3,
              '2K': 0.5,
              '4K': 0.9,
              '8K': 1.8
            }
          }
        },
        videos: {},
        audios: {}
      },
      vip: {
        llm: { default_multiplier: 0.9, model_multipliers: {} },
        images: {
          // 模拟存量 VIP 档尚未单独写入 3K，打开时自动继承 yingzo 档 0.65
          'seedream-5.5': {
            resolution_prices: {
              '1K': 0.22,
              '2K': 0.4
            },
            ref_image_price: 0.05,
            free_ref_images: 0
          }
        },
        videos: {},
        audios: {}
      },
      svip: {
        llm: { default_multiplier: 0.8, model_multipliers: {} },
        images: {},
        videos: {},
        audios: {}
      }
    },
    disabled_models: { llm: [], images: [], videos: [], audios: [] }
  }

  return {
    config,
    llm_models: [],
    image_models: [
      {
        id: 'seedream-5.5',
        label: 'Seedream 5.5',
        resolutions: ['1K', '2K', '3K'],
        supports_ref_pricing: true,
        supports_layer: true
      }
    ],
    video_models: [],
    audio_models: [],
    tier_groups: [
      { tier: 'yingzo', group_id: 1, name: 'yingzo' },
      { tier: 'vip', group_id: 2, name: 'vip' },
      { tier: 'svip', group_id: 3, name: 'svip' }
    ]
  }
}

describe('Seedream 5.5 3K & MaiToken Eco image adapter admin frontend integration', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    const imageCatalog = defaultCatalogForModality('image')
    getCatalogMock.mockResolvedValue(imageCatalog)
    getAllGroupsMock.mockResolvedValue([])
    listAccountsMock.mockResolvedValue({
      items: [
        {
          id: 701,
          name: 'MaiToken-Seedream-Eco-01',
          modality: 'image',
          adapter_type: 'maitoken_seedream_eco',
          base_url: 'https://api.mai-token.com',
          api_key_configured: true,
          api_key_masked: 'sk-***701',
          supported_models: [
            {
              logical_model: 'seedream-5.5',
              upstream_model: 'doubao-seedream-5.5',
              allowed_resolutions: ['1K', '1.5K', '2K', '3K'],
              enabled: true
            }
          ],
          concurrency_limit: 5,
          active_tasks: 0,
          priority: 10,
          weight: 100,
          rate_multiplier: 1,
          pricing_override: {},
          output_storage_rule: 'follow_global',
          status: 'active',
          schedulable: true,
          temp_unschedulable_until: null,
          temp_unschedulable_reason: '',
          last_used_at: null,
          last_error: '',
          notes: '特价优先号',
          created_at: new Date().toISOString(),
          updated_at: new Date().toISOString()
        } satisfies MediaAccount
      ],
      total: 1,
      page: 1,
      page_size: 20,
      model_coverage: [
        {
          logical_model: 'seedream-5.5',
          label: 'Seedream 5.5',
          active_accounts: 1,
          adapters: ['maitoken_seedream_eco']
        }
      ]
    })
    createAccountMock.mockImplementation(async (payload) => ({
      id: 702,
      ...payload,
      api_key_configured: true,
      api_key_masked: 'sk-***702',
      active_tasks: 0,
      pricing_override: {},
      temp_unschedulable_until: null,
      temp_unschedulable_reason: '',
      last_used_at: null,
      last_error: '',
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString()
    }) as MediaAccount)
    updateAccountMock.mockImplementation(async (id, payload) => ({
      id,
      ...payload,
      api_key_configured: true,
      api_key_masked: 'sk-***',
      active_tasks: 0,
      pricing_override: {},
      temp_unschedulable_until: null,
      temp_unschedulable_reason: '',
      last_used_at: null,
      last_error: '',
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString()
    }) as MediaAccount)
    getPricingConfigMock.mockResolvedValue(buildPricingResponse())
    updatePricingConfigMock.mockImplementation(async (cfg: YingzoPricingConfig) => cfg)
  })

  afterEach(() => {
    document.body.innerHTML = ''
    document.body.classList.remove('modal-open')
  })

  it('registers maitoken_seedream_eco adapter and seedream-5.5 3K metadata in fallback image catalog', () => {
    const official = DEFAULT_IMAGE_ADAPTERS.find((a) => a.type === 'maitoken')
    expect(official).toBeTruthy()
    expect(official?.default_base_url).toBe('https://api.mai-token.com')
    expect(official?.description).toContain('8.29M px')
    expect(official?.description).not.toContain('high')
    expect(zh.admin.videoAccounts.imageAdapters.maitoken.description).toContain('8.29M px')
    expect(zh.admin.videoAccounts.imageAdapters.maitoken.description).not.toContain('high')
    expect(zh.admin.videoAccounts.modal.seedream3kRoutingHint).toContain('3840x2160')
    expect(zh.admin.videoAccounts.modal.seedream3kRoutingHint).not.toContain('high')
    expect(en.admin.videoAccounts.imageAdapters.maitoken.description).toContain('8.29M px')
    expect(en.admin.videoAccounts.imageAdapters.maitoken.description).not.toContain('high')
    expect(en.admin.videoAccounts.modal.seedream3kRoutingHint).toContain('3840x2160')
    expect(en.admin.videoAccounts.modal.seedream3kRoutingHint).not.toContain('high')
    expect(official?.default_upstream_models).toEqual({
      'seedream-5.5': 'seedream-5.5'
    })
    expect(official?.default_model_resolutions).toEqual({
      'seedream-5.5': ['1K', '1.5K', '2K', '3K']
    })

    const eco = DEFAULT_IMAGE_ADAPTERS.find((a) => a.type === 'maitoken_seedream_eco')
    expect(eco).toBeTruthy()
    expect(eco?.name).toBe('MaiToken（特价渠道）')
    expect(eco?.default_base_url).toBe('https://api.mai-token.com')
    expect(eco?.default_models).toEqual(['seedream-5.5'])
    expect(eco?.recommended_models).toEqual(['seedream-5.5'])
    expect(eco?.default_upstream_models).toEqual({
      'seedream-5.5': 'doubao-seedream-5.5'
    })
    expect(eco?.default_model_resolutions).toEqual({
      'seedream-5.5': ['1K', '1.5K', '2K', '3K']
    })

    const seedream = DEFAULT_IMAGE_MODELS.find((m) => m.id === 'seedream-5.5')
    expect(seedream).toBeTruthy()
    expect(seedream?.resolutions).toEqual(['1K', '1.5K', '2K', '3K'])
    expect(seedream?.supported_adapters).toEqual(['maitoken', 'maitoken_seedream_eco'])
    expect(seedream?.pricing_summary).toContain('3K')
  })

  it.each(['zh', 'en'] as const)(
    'renders MaiToken Eco accounts and creates a maitoken_seedream_eco account with 3K & doubao-seedream-5.5 (%s)',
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

        // 列表页应展示特价渠道徽章与 3K 分辨率信息
        const expectedShortName =
          locale === 'zh'
            ? zh.admin.videoAccounts.imageAdapters.maitoken_seedream_eco.shortName
            : en.admin.videoAccounts.imageAdapters.maitoken_seedream_eco.shortName
        expect(wrapper.text()).toContain(expectedShortName)
        expect(wrapper.text()).toContain('Seedream 5.5')
        expect(wrapper.text()).toContain('3K')

        // 打开新建图片账号弹窗
        const addLabel =
          locale === 'zh'
            ? zh.admin.videoAccounts.actions.addImageAccount
            : en.admin.videoAccounts.actions.addImageAccount
        const addBtn = wrapper.findAll('button').find((btn) => btn.text().includes(addLabel))
        expect(addBtn).toBeTruthy()
        await addBtn!.trigger('click')
        await flushPromises()

        const dialog = document.body.querySelector('[role="dialog"]')!
        expect(dialog).not.toBeNull()

        const ecoName =
          locale === 'zh'
            ? zh.admin.videoAccounts.imageAdapters.maitoken_seedream_eco.name
            : en.admin.videoAccounts.imageAdapters.maitoken_seedream_eco.name
        const ecoBtn = Array.from(dialog.querySelectorAll('button')).find((btn) =>
          btn.textContent?.includes(ecoName)
        )
        expect(ecoBtn).toBeTruthy()
        ecoBtn!.click()
        await flushPromises()

        const baseUrlInput = dialog.querySelector('input[type="url"]') as HTMLInputElement
        expect(baseUrlInput.value).toBe('https://api.mai-token.com')

        const expectedHint =
          locale === 'zh'
            ? zh.admin.videoAccounts.modal.seedream3kRoutingHint
            : en.admin.videoAccounts.modal.seedream3kRoutingHint
        expect(dialog.textContent).toContain(expectedHint)

        const nameInput = dialog.querySelector('input[type="text"]') as HTMLInputElement
        const apiKeyInput = dialog.querySelector('input[type="password"]') as HTMLInputElement
        nameInput.value = 'MaiToken-Seedream-Eco-02'
        nameInput.dispatchEvent(new Event('input', { bubbles: true }))
        apiKeyInput.value = 'sk-seedream-eco-secret'
        apiKeyInput.dispatchEvent(new Event('input', { bubbles: true }))
        await flushPromises()

        const form = dialog.querySelector('#video-account-form') as HTMLFormElement
        form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
        await flushPromises()

        expect(createAccountMock).toHaveBeenCalledTimes(1)
        expect(createAccountMock).toHaveBeenCalledWith(
          expect.objectContaining({
            name: 'MaiToken-Seedream-Eco-02',
            modality: 'image',
            adapter_type: 'maitoken_seedream_eco',
            base_url: 'https://api.mai-token.com',
            api_key: 'sk-seedream-eco-secret',
            supported_models: [
              expect.objectContaining({
                logical_model: 'seedream-5.5',
                upstream_model: 'doubao-seedream-5.5',
                allowed_resolutions: ['1K', '1.5K', '2K', '3K'],
                enabled: true
              })
            ]
          })
        )
        expect(showSuccessMock).toHaveBeenCalledTimes(1)
        expect(showErrorMock).not.toHaveBeenCalled()
        expect(errorSpy).not.toHaveBeenCalled()
        expect(warnSpy).not.toHaveBeenCalled()

        wrapper.unmount()
      } finally {
        warnSpy.mockRestore()
        errorSpy.mockRestore()
      }
    }
  )

  it('allows enabling 3K resolution when editing an existing official maitoken image account', async () => {
    const i18n = createRealI18n('zh')
    const catalog = defaultCatalogForModality('image')

    const legacyOfficialAccount: MediaAccount = {
      id: 709,
      name: 'MaiToken-Seedream-Official-01',
      modality: 'image',
      adapter_type: 'maitoken',
      base_url: 'https://api.mai-token.com',
      api_key_configured: true,
      api_key_masked: 'sk-***709',
      supported_models: [
        {
          logical_model: 'seedream-5.5',
          upstream_model: '',
          allowed_resolutions: ['1K', '1.5K', '2K'],
          enabled: true
        }
      ],
      concurrency_limit: 5,
      active_tasks: 0,
      priority: 50,
      weight: 100,
      rate_multiplier: 1,
      pricing_override: {},
      output_storage_rule: 'follow_global',
      status: 'active',
      schedulable: true,
      temp_unschedulable_until: null,
      temp_unschedulable_reason: '',
      last_used_at: null,
      last_error: '',
      notes: '',
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString()
    }

    const wrapper = mount(VideoAccountModal, {
      attachTo: document.body,
      props: {
        show: true,
        account: legacyOfficialAccount,
        catalog,
        groups: [],
        defaultModality: 'image'
      },
      global: {
        plugins: [i18n],
        stubs: { Transition: TransitionPassthrough }
      }
    })
    await flushPromises()

    const dialog = document.body.querySelector('[role="dialog"]')!
    expect(dialog).not.toBeNull()
    expect(dialog.textContent).toContain(zh.admin.videoAccounts.modal.seedream3kRoutingHint)

    const advToggleBtn = Array.from(dialog.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes(zh.admin.videoAccounts.modal.advancedMappingTitle)
    )
    expect(advToggleBtn).toBeTruthy()
    advToggleBtn!.click()
    await flushPromises()

    const res3kBtn = Array.from(dialog.querySelectorAll('button')).find(
      (btn) => btn.textContent?.trim() === '3K'
    )
    expect(res3kBtn).toBeTruthy()
    res3kBtn!.click()
    await flushPromises()

    const form = dialog.querySelector('#video-account-form') as HTMLFormElement
    form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await flushPromises()

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0][1].supported_models).toEqual([
      expect.objectContaining({
        logical_model: 'seedream-5.5',
        upstream_model: 'seedream-5.5',
        allowed_resolutions: ['1K', '1.5K', '2K', '3K'],
        enabled: true
      })
    ])
    expect(showErrorMock).not.toHaveBeenCalled()

    wrapper.unmount()
  })

  it('displays, edits, discount-fills, and saves Seedream 5.5 3K pricing across tiers in YingzoPricingView', async () => {
    const i18n = createRealI18n('zh')
    const wrapper = mount(YingzoPricingView, {
      global: {
        plugins: [i18n],
        stubs: {
          AppLayout: AppLayoutStub,
          RouterLink: RouterLinkStub
        }
      }
    })
    await flushPromises()

    const imageTab = wrapper.findAll('button').find((btn) => btn.text().includes('图片模型'))
    expect(imageTab).toBeTruthy()
    await imageTab!.trigger('click')
    await flushPromises()

    // 验证顶部说明与 Seedream 5.5 卡片的 1K/1.5K、2K、3K 标签及默认价格
    expect(wrapper.text()).toContain('Seedream 5.5 支持 1K / 1.5K / 2K / 3K')
    expect(wrapper.text()).toContain('1K / 1.5K 分辨率')
    expect(wrapper.text()).toContain('2K 分辨率')
    expect(wrapper.text()).toContain('3K 分辨率')

    const findSeedreamCard = () =>
      wrapper
        .findAll('.card')
        .find((c) => c.text().includes('Seedream 5.5') && c.text().includes('seedream-5.5'))!
    const findWildcardCard = () =>
      wrapper.findAll('.card').find((c) => c.text().includes('兜底默认图片定价'))!
    const findResInput = (card: ReturnType<typeof findSeedreamCard>, labelText: string) => {
      const boxes = card.findAll('div.rounded-lg')
      const target = boxes.find((box) => box.find('label').text().includes(labelText))
      expect(target).toBeTruthy()
      return target!.find('input[type="number"]')
    }

    const yingzoCard = findSeedreamCard()
    expect((findResInput(yingzoCard, '1K / 1.5K 分辨率').element as HTMLInputElement).value).toBe('0.25')
    expect((findResInput(yingzoCard, '2K 分辨率').element as HTMLInputElement).value).toBe('0.45')
    expect((findResInput(yingzoCard, '3K 分辨率').element as HTMLInputElement).value).toBe('0.65')

    // 验证存量兜底 * 缺失 3K 时自动回退 0.7（不会展示 0）
    const yingzoWildcardCard = findWildcardCard()
    expect((findResInput(yingzoWildcardCard, '3K').element as HTMLInputElement).value).toBe('0.7')

    // 切换 VIP 档：未配置 3K 时自动继承 yingzo 档 0.65，修改为 0.58
    const vipTab = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes('VIP') && !btn.text().includes('SVIP'))
    expect(vipTab).toBeTruthy()
    await vipTab!.trigger('click')
    await flushPromises()

    const vipCard = findSeedreamCard()
    const vip3kInput = findResInput(vipCard, '3K 分辨率')
    expect((vip3kInput.element as HTMLInputElement).value).toBe('0.65')
    await vip3kInput.setValue('0.58')
    await flushPromises()

    // 切换 SVIP 档并点击「一键填充当前档」（默认 0.85 倍率：0.65 * 0.85 = 0.55）
    const svipTab = wrapper.findAll('button').find((btn) => btn.text().includes('SVIP'))
    expect(svipTab).toBeTruthy()
    await svipTab!.trigger('click')
    await flushPromises()

    const fillBtn = wrapper.findAll('button').find((btn) => btn.text().includes('一键填充当前档'))
    expect(fillBtn).toBeTruthy()
    await fillBtn!.trigger('click')
    await flushPromises()

    const svipCard = findSeedreamCard()
    expect((findResInput(svipCard, '3K 分辨率').element as HTMLInputElement).value).toBe('0.55')
    // 兜底 * 缺失 3K 时按 0.7 * 0.85 = 0.6 自动补齐（非 0）
    const svipWildcardCard = findWildcardCard()
    expect((findResInput(svipWildcardCard, '3K').element as HTMLInputElement).value).toBe('0.6')

    // 保存全部配置并校验 payload 完整包含 3K
    const saveBtn = wrapper.findAll('button').find((btn) => btn.text().includes('保存全部配置'))
    expect(saveBtn).toBeTruthy()
    await saveBtn!.trigger('click')
    await flushPromises()

    expect(updatePricingConfigMock).toHaveBeenCalledTimes(1)
    const saved = updatePricingConfigMock.mock.calls[0][0] as YingzoPricingConfig
    expect(saved.tiers.yingzo.images['seedream-5.5'].resolution_prices).toEqual({
      '1K': 0.25,
      '2K': 0.45,
      '3K': 0.65
    })
    expect(saved.tiers.vip.images['seedream-5.5'].resolution_prices).toEqual({
      '1K': 0.22,
      '2K': 0.4,
      '3K': 0.58
    })
    expect(saved.tiers.svip.images['seedream-5.5'].resolution_prices).toEqual({
      '1K': 0.21,
      '2K': 0.38,
      '3K': 0.55
    })
    expect(saved.tiers.svip.images['*'].resolution_prices).toEqual({
      '1K': 0.26,
      '2K': 0.43,
      '3K': 0.6,
      '4K': 0.77,
      '8K': 1.53
    })
    expect(showErrorMock).not.toHaveBeenCalled()

    wrapper.unmount()
  })
})
