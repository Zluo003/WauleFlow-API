import { defineComponent } from 'vue'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import {
  DEFAULT_MEDIA_ADAPTERS,
  DEFAULT_VIDEO_MODELS,
  defaultCatalogForModality,
  type MediaAccount
} from '@/api/admin/mediaAccounts'
import type { YingzoAdminPricingResponse, YingzoPricingConfig } from '@/api/admin/yingzoPricing'
import VideoAccountsView from '@/views/admin/VideoAccountsView.vue'
import YingzoPricingView from '@/views/admin/YingzoPricingView.vue'

const {
  getCatalogMock,
  listAccountsMock,
  createAccountMock,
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
    meta: { modality: 'video' },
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
      create: createAccountMock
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
        images: {},
        videos: {
          'kling-4.5-preview-eco': {
            billing_mode: 'per_second',
            resolution_prices: {
              '480p': { without_video_ref: 0.25, with_video_ref: 0.25 },
              '1080p': { without_video_ref: 0.75, with_video_ref: 0.75 }
            }
          },
          'happywan-eco': {
            billing_mode: 'per_second',
            resolution_prices: {
              '480p': { without_video_ref: 0.15, with_video_ref: 0.15 },
              '720p': { without_video_ref: 0.3, with_video_ref: 0.3 },
              '1080p': { without_video_ref: 0.5, with_video_ref: 0.5 }
            }
          },
          'magi-2.5-eco': {
            billing_mode: 'per_second',
            resolution_prices: {
              '1080p': { without_video_ref: 0.6, with_video_ref: 0.6 }
            }
          },
          happywan: {
            resolution_prices: {
              '480p': { without_video_ref: 0.3, with_video_ref: 0.3 },
              '720p': { without_video_ref: 0.6, with_video_ref: 0.6 },
              '1080p': { without_video_ref: 1.0, with_video_ref: 1.0 }
            }
          }
        },
        audios: {}
      },
      vip: {
        llm: { default_multiplier: 0.9, model_multipliers: {} },
        images: {},
        videos: {
          'kling-4.5-preview-eco': {
            resolution_prices: {
              '1080p': { without_video_ref: 0.68, with_video_ref: 0.68 }
            }
          }
        },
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
    image_models: [],
    video_models: [
      {
        id: 'kling-4.5-preview-eco',
        label: 'Kling 4.5 Preview 特价',
        resolutions: ['480p', '1080p'],
        output_duration_only_billing: true,
        supports_per_request_billing: true
      },
      {
        id: 'happywan-eco',
        label: 'HappyWan 特价',
        resolutions: ['480p', '720p', '1080p'],
        supports_per_request_billing: true
      },
      {
        id: 'magi-2.5-eco',
        label: 'Magi-2.5 特价',
        resolutions: ['1080p'],
        supports_per_request_billing: true
      },
      {
        id: 'happywan',
        label: 'HappyWan',
        resolutions: ['480p', '720p', '1080p']
      }
    ],
    audio_models: [],
    tier_groups: [
      { tier: 'yingzo', group_id: 1, name: 'yingzo' },
      { tier: 'vip', group_id: 2, name: 'vip' },
      { tier: 'svip', group_id: 3, name: 'svip' }
    ]
  }
}

describe('NSKeven video adapter & Kling 4.5 Preview Eco admin frontend integration', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    const videoCatalog = defaultCatalogForModality('video')
    getCatalogMock.mockResolvedValue(videoCatalog)
    getAllGroupsMock.mockResolvedValue([])
    listAccountsMock.mockResolvedValue({
      items: [
        {
          id: 601,
          name: 'NSKeven-Kling-Eco-01',
          modality: 'video',
          adapter_type: 'nskeven',
          base_url: 'https://newapi.nskeven.uk',
          api_key_configured: true,
          api_key_masked: 'sk-***601',
          supported_models: [
            {
              logical_model: 'kling-4.5-preview-eco',
              upstream_model: 'kling-4.5-preview',
              allowed_resolutions: ['480p', '1080p'],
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
        } satisfies MediaAccount
      ],
      total: 1,
      page: 1,
      page_size: 20,
      model_coverage: [
        {
          logical_model: 'kling-4.5-preview-eco',
          label: 'Kling 4.5 Preview 特价',
          active_accounts: 1,
          adapters: ['nskeven']
        }
      ]
    })
    createAccountMock.mockImplementation(async (payload) => ({
      id: 602,
      ...payload,
      api_key_configured: true,
      api_key_masked: 'sk-***602',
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

  it('registers nskeven adapter and eco video model metadata (kling-4.5-preview-eco, happywan-eco & magi-2.5-eco) in fallback video catalog', () => {
    const adapter = DEFAULT_MEDIA_ADAPTERS.find((a) => a.type === 'nskeven')
    expect(adapter).toBeTruthy()
    expect(adapter?.default_base_url).toBe('https://newapi.nskeven.uk')
    expect(adapter?.default_models).toEqual(['kling-4.5-preview-eco', 'happywan-eco', 'magi-2.5-eco'])
    expect(adapter?.recommended_models).toEqual(['kling-4.5-preview-eco', 'happywan-eco', 'magi-2.5-eco'])
    expect(adapter?.default_upstream_models).toEqual({
      'kling-4.5-preview-eco': 'kling-4.5-preview',
      'happywan-eco': 'happywan-nn',
      'magi-2.5-eco': 'magi-2.5'
    })
    expect(adapter?.default_model_resolutions).toEqual({
      'kling-4.5-preview-eco': ['480p', '1080p'],
      'happywan-eco': ['480p', '720p', '1080p'],
      'magi-2.5-eco': ['1080p']
    })

    const model = DEFAULT_VIDEO_MODELS.find((m) => m.id === 'kling-4.5-preview-eco')
    expect(model).toBeTruthy()
    expect(model?.label).toBe('Kling 4.5 Preview 特价')
    expect(model?.family).toBe('kling')
    expect(model?.min_duration).toBe(4)
    expect(model?.max_duration).toBe(45)
    expect(model?.resolutions).toEqual(['480p', '1080p'])
    expect(model?.ratios).toEqual(['16:9', '4:3', '1:1', '3:4', '9:16', '21:9'])
    expect(model?.supports_audio).toBe(true)
    expect(model?.supports_retake).toBe(false)
    expect(model?.supports_draft_mode).toBe(false)
    expect(model?.supported_adapters).toEqual(['nskeven', 'vipprompt'])

    const vippromptAdapter = DEFAULT_MEDIA_ADAPTERS.find((a) => a.type === 'vipprompt')
    expect(vippromptAdapter).toBeTruthy()
    expect(vippromptAdapter?.default_base_url).toBe('https://vipprompt.cn')
    expect(vippromptAdapter?.default_models).toEqual([
      'kling-4.5-preview-eco',
      'happywan-eco',
      'happywan-prime-eco',
      'seedance-2.6-eco',
      'seedance-2.6-flash-eco'
    ])
    expect(vippromptAdapter?.default_upstream_models).toEqual({
      'kling-4.5-preview-eco': 'Lz-kling-4.5-条',
      'happywan-eco': 'happywan-官key',
      'happywan-prime-eco': 'happywan-prime-官key',
      'seedance-2.6-eco': 'Lz-sd-2.6',
      'seedance-2.6-flash-eco': 'Lz-sd-2.6-flash'
    })
    expect(vippromptAdapter?.default_model_resolutions).toEqual({
      'kling-4.5-preview-eco': ['480p', '1080p'],
      'happywan-eco': ['480p', '720p', '1080p'],
      'happywan-prime-eco': ['480p', '720p', '1080p'],
      'seedance-2.6-eco': ['720p', '1080p', '4k'],
      'seedance-2.6-flash-eco': ['480p', '720p', '1080p']
    })

    const happyWanEco = DEFAULT_VIDEO_MODELS.find((m) => m.id === 'happywan-eco')
    expect(happyWanEco).toBeTruthy()
    expect(happyWanEco?.label).toBe('HappyWan 特价')
    expect(happyWanEco?.family).toBe('happywan')
    expect(happyWanEco?.min_duration).toBe(4)
    expect(happyWanEco?.max_duration).toBe(45)
    expect(happyWanEco?.resolutions).toEqual(['480p', '720p', '1080p'])
    expect(happyWanEco?.ratios).toEqual(['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive'])
    expect(happyWanEco?.supports_audio).toBe(true)
    expect(happyWanEco?.supports_retake).toBe(true)
    expect(happyWanEco?.supports_draft_mode).toBe(false)
    expect(happyWanEco?.supported_adapters).toEqual(['nskeven', 'vipprompt'])

    const happyWanPrimeEco = DEFAULT_VIDEO_MODELS.find((m) => m.id === 'happywan-prime-eco')
    expect(happyWanPrimeEco).toBeTruthy()
    expect(happyWanPrimeEco?.label).toBe('HappyWan Prime 特价')
    expect(happyWanPrimeEco?.family).toBe('happywan')
    expect(happyWanPrimeEco?.min_duration).toBe(4)
    expect(happyWanPrimeEco?.max_duration).toBe(45)
    expect(happyWanPrimeEco?.resolutions).toEqual(['480p', '720p', '1080p'])
    expect(happyWanPrimeEco?.ratios).toEqual(['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive'])
    expect(happyWanPrimeEco?.supports_audio).toBe(true)
    expect(happyWanPrimeEco?.supports_retake).toBe(true)
    expect(happyWanPrimeEco?.supports_draft_mode).toBe(false)
    expect(happyWanPrimeEco?.supported_adapters).toEqual(['vipprompt'])

    const seedance26Eco = DEFAULT_VIDEO_MODELS.find((m) => m.id === 'seedance-2.6-eco')
    expect(seedance26Eco).toBeTruthy()
    expect(seedance26Eco?.label).toBe('Seedance 2.6 特价')
    expect(seedance26Eco?.family).toBe('seedance')
    expect(seedance26Eco?.min_duration).toBe(4)
    expect(seedance26Eco?.max_duration).toBe(30)
    expect(seedance26Eco?.resolutions).toEqual(['720p', '1080p', '4k'])
    expect(seedance26Eco?.ratios).toEqual(['16:9', '9:16', '1:1', '4:3', '3:4', '21:9'])
    expect(seedance26Eco?.supports_audio).toBe(true)
    expect(seedance26Eco?.supports_retake).toBe(true)
    expect(seedance26Eco?.supports_draft_mode).toBe(false)
    expect(seedance26Eco?.supported_adapters).toEqual(['vipprompt'])

    const seedance26FlashEco = DEFAULT_VIDEO_MODELS.find((m) => m.id === 'seedance-2.6-flash-eco')
    expect(seedance26FlashEco).toBeTruthy()
    expect(seedance26FlashEco?.label).toBe('Seedance 2.6 Flash 特价')
    expect(seedance26FlashEco?.family).toBe('seedance')
    expect(seedance26FlashEco?.min_duration).toBe(4)
    expect(seedance26FlashEco?.max_duration).toBe(30)
    expect(seedance26FlashEco?.resolutions).toEqual(['480p', '720p', '1080p'])
    expect(seedance26FlashEco?.ratios).toEqual(['16:9', '9:16', '1:1', '4:3', '3:4', '21:9'])
    expect(seedance26FlashEco?.supports_audio).toBe(true)
    expect(seedance26FlashEco?.supports_retake).toBe(true)
    expect(seedance26FlashEco?.supports_draft_mode).toBe(false)
    expect(seedance26FlashEco?.supported_adapters).toEqual(['vipprompt'])

    const magi25Eco = DEFAULT_VIDEO_MODELS.find((m) => m.id === 'magi-2.5-eco')
    expect(magi25Eco).toBeTruthy()
    expect(magi25Eco?.label).toBe('Magi-2.5 特价')
    expect(magi25Eco?.family).toBe('magi')
    expect(magi25Eco?.min_duration).toBe(4)
    expect(magi25Eco?.max_duration).toBe(30)
    expect(magi25Eco?.resolutions).toEqual(['1080p'])
    expect(magi25Eco?.ratios).toEqual(['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive'])
    expect(magi25Eco?.supports_audio).toBe(true)
    expect(magi25Eco?.supports_retake).toBe(true)
    expect(magi25Eco?.supports_draft_mode).toBe(false)
    expect(magi25Eco?.supported_adapters).toEqual(['nskeven'])
  })

  it.each(['zh', 'en'] as const)(
    'renders NSKeven accounts and creates a kling-4.5-preview-eco video account with real vue-i18n (%s)',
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

        expect(wrapper.text()).toContain('NSKeven')
        expect(wrapper.text()).toContain('Kling 4.5 特价')

        const addLabel = locale === 'zh' ? '添加视频账号' : 'Add Video Account'
        const addBtn = wrapper.findAll('button').find((btn) => btn.text().includes(addLabel))
        expect(addBtn).toBeTruthy()
        await addBtn!.trigger('click')
        await flushPromises()

        const dialog = document.body.querySelector('[role="dialog"]')!
        expect(dialog).not.toBeNull()

        const nskevenBtn = Array.from(dialog.querySelectorAll('button')).find((btn) =>
          btn.textContent?.includes('NSKeven')
        )
        expect(nskevenBtn).toBeTruthy()
        nskevenBtn!.click()
        await flushPromises()

        const baseUrlInput = dialog.querySelector('input[type="url"]') as HTMLInputElement
        expect(baseUrlInput.value).toBe('https://newapi.nskeven.uk')
        expect(dialog.textContent).toContain('Kling 4.5 Preview 特价')
        expect(dialog.textContent).toContain('HappyWan 特价')
        expect(dialog.textContent).toContain('Magi-2.5 特价')
        expect(dialog.textContent).toContain('kling-4.5-preview-1080p')
        expect(dialog.textContent).toContain('happywan-nn')
        expect(dialog.textContent).toContain('magi-2.5')
        expect(dialog.textContent).toContain(
          locale === 'zh' ? '不支持 480p 样片转 1080p 正片' : '480p-to-1080p draft upgrade is not supported'
        )

        const nameInput = dialog.querySelector('input[type="text"]') as HTMLInputElement
        const apiKeyInput = dialog.querySelector('input[type="password"]') as HTMLInputElement
        nameInput.value = 'NSKeven-Pool-02'
        nameInput.dispatchEvent(new Event('input', { bubbles: true }))
        apiKeyInput.value = 'sk-nskeven-secret'
        apiKeyInput.dispatchEvent(new Event('input', { bubbles: true }))
        await flushPromises()

        const form = dialog.querySelector('#video-account-form') as HTMLFormElement
        form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
        await flushPromises()

        expect(createAccountMock).toHaveBeenCalledTimes(1)
        expect(createAccountMock).toHaveBeenCalledWith(
          expect.objectContaining({
            name: 'NSKeven-Pool-02',
            modality: 'video',
            adapter_type: 'nskeven',
            base_url: 'https://newapi.nskeven.uk',
            api_key: 'sk-nskeven-secret',
            supported_models: expect.arrayContaining([
              expect.objectContaining({
                logical_model: 'kling-4.5-preview-eco',
                allowed_resolutions: ['480p', '1080p'],
                enabled: true
              }),
              expect.objectContaining({
                logical_model: 'happywan-eco',
                upstream_model: 'happywan-nn',
                allowed_resolutions: ['480p', '720p', '1080p'],
                enabled: true
              }),
              expect.objectContaining({
                logical_model: 'magi-2.5-eco',
                upstream_model: 'magi-2.5',
                allowed_resolutions: ['1080p'],
                enabled: true
              })
            ])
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

  it('displays and saves eco video models (kling-4.5-preview-eco & happywan-eco) with per-request billing toggle across tiers', async () => {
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

    const videoTab = wrapper.findAll('button').find((btn) => btn.text().includes('视频模型'))
    expect(videoTab).toBeTruthy()
    await videoTab!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Kling 4.5 Preview 特价')
    expect(wrapper.text()).toContain('HappyWan 特价')
    expect(wrapper.text()).toContain('Magi-2.5 特价')
    expect(wrapper.text()).toContain('happywan-eco')
    expect(wrapper.text()).toContain('magi-2.5-eco')

    const cards = wrapper.findAll('.card').filter((c) => c.find('table').exists())
    const klingCard = cards.find((c) => c.text().includes('kling-4.5-preview-eco'))!
    const happyWanEcoCard = cards.find((c) => c.text().includes('happywan-eco'))!
    const magi25EcoCard = cards.find((c) => c.text().includes('magi-2.5-eco'))!
    const happyWanOfficialCard = cards.find(
      (c) => c.text().includes('HappyWan') && !c.text().includes('happywan-eco')
    )!
    expect(klingCard).toBeTruthy()
    expect(happyWanEcoCard).toBeTruthy()
    expect(magi25EcoCard).toBeTruthy()
    expect(happyWanOfficialCard).toBeTruthy()

    // 仅特价视频模型提供「按秒计费 / 按次计费」切换按钮，常规模型不提供
    expect(klingCard.find('[role="group"]').exists()).toBe(true)
    expect(happyWanEcoCard.find('[role="group"]').exists()).toBe(true)
    expect(magi25EcoCard.find('[role="group"]').exists()).toBe(true)
    expect(happyWanOfficialCard.find('[role="group"]').exists()).toBe(false)

    // 将 HappyWan 特价切换为「按次计费」并配置 1080p 按次单价
    const perReqBtn = happyWanEcoCard.findAll('button').find((b) => b.text().trim() === '按次计费')!
    expect(perReqBtn).toBeTruthy()
    await perReqBtn.trigger('click')
    await flushPromises()

    expect(happyWanEcoCard.text()).toContain('无参考视频单价（元 / 次）')
    expect(happyWanEcoCard.text()).toContain('按次计费（不随时长变化）')

    const hw1080Row = happyWanEcoCard.findAll('tbody tr').find((tr) => tr.find('td').text().trim() === '1080p')!
    const hw1080Inputs = hw1080Row.findAll('input[type="number"]')
    await hw1080Inputs[0].setValue('2.5')
    await hw1080Inputs[1].setValue('3.8')
    await flushPromises()

    const row480 = klingCard.findAll('tbody tr').find((tr) => tr.find('td').text().trim() === '480p')!
    const row1080 = klingCard.findAll('tbody tr').find((tr) => tr.find('td').text().trim() === '1080p')!
    expect((row480.findAll('input[type="number"]')[0].element as HTMLInputElement).value).toBe('0.25')
    expect((row1080.findAll('input[type="number"]')[0].element as HTMLInputElement).value).toBe('0.75')

    // 切换 VIP 档：happywan-eco 同步处于按次计费；kling-4.5-preview-eco 480p 继承 0.25，修改后保存
    const vipTab = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes('VIP') && !btn.text().includes('SVIP'))
    await vipTab!.trigger('click')
    await flushPromises()

    expect(happyWanEcoCard.text()).toContain('无参考视频单价（元 / 次）')

    const vipRow480 = klingCard.findAll('tbody tr').find((tr) => tr.find('td').text().trim() === '480p')!
    const vipInputs480 = vipRow480.findAll('input[type="number"]')
    expect((vipInputs480[0].element as HTMLInputElement).value).toBe('0.25')
    await vipInputs480[0].setValue('0.22')
    await vipInputs480[1].setValue('0.22')
    await flushPromises()

    const saveBtn = wrapper.findAll('button').find((btn) => btn.text().includes('保存全部配置'))
    await saveBtn!.trigger('click')
    await flushPromises()

    expect(updatePricingConfigMock).toHaveBeenCalledTimes(1)
    const saved = updatePricingConfigMock.mock.calls[0][0] as YingzoPricingConfig
    expect(saved.tiers.yingzo.videos['happywan-eco'].billing_mode).toBe('per_request')
    expect(saved.tiers.vip.videos['happywan-eco'].billing_mode).toBe('per_request')
    expect(saved.tiers.svip.videos['happywan-eco'].billing_mode).toBe('per_request')
    expect(saved.tiers.yingzo.videos['happywan-eco'].resolution_prices['1080p']).toEqual({
      without_video_ref: 2.5,
      with_video_ref: 3.8
    })
    expect(saved.tiers.vip.videos['kling-4.5-preview-eco'].resolution_prices).toEqual({
      '480p': { without_video_ref: 0.22, with_video_ref: 0.22 },
      '1080p': { without_video_ref: 0.68, with_video_ref: 0.68 }
    })
    expect(showErrorMock).not.toHaveBeenCalled()

    wrapper.unmount()
  })
})
