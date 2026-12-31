/**
 * Admin HTTP/HTTPS (80/443) IP ban management API.
 */

import { apiClient } from '../client'
import type { PaginatedResponse } from '@/types'

export type IPBanSource = 'manual' | 'audit_log' | string

export interface IPBanRecord {
  id: number
  ip_or_cidr: string
  reason: string
  source: IPBanSource
  source_audit_log_id?: number
  banned_by_user_id?: number
  banned_by_email: string
  expires_at?: string | null
  created_at: string
  updated_at: string
}

export interface IPBanListQuery {
  page?: number
  page_size?: number
  q?: string
  include_expired?: boolean
}

export type IPBanListResponse = PaginatedResponse<IPBanRecord>

export interface IPBanCheckResponse {
  ip: string
  banned: boolean
  matched_rule?: string
  ban?: IPBanRecord
  is_self: boolean
  is_protected: boolean
  current_client_ip?: string
}

export interface CreateIPBanRequest {
  ip_or_cidr: string
  reason?: string
  duration_seconds?: number
  source?: IPBanSource
  source_audit_log_id?: number
}

export async function list(params: IPBanListQuery = {}): Promise<IPBanListResponse> {
  const { data } = await apiClient.get('/admin/ip-bans', { params })
  return data
}

export async function check(ip: string): Promise<IPBanCheckResponse> {
  const { data } = await apiClient.get('/admin/ip-bans/check', { params: { ip } })
  return data
}

export async function create(payload: CreateIPBanRequest): Promise<IPBanRecord> {
  const { data } = await apiClient.post('/admin/ip-bans', payload)
  return data
}

export async function remove(id: number): Promise<IPBanRecord> {
  const { data } = await apiClient.delete(`/admin/ip-bans/${id}`)
  return data
}

export async function unbanByIp(ipOrCidr: string): Promise<IPBanRecord> {
  const { data } = await apiClient.post('/admin/ip-bans/unban', { ip_or_cidr: ipOrCidr })
  return data
}

export const ipBansAPI = {
  list,
  check,
  create,
  remove,
  unbanByIp
}

export default ipBansAPI
