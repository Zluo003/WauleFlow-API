/**
 * Admin Teams & Team Applications API endpoints
 * Manages team upgrade applications and active/suspended teams.
 */

import { apiClient } from '../client'

export type TeamApplicationStatus = 'pending' | 'approved' | 'rejected'
export type AdminTeamStatus = 'active' | 'suspended' | 'frozen' | 'disabled'

export interface TeamUserBrief {
  id?: number
  email?: string
  username?: string
}

export interface TeamApplicationItem {
  id: number
  user_id: number
  user_email?: string
  username?: string
  applicant?: TeamUserBrief
  team_name: string
  organization_name?: string
  reason?: string
  note?: string
  expected_members?: number
  status: TeamApplicationStatus | string
  reject_reason?: string
  reviewed_by?: number | null
  reviewed_at?: string | null
  team_id?: number | null
  created_at: string
  updated_at?: string
}

export interface AdminTeamItem {
  id: number
  name: string
  owner_user_id: number
  owner_email?: string
  owner_username?: string
  owner?: TeamUserBrief
  status: AdminTeamStatus | string
  max_members: number
  member_count?: number
  active_member_count?: number
  created_at: string
  updated_at?: string
}

export interface TeamPaginatedList<T> {
  items: T[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface ListTeamApplicationsParams {
  page?: number
  page_size?: number
  status?: string
  search?: string
}

export interface ListTeamsParams {
  page?: number
  page_size?: number
  status?: string
  search?: string
}

export interface ApproveTeamApplicationPayload {
  max_members?: number
}

export interface UpdateAdminTeamPayload {
  name?: string
  max_members?: number
  status?: 'active' | 'suspended'
}

function normalizePaginatedList<T>(
  raw: unknown,
  fallbackPage: number,
  fallbackPageSize: number
): TeamPaginatedList<T> {
  if (Array.isArray(raw)) {
    return {
      items: raw as T[],
      total: raw.length,
      page: fallbackPage,
      page_size: fallbackPageSize,
      pages: Math.max(1, Math.ceil(raw.length / Math.max(1, fallbackPageSize)))
    }
  }
  const obj = (raw ?? {}) as Record<string, unknown>
  const items = Array.isArray(obj.items)
    ? (obj.items as T[])
    : Array.isArray(obj.list)
      ? (obj.list as T[])
      : Array.isArray(obj.data)
        ? (obj.data as T[])
        : []
  const total = typeof obj.total === 'number' ? obj.total : items.length
  const page = typeof obj.page === 'number' ? obj.page : fallbackPage
  const pageSize = typeof obj.page_size === 'number' ? obj.page_size : fallbackPageSize
  const pages =
    typeof obj.pages === 'number'
      ? obj.pages
      : Math.max(1, Math.ceil(total / Math.max(1, pageSize)))

  return {
    items,
    total,
    page,
    page_size: pageSize,
    pages
  }
}

export async function listTeamApplications(
  params: ListTeamApplicationsParams = {}
): Promise<TeamPaginatedList<TeamApplicationItem>> {
  const page = params.page ?? 1
  const pageSize = params.page_size ?? 20
  const { data } = await apiClient.get<unknown>('/admin/team-applications', {
    params: {
      page,
      page_size: pageSize,
      ...(params.status ? { status: params.status } : {}),
      ...(params.search?.trim() ? { search: params.search.trim() } : {})
    }
  })
  return normalizePaginatedList<TeamApplicationItem>(data, page, pageSize)
}

export async function approveTeamApplication(
  id: number,
  payload?: ApproveTeamApplicationPayload
): Promise<unknown> {
  const { data } = await apiClient.post<unknown>(
    `/admin/team-applications/${id}/approve`,
    payload ?? {}
  )
  return data
}

export async function rejectTeamApplication(id: number, reason: string): Promise<unknown> {
  const trimmed = reason.trim()
  const { data } = await apiClient.post<unknown>(`/admin/team-applications/${id}/reject`, {
    reason: trimmed,
    reject_reason: trimmed
  })
  return data
}

export async function listTeams(
  params: ListTeamsParams = {}
): Promise<TeamPaginatedList<AdminTeamItem>> {
  const page = params.page ?? 1
  const pageSize = params.page_size ?? 20
  const { data } = await apiClient.get<unknown>('/admin/teams', {
    params: {
      page,
      page_size: pageSize,
      ...(params.status ? { status: params.status } : {}),
      ...(params.search?.trim() ? { search: params.search.trim() } : {})
    }
  })
  return normalizePaginatedList<AdminTeamItem>(data, page, pageSize)
}

export async function updateTeam(
  id: number,
  payload: UpdateAdminTeamPayload
): Promise<AdminTeamItem> {
  const { data } = await apiClient.patch<AdminTeamItem>(`/admin/teams/${id}`, payload)
  return data
}

export const teamsAPI = {
  listTeamApplications,
  approveTeamApplication,
  rejectTeamApplication,
  listTeams,
  updateTeam
}

export default teamsAPI
