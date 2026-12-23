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
import VideoAccountModal from '@/components/admin/account/VideoAccountModal.vue'
import YingzoPricingView from '@/views/admin/YingzoPricingView.vue'

const {
  getCatalogMock,
  createMediaAccountMock,
  updateMediaAccountMock,
  getAllGroupsMock,
  getPricingConfigMock,
  updatePricingConfigMock,
  showSuccessMock,
  showErrorMock,
  showWarningMock
} = vi.hoisted(() => ({
  getCatalogMock: vi.fn(),
  createMediaAccountMock: vi.fn(),
  updateMediaAccountMock: vi.fn(),
  getAllGroupsMock: vi.fn(),
  getPricingConfigMock: vi.fn(),
  updatePricingConfigMock: vi.fn(),
  showSuccessMock: vi.fn(),
  showErrorMock: vi.fn(),
  showWarningMock: vi.fn()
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
      create: createMediaAccountMock,
      update: updateMediaAccountMock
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
          'seedance-2.6-flash': {
            resolution_prices: {
              '480p': { without_video_ref: 0.052, with_video_ref: 0.104 },
              '720p': { without_video_ref: 0.078, with_video_ref: 0.156 },
              '1080p': { without_video_ref: 0.351, with_video_ref: 0.689 }
            }
          }
        },
        audios: {}
      },
      vip: {
        llm: { default_multiplier: 0.9, model_multipliers: {} },
        images: {},
        videos: {
          // 模拟存量 VIP 档尚未单独写入 480p，自动继承 yingzo 档 480p
          'seedance-2.6-flash': {
            resolution_prices: {
              '720p': { without_video_ref: 0.07, with_video_ref: 0.14 },
              '1080p': { without_video_ref: 0.31, with_video_ref: 0.62 }
            }
          }
        },
        audios: {}
      },
      svip: {
        llm: { default_multiplier: 0.8, model_multipliers: {} },
        images: {},
        videos: {
          'seedance-2.6-flash': {
            resolution_prices: {
              '480p': { without_video_ref: 0.042, with_video_ref: 0.083 },
              '720p': { without_video_ref: 0.062, with_video_ref: 0.125 },
              '1080p': { without_video_ref: 0.281, with_video_ref: 0.551 }
            }
          }
        },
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
        id: 'seedance-2.6-flash',
        label: 'Seedance 2.6 Flash',
        resolutions: ['480p', '720p', '1080p'],
        output_duration_only_billing: true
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

describe('Seedance 2.6 Flash 480p admin frontend support', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    const videoCatalog = defaultCatalogForModality('video')
    getCatalogMock.mockResolvedValue(videoCatalog)
    getAllGroupsMock.mockResolvedValue([])
    createMediaAccountMock.mockImplementation(async (payload) => ({
      id: 101,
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
    updateMediaAccountMock.mockImplementation(async (id, payload) => ({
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

  it('includes 480p in fallback catalog adapter defaults and model metadata', () => {
    const sdjAdapter = DEFAULT_MEDIA_ADAPTERS.find((a) => a.type === 'maitoken_sdj')
    expect(sdjAdapter?.default_model_resolutions?.['seedance-2.6-flash']).toEqual([
      '480p',
      '720p',
      '1080p'
    ])

    const flashModel = DEFAULT_VIDEO_MODELS.find((m) => m.id === 'seedance-2.6-flash')
    expect(flashModel?.resolutions).toEqual(['480p', '720p', '1080p'])
    expect(flashModel?.pricing_summary).toBe(
      '480p: ¥0.052/0.104/秒 · 720p: ¥0.078/0.156/秒 · 1080p: ¥0.351/0.689/秒'
    )
  })

  it('allows creating and editing maitoken_sdj accounts with 480p enabled for seedance-2.6-flash', async () => {
    const i18n = createRealI18n('zh')
    const catalog = defaultCatalogForModality('video')

    // 1. 新建 maitoken_sdj 账号时默认包含 480p/720p/1080p
    const createWrapper = mount(VideoAccountModal, {
      attachTo: document.body,
      props: {
        show: true,
        account: null,
        catalog,
        groups: [],
        defaultModality: 'video'
      },
      global: {
        plugins: [i18n],
        stubs: { Transition: TransitionPassthrough }
      }
    })
    await flushPromises()

    const dialog = document.body.querySelector('[role="dialog"]')!
    expect(dialog).not.toBeNull()

    const sdjBtn = Array.from(dialog.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes('MaiToken SDJ')
    )
    expect(sdjBtn).toBeTruthy()
    sdjBtn!.click()
    await flushPromises()

    const nameInput = dialog.querySelector('input[type="text"]') as HTMLInputElement
    const keyInput = dialog.querySelector('input[type="password"]') as HTMLInputElement
    nameInput.value = 'SDJ-Pool-01'
    nameInput.dispatchEvent(new Event('input', { bubbles: true }))
    keyInput.value = 'sk-sdj-secret'
    keyInput.dispatchEvent(new Event('input', { bubbles: true }))
    await flushPromises()

    const form = dialog.querySelector('#video-account-form') as HTMLFormElement
    form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await flushPromises()

    expect(createMediaAccountMock).toHaveBeenCalledTimes(1)
    const createdModels = createMediaAccountMock.mock.calls[0][0].supported_models as Array<{
      logical_model: string
      allowed_resolutions: string[]
    }>
    const flashBinding = createdModels.find((m) => m.logical_model === 'seedance-2.6-flash')
    expect(flashBinding?.allowed_resolutions).toEqual(['480p', '720p', '1080p'])
    createWrapper.unmount()

    // 2. 编辑存量仅配置了 720p/1080p 的账号：展开高级设置可勾选 480p 并按序保存
    const legacyAccount: MediaAccount = {
      id: 88,
      name: 'SDJ-Legacy',
      modality: 'video',
      adapter_type: 'maitoken_sdj',
      base_url: 'https://api.mai-token.com',
      api_key_configured: true,
      api_key_masked: 'sk-***88',
      supported_models: [
        {
          logical_model: 'seedance-2.6-flash',
          upstream_model: 'sdj-2.6-flash',
          allowed_resolutions: ['720p', '1080p'],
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

    const editWrapper = mount(VideoAccountModal, {
      attachTo: document.body,
      props: {
        show: true,
        account: legacyAccount,
        catalog,
        groups: [],
        defaultModality: 'video'
      },
      global: {
        plugins: [i18n],
        stubs: { Transition: TransitionPassthrough }
      }
    })
    await flushPromises()

    const editDialog = document.body.querySelector('[role="dialog"]')!
    const advToggleBtn = Array.from(editDialog.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes(zh.admin.videoAccounts.modal.advancedMappingTitle)
    )
    expect(advToggleBtn).toBeTruthy()
    advToggleBtn!.click()
    await flushPromises()

    const res480Btn = Array.from(editDialog.querySelectorAll('button')).find(
      (btn) => btn.textContent?.trim() === '480p'
    )
    expect(res480Btn).toBeTruthy()
    res480Btn!.click()
    await flushPromises()

    const editForm = editDialog.querySelector('#video-account-form') as HTMLFormElement
    editForm.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await flushPromises()

    expect(updateMediaAccountMock).toHaveBeenCalledTimes(1)
    expect(updateMediaAccountMock.mock.calls[0][1].supported_models).toEqual([
      expect.objectContaining({
        logical_model: 'seedance-2.6-flash',
        allowed_resolutions: ['480p', '720p', '1080p']
      })
    ])
    editWrapper.unmount()
  })

  it('displays and edits seedance-2.6-flash 480p prices across yingzo, vip, and svip tiers in YingzoPricingView', async () => {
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

    // 切换到「视频模型」分栏
    const videoTab = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes('视频'))
    expect(videoTab).toBeTruthy()
    await videoTab!.trigger('click')
    await flushPromises()

    // 断言卡片展示 480p / 720p / 1080p 且 yingzo 档 480p 默认单价与 5 秒示例正确
    expect(wrapper.text()).toContain('支持分辨率：480p / 720p / 1080p')
    const rows = wrapper.findAll('tbody tr')
    const row480 = rows.find((tr) => tr.find('td').text().trim() === '480p')
    expect(row480).toBeTruthy()
    const yingzoInputs = row480!.findAll('input[type="number"]')
    expect((yingzoInputs[0].element as HTMLInputElement).value).toBe('0.052')
    expect((yingzoInputs[1].element as HTMLInputElement).value).toBe('0.104')
    expect(row480!.text()).toContain('¥0.26')
    expect(row480!.text()).toContain('¥0.52')

    // 切换至 SVIP 档，验证展示独立 480p 价格
    const svipTab = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes('SVIP'))
    expect(svipTab).toBeTruthy()
    await svipTab!.trigger('click')
    await flushPromises()

    const svipRow480 = wrapper
      .findAll('tbody tr')
      .find((tr) => tr.find('td').text().trim() === '480p')!
    const svipInputs = svipRow480.findAll('input[type="number"]')
    expect((svipInputs[0].element as HTMLInputElement).value).toBe('0.042')
    expect((svipInputs[1].element as HTMLInputElement).value).toBe('0.083')

    // 切换至 VIP 档：未单独配 480p 时自动继承 yingzo 档 0.052 / 0.104，修改后保存应写入 VIP 档且保留 720p/1080p
    const vipTab = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes('VIP') && !btn.text().includes('SVIP'))
    expect(vipTab).toBeTruthy()
    await vipTab!.trigger('click')
    await flushPromises()

    const vipRow480 = wrapper
      .findAll('tbody tr')
      .find((tr) => tr.find('td').text().trim() === '480p')!
    const vipInputs = vipRow480.findAll('input[type="number"]')
    expect((vipInputs[0].element as HTMLInputElement).value).toBe('0.052')
    expect((vipInputs[1].element as HTMLInputElement).value).toBe('0.104')

    await vipInputs[0].setValue('0.046')
    await vipInputs[1].setValue('0.092')
    await flushPromises()

    const saveBtn = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes('保存全部配置'))
    expect(saveBtn).toBeTruthy()
    await saveBtn!.trigger('click')
    await flushPromises()

    expect(updatePricingConfigMock).toHaveBeenCalledTimes(1)
    const savedConfig = updatePricingConfigMock.mock.calls[0][0] as YingzoPricingConfig
    expect(savedConfig.tiers.vip.videos['seedance-2.6-flash'].resolution_prices).toEqual({
      '480p': { without_video_ref: 0.046, with_video_ref: 0.092 },
      '720p': { without_video_ref: 0.07, with_video_ref: 0.14 },
      '1080p': { without_video_ref: 0.31, with_video_ref: 0.62 }
    })
    expect(showSuccessMock).toHaveBeenCalledTimes(1)
    expect(showErrorMock).not.toHaveBeenCalled()

    wrapper.unmount()
  })
})
