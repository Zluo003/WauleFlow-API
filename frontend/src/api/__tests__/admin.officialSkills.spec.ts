import { beforeEach, describe, expect, it, vi } from 'vitest'

const { getMock, postMock, putMock, patchMock, deleteMock } = vi.hoisted(() => ({
  getMock: vi.fn(),
  postMock: vi.fn(),
  putMock: vi.fn(),
  patchMock: vi.fn(),
  deleteMock: vi.fn()
}))

vi.mock('@/api/client', () => ({
  apiClient: {
    get: getMock,
    post: postMock,
    put: putMock,
    patch: patchMock,
    delete: deleteMock
  }
}))

import officialSkillsAPI from '@/api/admin/officialSkills'

describe('admin officialSkills API client', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('lists official skills with optional query filters', async () => {
    getMock.mockResolvedValue({
      data: {
        items: [
          {
            id: 1,
            slug: 'film-directing',
            display_name: '电影导演调度',
            description: '导演调度指南',
            category: '导演',
            version: '1.0.0',
            changelog: '',
            enabled: true,
            recommended: true,
            sort_order: 10,
            package_size: 1024,
            content_sha256: 'abc123',
            file_count: 1,
            created_at: '2026-12-28T00:00:00Z',
            updated_at: '2026-12-28T00:00:00Z'
          }
        ]
      }
    })

    const res = await officialSkillsAPI.list({
      search: ' 导演 ',
      category: '导演',
      enabled: true
    })

    expect(getMock).toHaveBeenCalledWith('/admin/official-skills', {
      params: { search: '导演', category: '导演', enabled: 'true' }
    })
    expect(res.items).toHaveLength(1)
    expect(res.items[0].slug).toBe('film-directing')
  })

  it('parses an uploaded skill package via multipart FormData', async () => {
    postMock.mockResolvedValue({
      data: {
        slug: 'film-directing',
        display_name: '电影导演调度',
        description: '院线级导演调度专家技能',
        category: '导演调度',
        version: '2.1.0',
        changelog: '新增景别控制',
        recommended: true,
        sort_order: 80,
        package_size: 4096,
        content_sha256: 'deadbeef0123456789',
        file_count: 2,
        skill_md: '---\nname: film-directing\n---',
        files: [
          { path: 'SKILL.md', size: 1024 },
          { path: 'references/blocking.md', size: 3072 }
        ],
        existing_id: 9,
        existing_version: '2.0.0'
      }
    })

    const zipFile = new File(['PK'], 'film-directing.zip', { type: 'application/zip' })
    const parsed = await officialSkillsAPI.parsePackage(zipFile)

    expect(postMock).toHaveBeenCalledTimes(1)
    const [url, body, config] = postMock.mock.calls[0]
    expect(url).toBe('/admin/official-skills/parse')
    expect(body).toBeInstanceOf(FormData)
    expect((body as FormData).get('file')).toBe(zipFile)
    expect(config).toEqual(
      expect.objectContaining({
        headers: { 'Content-Type': 'multipart/form-data' }
      })
    )
    expect(parsed.slug).toBe('film-directing')
    expect(parsed.version).toBe('2.1.0')
    expect(parsed.existing_id).toBe(9)
    expect(parsed.existing_version).toBe('2.0.0')
    expect(parsed.files).toHaveLength(2)
  })

  it('creates an official skill via multipart FormData with file upload', async () => {
    postMock.mockResolvedValue({
      data: {
        id: 2,
        slug: 'my-skill',
        display_name: 'My Skill',
        version: '1.0.0',
        enabled: true,
        recommended: false,
        sort_order: 5,
        skill_md: '---\nname: my-skill\n---',
        files: [{ path: 'SKILL.md', size: 22 }]
      }
    })

    const zipFile = new File(['zip-content'], 'my-skill.zip', { type: 'application/zip' })
    const res = await officialSkillsAPI.create({
      slug: 'my-skill',
      display_name: 'My Skill',
      version: '1.0.0',
      enabled: true,
      recommended: false,
      sort_order: 5,
      file: zipFile
    })

    expect(postMock).toHaveBeenCalledTimes(1)
    const [url, body, config] = postMock.mock.calls[0]
    expect(url).toBe('/admin/official-skills')
    expect(body).toBeInstanceOf(FormData)
    expect((body as FormData).get('file')).toBe(zipFile)
    expect((body as FormData).get('slug')).toBe('my-skill')
    expect((body as FormData).get('enabled')).toBe('true')
    expect(config).toEqual(
      expect.objectContaining({
        headers: { 'Content-Type': 'multipart/form-data' }
      })
    )
    expect(res.files).toEqual([{ path: 'SKILL.md', size: 22 }])
  })

  it('updates metadata/skill_md via JSON and file replacement via multipart FormData', async () => {
    putMock.mockResolvedValue({
      data: { id: 3, slug: 'edit-skill', version: '1.1.0', skill_md: '# v1.1', files: [] }
    })

    await officialSkillsAPI.update(3, {
      display_name: 'Edited Skill',
      version: '1.1.0',
      enabled: true,
      recommended: true,
      sort_order: 20
    })

    expect(putMock).toHaveBeenNthCalledWith(
      1,
      '/admin/official-skills/3',
      {
        display_name: 'Edited Skill',
        version: '1.1.0',
        enabled: true,
        recommended: true,
        sort_order: 20
      },
      expect.objectContaining({ timeout: 120000 })
    )

    const mdFile = new File(['---\nname: edit-skill\n---'], 'SKILL.md', { type: 'text/markdown' })
    await officialSkillsAPI.update(3, {
      version: '1.2.0',
      file: mdFile
    })

    const [url2, body2, config2] = putMock.mock.calls[1]
    expect(url2).toBe('/admin/official-skills/3')
    expect(body2).toBeInstanceOf(FormData)
    expect((body2 as FormData).get('file')).toBe(mdFile)
    expect(config2).toEqual(
      expect.objectContaining({
        headers: { 'Content-Type': 'multipart/form-data' }
      })
    )
  })

  it('toggles enabled status, removes skill, and downloads zip with parsed filename', async () => {
    patchMock.mockResolvedValue({ data: { id: 4, slug: 's1', enabled: false } })
    deleteMock.mockResolvedValue({})
    const blob = new Blob(['PK'], { type: 'application/zip' })
    getMock.mockResolvedValue({
      data: blob,
      headers: {
        'content-disposition': 'attachment; filename="s1-2.0.0.zip"'
      }
    })

    const toggled = await officialSkillsAPI.setEnabled(4, false)
    expect(patchMock).toHaveBeenCalledWith('/admin/official-skills/4/enabled', { enabled: false })
    expect(toggled.enabled).toBe(false)

    await officialSkillsAPI.remove(4)
    expect(deleteMock).toHaveBeenCalledWith('/admin/official-skills/4')

    const dl = await officialSkillsAPI.download(4)
    expect(getMock).toHaveBeenCalledWith('/admin/official-skills/4/download', {
      responseType: 'blob',
      timeout: 120000
    })
    expect(dl.blob).toBe(blob)
    expect(dl.filename).toBe('s1-2.0.0.zip')
  })
})
