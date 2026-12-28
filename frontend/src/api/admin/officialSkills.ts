/**
 * Admin Official Skills API
 * 管理面向 WauleFlow 客户端分发的官方技能库（列表、详情、上传/在线编辑、启停、下载、删除）
 */

import { apiClient } from '../client'

export interface OfficialSkillItem {
  id: number
  slug: string
  display_name: string
  description: string
  category: string
  version: string
  changelog: string
  enabled: boolean
  recommended: boolean
  sort_order: number
  package_size: number
  content_sha256: string
  file_count: number
  created_at: string
  updated_at: string
}

export interface OfficialSkillFileEntry {
  path: string
  size: number
}

export interface OfficialSkillDetail extends OfficialSkillItem {
  skill_md: string
  files: OfficialSkillFileEntry[]
}

export interface OfficialSkillParsedPreview {
  slug: string
  display_name: string
  description: string
  category: string
  version: string
  changelog: string
  recommended: boolean
  sort_order: number
  package_size: number
  content_sha256: string
  file_count: number
  skill_md: string
  files: OfficialSkillFileEntry[]
  existing_id?: number
  existing_version?: string
}

export interface ListOfficialSkillsParams {
  search?: string
  category?: string
  enabled?: boolean | ''
}

export interface ListOfficialSkillsResponse {
  items: OfficialSkillItem[]
}

export interface CreateOfficialSkillPayload {
  slug?: string
  display_name?: string
  description?: string
  category?: string
  version?: string
  changelog?: string
  enabled?: boolean
  recommended?: boolean
  sort_order?: number
  file?: File | null
  skill_md?: string
}

export interface UpdateOfficialSkillPayload {
  slug?: string
  display_name?: string
  description?: string
  category?: string
  version?: string
  changelog?: string
  enabled?: boolean
  recommended?: boolean
  sort_order?: number
  file?: File | null
  skill_md?: string
}

export interface DownloadOfficialSkillResult {
  blob: Blob
  filename?: string
}

function normalizeOfficialSkillItem(raw: Partial<OfficialSkillItem> | null | undefined): OfficialSkillItem {
  const src = raw ?? {}
  return {
    id: Number(src.id ?? 0),
    slug: String(src.slug ?? ''),
    display_name: String(src.display_name ?? src.slug ?? ''),
    description: String(src.description ?? ''),
    category: String(src.category ?? ''),
    version: String(src.version ?? '1.0.0'),
    changelog: String(src.changelog ?? ''),
    enabled: Boolean(src.enabled),
    recommended: Boolean(src.recommended),
    sort_order: Number(src.sort_order ?? 0),
    package_size: Number(src.package_size ?? 0),
    content_sha256: String(src.content_sha256 ?? ''),
    file_count: Number(src.file_count ?? 1),
    created_at: String(src.created_at ?? ''),
    updated_at: String(src.updated_at ?? '')
  }
}

function normalizeOfficialSkillDetail(raw: Partial<OfficialSkillDetail> | null | undefined): OfficialSkillDetail {
  const base = normalizeOfficialSkillItem(raw)
  const files = Array.isArray(raw?.files)
    ? raw.files.map((item) => ({
        path: String(item?.path ?? ''),
        size: Number(item?.size ?? 0)
      }))
    : []
  return {
    ...base,
    skill_md: typeof raw?.skill_md === 'string' ? raw.skill_md : '',
    files
  }
}

function normalizeOfficialSkillParsedPreview(
  raw: Partial<OfficialSkillParsedPreview> | null | undefined
): OfficialSkillParsedPreview {
  const src = raw ?? {}
  const files = Array.isArray(src.files)
    ? src.files.map((item) => ({
        path: String(item?.path ?? ''),
        size: Number(item?.size ?? 0)
      }))
    : []
  const existingIdNum = Number(src.existing_id ?? 0)
  const existingVersion =
    typeof src.existing_version === 'string' && src.existing_version.trim()
      ? src.existing_version.trim()
      : undefined
  return {
    slug: String(src.slug ?? ''),
    display_name: String(src.display_name ?? src.slug ?? ''),
    description: String(src.description ?? ''),
    category: String(src.category ?? ''),
    version: String(src.version ?? '1.0.0'),
    changelog: String(src.changelog ?? ''),
    recommended: Boolean(src.recommended),
    sort_order: Number(src.sort_order ?? 0),
    package_size: Number(src.package_size ?? 0),
    content_sha256: String(src.content_sha256 ?? ''),
    file_count: Number(src.file_count ?? files.length),
    skill_md: typeof src.skill_md === 'string' ? src.skill_md : '',
    files,
    ...(Number.isFinite(existingIdNum) && existingIdNum > 0 ? { existing_id: existingIdNum } : {}),
    ...(existingVersion ? { existing_version: existingVersion } : {})
  }
}

function buildOfficialSkillFormData(
  payload: CreateOfficialSkillPayload | UpdateOfficialSkillPayload
): FormData {
  const form = new FormData()
  if (payload.file) {
    form.append('file', payload.file)
  } else if (payload.skill_md !== undefined) {
    form.append('skill_md', payload.skill_md)
  }
  if (payload.slug !== undefined) {
    form.append('slug', payload.slug.trim())
  }
  if (payload.display_name !== undefined) {
    form.append('display_name', payload.display_name.trim())
  }
  if (payload.description !== undefined) {
    form.append('description', payload.description.trim())
  }
  if (payload.category !== undefined) {
    form.append('category', payload.category.trim())
  }
  if (payload.version !== undefined) {
    form.append('version', payload.version.trim())
  }
  if (payload.changelog !== undefined) {
    form.append('changelog', payload.changelog)
  }
  if (typeof payload.enabled === 'boolean') {
    form.append('enabled', String(payload.enabled))
  }
  if (typeof payload.recommended === 'boolean') {
    form.append('recommended', String(payload.recommended))
  }
  if (typeof payload.sort_order === 'number' && Number.isFinite(payload.sort_order)) {
    form.append('sort_order', String(Math.trunc(payload.sort_order)))
  }
  return form
}

function parseFilenameFromContentDisposition(headerValue: unknown): string | undefined {
  if (typeof headerValue !== 'string' || !headerValue.trim()) return undefined
  const utf8Match = headerValue.match(/filename\*=UTF-8''([^;]+)/i)
  if (utf8Match?.[1]) {
    try {
      return decodeURIComponent(utf8Match[1].trim().replace(/^"|"$/g, ''))
    } catch {
      return utf8Match[1].trim().replace(/^"|"$/g, '')
    }
  }
  const plainMatch = headerValue.match(/filename="?([^";]+)"?/i)
  return plainMatch?.[1]?.trim() || undefined
}

export async function list(params?: ListOfficialSkillsParams): Promise<ListOfficialSkillsResponse> {
  const query: Record<string, string> = {}
  if (params?.search?.trim()) {
    query.search = params.search.trim()
  }
  if (params?.category?.trim()) {
    query.category = params.category.trim()
  }
  if (typeof params?.enabled === 'boolean') {
    query.enabled = String(params.enabled)
  }
  const { data } = await apiClient.get<ListOfficialSkillsResponse | OfficialSkillItem[]>(
    '/admin/official-skills',
    { params: query }
  )
  const rawItems = Array.isArray(data) ? data : Array.isArray(data?.items) ? data.items : []
  return {
    items: rawItems.map((item) => normalizeOfficialSkillItem(item))
  }
}

export async function getById(id: number): Promise<OfficialSkillDetail> {
  const { data } = await apiClient.get<OfficialSkillDetail>(`/admin/official-skills/${id}`)
  return normalizeOfficialSkillDetail(data)
}

export async function parsePackage(file: File): Promise<OfficialSkillParsedPreview> {
  const form = new FormData()
  form.append('file', file)
  const { data } = await apiClient.post<OfficialSkillParsedPreview>(
    '/admin/official-skills/parse',
    form,
    {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: 120000
    }
  )
  return normalizeOfficialSkillParsedPreview(data)
}

export async function create(payload: CreateOfficialSkillPayload): Promise<OfficialSkillDetail> {
  const form = buildOfficialSkillFormData(payload)
  const { data } = await apiClient.post<OfficialSkillDetail>('/admin/official-skills', form, {
    headers: { 'Content-Type': 'multipart/form-data' },
    timeout: 120000
  })
  return normalizeOfficialSkillDetail(data)
}

export async function update(
  id: number,
  payload: UpdateOfficialSkillPayload
): Promise<OfficialSkillDetail> {
  if (payload.file) {
    const form = buildOfficialSkillFormData(payload)
    const { data } = await apiClient.put<OfficialSkillDetail>(`/admin/official-skills/${id}`, form, {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: 120000
    })
    return normalizeOfficialSkillDetail(data)
  }

  const body: Record<string, unknown> = {}
  if (payload.slug !== undefined) body.slug = payload.slug.trim()
  if (payload.display_name !== undefined) body.display_name = payload.display_name.trim()
  if (payload.description !== undefined) body.description = payload.description.trim()
  if (payload.category !== undefined) body.category = payload.category.trim()
  if (payload.version !== undefined) body.version = payload.version.trim()
  if (payload.changelog !== undefined) body.changelog = payload.changelog
  if (typeof payload.enabled === 'boolean') body.enabled = payload.enabled
  if (typeof payload.recommended === 'boolean') body.recommended = payload.recommended
  if (typeof payload.sort_order === 'number' && Number.isFinite(payload.sort_order)) {
    body.sort_order = Math.trunc(payload.sort_order)
  }
  if (payload.skill_md !== undefined) body.skill_md = payload.skill_md

  const { data } = await apiClient.put<OfficialSkillDetail>(`/admin/official-skills/${id}`, body, {
    timeout: 120000
  })
  return normalizeOfficialSkillDetail(data)
}

export async function setEnabled(id: number, enabled: boolean): Promise<OfficialSkillItem> {
  const { data } = await apiClient.patch<OfficialSkillItem>(`/admin/official-skills/${id}/enabled`, {
    enabled
  })
  return normalizeOfficialSkillItem(data)
}

export async function remove(id: number): Promise<void> {
  await apiClient.delete(`/admin/official-skills/${id}`)
}

export async function download(id: number): Promise<DownloadOfficialSkillResult> {
  const response = await apiClient.get<Blob>(`/admin/official-skills/${id}/download`, {
    responseType: 'blob',
    timeout: 120000
  })
  const headers = response.headers as Record<string, unknown> | undefined
  const disposition = headers?.['content-disposition'] ?? headers?.['Content-Disposition']
  return {
    blob: response.data,
    filename: parseFilenameFromContentDisposition(disposition)
  }
}

export const officialSkillsAPI = {
  list,
  getById,
  parsePackage,
  create,
  update,
  setEnabled,
  remove,
  download
}

export default officialSkillsAPI
