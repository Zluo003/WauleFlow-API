/**
 * Admin & Public Client Releases API
 * Manages dedicated OSS storage config, direct/relayed multipart artifact uploads,
 * release publishing, active version switching, and public download metadata.
 */

import { apiClient, buildApiUrl } from '../client'
import type { AliyunOSSTestChannelResult, AliyunOSSTestResponse, OSSChannelKey, OSSChannelStatus } from './storage'

export type ClientTarget = 'macos-arm64' | 'win-x64'

export interface ClientReleaseOSSConfig {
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
  object_prefix: string
  public_base_url: string
  presign_put_expiry_seconds: number
  presign_get_expiry_seconds: number
  multipart_threshold_bytes: number
}

export type UpdateClientReleaseOSSConfigRequest = Omit<
  ClientReleaseOSSConfig,
  'secret_configured' | 'masked_access_key_secret' | 'access_key_secret'
> & {
  access_key_secret?: string
}

export interface ClientReleaseAsset {
  filename: string
  object_key: string
  size_bytes: number
  sha256: string
  kind?: string
}

export interface ClientReleaseUpdaterBundle {
  archive: ClientReleaseAsset
  checksum_json?: string
  update_json: string
  patches?: ClientReleaseAsset[]
}

export interface ClientReleaseRecord {
  id: string
  target: ClientTarget
  platform: string
  arch: string
  channel: string
  version: string
  hash?: string
  release_notes?: string
  installer?: ClientReleaseAsset
  updater?: ClientReleaseUpdaterBundle
  published_at: string
}

export interface ClientTargetCatalog {
  target: ClientTarget
  platform: string
  arch: string
  download_enabled: boolean
  update_enabled: boolean
  active_release_id: string
  releases: ClientReleaseRecord[]
}

export interface ClientReleaseAdminOverview {
  oss_enabled: boolean
  oss_bucket: string
  object_prefix: string
  targets: Record<ClientTarget, ClientTargetCatalog>
}

export interface InitClientReleaseUploadRequest {
  target: ClientTarget
  version: string
  filename: string
  mime_type?: string
  size_bytes: number
  sha256: string
  prefer_mode?: 'single' | 'multipart'
}

export interface ClientReleasePartSignature {
  part_number: number
  url: string
  headers?: Record<string, string>
}

export interface InitClientReleaseUploadResponse {
  session_id: string
  object_key: string
  filename: string
  upload_mode: 'single' | 'multipart'
  put_url?: string
  headers?: Record<string, string>
  upload_id?: string
  part_size?: number
  part_count: number
  part_urls?: ClientReleasePartSignature[]
  expires_at: string
  accelerated: boolean
}

export interface CompleteClientReleaseUploadResponse {
  object_key: string
  filename: string
  size_bytes: number
  sha256: string
  status: string
  transport?: 'direct' | 'relay'
}

export interface PublishClientReleaseRequest {
  target: ClientTarget
  version: string
  hash?: string
  release_notes?: string
  set_active?: boolean
  installer?: ClientReleaseAsset
  updater?: {
    archive: ClientReleaseAsset
    checksum_json?: string
    update_json?: string
    patches?: ClientReleaseAsset[]
  }
}

export interface PublicClientReleaseTarget {
  target: ClientTarget
  platform: string
  arch: string
  available: boolean
  version?: string
  hash?: string
  filename?: string
  kind?: string
  size_bytes?: number
  sha256?: string
  release_notes?: string
  published_at?: string
  download_url?: string
  has_updater: boolean
}

export interface PublicClientReleasesResponse {
  macos_arm64: PublicClientReleaseTarget
  win_x64: PublicClientReleaseTarget
}

export interface ReleaseUploadProgress {
  phase: 'hashing' | 'uploading' | 'completing'
  percent: number
  transport?: 'direct' | 'relay'
}

export const defaultClientReleaseOSSConfig = (): ClientReleaseOSSConfig => ({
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
  uplink_accelerate_enabled: false,
  downlink_accelerate_enabled: false,
  object_prefix: 'client-releases',
  public_base_url: '',
  presign_put_expiry_seconds: 1800,
  presign_get_expiry_seconds: 3600,
  multipart_threshold_bytes: 16 * 1024 * 1024
})

function normalizeClientReleaseOSSConfig(raw: unknown): ClientReleaseOSSConfig {
  const defaults = defaultClientReleaseOSSConfig()
  const src = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  const secretConfigured = Boolean(
    src.secret_configured ??
      (typeof src.masked_access_key_secret === 'string' && src.masked_access_key_secret.length > 0)
  )
  return {
    enabled: Boolean(src.enabled ?? defaults.enabled),
    region: String(src.region ?? defaults.region),
    bucket: String(src.bucket ?? defaults.bucket),
    access_key_id: String(src.access_key_id ?? defaults.access_key_id),
    access_key_secret: '',
    secret_configured: secretConfigured,
    masked_access_key_secret:
      typeof src.masked_access_key_secret === 'string' ? src.masked_access_key_secret : '',
    endpoint: String(src.endpoint ?? defaults.endpoint),
    internal_endpoint: String(src.internal_endpoint ?? defaults.internal_endpoint),
    accelerate_endpoint: String(src.accelerate_endpoint ?? defaults.accelerate_endpoint),
    uplink_accelerate_enabled: Boolean(
      src.uplink_accelerate_enabled ?? defaults.uplink_accelerate_enabled
    ),
    downlink_accelerate_enabled: Boolean(
      src.downlink_accelerate_enabled ?? defaults.downlink_accelerate_enabled
    ),
    object_prefix: String(src.object_prefix ?? defaults.object_prefix) || defaults.object_prefix,
    public_base_url: String(src.public_base_url ?? defaults.public_base_url),
    presign_put_expiry_seconds:
      Number(src.presign_put_expiry_seconds) || defaults.presign_put_expiry_seconds,
    presign_get_expiry_seconds:
      Number(src.presign_get_expiry_seconds) || defaults.presign_get_expiry_seconds,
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
    const lower = obj.status.toLowerCase()
    if (lower === 'ok' || lower === 'success' || lower === 'passed') status = 'ok'
    else if (lower === 'skipped' || lower === 'disabled') status = 'skipped'
    else status = 'error'
  } else if (typeof obj.ok === 'boolean') {
    status = obj.ok ? 'ok' : 'error'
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
  const root = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  const src =
    root.channels && typeof root.channels === 'object'
      ? (root.channels as Record<string, unknown>)
      : root
  const channels: Record<OSSChannelKey, AliyunOSSTestChannelResult> = {
    server: normalizeChannelResult('server', src.server),
    uplink: normalizeChannelResult('uplink', src.uplink),
    downlink: normalizeChannelResult('downlink', src.downlink)
  }
  const ok =
    typeof root.ok === 'boolean'
      ? root.ok
      : Object.values(channels).every((ch) => ch.status !== 'error')
  return {
    ok,
    message: typeof root.message === 'string' ? root.message : undefined,
    channels
  }
}

// ==================== 纯 TypeScript 流式 SHA-256（兼容非 HTTPS 局域网环境） ====================

const SHA256_K = new Uint32Array([
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
  0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
  0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
  0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
  0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
  0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2
])

class IncrementalSha256 {
  private h = new Uint32Array([
    0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a,
    0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19
  ])
  private w = new Uint32Array(64)
  private buf = new Uint8Array(64)
  private bufLen = 0
  private totalBytes = 0

  update(chunk: Uint8Array): void {
    this.totalBytes += chunk.length
    let offset = 0
    if (this.bufLen > 0) {
      const take = Math.min(64 - this.bufLen, chunk.length)
      this.buf.set(chunk.subarray(0, take), this.bufLen)
      this.bufLen += take
      offset += take
      if (this.bufLen === 64) {
        this.processBlock(this.buf, 0)
        this.bufLen = 0
      }
    }
    while (offset + 64 <= chunk.length) {
      this.processBlock(chunk, offset)
      offset += 64
    }
    if (offset < chunk.length) {
      this.buf.set(chunk.subarray(offset), 0)
      this.bufLen = chunk.length - offset
    }
  }

  digestHex(): string {
    const totalBytes = this.totalBytes
    const padLen = this.bufLen < 56 ? 56 - this.bufLen : 120 - this.bufLen
    const tail = new Uint8Array(padLen + 8)
    tail[0] = 0x80
    const highBits = Math.floor(totalBytes / 0x20000000) >>> 0
    const lowBits = (totalBytes << 3) >>> 0
    const view = new DataView(tail.buffer)
    view.setUint32(padLen, highBits, false)
    view.setUint32(padLen + 4, lowBits, false)
    this.update(tail)

    let hex = ''
    for (let i = 0; i < 8; i++) {
      hex += this.h[i].toString(16).padStart(8, '0')
    }
    return hex
  }

  private processBlock(data: Uint8Array, offset: number): void {
    const w = this.w
    for (let i = 0; i < 16; i++) {
      const j = offset + i * 4
      w[i] = ((data[j] << 24) | (data[j + 1] << 16) | (data[j + 2] << 8) | data[j + 3]) >>> 0
    }
    for (let i = 16; i < 64; i++) {
      const w15 = w[i - 15]
      const w2 = w[i - 2]
      const s0 = ((w15 >>> 7) | (w15 << 25)) ^ ((w15 >>> 18) | (w15 << 14)) ^ (w15 >>> 3)
      const s1 = ((w2 >>> 17) | (w2 << 15)) ^ ((w2 >>> 19) | (w2 << 13)) ^ (w2 >>> 10)
      w[i] = (w[i - 16] + s0 + w[i - 7] + s1) >>> 0
    }

    let a = this.h[0]
    let b = this.h[1]
    let c = this.h[2]
    let d = this.h[3]
    let e = this.h[4]
    let f = this.h[5]
    let g = this.h[6]
    let hh = this.h[7]

    for (let i = 0; i < 64; i++) {
      const s1 = ((e >>> 6) | (e << 26)) ^ ((e >>> 11) | (e << 21)) ^ ((e >>> 25) | (e << 7))
      const ch = (e & f) ^ (~e & g)
      const temp1 = (hh + s1 + ch + SHA256_K[i] + w[i]) >>> 0
      const s0 = ((a >>> 2) | (a << 30)) ^ ((a >>> 13) | (a << 19)) ^ ((a >>> 22) | (a << 10))
      const maj = (a & b) ^ (a & c) ^ (b & c)
      const temp2 = (s0 + maj) >>> 0

      hh = g
      g = f
      f = e
      e = (d + temp1) >>> 0
      d = c
      c = b
      b = a
      a = (temp1 + temp2) >>> 0
    }

    this.h[0] = (this.h[0] + a) >>> 0
    this.h[1] = (this.h[1] + b) >>> 0
    this.h[2] = (this.h[2] + c) >>> 0
    this.h[3] = (this.h[3] + d) >>> 0
    this.h[4] = (this.h[4] + e) >>> 0
    this.h[5] = (this.h[5] + f) >>> 0
    this.h[6] = (this.h[6] + g) >>> 0
    this.h[7] = (this.h[7] + hh) >>> 0
  }
}

export async function computeFileSha256(
  file: File,
  onProgress?: (percent: number) => void
): Promise<string> {
  const chunkSize = 4 * 1024 * 1024
  const hasher = new IncrementalSha256()
  let offset = 0
  while (offset < file.size) {
    const end = Math.min(offset + chunkSize, file.size)
    const buf = await file.slice(offset, end).arrayBuffer()
    hasher.update(new Uint8Array(buf))
    offset = end
    onProgress?.(Math.min(100, Math.round((offset / Math.max(1, file.size)) * 100)))
  }
  return hasher.digestHex()
}

// ==================== API Methods ====================

export async function getClientReleaseOSSConfig(): Promise<ClientReleaseOSSConfig> {
  const { data } = await apiClient.get<unknown>('/admin/client-releases/oss')
  return normalizeClientReleaseOSSConfig(data)
}

export async function updateClientReleaseOSSConfig(
  payload: UpdateClientReleaseOSSConfigRequest
): Promise<ClientReleaseOSSConfig> {
  const { data } = await apiClient.put<unknown>('/admin/client-releases/oss', payload)
  return normalizeClientReleaseOSSConfig(data)
}

export async function testClientReleaseOSSConfig(
  payload: UpdateClientReleaseOSSConfigRequest
): Promise<AliyunOSSTestResponse> {
  const { data } = await apiClient.post<unknown>('/admin/client-releases/oss/test', payload)
  return normalizeOSSTestResponse(data)
}

export async function getClientReleaseOverview(): Promise<ClientReleaseAdminOverview> {
  const { data } = await apiClient.get<ClientReleaseAdminOverview>('/admin/client-releases')
  return data
}

export async function initClientReleaseUpload(
  payload: InitClientReleaseUploadRequest
): Promise<InitClientReleaseUploadResponse> {
  const { data } = await apiClient.post<InitClientReleaseUploadResponse>(
    '/admin/client-releases/uploads/init',
    payload,
    { timeout: 5 * 60 * 1000 }
  )
  return data
}

export async function completeClientReleaseUpload(
  sessionId: string,
  payload: { etag?: string; parts?: Array<{ part_number: number; etag: string }> }
): Promise<CompleteClientReleaseUploadResponse> {
  const { data } = await apiClient.post<CompleteClientReleaseUploadResponse>(
    `/admin/client-releases/uploads/${encodeURIComponent(sessionId)}/complete`,
    payload,
    { timeout: 5 * 60 * 1000 }
  )
  return data
}

export async function publishClientRelease(
  payload: PublishClientReleaseRequest
): Promise<ClientReleaseRecord> {
  const { data } = await apiClient.post<ClientReleaseRecord>('/admin/client-releases', payload)
  return data
}

export async function setActiveClientRelease(
  target: ClientTarget,
  releaseId: string
): Promise<ClientTargetCatalog> {
  const { data } = await apiClient.put<ClientTargetCatalog>(
    `/admin/client-releases/targets/${encodeURIComponent(target)}/active`,
    { release_id: releaseId }
  )
  return data
}

export async function deleteClientRelease(
  target: ClientTarget,
  releaseId: string
): Promise<ClientTargetCatalog> {
  const { data } = await apiClient.delete<ClientTargetCatalog>(
    `/admin/client-releases/targets/${encodeURIComponent(target)}/releases/${encodeURIComponent(releaseId)}`
  )
  return data
}

export async function updateClientTargetToggles(
  target: ClientTarget,
  payload: { download_enabled: boolean; update_enabled: boolean }
): Promise<ClientTargetCatalog> {
  const { data } = await apiClient.put<ClientTargetCatalog>(
    `/admin/client-releases/targets/${encodeURIComponent(target)}/toggles`,
    payload
  )
  return data
}

export async function getPublicLatestClientReleases(): Promise<PublicClientReleasesResponse> {
  const response = await fetch(buildApiUrl('/client-releases/latest'), {
    method: 'GET',
    cache: 'no-store'
  })
  if (!response.ok) {
    throw new Error(`HTTP ${response.status}`)
  }
  const json = (await response.json()) as {
    code?: number
    message?: string
    data?: PublicClientReleasesResponse
  }
  if (json && typeof json === 'object' && 'data' in json && json.data) {
    return json.data
  }
  throw new Error(json?.message || '无法解析客户端最新版本数据')
}

// ==================== 直传 + CORS 自动降级网关中继上传 ====================

function putBlobDirect(
  url: string,
  blob: Blob,
  headers: Record<string, string> | undefined,
  onProgress?: (loaded: number) => void
): Promise<{ etag: string }> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('PUT', url, true)
    if (headers) {
      for (const [k, v] of Object.entries(headers)) {
        const lower = k.toLowerCase()
        if (lower === 'host' || lower === 'content-length') continue
        xhr.setRequestHeader(k, v)
      }
    }
    xhr.upload.onprogress = (ev) => {
      if (ev.lengthComputable) {
        onProgress?.(ev.loaded)
      }
    }
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        const rawEtag = xhr.getResponseHeader('ETag') || xhr.getResponseHeader('etag') || ''
        resolve({ etag: rawEtag.replace(/^"+|"+$/g, '') })
      } else {
        reject(new Error(`DIRECT_HTTP_${xhr.status}`))
      }
    }
    xhr.onerror = () => reject(new Error('DIRECT_NETWORK_OR_CORS'))
    xhr.onabort = () => reject(new Error('DIRECT_ABORTED'))
    xhr.send(blob)
  })
}

const DEFAULT_RELAY_PART_SIZE = 4 * 1024 * 1024
const RELAY_RETRY_DELAYS_MS = [1500, 3000]
const RETRYABLE_RELAY_STATUSES = new Set([0, 408, 429, 502, 503, 504])

function isRetryableRelayError(error: unknown): boolean {
  if (!error || typeof error !== 'object') return false
  const err = error as {
    status?: number
    code?: string | number
    response?: { status?: number }
  }
  if (err.code === 'ERR_CANCELED') return false
  const status =
    typeof err.status === 'number'
      ? err.status
      : typeof err.response?.status === 'number'
        ? err.response.status
        : undefined
  if (typeof status === 'number') {
    return RETRYABLE_RELAY_STATUSES.has(status)
  }
  const code = typeof err.code === 'string' ? err.code : ''
  return code === 'ERR_NETWORK' || code === 'ECONNABORTED' || code === 'ETIMEDOUT'
}

function sleepMs(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

async function putBlobViaGatewayRelay(
  sessionId: string,
  partNumber: number,
  blob: Blob,
  onProgress?: (loaded: number) => void
): Promise<{ etag: string }> {
  const maxAttempts = RELAY_RETRY_DELAYS_MS.length + 1
  let lastError: unknown
  for (let attempt = 1; attempt <= maxAttempts; attempt++) {
    try {
      const { data } = await apiClient.put<{ part_number: number; etag: string }>(
        `/admin/client-releases/uploads/${encodeURIComponent(sessionId)}/parts/${partNumber}`,
        blob,
        {
          timeout: 10 * 60 * 1000,
          headers: {
            'Content-Type': 'application/octet-stream'
          },
          onUploadProgress: (ev) => {
            if (typeof ev.loaded === 'number') {
              onProgress?.(ev.loaded)
            }
          }
        }
      )
      return { etag: data?.etag || '' }
    } catch (error) {
      lastError = error
      if (attempt < maxAttempts && isRetryableRelayError(error)) {
        await sleepMs(RELAY_RETRY_DELAYS_MS[attempt - 1])
        continue
      }
      throw error
    }
  }
  throw lastError
}

async function uploadMultipartViaGatewayRelay(
  initResp: InitClientReleaseUploadResponse,
  file: File,
  onProgress?: (progress: ReleaseUploadProgress) => void
): Promise<CompleteClientReleaseUploadResponse> {
  const partSize = initResp.part_size || DEFAULT_RELAY_PART_SIZE
  const partCount = initResp.part_count || Math.max(1, Math.ceil(file.size / partSize))
  const completedParts: Array<{ part_number: number; etag: string }> = []
  let uploadedBytes = 0

  onProgress?.({ phase: 'uploading', percent: 0, transport: 'relay' })
  for (let partNumber = 1; partNumber <= partCount; partNumber++) {
    const start = (partNumber - 1) * partSize
    const end = Math.min(start + partSize, file.size)
    const slice = file.slice(start, end)
    const relayed = await putBlobViaGatewayRelay(
      initResp.session_id,
      partNumber,
      slice,
      (loaded) => {
        onProgress?.({
          phase: 'uploading',
          percent: Math.min(
            99,
            Math.round(
              ((uploadedBytes + Math.min(loaded, slice.size)) / Math.max(1, file.size)) * 100
            )
          ),
          transport: 'relay'
        })
      }
    )
    uploadedBytes += slice.size
    completedParts.push({ part_number: partNumber, etag: relayed.etag })
    onProgress?.({
      phase: 'uploading',
      percent: Math.min(99, Math.round((uploadedBytes / Math.max(1, file.size)) * 100)),
      transport: 'relay'
    })
  }

  onProgress?.({ phase: 'completing', percent: 100, transport: 'relay' })
  const completed = await completeClientReleaseUpload(initResp.session_id, {
    parts: completedParts
  })
  return { ...completed, transport: 'relay' }
}

/**
 * 上传单个客户端安装包/升级产物到独立 OSS Bucket：
 * 1. 分块流式计算 SHA-256（兼容局域网非 HTTPS）；
 * 2. 阶段 1 优先请求单文件预签名 URL 由浏览器单文件 PUT 直传 OSS（不分片、不依赖响应暴露 ETag）；
 * 3. 阶段 2 仅当直传被 CORS 或网络拦截时降级网关中继：<= 4MB 复用当前会话单次中继，> 4MB 重新初始化为网关 4MB 分片中继（单片自带瞬时错误退避重试）；
 * 4. 合并分片（如适用）并执行 HeadObject 核验。
 */
export async function uploadClientReleaseArtifact(params: {
  target: ClientTarget
  version: string
  file: File
  onProgress?: (progress: ReleaseUploadProgress) => void
}): Promise<CompleteClientReleaseUploadResponse> {
  const { target, version, file, onProgress } = params

  onProgress?.({ phase: 'hashing', percent: 0 })
  const sha256 = await computeFileSha256(file, (p) => {
    onProgress?.({ phase: 'hashing', percent: p })
  })

  const baseInitPayload: InitClientReleaseUploadRequest = {
    target,
    version,
    filename: file.name,
    mime_type: file.type || 'application/octet-stream',
    size_bytes: file.size,
    sha256
  }

  const initResp = await initClientReleaseUpload({
    ...baseInitPayload,
    prefer_mode: 'single'
  })

  if (initResp.upload_mode === 'single') {
    let directSucceeded = false
    let directEtag = ''
    onProgress?.({ phase: 'uploading', percent: 0, transport: 'direct' })
    try {
      if (!initResp.put_url) throw new Error('DIRECT_MISSING_URL')
      const res = await putBlobDirect(initResp.put_url, file, initResp.headers, (loaded) => {
        onProgress?.({
          phase: 'uploading',
          percent: Math.min(99, Math.round((loaded / Math.max(1, file.size)) * 100)),
          transport: 'direct'
        })
      })
      directEtag = res.etag
      directSucceeded = true
    } catch {
      // 浏览器直传被 CORS 或网络拦截，降级至阶段 2 网关中继
    }

    if (directSucceeded) {
      onProgress?.({ phase: 'completing', percent: 100, transport: 'direct' })
      const completed = await completeClientReleaseUpload(initResp.session_id, {
        etag: directEtag
      })
      return { ...completed, transport: 'direct' }
    }

    // 阶段 2：小文件（<= 4MB）直接复用当前 single 会话经网关中继
    if (file.size <= DEFAULT_RELAY_PART_SIZE) {
      onProgress?.({ phase: 'uploading', percent: 0, transport: 'relay' })
      const relayed = await putBlobViaGatewayRelay(initResp.session_id, 1, file, (loaded) => {
        onProgress?.({
          phase: 'uploading',
          percent: Math.min(99, Math.round((loaded / Math.max(1, file.size)) * 100)),
          transport: 'relay'
        })
      })
      onProgress?.({ phase: 'completing', percent: 100, transport: 'relay' })
      const completed = await completeClientReleaseUpload(initResp.session_id, {
        etag: relayed.etag
      })
      return { ...completed, transport: 'relay' }
    }

    // 阶段 2：超过 4MB 重新初始化网关 4MB 分片中继会话
    const mpInit = await initClientReleaseUpload({
      ...baseInitPayload,
      prefer_mode: 'multipart'
    })
    if (mpInit.upload_mode === 'single') {
      onProgress?.({ phase: 'uploading', percent: 0, transport: 'relay' })
      const relayed = await putBlobViaGatewayRelay(mpInit.session_id, 1, file, (loaded) => {
        onProgress?.({
          phase: 'uploading',
          percent: Math.min(99, Math.round((loaded / Math.max(1, file.size)) * 100)),
          transport: 'relay'
        })
      })
      onProgress?.({ phase: 'completing', percent: 100, transport: 'relay' })
      const completed = await completeClientReleaseUpload(mpInit.session_id, {
        etag: relayed.etag
      })
      return { ...completed, transport: 'relay' }
    }
    return uploadMultipartViaGatewayRelay(mpInit, file, onProgress)
  }

  // 兜底：若服务端因超大文件（> 5GB）或旧版本直接返回 multipart 会话，兼容直传分片并在受阻时切网关 4MB 分片中继
  let transport: 'direct' | 'relay' = 'direct'
  const partSize = initResp.part_size || DEFAULT_RELAY_PART_SIZE
  const partCount = initResp.part_count || Math.max(1, Math.ceil(file.size / partSize))
  const partUrlMap = new Map<number, ClientReleasePartSignature>()
  for (const item of initResp.part_urls || []) {
    partUrlMap.set(item.part_number, item)
  }

  const completedParts: Array<{ part_number: number; etag: string }> = []
  let uploadedBytes = 0

  for (let partNumber = 1; partNumber <= partCount; partNumber++) {
    const start = (partNumber - 1) * partSize
    const end = Math.min(start + partSize, file.size)
    const slice = file.slice(start, end)
    let etag = ''

    if (transport === 'direct') {
      const sig = partUrlMap.get(partNumber)
      try {
        if (!sig?.url) throw new Error('DIRECT_MISSING_PART_URL')
        const res = await putBlobDirect(sig.url, slice, sig.headers, (loaded) => {
          onProgress?.({
            phase: 'uploading',
            percent: Math.min(
              99,
              Math.round(
                ((uploadedBytes + Math.min(loaded, slice.size)) / Math.max(1, file.size)) * 100
              )
            ),
            transport: 'direct'
          })
        })
        if (!res.etag) {
          // Bucket 未配置 ExposeHeaders: ETag 时，自动切为网关中继重新上传当前片以拿到真实 ETag
          throw new Error('DIRECT_MISSING_ETAG')
        }
        etag = res.etag
      } catch {
        transport = 'relay'
      }
    }

    if (transport === 'relay') {
      const relayed = await putBlobViaGatewayRelay(
        initResp.session_id,
        partNumber,
        slice,
        (loaded) => {
          onProgress?.({
            phase: 'uploading',
            percent: Math.min(
              99,
              Math.round(
                ((uploadedBytes + Math.min(loaded, slice.size)) / Math.max(1, file.size)) * 100
              )
            ),
            transport: 'relay'
          })
        }
      )
      etag = relayed.etag
    }

    uploadedBytes += slice.size
    completedParts.push({ part_number: partNumber, etag })
    onProgress?.({
      phase: 'uploading',
      percent: Math.min(99, Math.round((uploadedBytes / Math.max(1, file.size)) * 100)),
      transport
    })
  }

  onProgress?.({ phase: 'completing', percent: 100, transport })
  const completed = await completeClientReleaseUpload(initResp.session_id, {
    parts: completedParts
  })
  return { ...completed, transport }
}

export const clientReleasesAPI = {
  getOSSConfig: getClientReleaseOSSConfig,
  updateOSSConfig: updateClientReleaseOSSConfig,
  testOSSConfig: testClientReleaseOSSConfig,
  getOverview: getClientReleaseOverview,
  initUpload: initClientReleaseUpload,
  completeUpload: completeClientReleaseUpload,
  uploadArtifact: uploadClientReleaseArtifact,
  publishRelease: publishClientRelease,
  setActiveRelease: setActiveClientRelease,
  deleteRelease: deleteClientRelease,
  updateTargetToggles: updateClientTargetToggles,
  getPublicLatest: getPublicLatestClientReleases
}

export default clientReleasesAPI
