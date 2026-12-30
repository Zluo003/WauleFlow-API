/**
 * Admin Media (Video / Image) Accounts API endpoints
 * Manages unified upstream video & image provider accounts, model bindings, status and connectivity tests.
 */

import { apiClient } from '../client'

export type MediaModality = 'video' | 'image' | 'audio'
export type MediaAdapterType =
  | 'seedance_official'
  | 'maitoken_sdj'
  | 'maitoken_kling'
  | 'nskeven'
  | 'vipprompt'
  | 'maitoken'
  | 'maitoken_seedream_eco'
  | 'oairegbox'
  | 'xingapi'
  | 'openai_images'
  | 'midjourney_discord'
  | 'apimart'
export type MediaAccountStatus = 'active' | 'disabled'
export type MediaOutputStorageRule = 'follow_global' | 'forward_url'

export interface MediaAdapterMeta {
  type: MediaAdapterType
  modality?: MediaModality
  name: string
  description: string
  default_base_url: string
  default_models: string[]
  recommended_models: string[]
  default_upstream_models?: Record<string, string>
  default_model_resolutions?: Record<string, string[]>
}

export interface AudioMusicLimits {
  prompt_max_chars: number
  lyrics_max_chars: number
  style_max_chars: number
  title_max_chars: number
  negative_tags_max_chars: number
  min_duration_seconds: number
  max_duration_seconds: number
}

export interface MediaAdminModelCatalogItem {
  id: string
  label: string
  modality?: MediaModality
  family: string
  billing_mode: 'token' | 'per_second' | 'per_image_pixel_tier' | 'per_request' | string
  currency: string
  min_duration?: number
  max_duration?: number
  resolutions: string[]
  ratios: string[]
  supports_retake?: boolean
  supports_audio?: boolean
  supports_draft_mode?: boolean
  frame_mode_omits_ratio?: boolean
  max_ref_images?: number
  max_ref_audios?: number
  max_ref_videos?: number
  supports_layer?: boolean
  layer_max_count_min?: number
  layer_max_count_max?: number
  scenarios?: string[]
  supports_voice_design?: boolean
  voice_count?: number
  supports_music_generation?: boolean
  music_limits?: AudioMusicLimits
  pricing_summary: string
  supported_adapters: MediaAdapterType[]
}

export type MediaLogicalModelSpec = MediaAdminModelCatalogItem

export interface ImageAdminModelCatalogItem extends MediaAdminModelCatalogItem {
  modality: 'image'
  max_ref_images: number
  supports_layer: boolean
  layer_max_count_min: number
  layer_max_count_max: number
}

export interface AudioAdminModelCatalogItem extends MediaAdminModelCatalogItem {
  modality: 'audio'
  scenarios?: string[]
  supports_voice_design?: boolean
  voice_count?: number
  supports_music_generation?: boolean
  music_limits?: AudioMusicLimits
  max_ref_images?: number
  max_ref_audios?: number
  max_ref_videos?: number
}

export interface MediaAccountsCatalogResponse {
  adapters: MediaAdapterMeta[]
  models: MediaAdminModelCatalogItem[]
  video_adapters: MediaAdapterMeta[]
  video_models: MediaAdminModelCatalogItem[]
  image_adapters: MediaAdapterMeta[]
  image_models: MediaAdminModelCatalogItem[]
  audio_adapters: MediaAdapterMeta[]
  audio_models: MediaAdminModelCatalogItem[]
}

export interface MediaAccountSupportedModel {
  logical_model: string
  upstream_model: string
  allowed_resolutions: string[]
  enabled: boolean
}

export interface MediaAccountExtra {
  server_id?: string
  channel_id?: string
  proxy_url?: string
  [key: string]: unknown
}

export interface MediaAccountGroupSummary {
  id: number
  name: string
  platform: string
}

export interface MediaAccount {
  id: number
  name: string
  modality: MediaModality | string
  adapter_type: MediaAdapterType
  base_url: string
  api_key_configured: boolean
  api_key_masked: string
  supported_models: MediaAccountSupportedModel[]
  concurrency_limit: number
  active_tasks: number
  priority: number
  weight: number
  rate_multiplier: number
  pricing_override: Record<string, unknown>
  output_storage_rule?: MediaOutputStorageRule
  status: MediaAccountStatus
  schedulable: boolean
  temp_unschedulable_until: string | null
  temp_unschedulable_reason: string
  last_used_at: string | null
  last_error: string
  notes: string
  extra?: MediaAccountExtra
  group_ids?: number[]
  groups?: MediaAccountGroupSummary[]
  created_at: string
  updated_at: string
}

export interface MediaModelCoverageItem {
  logical_model: string
  label: string
  active_accounts: number
  adapters: MediaAdapterType[]
}

export interface ListMediaAccountsParams {
  modality?: MediaModality
  adapter_type?: string
  logical_model?: string
  group_id?: number
  status?: string
  search?: string
  page?: number
  page_size?: number
}

export interface ListMediaAccountsResponse {
  items: MediaAccount[]
  total: number
  page: number
  page_size: number
  model_coverage: MediaModelCoverageItem[]
}

export interface CreateMediaAccountRequest {
  name: string
  modality?: MediaModality
  adapter_type: MediaAdapterType
  base_url: string
  api_key: string
  supported_models: MediaAccountSupportedModel[]
  concurrency_limit: number
  priority: number
  weight: number
  rate_multiplier: number
  pricing_override?: Record<string, unknown>
  output_storage_rule?: MediaOutputStorageRule
  status?: MediaAccountStatus
  schedulable?: boolean
  notes?: string
  extra?: MediaAccountExtra
  group_ids?: number[]
}

export interface UpdateMediaAccountRequest {
  name: string
  modality?: MediaModality
  adapter_type: MediaAdapterType
  base_url: string
  api_key?: string
  supported_models: MediaAccountSupportedModel[]
  concurrency_limit: number
  priority: number
  weight: number
  rate_multiplier: number
  pricing_override?: Record<string, unknown>
  output_storage_rule?: MediaOutputStorageRule
  status?: MediaAccountStatus
  schedulable?: boolean
  notes?: string
  extra?: MediaAccountExtra
  group_ids?: number[]
}

export interface UpdateMediaAccountStatusRequest {
  status?: MediaAccountStatus
  schedulable?: boolean
  clear_cooldown?: boolean
}

export interface TestMediaAccountDraftRequest {
  modality?: MediaModality
  adapter_type: MediaAdapterType
  base_url: string
  api_key?: string
  account_id?: number
  extra?: MediaAccountExtra
}

export interface TestMediaAccountResponse {
  ok: boolean
  latency_ms: number
  http_status: number
  message: string
  detected_models?: string[]
}

export const DEFAULT_MEDIA_ADAPTERS: MediaAdapterMeta[] = [
  {
    type: 'seedance_official',
    modality: 'video',
    name: 'Seedance 官方协议',
    description:
      '火山方舟 / NewToken 任务协议（/api/v3/contents/generations/tasks），统一公网 URL 传输',
    default_base_url: 'https://api.newtoken.club',
    default_models: [
      'doubao-seedance-2-0-260128',
      'doubao-seedance-2-0-fast-260128',
      'doubao-seedance-2-0-mini-260615',
      'doubao-seedance-2-5-260628',
      'doubao-seedance-2-5-flash-261115'
    ],
    recommended_models: [
      'doubao-seedance-2-0-260128',
      'doubao-seedance-2-0-fast-260128',
      'doubao-seedance-2-0-mini-260615',
      'doubao-seedance-2-5-260628',
      'doubao-seedance-2-5-flash-261115'
    ]
  },
  {
    type: 'maitoken_sdj',
    modality: 'video',
    name: 'MaiToken SDJ',
    description:
      'MaiToken sdj分组协议（/v1/videos），自动映射 Seedance 2.0 / 2.5 / 2.6 全系 7 款模型并支持按实际成片秒数结算',
    default_base_url: 'https://api.mai-token.com',
    default_models: [
      'doubao-seedance-2-0-260128',
      'doubao-seedance-2-0-fast-260128',
      'doubao-seedance-2-0-mini-260615',
      'doubao-seedance-2-5-260628',
      'doubao-seedance-2-5-flash-261115',
      'seedance-2.6',
      'seedance-2.6-flash'
    ],
    recommended_models: [
      'doubao-seedance-2-0-260128',
      'doubao-seedance-2-0-fast-260128',
      'doubao-seedance-2-0-mini-260615',
      'doubao-seedance-2-5-260628',
      'doubao-seedance-2-5-flash-261115',
      'seedance-2.6',
      'seedance-2.6-flash'
    ],
    default_upstream_models: {
      'doubao-seedance-2-0-260128': 'sdj-2.0',
      'doubao-seedance-2-0-fast-260128': 'sdj-2.0-fast',
      'doubao-seedance-2-0-mini-260615': 'sdj-2.0-mini',
      'doubao-seedance-2-5-260628': 'sdj-2.5',
      'doubao-seedance-2-5-flash-261115': 'sdj-2.5-flash',
      'seedance-2.6': 'sdj-2.6',
      'seedance-2.6-flash': 'sdj-2.6-flash'
    },
    default_model_resolutions: {
      'doubao-seedance-2-0-260128': ['480p', '720p', '1080p', '4k'],
      'doubao-seedance-2-0-fast-260128': ['480p', '720p'],
      'doubao-seedance-2-0-mini-260615': ['480p', '720p'],
      'doubao-seedance-2-5-260628': ['480p', '720p', '1080p', '4k'],
      'doubao-seedance-2-5-flash-261115': ['480p', '720p'],
      'seedance-2.6': ['720p', '1080p', '4k'],
      'seedance-2.6-flash': ['480p', '720p', '1080p']
    }
  },
  {
    type: 'maitoken_kling',
    modality: 'video',
    name: 'MaiToken Kling',
    description:
      'MaiToken kling4.5官方分组协议（/v1/videos），原生支持 Kling 4.5 Preview 1080p 直出、4-45 秒长时长、首尾帧、多图参考（1-9 张）及 480p 样片→1080p 一键转正',
    default_base_url: 'https://api.mai-token.com',
    default_models: ['kling-4.5-preview'],
    recommended_models: ['kling-4.5-preview'],
    default_upstream_models: {
      'kling-4.5-preview': 'kling-4.5-preview'
    },
    default_model_resolutions: {
      'kling-4.5-preview': ['480p', '1080p']
    }
  },
  {
    type: 'nskeven',
    modality: 'video',
    name: 'NSKeven',
    description:
      'NSKeven 视频协议（/v1/video/generations），支持 Kling 4.5 Preview 特价（480p/1080p 双上游自动路由，不支持样片转正）、HappyWan 特价（默认上游 happywan-nn）与 Magi-2.5 特价（默认上游 magi-2.5），均支持自定义上游模型名',
    default_base_url: 'https://newapi.nskeven.uk',
    default_models: ['kling-4.5-preview-eco', 'happywan-eco', 'magi-2.5-eco'],
    recommended_models: ['kling-4.5-preview-eco', 'happywan-eco', 'magi-2.5-eco'],
    default_upstream_models: {
      'kling-4.5-preview-eco': 'kling-4.5-preview',
      'happywan-eco': 'happywan-nn',
      'magi-2.5-eco': 'magi-2.5'
    },
    default_model_resolutions: {
      'kling-4.5-preview-eco': ['480p', '1080p'],
      'happywan-eco': ['480p', '720p', '1080p'],
      'magi-2.5-eco': ['1080p']
    }
  },
  {
    type: 'vipprompt',
    modality: 'video',
    name: 'VipPrompt',
    description:
      '狼帧统一视频协议（/v1/videos & /v1/videos/tasks/{id}），支持 Kling 4.5 Preview 特价、HappyWan 特价、HappyWan Prime 特价、Seedance 2.6 特价与 Seedance 2.6 Flash 特价，均可在高级设置中自由修改上游模型 ID',
    default_base_url: 'https://vipprompt.cn',
    default_models: [
      'kling-4.5-preview-eco',
      'happywan-eco',
      'happywan-prime-eco',
      'seedance-2.6-eco',
      'seedance-2.6-flash-eco'
    ],
    recommended_models: [
      'kling-4.5-preview-eco',
      'happywan-eco',
      'happywan-prime-eco',
      'seedance-2.6-eco',
      'seedance-2.6-flash-eco'
    ],
    default_upstream_models: {
      'kling-4.5-preview-eco': 'Lz-kling-4.5-条',
      'happywan-eco': 'happywan-官key',
      'happywan-prime-eco': 'happywan-prime-官key',
      'seedance-2.6-eco': 'Lz-sd-2.6',
      'seedance-2.6-flash-eco': 'Lz-sd-2.6-flash'
    },
    default_model_resolutions: {
      'kling-4.5-preview-eco': ['480p', '1080p'],
      'happywan-eco': ['480p', '720p', '1080p'],
      'happywan-prime-eco': ['480p', '720p', '1080p'],
      'seedance-2.6-eco': ['720p', '1080p', '4k'],
      'seedance-2.6-flash-eco': ['480p', '720p', '1080p']
    }
  },
  {
    type: 'maitoken',
    modality: 'video',
    name: 'MaiToken',
    description: 'MaiToken 全能视频协议（/v1/videos），原生支持 HappyWan、HappyWan Prime 与 Muse Video 2.0 按秒计费',
    default_base_url: 'https://api.mai-token.com',
    default_models: ['happywan', 'happywan-prime', 'muse-video-2.0'],
    recommended_models: ['happywan', 'happywan-prime', 'magi-2', 'muse-video-2.0']
  },
  {
    type: 'oairegbox',
    modality: 'video',
    name: 'Oairegbox',
    description:
      'Oairegbox 视频协议（/v1/videos），支持 Muse Video 2.0（720p 4-30 秒原生直出、首尾帧及多模态参考，不支持 21:9）',
    default_base_url: 'https://api.oairegbox.cc',
    default_models: ['muse-video-2.0'],
    recommended_models: ['muse-video-2.0'],
    default_upstream_models: {
      'muse-video-2.0': 'muse-video-2.0'
    },
    default_model_resolutions: {
      'muse-video-2.0': ['720p']
    }
  },
  {
    type: 'xingapi',
    modality: 'video',
    name: 'XingAPI',
    description: 'XingAPI 统一视频聚合协议（/v1/videos/generations），支持 HappyWan 及多渠道视频模型',
    default_base_url: 'https://xingapi.top/v1',
    default_models: ['happywan'],
    recommended_models: [
      'happywan',
      'happywan-prime',
      'doubao-seedance-2-0-260128',
      'doubao-seedance-2-0-fast-260128',
      'doubao-seedance-2-0-mini-260615',
      'doubao-seedance-2-5-260628',
      'doubao-seedance-2-5-flash-261115'
    ]
  }
]

export const DEFAULT_IMAGE_ADAPTERS: MediaAdapterMeta[] = [
  {
    type: 'maitoken',
    modality: 'image',
    name: 'MaiToken（Seedream 官方生图协议）',
    description:
      'MaiToken 官方 Seedream 生图与图层拆解协议（/v1/images/tasks），支持 1K/1.5K/2K/3K（3K 自动按画幅换算为 ≤8.29M px 精确 WxH，如 3840x2160 / 2880x2880）、最多 14 张参考图编辑与透明图层拆解',
    default_base_url: 'https://api.mai-token.com',
    default_models: ['seedream-5.5'],
    recommended_models: ['seedream-5.5'],
    default_upstream_models: {
      'seedream-5.5': 'seedream-5.5'
    },
    default_model_resolutions: {
      'seedream-5.5': ['1K', '1.5K', '2K', '3K']
    }
  },
  {
    type: 'maitoken_seedream_eco',
    modality: 'image',
    name: 'MaiToken（特价渠道）',
    description:
      'MaiToken default 分组 Seedream 5.5 特价生图协议（/v1/images/generations · doubao-seedream-5.5），支持 1K/1.5K/2K/3K、8 种画幅与最多 10 张免费参考图（不支持透明图层拆解），可与官方渠道按优先级混跑与故障自动切换',
    default_base_url: 'https://api.mai-token.com',
    default_models: ['seedream-5.5'],
    recommended_models: ['seedream-5.5'],
    default_upstream_models: {
      'seedream-5.5': 'doubao-seedream-5.5'
    },
    default_model_resolutions: {
      'seedream-5.5': ['1K', '1.5K', '2K', '3K']
    }
  },
  {
    type: 'oairegbox',
    modality: 'image',
    name: 'Oairegbox（Muse 生图协议）',
    description:
      'Oairegbox 生图与多图编辑协议（/v1/images/generations），支持 Muse Image 2.0 原生 2K 画质与最多 20 张参考图编辑',
    default_base_url: 'https://api.oairegbox.cc',
    default_models: ['muse-image-2.0'],
    recommended_models: ['muse-image-2.0']
  },
  {
    type: 'midjourney_discord',
    modality: 'image',
    name: 'Midjourney (Discord)',
    description:
      '通过 Discord 号池直连 Midjourney V9（首轮 1K 四宫格生图 + 一键 4K 选图放大），支持并发排队、单号独立代理与强制 OSS 转存',
    default_base_url: '',
    default_models: ['midjourney-v9'],
    recommended_models: ['midjourney-v9']
  }
]

export const DEFAULT_AUDIO_ADAPTERS: MediaAdapterMeta[] = [
  {
    type: 'maitoken',
    modality: 'audio',
    name: 'MaiToken（Seed Audio 官方配音协议）',
    description:
      'MaiToken 官方 Seed Audio 1.5 异步语音生成与多模态配音协议（/v1/audio/generations），支持文本朗读、音色设计与视频/音频/图片多模态配音',
    default_base_url: 'https://api.mai-token.com',
    default_models: ['seed-audio-1.5'],
    recommended_models: ['seed-audio-1.5']
  },
  {
    type: 'apimart',
    modality: 'audio',
    name: 'APIMart（Suno AI 音乐协议）',
    description:
      'APIMart AI 音乐异步生成协议（/v1/music/generations），支持 Suno V6 / V6.1 灵感纯音乐与自定义歌词风格生成歌曲',
    default_base_url: 'https://api.apimart.ai',
    default_models: ['suno-v6', 'suno-v6.1'],
    recommended_models: ['suno-v6', 'suno-v6.1'],
    default_upstream_models: {
      'suno-v6': 'ai-music',
      'suno-v6.1': 'ai-music'
    }
  }
]

export const DEFAULT_VIDEO_MODELS: MediaAdminModelCatalogItem[] = [
  {
    id: 'doubao-seedance-2-0-260128',
    label: 'Seedance 2.0',
    modality: 'video',
    family: 'seedance',
    billing_mode: 'token',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 15,
    resolutions: ['480p', '720p', '1080p', '4k'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive'],
    supports_retake: false,
    supports_audio: true,
    pricing_summary: '480p/720p: 46/28元/M · 1080p: 51/31元/M · 4K: 26/16元/M',
    supported_adapters: ['seedance_official', 'maitoken_sdj', 'xingapi']
  },
  {
    id: 'doubao-seedance-2-0-fast-260128',
    label: 'Seedance 2.0 Fast',
    modality: 'video',
    family: 'seedance',
    billing_mode: 'token',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 15,
    resolutions: ['480p', '720p'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive'],
    supports_retake: false,
    supports_audio: true,
    pricing_summary: '480p/720p: 37/22元/M',
    supported_adapters: ['seedance_official', 'maitoken_sdj', 'xingapi']
  },
  {
    id: 'doubao-seedance-2-0-mini-260615',
    label: 'Seedance 2.0 Mini',
    modality: 'video',
    family: 'seedance',
    billing_mode: 'token',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 15,
    resolutions: ['480p', '720p'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive'],
    supports_retake: false,
    supports_audio: true,
    pricing_summary: '480p/720p: 23/14元/M',
    supported_adapters: ['seedance_official', 'maitoken_sdj', 'xingapi']
  },
  {
    id: 'doubao-seedance-2-5-260628',
    label: 'Seedance 2.5',
    modality: 'video',
    family: 'seedance',
    billing_mode: 'token',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 30,
    resolutions: ['480p', '720p', '1080p', '4k'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive'],
    supports_retake: true,
    supports_audio: true,
    pricing_summary: '480p/720p: 70/42元/M · 1080p: 77/46元/M · 4K: 31/19元/M',
    supported_adapters: ['seedance_official', 'maitoken_sdj', 'xingapi']
  },
  {
    id: 'doubao-seedance-2-5-flash-261115',
    label: 'Seedance 2.5 Flash',
    modality: 'video',
    family: 'seedance',
    billing_mode: 'token',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 30,
    resolutions: ['480p', '720p', '1080p'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive'],
    supports_retake: true,
    supports_audio: true,
    pricing_summary: '480p/720p: 46/28元/M · 1080p: 51/31元/M',
    supported_adapters: ['seedance_official', 'maitoken_sdj', 'xingapi']
  },
  {
    id: 'seedance-2.6',
    label: 'Seedance 2.6',
    modality: 'video',
    family: 'seedance',
    billing_mode: 'per_second',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 30,
    resolutions: ['720p', '1080p', '4k'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9'],
    supports_retake: true,
    supports_audio: true,
    pricing_summary: '720p: ¥0.338/0.494/秒 · 1080p: ¥1.235/2.47/秒 · 4K: ¥1.95/3.90/秒',
    supported_adapters: ['maitoken_sdj']
  },
  {
    id: 'seedance-2.6-flash',
    label: 'Seedance 2.6 Flash',
    modality: 'video',
    family: 'seedance',
    billing_mode: 'per_second',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 30,
    resolutions: ['480p', '720p', '1080p'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9'],
    supports_retake: true,
    supports_audio: true,
    pricing_summary: '480p: ¥0.052/0.104/秒 · 720p: ¥0.078/0.156/秒 · 1080p: ¥0.351/0.689/秒',
    supported_adapters: ['maitoken_sdj']
  },
  {
    id: 'seedance-2.6-eco',
    label: 'Seedance 2.6 特价',
    modality: 'video',
    family: 'seedance',
    billing_mode: 'per_second',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 30,
    resolutions: ['720p', '1080p', '4k'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9'],
    supports_retake: true,
    supports_audio: true,
    supports_draft_mode: false,
    pricing_summary: '720p: ¥0.20/0.30/秒 · 1080p: ¥0.70/1.40/秒 · 4K: ¥1.20/2.40/秒（支持按次计费）',
    supported_adapters: ['vipprompt']
  },
  {
    id: 'seedance-2.6-flash-eco',
    label: 'Seedance 2.6 Flash 特价',
    modality: 'video',
    family: 'seedance',
    billing_mode: 'per_second',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 30,
    resolutions: ['480p', '720p', '1080p'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9'],
    supports_retake: true,
    supports_audio: true,
    supports_draft_mode: false,
    pricing_summary: '480p: ¥0.04/0.08/秒 · 720p: ¥0.06/0.12/秒 · 1080p: ¥0.25/0.50/秒（支持按次计费）',
    supported_adapters: ['vipprompt']
  },
  {
    id: 'happywan',
    label: 'HappyWan',
    modality: 'video',
    family: 'happywan',
    billing_mode: 'per_second',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 45,
    resolutions: ['480p', '720p', '1080p'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive'],
    supports_retake: true,
    supports_audio: true,
    pricing_summary: '480p: 0.30元/秒 · 720p: 0.60元/秒 · 1080p: 1.00元/秒',
    supported_adapters: ['maitoken', 'xingapi']
  },
  {
    id: 'happywan-prime',
    label: 'HappyWan Prime',
    modality: 'video',
    family: 'happywan',
    billing_mode: 'per_second',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 45,
    resolutions: ['480p', '720p', '1080p'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive'],
    supports_retake: true,
    supports_audio: true,
    pricing_summary: '480p: 0.20元/秒 · 720p: 0.40元/秒 · 1080p: 0.70元/秒',
    supported_adapters: ['maitoken', 'xingapi']
  },
  {
    id: 'happywan-eco',
    label: 'HappyWan 特价',
    modality: 'video',
    family: 'happywan',
    billing_mode: 'per_second',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 45,
    resolutions: ['480p', '720p', '1080p'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive'],
    supports_retake: true,
    supports_audio: true,
    supports_draft_mode: false,
    pricing_summary: '480p: 0.15元/秒 · 720p: 0.30元/秒 · 1080p: 0.50元/秒（支持按次计费）',
    supported_adapters: ['nskeven', 'vipprompt']
  },
  {
    id: 'happywan-prime-eco',
    label: 'HappyWan Prime 特价',
    modality: 'video',
    family: 'happywan',
    billing_mode: 'per_second',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 45,
    resolutions: ['480p', '720p', '1080p'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive'],
    supports_retake: true,
    supports_audio: true,
    supports_draft_mode: false,
    pricing_summary: '480p: 0.12元/秒 · 720p: 0.24元/秒 · 1080p: 0.42元/秒（支持按次计费）',
    supported_adapters: ['vipprompt']
  },
  {
    id: 'magi-2.5-eco',
    label: 'Magi-2.5 特价',
    modality: 'video',
    family: 'magi',
    billing_mode: 'per_second',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 30,
    resolutions: ['1080p'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive'],
    supports_retake: true,
    supports_audio: true,
    supports_draft_mode: false,
    pricing_summary: '1080p: 0.60元/秒（支持按次计费）',
    supported_adapters: ['nskeven']
  },
  {
    id: 'kling-4.5-preview',
    label: 'Kling 4.5 Preview',
    modality: 'video',
    family: 'kling',
    billing_mode: 'per_second',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 45,
    resolutions: ['480p', '1080p'],
    ratios: ['16:9', '4:3', '1:1', '3:4', '9:16', '21:9'],
    supports_retake: false,
    supports_audio: true,
    supports_draft_mode: true,
    pricing_summary: '480p 样片: 0.40元/秒 · 1080p 正片: 1.20元/秒',
    supported_adapters: ['maitoken_kling']
  },
  {
    id: 'kling-4.5-preview-eco',
    label: 'Kling 4.5 Preview 特价',
    modality: 'video',
    family: 'kling',
    billing_mode: 'per_second',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 45,
    resolutions: ['480p', '1080p'],
    ratios: ['16:9', '4:3', '1:1', '3:4', '9:16', '21:9'],
    supports_retake: false,
    supports_audio: true,
    supports_draft_mode: false,
    pricing_summary: '480p: 0.25元/秒 · 1080p: 0.75元/秒',
    supported_adapters: ['nskeven', 'vipprompt']
  },
  {
    id: 'muse-video-2.0',
    label: 'Muse Video 2.0',
    modality: 'video',
    family: 'muse',
    billing_mode: 'per_second',
    currency: 'CNY',
    min_duration: 4,
    max_duration: 30,
    resolutions: ['720p'],
    ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', 'adaptive'],
    supports_retake: false,
    supports_audio: false,
    supports_draft_mode: false,
    frame_mode_omits_ratio: true,
    pricing_summary: '720p: 0.07元/秒',
    supported_adapters: ['maitoken', 'oairegbox']
  }
]

export const DEFAULT_IMAGE_MODELS: ImageAdminModelCatalogItem[] = [
  {
    id: 'seedream-5.5',
    label: 'Seedream 5.5',
    modality: 'image',
    family: 'seedream',
    billing_mode: 'per_image_pixel_tier',
    currency: 'CNY',
    resolutions: ['1K', '1.5K', '2K', '3K'],
    ratios: ['1:1', '16:9', '9:16', '4:3', '3:4', '3:2', '2:3', '21:9'],
    max_ref_images: 14,
    supports_layer: true,
    layer_max_count_min: 2,
    layer_max_count_max: 30,
    pricing_summary:
      '1K/1.5K(≤2.61M px): 0.25元/张 · 2K(≤6.00M px): 0.45元/张 · 3K(>6.00M px): 0.65元/张 · 参考图: 0.05元/张',
    supported_adapters: ['maitoken', 'maitoken_seedream_eco']
  },
  {
    id: 'muse-image-2.0',
    label: 'Muse Image 2.0',
    modality: 'image',
    family: 'muse',
    billing_mode: 'per_image_pixel_tier',
    currency: 'CNY',
    resolutions: ['2K'],
    ratios: ['1:1', '16:9', '9:16', '4:3', '3:4', '3:2', '2:3'],
    max_ref_images: 20,
    supports_layer: false,
    layer_max_count_min: 0,
    layer_max_count_max: 0,
    pricing_summary: '2K: 0.03元/张',
    supported_adapters: ['oairegbox']
  },
  {
    id: 'midjourney-v9',
    label: 'Midjourney V9',
    modality: 'image',
    family: 'midjourney',
    billing_mode: 'per_request',
    currency: 'CNY',
    resolutions: ['1K'],
    ratios: ['1:1', '16:9', '9:16', '4:3', '3:4', '3:2', '2:3', '21:9'],
    max_ref_images: 10,
    supports_layer: false,
    layer_max_count_min: 0,
    layer_max_count_max: 0,
    pricing_summary: '四宫格生图(1K): ¥0.30/次 · 选图放大(4K): ¥0.60/次',
    supported_adapters: ['midjourney_discord']
  }
]

export const DEFAULT_AUDIO_MODELS: AudioAdminModelCatalogItem[] = [
  {
    id: 'seed-audio-1.5',
    label: 'Seed Audio 1.5',
    modality: 'audio',
    family: 'seed-audio',
    billing_mode: 'per_second',
    currency: 'CNY',
    resolutions: [],
    ratios: [],
    scenarios: ['text-reading', 'omni-dubbing'],
    supports_voice_design: true,
    voice_count: 143,
    max_ref_images: 1,
    max_ref_audios: 6,
    max_ref_videos: 1,
    pricing_summary: '无参考视频: ¥0.05/秒 · 含参考视频: ¥0.10/秒',
    supported_adapters: ['maitoken']
  },
  {
    id: 'suno-v6',
    label: 'Suno V6',
    modality: 'audio',
    family: 'suno',
    billing_mode: 'per_request',
    currency: 'CNY',
    resolutions: [],
    ratios: [],
    supports_music_generation: true,
    music_limits: {
      prompt_max_chars: 3000,
      lyrics_max_chars: 5000,
      style_max_chars: 1000,
      title_max_chars: 80,
      negative_tags_max_chars: 1000,
      min_duration_seconds: 10,
      max_duration_seconds: 360
    },
    pricing_summary: '¥0.80/次',
    supported_adapters: ['apimart']
  },
  {
    id: 'suno-v6.1',
    label: 'Suno V6.1',
    modality: 'audio',
    family: 'suno',
    billing_mode: 'per_request',
    currency: 'CNY',
    resolutions: [],
    ratios: [],
    supports_music_generation: true,
    music_limits: {
      prompt_max_chars: 3000,
      lyrics_max_chars: 5000,
      style_max_chars: 1000,
      title_max_chars: 80,
      negative_tags_max_chars: 1000,
      min_duration_seconds: 10,
      max_duration_seconds: 360
    },
    pricing_summary: '¥1.00/次',
    supported_adapters: ['apimart']
  }
]

export function defaultCatalogForModality(modality: MediaModality = 'video'): MediaAccountsCatalogResponse {
  return {
    adapters:
      modality === 'image'
        ? DEFAULT_IMAGE_ADAPTERS
        : modality === 'audio'
          ? DEFAULT_AUDIO_ADAPTERS
          : DEFAULT_MEDIA_ADAPTERS,
    models:
      modality === 'image'
        ? DEFAULT_IMAGE_MODELS
        : modality === 'audio'
          ? DEFAULT_AUDIO_MODELS
          : DEFAULT_VIDEO_MODELS,
    video_adapters: DEFAULT_MEDIA_ADAPTERS,
    video_models: DEFAULT_VIDEO_MODELS,
    image_adapters: DEFAULT_IMAGE_ADAPTERS,
    image_models: DEFAULT_IMAGE_MODELS,
    audio_adapters: DEFAULT_AUDIO_ADAPTERS,
    audio_models: DEFAULT_AUDIO_MODELS
  }
}

export async function getCatalog(
  modality: MediaModality = 'video'
): Promise<MediaAccountsCatalogResponse> {
  const { data } = await apiClient.get<Partial<MediaAccountsCatalogResponse>>(
    '/admin/media-accounts/catalog',
    {
      params: { modality }
    }
  )

  const videoAdapters =
    Array.isArray(data?.video_adapters) && data.video_adapters.length > 0
      ? data.video_adapters
      : modality === 'video' && Array.isArray(data?.adapters) && data.adapters.length > 0
        ? data.adapters
        : DEFAULT_MEDIA_ADAPTERS

  const videoModels =
    Array.isArray(data?.video_models) && data.video_models.length > 0
      ? data.video_models
      : modality === 'video' && Array.isArray(data?.models) && data.models.length > 0
        ? data.models
        : DEFAULT_VIDEO_MODELS

  const imageAdapters =
    Array.isArray(data?.image_adapters) && data.image_adapters.length > 0
      ? data.image_adapters
      : modality === 'image' && Array.isArray(data?.adapters) && data.adapters.length > 0
        ? data.adapters
        : DEFAULT_IMAGE_ADAPTERS

  const imageModels =
    Array.isArray(data?.image_models) && data.image_models.length > 0
      ? data.image_models
      : modality === 'image' && Array.isArray(data?.models) && data.models.length > 0
        ? data.models
        : DEFAULT_IMAGE_MODELS

  const audioAdapters =
    Array.isArray(data?.audio_adapters) && data.audio_adapters.length > 0
      ? data.audio_adapters
      : modality === 'audio' && Array.isArray(data?.adapters) && data.adapters.length > 0
        ? data.adapters
        : DEFAULT_AUDIO_ADAPTERS

  const audioModels =
    Array.isArray(data?.audio_models) && data.audio_models.length > 0
      ? data.audio_models
      : modality === 'audio' && Array.isArray(data?.models) && data.models.length > 0
        ? data.models
        : DEFAULT_AUDIO_MODELS

  return {
    adapters:
      modality === 'image'
        ? imageAdapters
        : modality === 'audio'
          ? audioAdapters
          : videoAdapters,
    models:
      modality === 'image'
        ? imageModels
        : modality === 'audio'
          ? audioModels
          : videoModels,
    video_adapters: videoAdapters,
    video_models: videoModels,
    image_adapters: imageAdapters,
    image_models: imageModels,
    audio_adapters: audioAdapters,
    audio_models: audioModels
  }
}

export async function list(
  params: ListMediaAccountsParams = {}
): Promise<ListMediaAccountsResponse> {
  const modality: MediaModality =
    params.modality === 'image' ? 'image' : params.modality === 'audio' ? 'audio' : 'video'
  const query: Record<string, string | number> = {
    modality,
    page: params.page ?? 1,
    page_size: params.page_size ?? 20
  }
  if (params.adapter_type) query.adapter_type = params.adapter_type
  if (params.logical_model) query.logical_model = params.logical_model
  if (params.group_id && params.group_id > 0) query.group_id = params.group_id
  if (params.status) query.status = params.status
  if (params.search?.trim()) query.search = params.search.trim()

  const { data } = await apiClient.get<ListMediaAccountsResponse>('/admin/media-accounts', {
    params: query
  })
  return {
    items: Array.isArray(data?.items) ? data.items : [],
    total: typeof data?.total === 'number' ? data.total : 0,
    page: typeof data?.page === 'number' ? data.page : (query.page as number),
    page_size: typeof data?.page_size === 'number' ? data.page_size : (query.page_size as number),
    model_coverage: Array.isArray(data?.model_coverage) ? data.model_coverage : []
  }
}

export async function create(payload: CreateMediaAccountRequest): Promise<MediaAccount> {
  const { data } = await apiClient.post<MediaAccount>('/admin/media-accounts', {
    ...payload,
    modality: payload.modality || 'video'
  })
  return data
}

export async function update(
  id: number,
  payload: UpdateMediaAccountRequest
): Promise<MediaAccount> {
  const { data } = await apiClient.put<MediaAccount>(`/admin/media-accounts/${id}`, {
    ...payload,
    modality: payload.modality || 'video'
  })
  return data
}

export async function updateStatus(
  id: number,
  payload: UpdateMediaAccountStatusRequest
): Promise<MediaAccount> {
  const { data } = await apiClient.patch<MediaAccount>(
    `/admin/media-accounts/${id}/status`,
    payload
  )
  return data
}

export async function remove(id: number): Promise<{ deleted: boolean }> {
  const { data } = await apiClient.delete<{ deleted: boolean }>(`/admin/media-accounts/${id}`)
  return data
}

export async function testDraft(
  payload: TestMediaAccountDraftRequest
): Promise<TestMediaAccountResponse> {
  const { data } = await apiClient.post<TestMediaAccountResponse>('/admin/media-accounts/test', {
    ...payload,
    modality: payload.modality || 'video'
  })
  return data
}

export async function testById(id: number): Promise<TestMediaAccountResponse> {
  const { data } = await apiClient.post<TestMediaAccountResponse>(
    `/admin/media-accounts/${id}/test`
  )
  return data
}

export const mediaAccountsAPI = {
  getCatalog,
  list,
  create,
  update,
  updateStatus,
  remove,
  testDraft,
  testById
}

export default mediaAccountsAPI
