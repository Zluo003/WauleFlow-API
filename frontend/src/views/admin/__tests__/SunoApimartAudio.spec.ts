import { defineComponent } from 'vue'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import {
  DEFAULT_AUDIO_ADAPTERS,
  DEFAULT_AUDIO_MODELS,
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
    meta: { modality: 'audio' },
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

function buildAudioPricingResponse(): YingzoAdminPricingResponse {
  const config: YingzoPricingConfig = {
    version: 1,
    currency: 'CNY',
    tiers: {
      yingzo: {
        llm: { default_multiplier: 1, model_multipliers: {} },
        images: {},
        videos: {},
        audios: {
          'seed-audio-1.5': { no_video: 0.05, with_video: 0.1 },
          'suno-v6': { price_per_request: 0.8 },
          'suno-v6.1': { price_per_request: 1.0 }
        }
      },
      vip: {
        llm: { default_multiplier: 0.9, model_multipliers: {} },
        images: {},
        videos: {},
        audios: {
          'seed-audio-1.5': { no_video: 0.045, with_video: 0.09 },
          'suno-v6': { price_per_request: 0.72 }
          // suno-v6.1 留空，验证自动继承 yingzo 档 1.00
        }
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
    video_models: [],
    audio_models: [
      {
        id: 'seed-audio-1.5',
        label: 'Seed Audio 1.5',
        billing_mode: 'per_second',
        scenarios: ['text-reading', 'omni-dubbing'],
        voice_count: 143,
        supports_voice_design: true
      },
      {
        id: 'suno-v6',
        label: 'Suno V6',
        billing_mode: 'per_request',
        supports_music_generation: true
      },
      {
        id: 'suno-v6.1',
        label: 'Suno V6.1',
        billing_mode: 'per_request',
        supports_music_generation: true
      }
    ],
    tier_groups: [
      { tier: 'yingzo', group_id: 1, name: 'yingzo' },
      { tier: 'vip', group_id: 2, name: 'vip' },
      { tier: 'svip', group_id: 3, name: 'svip' }
    ]
  }
}

describe('APIMart Suno V6 / V6.1 admin frontend integration', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    const audioCatalog = defaultCatalogForModality('audio')
    getCatalogMock.mockResolvedValue(audioCatalog)
    getAllGroupsMock.mockResolvedValue([])
    listAccountsMock.mockResolvedValue({
      items: [
        {
          id: 501,
          name: 'APIMart-Music-01',
          modality: 'audio',
          adapter_type: 'apimart',
          base_url: 'https://api.apimart.ai',
          api_key_configured: true,
          api_key_masked: 'am-***01',
          supported_models: [
            { logical_model: 'suno-v6', upstream_model: 'ai-music', allowed_resolutions: [], enabled: true },
            { logical_model: 'suno-v6.1', upstream_model: 'ai-music', allowed_resolutions: [], enabled: true }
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
        { logical_model: 'suno-v6', label: 'Suno V6', active_accounts: 1, adapters: ['apimart'] },
        { logical_model: 'suno-v6.1', label: 'Suno V6.1', active_accounts: 1, adapters: ['apimart'] }
      ]
    })
    createAccountMock.mockImplementation(async (payload) => ({
      id: 502,
      ...payload,
      api_key_configured: true,
      api_key_masked: 'am-***02',
      active_tasks: 0,
      pricing_override: {},
      temp_unschedulable_until: null,
      temp_unschedulable_reason: '',
      last_used_at: null,
      last_error: '',
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString()
    }) as MediaAccount)
    getPricingConfigMock.mockResolvedValue(buildAudioPricingResponse())
    updatePricingConfigMock.mockImplementation(async (cfg: YingzoPricingConfig) => cfg)
  })

  afterEach(() => {
    document.body.innerHTML = ''
    document.body.classList.remove('modal-open')
  })

  it('registers apimart adapter and Suno V6 / V6.1 (excluding wild/mini) in fallback audio catalog', () => {
    const apimart = DEFAULT_AUDIO_ADAPTERS.find((a) => a.type === 'apimart')
    expect(apimart).toBeTruthy()
    expect(apimart?.default_base_url).toBe('https://api.apimart.ai')
    expect(apimart?.default_models).toEqual(['suno-v6', 'suno-v6.1'])
    expect(apimart?.recommended_models).toEqual(['suno-v6', 'suno-v6.1'])

    const sunoModels = DEFAULT_AUDIO_MODELS.filter((m) => m.family === 'suno')
    expect(sunoModels.map((m) => m.id)).toEqual(['suno-v6', 'suno-v6.1'])
    expect(sunoModels.every((m) => m.billing_mode === 'per_request')).toBe(true)
    expect(sunoModels.every((m) => m.supports_music_generation === true)).toBe(true)
    expect(sunoModels[0].pricing_summary).toBe('¥0.80/次')
    expect(sunoModels[1].pricing_summary).toBe('¥1.00/次')
    expect(sunoModels[0].music_limits).toEqual({
      prompt_max_chars: 3000,
      lyrics_max_chars: 5000,
      style_max_chars: 1000,
      title_max_chars: 80,
      negative_tags_max_chars: 1000,
      min_duration_seconds: 10,
      max_duration_seconds: 360
    })
  })

  it.each(['zh', 'en'] as const)(
    'renders APIMart audio accounts and creates Suno V6/V6.1 account with real vue-i18n (%s)',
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

        // 列表页应显示 APIMart 适配器短名及 Suno V6 / V6.1 覆盖胶囊
        expect(wrapper.text()).toContain(locale === 'zh' ? 'APIMart 音乐' : 'APIMart Music')
        expect(wrapper.text()).toContain('Suno V6')
        expect(wrapper.text()).toContain('Suno V6.1')

        // 点击「添加音频账号」打开弹窗
        const addLabel = locale === 'zh' ? '添加音频账号' : 'Add Audio Account'
        const addBtn = wrapper
          .findAll('button')
          .find((btn) => btn.text().includes(addLabel))
        expect(addBtn).toBeTruthy()
        await addBtn!.trigger('click')
        await flushPromises()

        const dialog = document.body.querySelector('[role="dialog"]')!
        expect(dialog).not.toBeNull()

        // 选中 APIMart 音频适配器
        const apimartBtn = Array.from(dialog.querySelectorAll('button')).find((btn) =>
          btn.textContent?.includes('APIMart')
        )
        expect(apimartBtn).toBeTruthy()
        apimartBtn!.click()
        await flushPromises()

        const baseUrlInput = dialog.querySelector('input[type="url"]') as HTMLInputElement
        expect(baseUrlInput.value).toBe('https://api.apimart.ai')

        // 校验卡片文案、Suno 图标、按次计费徽章与音乐徽章
        expect(dialog.textContent).toContain('Suno V6')
        expect(dialog.textContent).toContain('Suno V6.1')
        expect(dialog.textContent).toContain(locale === 'zh' ? '按次计费' : 'Per-request')
        expect(dialog.textContent).toContain(
          locale === 'zh' ? 'AI 音乐 / 歌词创作' : 'AI Music / Lyrics'
        )
        expect(dialog.querySelectorAll('svg.model-icon').length).toBeGreaterThanOrEqual(2)

        const nameInput = dialog.querySelector('input[type="text"]') as HTMLInputElement
        const apiKeyInput = dialog.querySelector('input[type="password"]') as HTMLInputElement
        nameInput.value = 'APIMart-Music-02'
        nameInput.dispatchEvent(new Event('input', { bubbles: true }))
        apiKeyInput.value = 'am-secret-key'
        apiKeyInput.dispatchEvent(new Event('input', { bubbles: true }))
        await flushPromises()

        const form = dialog.querySelector('#video-account-form') as HTMLFormElement
        form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
        await flushPromises()

        expect(createAccountMock).toHaveBeenCalledTimes(1)
        expect(createAccountMock).toHaveBeenCalledWith(
          expect.objectContaining({
            name: 'APIMart-Music-02',
            modality: 'audio',
            adapter_type: 'apimart',
            base_url: 'https://api.apimart.ai',
            api_key: 'am-secret-key',
            supported_models: [
              expect.objectContaining({ logical_model: 'suno-v6', enabled: true }),
              expect.objectContaining({ logical_model: 'suno-v6.1', enabled: true })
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

  it('supports both per_second and per_request audio models across tiers and batch discount fill in YingzoPricingView', async () => {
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

    // 切换到「音频模型」分栏
    const audioTab = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes('音频模型'))
    expect(audioTab).toBeTruthy()
    await audioTab!.trigger('click')
    await flushPromises()

    // 同屏兼容展示 Seed Audio 1.5（元/秒）与 Suno V6 / V6.1（元/次）
    expect(wrapper.text()).toContain('Seed Audio 1.5')
    expect(wrapper.text()).toContain('无参考视频（no_video）')
    expect(wrapper.text()).toContain('Suno V6')
    expect(wrapper.text()).toContain('Suno V6.1')
    expect(wrapper.text()).toContain('按次生成（price_per_request）')
    expect(wrapper.findAll('svg.model-icon').length).toBeGreaterThanOrEqual(2)

    // 切到 VIP 档：校验 suno-v6 展示独立价 0.72，suno-v6.1 继承 yingzo 档 1.00，并修改 suno-v6.1 后保存
    const vipTab = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes('VIP') && !btn.text().includes('SVIP'))
    expect(vipTab).toBeTruthy()
    await vipTab!.trigger('click')
    await flushPromises()

    const cards = wrapper.findAll('.card')
    const sunoV6Card = cards.find((c) => c.text().includes('suno-v6') && !c.text().includes('suno-v6.1'))!
    const sunoV61Card = cards.find((c) => c.text().includes('suno-v6.1'))!
    expect((sunoV6Card.find('input[type="number"]').element as HTMLInputElement).value).toBe('0.72')
    expect((sunoV61Card.find('input[type="number"]').element as HTMLInputElement).value).toBe('1')

    await sunoV61Card.find('input[type="number"]').setValue('0.88')
    await flushPromises()

    // 切到 SVIP 档，设置折扣系数 0.8 并点击「一键填充当前档」
    const svipTab = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes('SVIP'))
    expect(svipTab).toBeTruthy()
    await svipTab!.trigger('click')
    await flushPromises()

    const ratioInput = wrapper.find('input[step="0.05"]')
    await ratioInput.setValue('0.8')
    const fillBtn = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes('一键填充当前档'))
    expect(fillBtn).toBeTruthy()
    await fillBtn!.trigger('click')
    await flushPromises()

    const saveBtn = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes('保存全部配置'))
    expect(saveBtn).toBeTruthy()
    await saveBtn!.trigger('click')
    await flushPromises()

    expect(updatePricingConfigMock).toHaveBeenCalledTimes(1)
    const saved = updatePricingConfigMock.mock.calls[0][0] as YingzoPricingConfig
    expect(saved.tiers.vip.audios['suno-v6.1']).toEqual({ price_per_request: 0.88 })
    expect(saved.tiers.vip.audios['seed-audio-1.5']).toEqual({ no_video: 0.045, with_video: 0.09 })
    expect(saved.tiers.svip.audios['suno-v6']).toEqual({ price_per_request: 0.64 })
    expect(saved.tiers.svip.audios['suno-v6.1']).toEqual({ price_per_request: 0.8 })
    expect(saved.tiers.svip.audios['seed-audio-1.5']).toEqual({ no_video: 0.04, with_video: 0.08 })
    expect(showErrorMock).not.toHaveBeenCalled()

    wrapper.unmount()
  })
})
