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
  resolution_prices: Record<string, YingzoVideoTierPrice>
}

export interface YingzoTierPricingConfig {
  llm: YingzoLLMPricingConfig
  images: Record<string, YingzoImageModelPricing>
  videos: Record<string, YingzoVideoModelPricing>
}

export interface YingzoDisabledModels {
  llm?: string[]
  images?: string[]
  videos?: string[]
}

export interface YingzoPricingConfig {
  version: number
  currency: string
  updated_at?: string
  tiers: Record<YingzoTier, YingzoTierPricingConfig>
  disabled_models?: YingzoDisabledModels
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
  tier_groups: YingzoTierGroupMeta[]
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
