/**
 * Admin WauleFlow multi-tier (yingzo / vip / svip) CNY model pricing API endpoints
 */

import { apiClient } from '../client'

export type YingzoTier = 'yingzo' | 'vip' | 'svip'

export interface YingzoLLMPricingConfig {
  default_multiplier: number
  model_multipliers: Record<string, number>
}

export interface YingzoImageModelPricing {
  resolution_prices: Record<string, number>
  ref_image_price?: number
  free_ref_images?: number
}

export interface YingzoVideoTierPrice {
  without_video_ref: number
  with_video_ref: number
}

export interface YingzoVideoModelPricing {
  billing_mode?: 'per_second' | 'per_request' | string
  resolution_prices: Record<string, YingzoVideoTierPrice>
}

export interface YingzoAudioModelPricing {
  no_video?: number
  with_video?: number
  price_per_request?: number
}

export interface YingzoTierPricingConfig {
  llm: YingzoLLMPricingConfig
  images: Record<string, YingzoImageModelPricing>
  videos: Record<string, YingzoVideoModelPricing>
  audios: Record<string, YingzoAudioModelPricing>
}

export interface YingzoDisabledModels {
  llm?: string[]
  images?: string[]
  videos?: string[]
  audios?: string[]
}

export interface YingzoClientAPIKeyGroupConfig {
  enabled: boolean
}

export interface YingzoClientAPIKeysConfig {
  openai: YingzoClientAPIKeyGroupConfig
  gemini: YingzoClientAPIKeyGroupConfig
  claude: YingzoClientAPIKeyGroupConfig
  require_recharged: boolean
}

export interface YingzoClientAPIKeyGroupStatus {
  slot: 'openai' | 'gemini' | 'claude'
  label: string
  platform: string
  group_id: number
  group_name: string
  group_exists: boolean
  group_active: boolean
  enabled: boolean
  price_configured: boolean
  ready: boolean
  reason?: string
  active_accounts: number
  enabled_model_count: number
  priced_model_count: number
  available_models: string[]
}

export interface YingzoPricingConfig {
  version: number
  currency: string
  updated_at?: string
  tiers: Record<YingzoTier, YingzoTierPricingConfig>
  disabled_models?: YingzoDisabledModels
  client_api_keys?: YingzoClientAPIKeysConfig
}

export interface YingzoAdminLLMModelItem {
  id: string
  label: string
  platform?: string
  channel_input_price_per_m?: number
  channel_output_price_per_m?: number
  channel_cache_read_per_m?: number
  channel_cache_write_per_m?: number
  pricing_source?: string
  has_explicit_channel_price: boolean
}

export interface YingzoAdminImageModelItem {
  id: string
  label: string
  resolutions: string[]
  supports_ref_pricing: boolean
  supports_layer: boolean
}

export interface YingzoAdminVideoModelItem {
  id: string
  label: string
  resolutions: string[]
  output_duration_only_billing?: boolean
  supports_per_request_billing?: boolean
}

export interface YingzoAdminAudioModelItem {
  id: string
  label: string
  billing_mode?: 'per_second' | 'per_request' | string
  scenarios?: string[]
  voice_count?: number
  supports_voice_design?: boolean
  supports_music_generation?: boolean
}

export interface YingzoTierGroupMeta {
  tier: YingzoTier
  group_id: number
  name: string
}

export interface YingzoAdminPricingResponse {
  config: YingzoPricingConfig
  llm_models: YingzoAdminLLMModelItem[]
  image_models: YingzoAdminImageModelItem[]
  video_models: YingzoAdminVideoModelItem[]
  audio_models: YingzoAdminAudioModelItem[]
  tier_groups: YingzoTierGroupMeta[]
  client_api_key_statuses?: YingzoClientAPIKeyGroupStatus[]
}

export interface SetUserTierResponse {
  user_id: number
  tier: YingzoTier
}

export async function getConfig(): Promise<YingzoAdminPricingResponse> {
  const { data } = await apiClient.get<YingzoAdminPricingResponse>('/admin/yingzo-pricing')
  return data
}

export async function updateConfig(config: YingzoPricingConfig): Promise<YingzoPricingConfig> {
  const { data } = await apiClient.put<YingzoPricingConfig>('/admin/yingzo-pricing', config)
  return data
}

export async function setUserTier(userId: number, tier: YingzoTier): Promise<SetUserTierResponse> {
  const { data } = await apiClient.put<SetUserTierResponse>(`/admin/yingzo-pricing/users/${userId}/tier`, {
    tier
  })
  return data
}

export const yingzoPricingAPI = {
  getConfig,
  updateConfig,
  setUserTier
}

export default yingzoPricingAPI
