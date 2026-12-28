import { defineComponent } from 'vue'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import type {
  OfficialSkillDetail,
  OfficialSkillItem,
  OfficialSkillParsedPreview
} from '@/api/admin/officialSkills'
import OfficialSkillsView from '@/views/admin/OfficialSkillsView.vue'

const {
  listMock,
  getByIdMock,
  parsePackageMock,
  createMock,
  updateMock,
  setEnabledMock,
  removeMock,
  downloadMock,
  showSuccessMock,
  showErrorMock
} = vi.hoisted(() => ({
  listMock: vi.fn(),
  getByIdMock: vi.fn(),
  parsePackageMock: vi.fn(),
  createMock: vi.fn(),
  updateMock: vi.fn(),
  setEnabledMock: vi.fn(),
  removeMock: vi.fn(),
  downloadMock: vi.fn(),
  showSuccessMock: vi.fn(),
  showErrorMock: vi.fn()
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showSuccess: showSuccessMock,
    showError: showErrorMock,
    cachedPublicSettings: null
  })
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    officialSkills: {
      list: listMock,
      getById: getByIdMock,
      parsePackage: parsePackageMock,
      create: createMock,
      update: updateMock,
      setEnabled: setEnabledMock,
      remove: removeMock,
      download: downloadMock
    }
  }
}))

const AppLayoutStub = defineComponent({
  name: 'AppLayout',
  template: '<div class="app-layout-stub"><slot /></div>'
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

const sampleSkill: OfficialSkillItem = {
  id: 11,
  slug: 'film-cinematography',
  display_name: '电影摄影指导',
  description: '院线级运镜、焦段畸变与布光专家技能',
  category: '摄影运镜',
  version: '1.2.0',
  changelog: '新增变焦推轨与低光暗面布光指南',
  enabled: true,
  recommended: true,
  sort_order: 100,
  package_size: 8420,
  content_sha256: 'a1b2c3d4e5f67890a1b2c3d4e5f67890a1b2c3d4e5f67890a1b2c3d4e5f67890',
  file_count: 3,
  created_at: '2026-12-28T10:00:00Z',
  updated_at: '2026-12-28T12:00:00Z'
}

const sampleSkillDetail: OfficialSkillDetail = {
  ...sampleSkill,
  skill_md: '---\nname: film-cinematography\ndescription: 院线级运镜指南\n---\n\n# 电影摄影指导\n',
  files: [
    { path: 'SKILL.md', size: 2048 },
    { path: 'references/lighting.md', size: 4096 },
    { path: 'references/lenses.md', size: 2276 }
  ]
}

describe('OfficialSkillsView admin integration', () => {
  const createObjectURLMock = vi.fn(() => 'blob:mock-skill-zip')
  const revokeObjectURLMock = vi.fn()

  beforeEach(() => {
    vi.clearAllMocks()
    listMock.mockResolvedValue({ items: [sampleSkill] })
    getByIdMock.mockResolvedValue(sampleSkillDetail)
    parsePackageMock.mockResolvedValue({
      slug: 'film-directing',
      display_name: '电影导演调度',
      description: '自动解析出的导演调度描述',
      category: '导演调度',
      version: '1.5.0',
      changelog: '自动解析出的更新日志',
      recommended: true,
      sort_order: 60,
      package_size: 4096,
      content_sha256: 'feedface1234567890abcdef',
      file_count: 2,
      skill_md: '---\nname: film-directing\ndescription: 自动解析\n---\n',
      files: [
        { path: 'SKILL.md', size: 1024 },
        { path: 'references/guide.md', size: 3072 }
      ]
    } satisfies OfficialSkillParsedPreview)
    createMock.mockResolvedValue(sampleSkillDetail)
    updateMock.mockResolvedValue({ ...sampleSkillDetail, version: '1.2.1' })
    setEnabledMock.mockImplementation(async (id: number, enabled: boolean) => ({
      ...sampleSkill,
      id,
      enabled
    }))
    removeMock.mockResolvedValue(undefined)
    downloadMock.mockResolvedValue({
      blob: new Blob(['zip-bytes'], { type: 'application/zip' }),
      filename: 'film-cinematography-1.2.0.zip'
    })

    Object.defineProperty(URL, 'createObjectURL', {
      configurable: true,
      writable: true,
      value: createObjectURLMock
    })
    Object.defineProperty(URL, 'revokeObjectURL', {
      configurable: true,
      writable: true,
      value: revokeObjectURLMock
    })
  })

  afterEach(() => {
    document.body.innerHTML = ''
    document.body.classList.remove('modal-open')
  })

  it.each(['zh', 'en'] as const)(
    'renders official skills list and creates an inline SKILL.md skill with real vue-i18n (%s)',
    async (locale) => {
      const warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => {})
      const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
      try {
        const i18n = createRealI18n(locale)
        const dict = locale === 'zh' ? zh.admin.officialSkills : en.admin.officialSkills

        const wrapper = mount(OfficialSkillsView, {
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

        expect(listMock).toHaveBeenCalledTimes(1)
        expect(wrapper.text()).toContain('电影摄影指导')
        expect(wrapper.text()).toContain('film-cinematography')
        expect(wrapper.text()).toContain('v1.2.0')
        expect(wrapper.text()).toContain('a1b2c3d4e5f6')

        // 点击「新增技能」弹窗并切到在线编写 SKILL.md
        const createBtn = wrapper
          .findAll('button')
          .find((btn) => btn.text().includes(dict.actions.create))
        expect(createBtn).toBeTruthy()
        await createBtn!.trigger('click')
        await flushPromises()

        const dialog = document.body.querySelector('[role="dialog"]')!
        expect(dialog).not.toBeNull()

        const editorTabBtn = Array.from(dialog.querySelectorAll('button')).find((btn) =>
          btn.textContent?.includes(dict.modal.contentModes.editor)
        )
        expect(editorTabBtn).toBeTruthy()
        editorTabBtn!.click()
        await flushPromises()

        // 填写基本信息并插入标准模板
        const textInputs = dialog.querySelectorAll('input[type="text"]')
        const displayNameInput = textInputs[0] as HTMLInputElement
        const slugInput = textInputs[1] as HTMLInputElement
        displayNameInput.value = 'AI 视频提示词工程'
        displayNameInput.dispatchEvent(new Event('input', { bubbles: true }))
        slugInput.value = 'ai-video-prompt'
        slugInput.dispatchEvent(new Event('input', { bubbles: true }))
        await flushPromises()

        const templateBtn = Array.from(dialog.querySelectorAll('button')).find((btn) =>
          btn.textContent?.includes(dict.actions.insertTemplate)
        )
        expect(templateBtn).toBeTruthy()
        templateBtn!.click()
        await flushPromises()

        const form = dialog.querySelector('#official-skill-form') as HTMLFormElement
        form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
        await flushPromises()

        expect(createMock).toHaveBeenCalledTimes(1)
        expect(createMock).toHaveBeenCalledWith(
          expect.objectContaining({
            display_name: 'AI 视频提示词工程',
            slug: 'ai-video-prompt',
            version: '1.0.0',
            enabled: true,
            skill_md: expect.stringContaining('name: ai-video-prompt')
          })
        )
        expect(showSuccessMock).toHaveBeenCalledTimes(1)
        expect(showErrorMock).not.toHaveBeenCalled()
        expect(warnSpy).not.toHaveBeenCalled()
        expect(errorSpy).not.toHaveBeenCalled()

        wrapper.unmount()
      } finally {
        warnSpy.mockRestore()
        errorSpy.mockRestore()
      }
    }
  )

  it('edits an existing multi-file skill, bumps version, warns on inline edit, and saves', async () => {
    const i18n = createRealI18n('zh')
    const wrapper = mount(OfficialSkillsView, {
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

    const editBtn = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes(zh.admin.officialSkills.actions.editOrPublish))
    expect(editBtn).toBeTruthy()
    await editBtn!.trigger('click')
    await flushPromises()

    expect(getByIdMock).toHaveBeenCalledWith(11)
    const dialog = document.body.querySelector('[role="dialog"]')!
    expect(dialog).not.toBeNull()

    // 展开包内文件清单
    const filesToggleBtn = Array.from(dialog.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes('查看包内文件')
    )
    expect(filesToggleBtn).toBeTruthy()
    filesToggleBtn!.click()
    await flushPromises()
    expect(dialog.textContent).toContain('references/lighting.md')

    // 点击 +0.0.1 递增版本号（1.2.0 -> 1.2.1）
    const bumpBtn = Array.from(dialog.querySelectorAll('button')).find(
      (btn) => btn.textContent?.trim() === '+0.0.1'
    )
    expect(bumpBtn).toBeTruthy()
    bumpBtn!.click()
    await flushPromises()

    // 切到在线编辑 SKILL.md，断言出现多文件包提醒
    const inlineEditTab = Array.from(dialog.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes(zh.admin.officialSkills.modal.contentModes.editEditor)
    )
    expect(inlineEditTab).toBeTruthy()
    inlineEditTab!.click()
    await flushPromises()
    expect(dialog.textContent).toContain('当前技能包共包含 3 个文件')

    const form = dialog.querySelector('#official-skill-form') as HTMLFormElement
    form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await flushPromises()

    expect(updateMock).toHaveBeenCalledWith(
      11,
      expect.objectContaining({
        slug: 'film-cinematography',
        version: '1.2.1',
        skill_md: sampleSkillDetail.skill_md
      })
    )
    expect(showErrorMock).not.toHaveBeenCalled()

    wrapper.unmount()
  })

  it('supports toggling enabled state, downloading package, filtering, and confirmed deletion', async () => {
    const i18n = createRealI18n('zh')
    const wrapper = mount(OfficialSkillsView, {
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

    // 下载包（在 jsdom 中拦截 a.click 避免导航未实现日志）
    const anchorClickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    try {
      const downloadBtn = wrapper
        .findAll('button')
        .find((btn) => btn.text().includes(zh.admin.officialSkills.actions.download))
      expect(downloadBtn).toBeTruthy()
      await downloadBtn!.trigger('click')
      await flushPromises()
      expect(downloadMock).toHaveBeenCalledWith(11)
      expect(createObjectURLMock).toHaveBeenCalledTimes(1)
      expect(anchorClickSpy).toHaveBeenCalledTimes(1)
      expect(revokeObjectURLMock).toHaveBeenCalledTimes(1)
    } finally {
      anchorClickSpy.mockRestore()
    }

    // 切换状态开关
    const toggleBtn = wrapper.find('button[role="switch"]')
    expect(toggleBtn.exists()).toBe(true)
    await toggleBtn.trigger('click')
    await flushPromises()
    expect(setEnabledMock).toHaveBeenCalledWith(11, false)

    // 状态下拉筛选
    const selects = wrapper.findAll('select')
    await selects[1].setValue('disabled')
    await flushPromises()
    expect(listMock).toHaveBeenLastCalledWith(
      expect.objectContaining({
        enabled: false
      })
    )

    // 删除 + 二次确认
    const deleteBtn = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes(zh.admin.officialSkills.actions.delete))
    expect(deleteBtn).toBeTruthy()
    await deleteBtn!.trigger('click')
    await flushPromises()

    const confirmDialog = document.body.querySelector('[role="dialog"]')!
    expect(confirmDialog).not.toBeNull()
    expect(confirmDialog.textContent).toContain('film-cinematography')

    const confirmDeleteBtn = Array.from(confirmDialog.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes(zh.admin.officialSkills.confirmDelete.confirmText)
    )
    expect(confirmDeleteBtn).toBeTruthy()
    confirmDeleteBtn!.click()
    await flushPromises()

    expect(removeMock).toHaveBeenCalledWith(11)
    expect(showErrorMock).not.toHaveBeenCalled()

    wrapper.unmount()
  })

  it('auto-parses uploaded zip in create modal, populates fields, and switches to update when slug exists', async () => {
    parsePackageMock.mockResolvedValueOnce({
      slug: 'film-cinematography',
      display_name: '电影摄影指导 Pro',
      description: '新版自动解析简介',
      category: '摄影运镜',
      version: '1.3.0',
      changelog: '优化暗面布光指南',
      recommended: true,
      sort_order: 120,
      package_size: 9200,
      content_sha256: '11223344556677889900aabb',
      file_count: 3,
      skill_md: '---\nname: film-cinematography\ndescription: 新版\n---\n',
      files: [
        { path: 'SKILL.md', size: 2200 },
        { path: 'references/lighting.md', size: 4000 },
        { path: 'references/lenses.md', size: 3000 }
      ],
      existing_id: 11,
      existing_version: '1.2.0'
    } satisfies OfficialSkillParsedPreview)

    const i18n = createRealI18n('zh')
    const wrapper = mount(OfficialSkillsView, {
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

    const createBtn = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes(zh.admin.officialSkills.actions.create))
    await createBtn!.trigger('click')
    await flushPromises()

    const dialog = document.body.querySelector('[role="dialog"]')!
    const fileInput = dialog.querySelector('input[type="file"]') as HTMLInputElement
    const zipFile = new File(['PK'], 'film-cinematography.zip', { type: 'application/zip' })
    Object.defineProperty(fileInput, 'files', { value: [zipFile], configurable: true })
    fileInput.dispatchEvent(new Event('change', { bubbles: true }))
    await flushPromises()

    expect(parsePackageMock).toHaveBeenCalledWith(zipFile)

    // 校验已自动填入表单且弹出同名冲突切换按钮
    const textInputs = dialog.querySelectorAll('input[type="text"]')
    expect((textInputs[0] as HTMLInputElement).value).toBe('电影摄影指导 Pro')
    expect((textInputs[1] as HTMLInputElement).value).toBe('film-cinematography')
    expect((textInputs[2] as HTMLInputElement).value).toBe('摄影运镜')
    expect((textInputs[3] as HTMLInputElement).value).toBe('1.3.0')
    expect(dialog.textContent).toContain('112233445566')
    expect(dialog.textContent).toContain('当前版本 v1.2.0')

    const switchBtn = Array.from(dialog.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes(zh.admin.officialSkills.actions.switchToUpdateExisting)
    )
    expect(switchBtn).toBeTruthy()
    switchBtn!.click()
    await flushPromises()

    expect(getByIdMock).toHaveBeenCalledWith(11)

    const form = dialog.querySelector('#official-skill-form') as HTMLFormElement
    form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await flushPromises()

    expect(updateMock).toHaveBeenCalledWith(
      11,
      expect.objectContaining({
        slug: 'film-cinematography',
        display_name: '电影摄影指导 Pro',
        version: '1.3.0',
        file: zipFile
      })
    )
    expect(createMock).not.toHaveBeenCalled()
    expect(showErrorMock).not.toHaveBeenCalled()

    wrapper.unmount()
  })

  it('batch-imports multiple packages with auto-parse, inline edits, create + update flows', async () => {
    const newZip = new File(['PK-new'], 'film-art-direction.zip', { type: 'application/zip' })
    const existingZip = new File(['PK-upd'], 'film-cinematography.zip', {
      type: 'application/zip'
    })
    const brokenZip = new File(['bad'], 'broken.zip', { type: 'application/zip' })

    parsePackageMock.mockImplementation(async (file: File) => {
      if (file.name === 'film-art-direction.zip') {
        return {
          slug: 'film-art-direction',
          display_name: '美术指导',
          description: '院线美术概念设计',
          category: '美术概念',
          version: '1.0.0',
          changelog: '首发版本',
          recommended: false,
          sort_order: 20,
          package_size: 2048,
          content_sha256: 'aaaa1111bbbb2222',
          file_count: 1,
          skill_md: '---\nname: film-art-direction\n---\n',
          files: [{ path: 'SKILL.md', size: 2048 }]
        } satisfies OfficialSkillParsedPreview
      }
      if (file.name === 'film-cinematography.zip') {
        return {
          slug: 'film-cinematography',
          display_name: '电影摄影指导',
          description: '升级版摄影指南',
          category: '摄影运镜',
          version: '1.4.0',
          changelog: '新增低光布光',
          recommended: true,
          sort_order: 100,
          package_size: 8800,
          content_sha256: 'cccc3333dddd4444',
          file_count: 3,
          skill_md: '---\nname: film-cinematography\n---\n',
          files: [{ path: 'SKILL.md', size: 2200 }],
          existing_id: 11,
          existing_version: '1.2.0'
        } satisfies OfficialSkillParsedPreview
      }
      throw { message: '缺少必填 SKILL.md frontmatter name' }
    })

    const i18n = createRealI18n('zh')
    const wrapper = mount(OfficialSkillsView, {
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

    const batchBtn = wrapper
      .findAll('button')
      .find((btn) => btn.text().includes(zh.admin.officialSkills.actions.batchImport))
    expect(batchBtn).toBeTruthy()
    await batchBtn!.trigger('click')
    await flushPromises()

    const dialog = document.body.querySelector('[role="dialog"]')!
    expect(dialog).not.toBeNull()

    const fileInput = dialog.querySelector('input[type="file"][multiple]') as HTMLInputElement
    expect(fileInput).not.toBeNull()
    Object.defineProperty(fileInput, 'files', {
      value: [newZip, existingZip, brokenZip],
      configurable: true
    })
    fileInput.dispatchEvent(new Event('change', { bubbles: true }))
    await flushPromises()

    expect(parsePackageMock).toHaveBeenCalledTimes(3)
    expect(dialog.textContent).toContain('film-art-direction')
    expect(dialog.textContent).toContain('更新已有 v1.2.0')
    expect(dialog.textContent).toContain('缺少必填 SKILL.md frontmatter name')

    const importBtn = Array.from(dialog.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes('一键导入（2 项）')
    )
    expect(importBtn).toBeTruthy()
    importBtn!.click()
    await flushPromises()

    expect(createMock).toHaveBeenCalledTimes(1)
    expect(createMock).toHaveBeenCalledWith(
      expect.objectContaining({
        slug: 'film-art-direction',
        display_name: '美术指导',
        category: '美术概念',
        version: '1.0.0',
        enabled: true,
        file: newZip
      })
    )
    expect(updateMock).toHaveBeenCalledTimes(1)
    expect(updateMock).toHaveBeenCalledWith(
      11,
      expect.objectContaining({
        slug: 'film-cinematography',
        version: '1.4.0',
        file: existingZip
      })
    )
    expect(showSuccessMock).toHaveBeenCalledWith('批量导入完成：已成功导入 2 个官方技能')
    expect(showErrorMock).not.toHaveBeenCalled()

    wrapper.unmount()
  })
})
