/**
 * Admin Aliyun OSS Accelerated Storage API endpoints
 * Manages OSS transit storage config and 3-stage connectivity diagnostics.
 */

import { apiClient } from '../client'

export interface AliyunOSSStorageConfig {
  enabled: boolean
  region: string
  bucket: string
  access_key_id: string
  access_key_secret: string
  secret_configured?: boolean
  masked_access_key_secret?: string
  endpoint: string
  internal_endpoint: string
  accelerate_endpoint: string
  uplink_accelerate_enabled: boolean
  downlink_accelerate_enabled: boolean
  presign_put_expiry_seconds: number
  presign_get_expiry_seconds: number
  relay_presign_get_expiry_seconds: number
  max_upload_bytes: number
  multipart_threshold_bytes: number
}

export type UpdateAliyunOSSStorageRequest = Omit<
  AliyunOSSStorageConfig,
  'secret_configured' | 'masked_access_key_secret' | 'access_key_secret'
> & {
  access_key_secret?: string
}

export type OSSChannelKey = 'server' | 'uplink' | 'downlink'
export type OSSChannelStatus = 'ok' | 'error' | 'skipped'

export interface AliyunOSSTestChannelResult {
  key: OSSChannelKey
  status: OSSChannelStatus
  endpoint?: string
  latency_ms?: number
  message?: string
}

export interface AliyunOSSTestResponse {
  ok: boolean
  message?: string
  channels: Record<OSSChannelKey, AliyunOSSTestChannelResult>
}

export const defaultAliyunOSSStorageConfig = (): AliyunOSSStorageConfig => ({
  enabled: false,
  region: '',
  bucket: '',
  access_key_id: '',
  access_key_secret: '',
  secret_configured: false,
  masked_access_key_secret: '',
  endpoint: '',
  internal_endpoint: '',
  accelerate_endpoint: 'oss-accelerate.aliyuncs.com',
  uplink_accelerate_enabled: true,
  downlink_accelerate_enabled: true,
  presign_put_expiry_seconds: 900,
  presign_get_expiry_seconds: 3600,
  relay_presign_get_expiry_seconds: 600,
  max_upload_bytes: 0,
  multipart_threshold_bytes: 20971520
})

function normalizeOSSConfig(raw: unknown): AliyunOSSStorageConfig {
  const defaults = defaultAliyunOSSStorageConfig()
  const root = (raw ?? {}) as Record<string, unknown>
  const src =
    root.config && typeof root.config === 'object'
      ? ({ ...root, ...(root.config as Record<string, unknown>) } as Record<string, unknown>)
      : root

  const secretConfigured = Boolean(
    src.secret_configured ??
      src.access_key_secret_configured ??
      (typeof src.masked_access_key_secret === 'string' && src.masked_access_key_secret.length > 0)
  )

  const rawMaxUploadBytes = Number(src.max_upload_bytes)
  const maxUploadBytes =
    Number.isFinite(rawMaxUploadBytes) && rawMaxUploadBytes > 0
      ? Math.floor(rawMaxUploadBytes)
      : defaults.max_upload_bytes

  return {
    enabled: Boolean(src.enabled ?? defaults.enabled),
    region: String(src.region ?? defaults.region),
    bucket: String(src.bucket ?? defaults.bucket),
    access_key_id: String(src.access_key_id ?? defaults.access_key_id),
    access_key_secret: '',
    secret_configured: secretConfigured,
    masked_access_key_secret:
      typeof src.masked_access_key_secret === 'string'
        ? src.masked_access_key_secret
        : typeof src.access_key_secret_masked === 'string'
          ? src.access_key_secret_masked
          : '',
    endpoint: String(src.endpoint ?? defaults.endpoint),
    internal_endpoint: String(src.internal_endpoint ?? defaults.internal_endpoint),
    accelerate_endpoint: String(src.accelerate_endpoint ?? defaults.accelerate_endpoint),
    uplink_accelerate_enabled: Boolean(
      src.uplink_accelerate_enabled ?? defaults.uplink_accelerate_enabled
    ),
    downlink_accelerate_enabled: Boolean(
      src.downlink_accelerate_enabled ?? defaults.downlink_accelerate_enabled
    ),
    presign_put_expiry_seconds:
      Number(src.presign_put_expiry_seconds) || defaults.presign_put_expiry_seconds,
    presign_get_expiry_seconds:
      Number(src.presign_get_expiry_seconds) || defaults.presign_get_expiry_seconds,
    relay_presign_get_expiry_seconds:
      Number(src.relay_presign_get_expiry_seconds) || defaults.relay_presign_get_expiry_seconds,
    max_upload_bytes: maxUploadBytes,
    multipart_threshold_bytes:
      Number(src.multipart_threshold_bytes) || defaults.multipart_threshold_bytes
  }
}

function normalizeChannelResult(
  key: OSSChannelKey,
  raw: unknown
): AliyunOSSTestChannelResult {
  if (!raw || typeof raw !== 'object') {
    return { key, status: 'skipped' }
  }
  const obj = raw as Record<string, unknown>
  let status: OSSChannelStatus = 'skipped'
  if (typeof obj.status === 'string') {
    const normalized = obj.status.toLowerCase()
    if (normalized === 'ok' || normalized === 'success' || normalized === 'passed') {
      status = 'ok'
    } else if (normalized === 'skipped' || normalized === 'disabled') {
      status = 'skipped'
    } else {
      status = 'error'
    }
  } else if (typeof obj.skipped === 'boolean' && obj.skipped) {
    status = 'skipped'
  } else if (typeof obj.ok === 'boolean') {
    status = obj.ok ? 'ok' : 'error'
  } else if (typeof obj.success === 'boolean') {
    status = obj.success ? 'ok' : 'error'
  }

  return {
    key,
    status,
    endpoint: typeof obj.endpoint === 'string' ? obj.endpoint : undefined,
    latency_ms: typeof obj.latency_ms === 'number' ? obj.latency_ms : undefined,
    message:
      typeof obj.message === 'string'
        ? obj.message
        : typeof obj.error === 'string'
          ? obj.error
          : undefined
  }
}

function normalizeOSSTestResponse(raw: unknown): AliyunOSSTestResponse {
  const root = (raw ?? {}) as Record<string, unknown>
  const channelsSource =
    root.channels && typeof root.channels === 'object'
      ? (root.channels as Record<string, unknown>)
      : root

  let serverRaw = channelsSource.server ?? channelsSource.server_channel
  let uplinkRaw = channelsSource.uplink ?? channelsSource.uplink_channel
  let downlinkRaw = channelsSource.downlink ?? channelsSource.downlink_channel

  if (Array.isArray(root.checks)) {
    for (const entry of root.checks) {
      if (!entry || typeof entry !== 'object') continue
      const item = entry as Record<string, unknown>
      const name = String(item.key ?? item.channel ?? item.name ?? '').toLowerCase()
      if (name.includes('server') || name.includes('internal')) serverRaw = item
      else if (name.includes('uplink') || name.includes('put')) uplinkRaw = item
      else if (name.includes('downlink') || name.includes('get')) downlinkRaw = item
    }
  }

  const channels: Record<OSSChannelKey, AliyunOSSTestChannelResult> = {
    server: normalizeChannelResult('server', serverRaw),
    uplink: normalizeChannelResult('uplink', uplinkRaw),
    downlink: normalizeChannelResult('downlink', downlinkRaw)
  }

  const overallOk =
    typeof root.ok === 'boolean'
      ? root.ok
      : typeof root.success === 'boolean'
        ? root.success
        : Object.values(channels).every((ch) => ch.status !== 'error')

  return {
    ok: overallOk,
    message: typeof root.message === 'string' ? root.message : undefined,
    channels
  }
}

export async function getOSSConfig(): Promise<AliyunOSSStorageConfig> {
  const { data } = await apiClient.get<unknown>('/admin/storage/oss')
  return normalizeOSSConfig(data)
}

export async function updateOSSConfig(
  payload: UpdateAliyunOSSStorageRequest
): Promise<AliyunOSSStorageConfig> {
  const { data } = await apiClient.put<unknown>('/admin/storage/oss', payload)
  return normalizeOSSConfig(data)
}

export async function testOSSConnection(
  payload: UpdateAliyunOSSStorageRequest
): Promise<AliyunOSSTestResponse> {
  const { data } = await apiClient.post<unknown>('/admin/storage/oss/test', payload)
  return normalizeOSSTestResponse(data)
}

export const storageAPI = {
  getOSSConfig,
  updateOSSConfig,
  testOSSConnection
}

export default storageAPI
