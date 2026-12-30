<template>
  <BaseDialog
    :show="show"
    :title="dialogTitle"
    width="wide"
    @close="handleClose"
  >
    <form id="video-account-form" class="space-y-5" @submit.prevent="handleSubmit">
      <!-- Modality Switcher (Create mode) / Read-only Modality Badge (Edit mode) -->
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div
          v-if="!isEdit"
          class="inline-flex items-center rounded-xl border border-gray-200/80 bg-gray-100/90 p-1 dark:border-dark-700 dark:bg-dark-900/60"
          role="tablist"
        >
          <button
            type="button"
            role="tab"
            :aria-selected="form.modality === 'video'"
            class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-semibold transition-all"
            :class="
              form.modality === 'video'
                ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-400'
                : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
            "
            @click="switchModality('video')"
          >
            <Icon name="play" size="xs" />
            <span>{{ t('admin.videoAccounts.switcher.videoAccounts') }}</span>
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="form.modality === 'image'"
            class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-semibold transition-all"
            :class="
              form.modality === 'image'
                ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-400'
                : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
            "
            @click="switchModality('image')"
          >
            <Icon name="sparkles" size="xs" />
            <span>{{ t('admin.videoAccounts.switcher.imageAccounts') }}</span>
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="form.modality === 'audio'"
            class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-semibold transition-all"
            :class="
              form.modality === 'audio'
                ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-400'
                : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
            "
            @click="switchModality('audio')"
          >
            <Icon name="microphone" size="xs" />
            <span>{{ t('admin.videoAccounts.switcher.audioAccounts') }}</span>
          </button>
        </div>

        <div
          v-else
          class="inline-flex items-center gap-2 rounded-lg border border-gray-200 bg-gray-50 px-3 py-1.5 text-xs font-medium text-gray-700 dark:border-dark-700 dark:bg-dark-900/60 dark:text-gray-300"
        >
          <Icon
            :name="
              form.modality === 'image'
                ? 'sparkles'
                : form.modality === 'audio'
                  ? 'microphone'
                  : 'play'
            "
            size="xs"
            class="text-primary-500"
          />
          <span>
            {{
              form.modality === 'image'
                ? t('admin.videoAccounts.switcher.imageAccounts')
                : form.modality === 'audio'
                  ? t('admin.videoAccounts.switcher.audioAccounts')
                  : t('admin.videoAccounts.switcher.videoAccounts')
            }}
          </span>
          <span class="text-gray-400 dark:text-gray-500">·</span>
          <span class="text-[11px] text-gray-400 dark:text-gray-500">
            {{ t('admin.videoAccounts.modal.modalityLockedHint') }}
          </span>
        </div>

        <span class="inline-flex items-center gap-1.5 text-[11px] text-sky-700 dark:text-sky-300">
          <Icon name="infoCircle" size="xs" class="shrink-0" />
          <span>{{ t('admin.videoAccounts.poolNotice.compact') }}</span>
        </span>
      </div>

      <!-- Section 1: Upstream Adapter Selection -->
      <div>
        <div class="mb-2.5 flex items-center justify-between gap-2">
          <label class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('admin.videoAccounts.modal.sections.adapter') }}
          </label>
          <span class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.videoAccounts.modal.sections.adapterHint') }}
          </span>
        </div>

        <div class="grid grid-cols-1 gap-3" :class="adapterGridColsClass">
          <button
            v-for="adapter in adapters"
            :key="`${form.modality}-${adapter.type}`"
            type="button"
            class="group relative flex flex-col rounded-xl border p-3.5 text-left transition-all"
            :class="adapterCardClass(adapter.type)"
            @click="selectAdapter(adapter.type)"
          >
            <div class="flex items-start justify-between gap-2">
              <div class="flex items-center gap-2">
                <span
                  class="inline-flex h-2.5 w-2.5 shrink-0 rounded-full"
                  :class="adapterDotClass(adapter.type)"
                ></span>
                <span class="text-sm font-semibold text-gray-900 dark:text-white">
                  {{ adapterDisplayName(adapter) }}
                </span>
              </div>
              <span
                v-if="form.adapter_type === adapter.type"
                class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full"
                :class="adapterCheckClass(adapter.type)"
              >
                <Icon name="check" size="xs" />
              </span>
            </div>

            <p class="mt-2 line-clamp-2 text-xs leading-relaxed text-gray-500 dark:text-gray-400">
              {{ adapterDescription(adapter) }}
            </p>

            <div class="mt-3 flex items-center justify-between gap-2 border-t border-gray-100 pt-2 dark:border-dark-700/70">
              <span class="truncate font-mono text-[11px] text-gray-400 dark:text-gray-500">
                {{
                  adapter.type === 'midjourney_discord'
                    ? t('admin.videoAccounts.imageAdapters.midjourney_discord.protocolBadge')
                    : formatHost(adapter.default_base_url)
                }}
              </span>
              <span
                class="shrink-0 rounded-md px-1.5 py-0.5 text-[11px] font-medium"
                :class="adapterBadgeClass(adapter.type)"
              >
                {{
                  t('admin.videoAccounts.modal.recommendedCount', {
                    count: adapter.recommended_models?.length ?? 0
                  })
                }}
              </span>
            </div>
          </button>
        </div>
      </div>

      <!-- Section 2: Credentials -->
      <div class="rounded-xl border border-gray-200/80 bg-gray-50/50 p-4 dark:border-dark-700 dark:bg-dark-900/40">
        <div class="mb-3 text-sm font-semibold text-gray-900 dark:text-white">
          {{ t('admin.videoAccounts.modal.sections.credentials') }}
        </div>

        <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
          <div :class="isMidjourneyDiscord ? 'md:col-span-2' : ''">
            <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.videoAccounts.fields.name') }} <span class="text-red-500">*</span>
            </label>
            <input
              v-model="form.name"
              type="text"
              class="input text-sm"
              :placeholder="
                isMidjourneyDiscord
                  ? t('admin.videoAccounts.placeholders.midjourneyName')
                  : isSeedreamEco
                    ? t('admin.videoAccounts.placeholders.seedreamEcoName')
                    : isNSKeven
                      ? t('admin.videoAccounts.placeholders.nskevenName')
                      : isVipPrompt
                        ? t('admin.videoAccounts.placeholders.vippromptName')
                        : form.modality === 'image'
                        ? t('admin.videoAccounts.placeholders.imageName')
                        : form.modality === 'audio'
                          ? t('admin.videoAccounts.placeholders.audioName')
                          : t('admin.videoAccounts.placeholders.name')
              "
              required
            />
          </div>

          <div v-if="!isMidjourneyDiscord">
            <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.videoAccounts.fields.baseUrl') }} <span class="text-red-500">*</span>
            </label>
            <input
              v-model="form.base_url"
              type="url"
              class="input font-mono text-sm"
              :placeholder="currentAdapter?.default_base_url || 'https://api.example.com'"
              required
            />
          </div>

          <div class="md:col-span-2">
            <div class="mb-1.5 flex flex-wrap items-center justify-between gap-2">
              <label class="text-xs font-medium text-gray-700 dark:text-gray-300">
                {{
                  isMidjourneyDiscord
                    ? t('admin.videoAccounts.fields.discordToken')
                    : t('admin.videoAccounts.fields.apiKey')
                }}
                <span v-if="!isEdit" class="text-red-500">*</span>
              </label>
              <span
                v-if="isEdit && account?.api_key_configured"
                class="inline-flex items-center gap-1 rounded-full bg-emerald-50 px-2 py-0.5 font-mono text-[11px] font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
              >
                <Icon name="lock" size="xs" />
                {{ account.api_key_masked || t('admin.videoAccounts.modal.apiKeyConfigured') }}
              </span>
            </div>
            <div class="relative">
              <input
                v-model="form.api_key"
                :type="showApiKey ? 'text' : 'password'"
                autocomplete="new-password"
                class="input pr-10 font-mono text-sm"
                :placeholder="
                  isMidjourneyDiscord
                    ? isEdit
                      ? t('admin.videoAccounts.placeholders.discordTokenKeep')
                      : t('admin.videoAccounts.placeholders.discordToken')
                    : isEdit
                      ? t('admin.videoAccounts.placeholders.apiKeyKeep')
                      : t('admin.videoAccounts.placeholders.apiKey')
                "
                :required="!isEdit"
              />
              <button
                type="button"
                class="absolute inset-y-0 right-0 flex items-center pr-3 text-gray-400 transition-colors hover:text-gray-600 dark:hover:text-gray-200"
                @click="showApiKey = !showApiKey"
              >
                <Icon :name="showApiKey ? 'eyeOff' : 'eye'" size="sm" />
              </button>
            </div>
          </div>

          <!-- Midjourney Discord 专属精简配置：Server ID / Channel ID / 可选代理地址 -->
          <template v-if="isMidjourneyDiscord">
            <div>
              <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.videoAccounts.fields.discordServerId') }} <span class="text-red-500">*</span>
              </label>
              <input
                v-model="form.server_id"
                type="text"
                inputmode="numeric"
                class="input font-mono text-sm"
                :placeholder="t('admin.videoAccounts.placeholders.discordServerId')"
                required
              />
            </div>

            <div>
              <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.videoAccounts.fields.discordChannelId') }} <span class="text-red-500">*</span>
              </label>
              <input
                v-model="form.channel_id"
                type="text"
                inputmode="numeric"
                class="input font-mono text-sm"
                :placeholder="t('admin.videoAccounts.placeholders.discordChannelId')"
                required
              />
            </div>

            <div class="md:col-span-2">
              <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.videoAccounts.fields.discordProxyUrl') }}
              </label>
              <input
                v-model="form.proxy_url"
                type="text"
                class="input font-mono text-sm"
                :placeholder="t('admin.videoAccounts.placeholders.discordProxyUrl')"
              />
              <p class="mt-1 text-[11px] text-gray-500 dark:text-gray-400">
                {{ t('admin.videoAccounts.discord.proxyHint') }}
              </p>
            </div>
          </template>
        </div>
      </div>

      <!-- Section 3: Bound Models & Scheduling -->
      <div class="space-y-4">
        <div>
          <div class="mb-2.5 flex flex-wrap items-center justify-between gap-2">
            <div>
              <label class="text-sm font-semibold text-gray-900 dark:text-white">
                {{
                  form.modality === 'image'
                    ? t('admin.videoAccounts.modal.sections.imageModels')
                    : form.modality === 'audio'
                      ? t('admin.videoAccounts.modal.sections.audioModels')
                      : t('admin.videoAccounts.modal.sections.models')
                }}
                <span class="text-red-500">*</span>
              </label>
              <span class="ml-2 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.videoAccounts.modal.selectedModelsCount', { count: selectedModelIds.length }) }}
              </span>
            </div>
            <div class="flex items-center gap-2 text-xs">
              <button
                type="button"
                class="rounded-md px-2 py-1 font-medium text-primary-600 hover:bg-primary-50 dark:text-primary-400 dark:hover:bg-primary-900/20"
                @click="applyRecommendedModels"
              >
                {{ t('admin.videoAccounts.modal.selectRecommended') }}
              </button>
              <button
                v-if="selectableModels.length > 1"
                type="button"
                class="rounded-md px-2 py-1 font-medium text-gray-600 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700"
                @click="selectAllAvailableModels"
              >
                {{ t('admin.videoAccounts.modal.selectAll') }}
              </button>
              <button
                type="button"
                class="rounded-md px-2 py-1 font-medium text-gray-500 hover:bg-gray-100 dark:text-gray-400 dark:hover:bg-dark-700"
                @click="clearSelectedModels"
              >
                {{ t('admin.videoAccounts.modal.clearModels') }}
              </button>
            </div>
          </div>

          <div
            class="grid grid-cols-1 gap-2"
            :class="selectableModels.length > 1 ? 'sm:grid-cols-2' : ''"
          >
            <label
              v-for="model in selectableModels"
              :key="model.id"
              class="flex cursor-pointer items-start gap-2.5 rounded-xl border px-3 py-2.5 transition-all"
              :class="
                isModelSelected(model.id)
                  ? 'border-primary-500 bg-primary-50/60 dark:border-primary-500/70 dark:bg-primary-900/20'
                  : 'border-gray-200 bg-white hover:border-gray-300 dark:border-dark-700 dark:bg-dark-800 dark:hover:border-dark-600'
              "
            >
              <input
                type="checkbox"
                class="mt-0.5 h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600 dark:bg-dark-700"
                :checked="isModelSelected(model.id)"
                @change="toggleModel(model)"
              />
              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <span class="inline-flex min-w-0 items-center gap-1.5 truncate text-sm font-medium text-gray-900 dark:text-white">
                    <ModelIcon
                      v-if="form.modality === 'audio' && (model.family === 'suno' || model.id.toLowerCase().includes('suno'))"
                      :model="model.id"
                      size="16px"
                      class="shrink-0"
                    />
                    <span class="truncate">{{ model.label }}</span>
                  </span>
                  <div class="flex shrink-0 flex-wrap items-center gap-1">
                    <!-- Video model feature badges -->
                    <span
                      v-if="form.modality === 'video' && model.min_duration && model.max_duration"
                      class="rounded bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300"
                    >
                      {{ model.min_duration }}-{{ model.max_duration }}s
                    </span>

                    <!-- Image model feature badges -->
                    <span
                      v-if="form.modality === 'image' && Array.isArray(model.resolutions) && model.resolutions.length > 0"
                      class="rounded bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-200"
                    >
                      {{ imageResolutionRangeBadge(model.resolutions) }}
                    </span>
                    <span
                      v-if="form.modality === 'image' && model.supports_layer"
                      class="rounded bg-violet-50 px-1.5 py-0.5 text-[10px] font-medium text-violet-700 dark:bg-violet-900/30 dark:text-violet-300"
                    >
                      {{ t('admin.videoAccounts.imageFeatures.supportsLayer') }}
                    </span>

                    <!-- Audio model feature badges -->
                    <span
                      v-if="form.modality === 'audio' && model.voice_count"
                      class="rounded bg-sky-50 px-1.5 py-0.5 text-[10px] font-medium text-sky-700 dark:bg-sky-900/30 dark:text-sky-300"
                    >
                      {{ t('admin.videoAccounts.audioFeatures.voiceCount', { count: model.voice_count }) }}
                    </span>
                    <span
                      v-if="form.modality === 'audio' && model.supports_voice_design"
                      class="rounded bg-violet-50 px-1.5 py-0.5 text-[10px] font-medium text-violet-700 dark:bg-violet-900/30 dark:text-violet-300"
                    >
                      {{ t('admin.videoAccounts.audioFeatures.supportsVoiceDesign') }}
                    </span>
                    <span
                      v-if="form.modality === 'audio' && model.supports_music_generation"
                      class="rounded bg-rose-50 px-1.5 py-0.5 text-[10px] font-medium text-rose-700 dark:bg-rose-900/30 dark:text-rose-300"
                    >
                      {{ t('admin.videoAccounts.audioFeatures.supportsMusicGeneration') }}
                    </span>

                    <!-- Billing mode badge -->
                    <span
                      class="rounded px-1.5 py-0.5 text-[10px] font-medium"
                      :class="billingModeBadgeClass(model.billing_mode)"
                    >
                      {{ billingModeLabel(model.billing_mode) }}
                    </span>
                  </div>
                </div>
                <div class="mt-0.5 flex flex-wrap items-center gap-2 text-[11px] text-gray-400 dark:text-gray-500">
                  <span class="truncate font-mono">{{ model.id }}</span>
                  <span v-if="form.modality === 'image' && model.max_ref_images">
                    · {{ t('admin.videoAccounts.imageFeatures.maxRefImages', { count: model.max_ref_images }) }}
                  </span>
                  <span v-if="form.modality === 'audio' && (model.max_ref_images || model.max_ref_audios || model.max_ref_videos)">
                    ·
                    {{
                      t('admin.videoAccounts.audioFeatures.maxRefSummary', {
                        images: model.max_ref_images ?? 0,
                        audios: model.max_ref_audios ?? 0,
                        videos: model.max_ref_videos ?? 0
                      })
                    }}
                  </span>
                </div>
                <div
                  v-if="(form.modality === 'image' || form.modality === 'audio') && model.pricing_summary"
                  class="mt-1 text-[11px] text-gray-500 dark:text-gray-400"
                >
                  {{ model.pricing_summary }}
                </div>
              </div>
            </label>
          </div>

          <div
            v-if="isNSKeven"
            class="mt-2.5 flex items-start gap-2 rounded-xl border border-cyan-200/80 bg-cyan-50/60 px-3 py-2 text-xs leading-relaxed text-cyan-800 dark:border-cyan-800/50 dark:bg-cyan-950/30 dark:text-cyan-200"
          >
            <Icon name="infoCircle" size="xs" class="mt-0.5 shrink-0 text-cyan-600 dark:text-cyan-400" />
            <span>{{ t('admin.videoAccounts.modal.nskevenMappingHint') }}</span>
          </div>

          <div
            v-if="isVipPrompt"
            class="mt-2.5 flex items-start gap-2 rounded-xl border border-fuchsia-200/80 bg-fuchsia-50/60 px-3 py-2 text-xs leading-relaxed text-fuchsia-800 dark:border-fuchsia-800/50 dark:bg-fuchsia-950/30 dark:text-fuchsia-200"
          >
            <Icon name="infoCircle" size="xs" class="mt-0.5 shrink-0 text-fuchsia-600 dark:text-fuchsia-400" />
            <span>{{ t('admin.videoAccounts.modal.vippromptMappingHint') }}</span>
          </div>

          <div
            v-if="isSeedreamOfficialImage || isSeedreamEco"
            class="mt-2.5 flex items-start gap-2 rounded-xl border px-3 py-2 text-xs leading-relaxed"
            :class="
              isSeedreamEco
                ? 'border-orange-200/80 bg-orange-50/60 text-orange-800 dark:border-orange-800/50 dark:bg-orange-950/30 dark:text-orange-200'
                : 'border-emerald-200/80 bg-emerald-50/60 text-emerald-800 dark:border-emerald-800/50 dark:bg-emerald-950/30 dark:text-emerald-200'
            "
          >
            <Icon
              name="infoCircle"
              size="xs"
              class="mt-0.5 shrink-0"
              :class="isSeedreamEco ? 'text-orange-600 dark:text-orange-400' : 'text-emerald-600 dark:text-emerald-400'"
            />
            <span>{{ t('admin.videoAccounts.modal.seedream3kRoutingHint') }}</span>
          </div>
        </div>

        <!-- Collapsible Advanced Mapping & Resolution Limits -->
        <div
          v-if="selectedModelRows.length > 0 && !isMidjourneyDiscord"
          class="overflow-hidden rounded-xl border border-gray-200 dark:border-dark-700"
        >
          <button
            type="button"
            class="flex w-full items-center justify-between bg-gray-50/80 px-4 py-2.5 text-left text-xs font-medium text-gray-700 transition-colors hover:bg-gray-100/80 dark:bg-dark-900/50 dark:text-gray-300 dark:hover:bg-dark-800"
            @click="advancedExpanded = !advancedExpanded"
          >
            <div class="flex items-center gap-2">
              <Icon
                name="chevronRight"
                size="xs"
                class="text-gray-400 transition-transform duration-200"
                :class="advancedExpanded ? 'rotate-90' : ''"
              />
              <span>{{ t('admin.videoAccounts.modal.advancedMappingTitle') }}</span>
              <span
                v-if="customizedAdvancedCount > 0"
                class="rounded-full bg-primary-100 px-2 py-0.5 text-[11px] font-semibold text-primary-700 dark:bg-primary-900/40 dark:text-primary-300"
              >
                {{
                  t('admin.videoAccounts.modal.customizedCount', {
                    count: customizedAdvancedCount
                  })
                }}
              </span>
            </div>
            <span class="text-[11px] text-gray-400 dark:text-gray-500">
              {{
                advancedExpanded
                  ? t('admin.videoAccounts.modal.collapse')
                  : t('admin.videoAccounts.modal.expandOptional')
              }}
            </span>
          </button>

          <div
            v-if="advancedExpanded"
            class="divide-y divide-gray-100 bg-white dark:divide-dark-700/70 dark:bg-dark-800"
          >
            <div
              v-for="row in selectedModelRows"
              :key="row.spec.id"
              class="grid grid-cols-1 gap-3 px-4 py-3 md:grid-cols-12 md:items-center"
            >
              <div class="md:col-span-4">
                <div class="text-xs font-medium text-gray-900 dark:text-white">
                  {{ row.spec.label }}
                </div>
                <div class="truncate font-mono text-[11px] text-gray-400 dark:text-gray-500">
                  {{ row.spec.id }}
                </div>
              </div>

              <div class="md:col-span-4">
                <input
                  v-model="row.binding.upstream_model"
                  type="text"
                  class="input py-1.5 font-mono text-xs"
                  :placeholder="defaultUpstreamModelFor(row.spec.id)"
                  :aria-label="t('admin.videoAccounts.modal.upstreamModelPlaceholder')"
                />
              </div>

              <div class="flex flex-wrap items-center gap-1.5 md:col-span-4 md:justify-end">
                <button
                  v-for="res in row.spec.resolutions"
                  :key="res"
                  type="button"
                  class="rounded-md border px-2 py-0.5 text-[11px] font-medium transition-colors"
                  :class="
                    row.binding.allowed_resolutions.includes(res)
                      ? 'border-primary-500 bg-primary-50 text-primary-700 dark:border-primary-500/70 dark:bg-primary-900/30 dark:text-primary-300'
                      : 'border-gray-200 bg-gray-50 text-gray-400 hover:border-gray-300 dark:border-dark-600 dark:bg-dark-900/60 dark:text-gray-500'
                  "
                  @click="toggleModelResolution(row.spec, res)"
                >
                  {{ formatResolutionChip(res) }}
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- Group Assignment -->
        <div class="rounded-xl border border-gray-200/80 bg-gray-50/50 p-4 dark:border-dark-700 dark:bg-dark-900/40">
          <div class="mb-2.5 flex items-center justify-between gap-2">
            <span class="text-sm font-semibold text-gray-900 dark:text-white">
              {{ t('admin.videoAccounts.modal.sections.groups') }}
            </span>
          </div>
          <GroupSelector
            :model-value="form.group_ids"
            :groups="eligibleGroups"
            @update:model-value="handleGroupIdsChange"
          />
          <p class="mt-2 text-[11px] leading-relaxed text-gray-500 dark:text-gray-400">
            {{
              isMidjourneyDiscord
                ? t('admin.videoAccounts.groups.midjourneyHint')
                : t('admin.videoAccounts.groups.generalHint')
            }}
          </p>
        </div>

        <!-- Scheduling Parameters -->
        <div class="rounded-xl border border-gray-200/80 bg-gray-50/50 p-4 dark:border-dark-700 dark:bg-dark-900/40">
          <div class="mb-3 flex items-center justify-between">
            <span class="text-sm font-semibold text-gray-900 dark:text-white">
              {{ t('admin.videoAccounts.modal.sections.scheduling') }}
            </span>
            <div class="flex items-center gap-3 text-xs">
              <label class="inline-flex cursor-pointer items-center gap-2 text-gray-700 dark:text-gray-300">
                <span>{{ t('admin.videoAccounts.fields.schedulable') }}</span>
                <Toggle v-model="form.schedulable" />
              </label>
            </div>
          </div>

          <div
            class="grid grid-cols-2 gap-3"
            :class="isMidjourneyDiscord ? 'sm:grid-cols-3' : 'sm:grid-cols-4'"
          >
            <div>
              <label class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400">
                {{ t('admin.videoAccounts.fields.concurrencyLimit') }}
                <span v-if="isMidjourneyDiscord" class="text-red-500">*</span>
              </label>
              <input
                v-model.number="form.concurrency_limit"
                type="number"
                min="1"
                step="1"
                required
                class="input py-1.5 text-sm"
              />
            </div>

            <div>
              <label class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400">
                {{ t('admin.videoAccounts.fields.priority') }}
              </label>
              <input
                v-model.number="form.priority"
                type="number"
                min="1"
                step="1"
                class="input py-1.5 text-sm"
              />
            </div>

            <div>
              <label class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400">
                {{ t('admin.videoAccounts.fields.weight') }}
              </label>
              <input
                v-model.number="form.weight"
                type="number"
                min="1"
                step="1"
                class="input py-1.5 text-sm"
              />
            </div>

            <div v-if="!isMidjourneyDiscord">
              <label class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400">
                {{ t('admin.videoAccounts.fields.rateMultiplier') }}
              </label>
              <input
                v-model.number="form.rate_multiplier"
                type="number"
                min="0.001"
                step="0.001"
                class="input py-1.5 text-sm"
              />
            </div>
          </div>

          <p
            v-if="isMidjourneyDiscord"
            class="mt-2 flex items-center gap-1.5 text-[11px] text-purple-700 dark:text-purple-300"
          >
            <Icon name="infoCircle" size="xs" class="shrink-0" />
            <span>{{ t('admin.videoAccounts.discord.concurrencyHint') }}</span>
          </p>

          <div
            v-if="isMidjourneyDiscord"
            class="mt-3.5 flex items-center gap-2 rounded-xl border border-purple-200/80 bg-purple-50/60 px-3 py-2.5 text-xs text-purple-800 dark:border-purple-800/50 dark:bg-purple-950/30 dark:text-purple-200"
          >
            <Icon name="lock" size="xs" class="shrink-0 text-purple-600 dark:text-purple-400" />
            <span>{{ t('admin.videoAccounts.discord.forceOssHint') }}</span>
          </div>

          <div
            v-else
            class="mt-3.5 border-t border-gray-200/70 pt-3.5 dark:border-dark-700/70"
          >
            <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
              <label class="text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.videoAccounts.fields.outputStorageRule') }}
              </label>
              <span class="text-[11px] text-gray-400 dark:text-gray-500">
                {{ t('admin.videoAccounts.storageRules.hint') }}
              </span>
            </div>
            <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <button
                type="button"
                class="flex items-start gap-2.5 rounded-xl border px-3 py-2.5 text-left transition-all"
                :class="
                  form.output_storage_rule === 'follow_global'
                    ? 'border-primary-500 bg-primary-50/60 ring-1 ring-primary-500/20 dark:border-primary-500/70 dark:bg-primary-900/20'
                    : 'border-gray-200 bg-white hover:border-gray-300 dark:border-dark-700 dark:bg-dark-800 dark:hover:border-dark-600'
                "
                @click="form.output_storage_rule = 'follow_global'"
              >
                <span
                  class="mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded-full border"
                  :class="
                    form.output_storage_rule === 'follow_global'
                      ? 'border-primary-600 bg-primary-600 text-white'
                      : 'border-gray-300 dark:border-dark-500'
                  "
                >
                  <Icon v-if="form.output_storage_rule === 'follow_global'" name="check" size="xs" />
                </span>
                <div class="min-w-0 flex-1">
                  <div class="text-xs font-semibold text-gray-900 dark:text-white">
                    {{ t('admin.videoAccounts.storageRules.followGlobal') }}
                  </div>
                  <div class="mt-0.5 text-[11px] leading-relaxed text-gray-500 dark:text-gray-400">
                    {{ t('admin.videoAccounts.storageRules.followGlobalDesc') }}
                  </div>
                </div>
              </button>

              <button
                type="button"
                class="flex items-start gap-2.5 rounded-xl border px-3 py-2.5 text-left transition-all"
                :class="
                  form.output_storage_rule === 'forward_url'
                    ? 'border-sky-500 bg-sky-50/60 ring-1 ring-sky-500/20 dark:border-sky-500/70 dark:bg-sky-900/20'
                    : 'border-gray-200 bg-white hover:border-gray-300 dark:border-dark-700 dark:bg-dark-800 dark:hover:border-dark-600'
                "
                @click="form.output_storage_rule = 'forward_url'"
              >
                <span
                  class="mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded-full border"
                  :class="
                    form.output_storage_rule === 'forward_url'
                      ? 'border-sky-600 bg-sky-600 text-white'
                      : 'border-gray-300 dark:border-dark-500'
                  "
                >
                  <Icon v-if="form.output_storage_rule === 'forward_url'" name="check" size="xs" />
                </span>
                <div class="min-w-0 flex-1">
                  <div class="text-xs font-semibold text-gray-900 dark:text-white">
                    {{ t('admin.videoAccounts.storageRules.forwardUrl') }}
                  </div>
                  <div class="mt-0.5 text-[11px] leading-relaxed text-gray-500 dark:text-gray-400">
                    {{ t('admin.videoAccounts.storageRules.forwardUrlDesc') }}
                  </div>
                </div>
              </button>
            </div>
          </div>

          <div class="mt-3">
            <label class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400">
              {{ t('admin.videoAccounts.fields.notes') }}
            </label>
            <input
              v-model="form.notes"
              type="text"
              class="input py-1.5 text-sm"
              :placeholder="t('admin.videoAccounts.placeholders.notes')"
            />
          </div>
        </div>
      </div>

      <!-- Inline Connectivity Test Feedback -->
      <div
        v-if="testResult"
        class="flex items-start justify-between gap-3 rounded-xl border px-4 py-3 text-xs"
        :class="
          testResult.ok
            ? 'border-emerald-200 bg-emerald-50/80 text-emerald-800 dark:border-emerald-800/60 dark:bg-emerald-900/20 dark:text-emerald-200'
            : 'border-red-200 bg-red-50/80 text-red-800 dark:border-red-800/60 dark:bg-red-900/20 dark:text-red-200'
        "
      >
        <div class="flex items-start gap-2.5">
          <Icon
            :name="testResult.ok ? 'checkCircle' : 'exclamationCircle'"
            size="sm"
            class="mt-0.5 shrink-0"
          />
          <div>
            <div class="font-semibold">
              {{
                testResult.ok
                  ? t('admin.videoAccounts.test.passed')
                  : t('admin.videoAccounts.test.failed')
              }}
              <span v-if="testResult.http_status" class="ml-1.5 font-mono font-normal opacity-80">
                HTTP {{ testResult.http_status }}
              </span>
            </div>
            <div class="mt-0.5 opacity-90">{{ testResult.message }}</div>
            <div
              v-if="testResult.detected_models && testResult.detected_models.length > 0"
              class="mt-1 font-mono text-[11px] opacity-80"
            >
              {{ t('admin.videoAccounts.test.detectedModels') }}:
              {{ testResult.detected_models.slice(0, 5).join(', ') }}
              <span v-if="testResult.detected_models.length > 5">
                +{{ testResult.detected_models.length - 5 }}
              </span>
            </div>
          </div>
        </div>
        <span
          v-if="typeof testResult.latency_ms === 'number'"
          class="shrink-0 rounded-md bg-white/70 px-2 py-0.5 font-mono text-[11px] font-medium dark:bg-dark-900/60"
        >
          {{ testResult.latency_ms }} ms
        </span>
      </div>
    </form>

    <template #footer>
      <div class="flex flex-wrap items-center justify-between gap-3">
        <button
          type="button"
          class="btn btn-secondary inline-flex items-center gap-1.5"
          :disabled="testing || saving"
          @click="handleTestConnection"
        >
          <span
            v-if="testing"
            class="h-3.5 w-3.5 animate-spin rounded-full border-2 border-current border-t-transparent"
          ></span>
          <Icon v-else name="bolt" size="sm" />
          <span>
            {{ testing ? t('admin.videoAccounts.test.testing') : t('admin.videoAccounts.actions.testConnection') }}
          </span>
        </button>

        <div class="flex items-center gap-2.5">
          <button
            type="button"
            class="btn btn-secondary"
            :disabled="saving"
            @click="handleClose"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            type="submit"
            form="video-account-form"
            class="btn btn-primary inline-flex items-center gap-1.5"
            :disabled="saving"
          >
            <span
              v-if="saving"
              class="h-3.5 w-3.5 animate-spin rounded-full border-2 border-white border-t-transparent"
            ></span>
            <span>{{ saving ? t('common.saving') : t('common.save') }}</span>
          </button>
        </div>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import GroupSelector from '@/components/common/GroupSelector.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import ModelIcon from '@/components/common/ModelIcon.vue'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import { supportsImagePricingPlatform } from '@/views/admin/groupsImagePricing'
import type { AdminGroup } from '@/types'
import {
  DEFAULT_AUDIO_ADAPTERS,
  DEFAULT_AUDIO_MODELS,
  DEFAULT_IMAGE_ADAPTERS,
  DEFAULT_IMAGE_MODELS,
  DEFAULT_MEDIA_ADAPTERS,
  DEFAULT_VIDEO_MODELS,
  mediaAccountsAPI,
  type MediaAccount,
  type MediaAccountSupportedModel,
  type MediaAccountsCatalogResponse,
  type MediaAdapterMeta,
  type MediaAdapterType,
  type MediaAdminModelCatalogItem,
  type MediaModality,
  type MediaOutputStorageRule,
  type TestMediaAccountResponse
} from '@/api/admin/mediaAccounts'
import { extractApiErrorMessage } from '@/utils/apiError'

interface Props {
  show: boolean
  account?: MediaAccount | null
  catalog?: MediaAccountsCatalogResponse | null
  groups?: AdminGroup[]
  defaultModality?: MediaModality
}

const props = withDefaults(defineProps<Props>(), {
  account: null,
  catalog: null,
  groups: () => [],
  defaultModality: 'video'
})

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'saved', account: MediaAccount): void
}>()

const { t, te } = useI18n()
const appStore = useAppStore()

const localCatalog = ref<MediaAccountsCatalogResponse | null>(null)
const localGroups = ref<AdminGroup[]>([])
const showApiKey = ref(false)
const advancedExpanded = ref(false)
const saving = ref(false)
const testing = ref(false)
const testResult = ref<TestMediaAccountResponse | null>(null)

const isEdit = computed(() => Boolean(props.account?.id))

const form = reactive({
  modality: 'video' as MediaModality,
  name: '',
  adapter_type: 'seedance_official' as MediaAdapterType,
  base_url: 'https://api.newtoken.club',
  api_key: '',
  server_id: '',
  channel_id: '',
  proxy_url: '',
  concurrency_limit: 5,
  priority: 50,
  weight: 100,
  rate_multiplier: 1.0,
  output_storage_rule: 'follow_global' as MediaOutputStorageRule,
  status: 'active' as 'active' | 'disabled',
  schedulable: true,
  notes: '',
  group_ids: [] as number[]
})

const isMidjourneyDiscord = computed(() => form.adapter_type === 'midjourney_discord')
const isNSKeven = computed(() => form.adapter_type === 'nskeven')
const isVipPrompt = computed(() => form.adapter_type === 'vipprompt')
const isSeedreamOfficialImage = computed(
  () => form.modality === 'image' && form.adapter_type === 'maitoken'
)
const isSeedreamEco = computed(
  () => form.modality === 'image' && form.adapter_type === 'maitoken_seedream_eco'
)

const allAvailableGroups = computed<AdminGroup[]>(() =>
  props.groups && props.groups.length > 0 ? props.groups : localGroups.value
)

// 按适配器类型筛选可绑定分组：
// - midjourney_discord：展示 midjourney 专属分组与 composite 聚合分组
// - 其他媒体适配器：展示 composite 聚合分组与支持生图的分组（排除 midjourney 专属分组）
const eligibleGroups = computed<AdminGroup[]>(() => {
  const selectedIds = new Set(form.group_ids)
  return allAvailableGroups.value.filter((group) => {
    if (isEdit.value && selectedIds.has(group.id)) return true
    if (isMidjourneyDiscord.value) {
      return group.platform === 'midjourney' || group.platform === 'composite'
    }
    return (
      group.platform === 'composite' ||
      (group.platform !== 'midjourney' && supportsImagePricingPlatform(group.platform))
    )
  })
})

function handleGroupIdsChange(ids: number[]) {
  form.group_ids = ids
}

const dialogTitle = computed(() => {
  if (form.modality === 'image') {
    return isEdit.value
      ? t('admin.videoAccounts.modal.editImageTitle')
      : t('admin.videoAccounts.modal.createImageTitle')
  }
  if (form.modality === 'audio') {
    return isEdit.value
      ? t('admin.videoAccounts.modal.editAudioTitle')
      : t('admin.videoAccounts.modal.createAudioTitle')
  }
  return isEdit.value
    ? t('admin.videoAccounts.modal.editTitle')
    : t('admin.videoAccounts.modal.createTitle')
})

const mergedCatalog = computed<MediaAccountsCatalogResponse>(() => {
  const src = props.catalog || localCatalog.value
  return {
    adapters: src?.adapters ?? DEFAULT_MEDIA_ADAPTERS,
    models: src?.models ?? DEFAULT_VIDEO_MODELS,
    video_adapters: src?.video_adapters?.length ? src.video_adapters : DEFAULT_MEDIA_ADAPTERS,
    video_models: src?.video_models?.length ? src.video_models : DEFAULT_VIDEO_MODELS,
    image_adapters: src?.image_adapters?.length ? src.image_adapters : DEFAULT_IMAGE_ADAPTERS,
    image_models: src?.image_models?.length ? src.image_models : DEFAULT_IMAGE_MODELS,
    audio_adapters: src?.audio_adapters?.length ? src.audio_adapters : DEFAULT_AUDIO_ADAPTERS,
    audio_models: src?.audio_models?.length ? src.audio_models : DEFAULT_AUDIO_MODELS
  }
})

const adapters = computed<MediaAdapterMeta[]>(() => {
  if (form.modality === 'image') return mergedCatalog.value.image_adapters
  if (form.modality === 'audio') return mergedCatalog.value.audio_adapters
  return mergedCatalog.value.video_adapters
})

const allModels = computed<MediaAdminModelCatalogItem[]>(() => {
  if (form.modality === 'image') return mergedCatalog.value.image_models
  if (form.modality === 'audio') return mergedCatalog.value.audio_models
  return mergedCatalog.value.video_models
})

const adapterGridColsClass = computed(() => {
  if (adapters.value.length <= 1) return 'grid-cols-1'
  if (adapters.value.length === 2 || adapters.value.length === 4) return 'md:grid-cols-2'
  return 'md:grid-cols-3'
})

const modelMap = computed(() => new Map(allModels.value.map((m) => [m.id, m])))

// Logical model ID -> binding configuration (only present when selected)
const modelBindings = reactive<Record<string, MediaAccountSupportedModel>>({})

const currentAdapter = computed(
  () => adapters.value.find((a) => a.type === form.adapter_type) || adapters.value[0]
)

const selectableModels = computed<MediaAdminModelCatalogItem[]>(() => {
  const adapterType = form.adapter_type
  const recommended = new Set(currentAdapter.value?.recommended_models ?? [])
  return allModels.value.filter(
    (m) =>
      (Array.isArray(m.supported_adapters) && m.supported_adapters.includes(adapterType)) ||
      recommended.has(m.id) ||
      Boolean(modelBindings[m.id])
  )
})

const selectedModelIds = computed(() =>
  Object.keys(modelBindings).filter((id) => modelBindings[id]?.enabled !== false)
)

const selectedModelRows = computed(() =>
  allModels.value
    .filter((spec) => Boolean(modelBindings[spec.id]))
    .map((spec) => ({
      spec,
      binding: modelBindings[spec.id]
    }))
)

const customizedAdvancedCount = computed(() => {
  let count = 0
  for (const row of selectedModelRows.value) {
    const defaultUpstream = defaultUpstreamModelFor(row.spec.id)
    const customName =
      row.binding.upstream_model.trim() !== '' &&
      row.binding.upstream_model.trim() !== defaultUpstream
    const defaultResolutions = defaultResolutionsFor(row.spec)
    const restrictedRes =
      row.binding.allowed_resolutions.length > 0 &&
      (row.binding.allowed_resolutions.length !== defaultResolutions.length ||
        row.binding.allowed_resolutions.some((r) => !defaultResolutions.includes(r)))
    if (customName || restrictedRes) {
      count++
    }
  }
  return count
})

function defaultUpstreamModelFor(modelId: string, adapter?: MediaAdapterMeta): string {
  const target = adapter ?? currentAdapter.value
  const mapped = target?.default_upstream_models?.[modelId]
  if (mapped) return mapped
  if (target?.type === 'maitoken_seedream_eco' && modelId === 'seedream-5.5') {
    return 'doubao-seedream-5.5'
  }
  return modelId
}

function defaultResolutionsFor(spec: MediaAdminModelCatalogItem, adapter?: MediaAdapterMeta): string[] {
  const target = adapter ?? currentAdapter.value
  const override = target?.default_model_resolutions?.[spec.id]
  if (Array.isArray(override) && override.length > 0) {
    return [...override]
  }
  return [...spec.resolutions]
}

function clearBindings() {
  for (const key of Object.keys(modelBindings)) {
    delete modelBindings[key]
  }
}

function setModelSelection(
  modelIds: string[] | undefined,
  specs?: MediaAdminModelCatalogItem[],
  adapter?: MediaAdapterMeta
) {
  clearBindings()
  if (!Array.isArray(modelIds) || modelIds.length === 0) return
  const lookup = specs ? new Map(specs.map((m) => [m.id, m])) : modelMap.value
  for (const id of modelIds) {
    const spec = lookup.get(id)
    if (!spec) continue
    modelBindings[id] = {
      logical_model: id,
      upstream_model: '',
      allowed_resolutions: defaultResolutionsFor(spec, adapter),
      enabled: true
    }
  }
}

function switchModality(nextModality: MediaModality) {
  if (isEdit.value || form.modality === nextModality) return
  form.modality = nextModality
  advancedExpanded.value = false
  testResult.value = null

  const nextAdapters =
    nextModality === 'image'
      ? mergedCatalog.value.image_adapters
      : nextModality === 'audio'
        ? mergedCatalog.value.audio_adapters
        : mergedCatalog.value.video_adapters
  const nextModels =
    nextModality === 'image'
      ? mergedCatalog.value.image_models
      : nextModality === 'audio'
        ? mergedCatalog.value.audio_models
        : mergedCatalog.value.video_models
  const firstAdapter =
    nextAdapters[0] ||
    (nextModality === 'image'
      ? DEFAULT_IMAGE_ADAPTERS[0]
      : nextModality === 'audio'
        ? DEFAULT_AUDIO_ADAPTERS[0]
        : DEFAULT_MEDIA_ADAPTERS[0])

  form.adapter_type = firstAdapter.type
  form.base_url = firstAdapter.default_base_url
  form.server_id = ''
  form.channel_id = ''
  form.proxy_url = ''
  form.concurrency_limit = firstAdapter.type === 'midjourney_discord' ? 3 : 5
  form.output_storage_rule = 'follow_global'
  form.group_ids = []
  setModelSelection(firstAdapter.default_models, nextModels, firstAdapter)
}

function selectAdapter(type: MediaAdapterType) {
  if (form.adapter_type === type && isEdit.value) return
  const prevType = form.adapter_type
  form.adapter_type = type
  testResult.value = null
  const meta = adapters.value.find((a) => a.type === type)
  if (!meta) return
  if (type === 'midjourney_discord') {
    form.output_storage_rule = 'follow_global'
    advancedExpanded.value = false
  }
  if (!isEdit.value) {
    form.base_url = meta.default_base_url
    // 新建模式下切换适配器时自动应用推荐默认并发数（Discord 号池默认 3，其余默认 5）
    if (type === 'midjourney_discord' && prevType !== 'midjourney_discord' && form.concurrency_limit === 5) {
      form.concurrency_limit = 3
    } else if (type !== 'midjourney_discord' && prevType === 'midjourney_discord' && form.concurrency_limit === 3) {
      form.concurrency_limit = 5
    }
    // 清理不兼容目标适配器的已选分组
    const allowedIds = new Set(eligibleGroups.value.map((g) => g.id))
    form.group_ids = form.group_ids.filter((id) => allowedIds.has(id))
    setModelSelection(meta.default_models, undefined, meta)
  } else if (type === 'midjourney_discord') {
    form.base_url = ''
  } else if (!form.base_url.trim()) {
    form.base_url = meta.default_base_url
  }
}

function isModelSelected(modelId: string): boolean {
  return Boolean(modelBindings[modelId])
}

function toggleModel(spec: MediaAdminModelCatalogItem) {
  if (modelBindings[spec.id]) {
    delete modelBindings[spec.id]
  } else {
    modelBindings[spec.id] = {
      logical_model: spec.id,
      upstream_model: '',
      allowed_resolutions: defaultResolutionsFor(spec),
      enabled: true
    }
  }
}

function applyRecommendedModels() {
  const defaults = currentAdapter.value?.default_models ?? []
  setModelSelection(defaults)
}

function selectAllAvailableModels() {
  setModelSelection(selectableModels.value.map((m) => m.id))
}

function clearSelectedModels() {
  clearBindings()
}

function toggleModelResolution(spec: MediaAdminModelCatalogItem, resolution: string) {
  const binding = modelBindings[spec.id]
  if (!binding) return
  const idx = binding.allowed_resolutions.indexOf(resolution)
  if (idx >= 0) {
    if (binding.allowed_resolutions.length <= 1) return
    binding.allowed_resolutions.splice(idx, 1)
  } else {
    binding.allowed_resolutions.push(resolution)
    binding.allowed_resolutions.sort(
      (a, b) => spec.resolutions.indexOf(a) - spec.resolutions.indexOf(b)
    )
  }
}

function initForm() {
  showApiKey.value = false
  advancedExpanded.value = false
  testResult.value = null

  if (props.account) {
    const acc = props.account
    const accModality: MediaModality =
      acc.modality === 'image' ? 'image' : acc.modality === 'audio' ? 'audio' : 'video'
    form.modality = accModality
    form.name = acc.name || ''
    form.adapter_type =
      acc.adapter_type || (accModality === 'video' ? 'seedance_official' : 'maitoken')
    form.base_url = form.adapter_type === 'midjourney_discord' ? '' : acc.base_url || ''
    form.api_key = ''
    form.server_id = typeof acc.extra?.server_id === 'string' ? acc.extra.server_id : ''
    form.channel_id = typeof acc.extra?.channel_id === 'string' ? acc.extra.channel_id : ''
    form.proxy_url = typeof acc.extra?.proxy_url === 'string' ? acc.extra.proxy_url : ''
    form.concurrency_limit =
      acc.concurrency_limit || (form.adapter_type === 'midjourney_discord' ? 3 : 5)
    form.priority = acc.priority ?? 50
    form.weight = acc.weight ?? 100
    form.rate_multiplier = acc.rate_multiplier || 1.0
    form.output_storage_rule =
      form.adapter_type === 'midjourney_discord'
        ? 'follow_global'
        : acc.output_storage_rule === 'forward_url'
          ? 'forward_url'
          : 'follow_global'
    form.status = acc.status || 'active'
    form.schedulable = acc.schedulable ?? true
    form.notes = acc.notes || ''
    form.group_ids = Array.isArray(acc.group_ids)
      ? [...acc.group_ids]
      : (acc.groups?.map((g) => g.id) ?? [])

    const targetModels =
      accModality === 'image'
        ? mergedCatalog.value.image_models
        : accModality === 'audio'
          ? mergedCatalog.value.audio_models
          : mergedCatalog.value.video_models
    const lookup = new Map(targetModels.map((m) => [m.id, m]))

    const accAdapters =
      accModality === 'image'
        ? mergedCatalog.value.image_adapters
        : accModality === 'audio'
          ? mergedCatalog.value.audio_adapters
          : mergedCatalog.value.video_adapters
    const accAdapterMeta = accAdapters.find((a) => a.type === form.adapter_type)

    clearBindings()
    for (const item of acc.supported_models ?? []) {
      if (item.enabled === false) continue
      const spec = lookup.get(item.logical_model)
      const resolutions =
        Array.isArray(item.allowed_resolutions) && item.allowed_resolutions.length > 0
          ? [...item.allowed_resolutions]
          : spec
            ? defaultResolutionsFor(spec, accAdapterMeta)
            : []
      const defaultUpstream = defaultUpstreamModelFor(item.logical_model, accAdapterMeta)
      modelBindings[item.logical_model] = {
        logical_model: item.logical_model,
        upstream_model:
          item.upstream_model &&
          item.upstream_model !== item.logical_model &&
          item.upstream_model !== defaultUpstream
            ? item.upstream_model
            : '',
        allowed_resolutions: resolutions,
        enabled: true
      }
    }
  } else {
    const initModality: MediaModality =
      props.defaultModality === 'image'
        ? 'image'
        : props.defaultModality === 'audio'
          ? 'audio'
          : 'video'
    form.modality = initModality
    const targetAdapters =
      initModality === 'image'
        ? mergedCatalog.value.image_adapters
        : initModality === 'audio'
          ? mergedCatalog.value.audio_adapters
          : mergedCatalog.value.video_adapters
    const targetModels =
      initModality === 'image'
        ? mergedCatalog.value.image_models
        : initModality === 'audio'
          ? mergedCatalog.value.audio_models
          : mergedCatalog.value.video_models
    const firstAdapter =
      targetAdapters[0] ||
      (initModality === 'image'
        ? DEFAULT_IMAGE_ADAPTERS[0]
        : initModality === 'audio'
          ? DEFAULT_AUDIO_ADAPTERS[0]
          : DEFAULT_MEDIA_ADAPTERS[0])

    form.name = ''
    form.adapter_type = firstAdapter.type
    form.base_url = firstAdapter.default_base_url
    form.api_key = ''
    form.server_id = ''
    form.channel_id = ''
    form.proxy_url = ''
    form.concurrency_limit = firstAdapter.type === 'midjourney_discord' ? 3 : 5
    form.priority = 50
    form.weight = 100
    form.rate_multiplier = 1.0
    form.output_storage_rule = 'follow_global'
    form.status = 'active'
    form.schedulable = true
    form.notes = ''
    form.group_ids = []
    setModelSelection(firstAdapter.default_models, targetModels, firstAdapter)
  }
}

async function ensureGroupsLoaded() {
  if (props.groups && props.groups.length > 0) return
  try {
    const data = await adminAPI.groups.getAll()
    localGroups.value = Array.isArray(data) ? data : []
  } catch {
    // 分组列表拉取失败时静默降级，不阻塞账号创建/编辑
  }
}

async function ensureCatalogLoaded() {
  if (
    props.catalog?.video_adapters?.length &&
    props.catalog?.image_adapters?.length &&
    props.catalog?.audio_adapters?.length
  ) {
    return
  }
  if (
    localCatalog.value?.video_adapters?.length &&
    localCatalog.value?.image_adapters?.length &&
    localCatalog.value?.audio_adapters?.length
  ) {
    return
  }
  try {
    localCatalog.value = await mediaAccountsAPI.getCatalog(props.defaultModality)
  } catch {
    // Fallback to built-in catalog defaults silently
  }
}

watch(
  () => props.show,
  async (visible) => {
    if (!visible) return
    // 首帧同步初始化表单，确保弹窗立即以正确模态渲染，避免等待异步请求导致闪烁或阻塞
    initForm()
    const prevAdapterCount = adapters.value.length
    await Promise.all([ensureCatalogLoaded(), ensureGroupsLoaded()])
    if (
      props.show &&
      !isEdit.value &&
      adapters.value.length !== prevAdapterCount &&
      selectedModelIds.value.length === 0
    ) {
      initForm()
    }
  },
  { immediate: true }
)

function buildSupportedModelsPayload(): MediaAccountSupportedModel[] {
  return selectedModelRows.value.map(({ spec, binding }) => {
    const customUpstream = binding.upstream_model.trim()
    const mappedDefault =
      currentAdapter.value?.default_upstream_models?.[spec.id] ||
      (currentAdapter.value?.type === 'maitoken_seedream_eco' && spec.id === 'seedream-5.5'
        ? 'doubao-seedream-5.5'
        : '')
    return {
      logical_model: spec.id,
      upstream_model: customUpstream || mappedDefault,
      allowed_resolutions:
        binding.allowed_resolutions.length > 0
          ? [...binding.allowed_resolutions]
          : defaultResolutionsFor(spec),
      enabled: true
    }
  })
}

// 校验 Discord 代理地址格式：留空视为直连，非空须为 http/https/socks5/socks5h 且含有效主机名
function isValidDiscordProxyUrl(raw: string): boolean {
  const trimmed = raw.trim()
  if (!trimmed) return true
  if (!/^(https?|socks5h?):\/\//i.test(trimmed)) return false
  try {
    const normalized = trimmed.replace(/^(https?|socks5h?):\/\//i, 'http://')
    const parsed = new URL(normalized)
    return Boolean(parsed.hostname)
  } catch {
    return false
  }
}

// 校验 Midjourney Discord 专属字段（Server ID / Channel ID 为纯数字 Snowflake，Proxy URL 可选）
function validateMidjourneyDiscordFields(): boolean {
  if (!/^\d+$/.test(form.server_id.trim())) {
    appStore.showWarning(t('admin.videoAccounts.validation.discordServerIdRequired'))
    return false
  }
  if (!/^\d+$/.test(form.channel_id.trim())) {
    appStore.showWarning(t('admin.videoAccounts.validation.discordChannelIdRequired'))
    return false
  }
  if (!isValidDiscordProxyUrl(form.proxy_url)) {
    appStore.showWarning(t('admin.videoAccounts.validation.discordProxyUrlInvalid'))
    return false
  }
  return true
}

function buildDiscordExtraPayload() {
  return {
    server_id: form.server_id.trim(),
    channel_id: form.channel_id.trim(),
    proxy_url: form.proxy_url.trim()
  }
}

async function handleTestConnection() {
  if (isMidjourneyDiscord.value) {
    if (!isEdit.value && !form.api_key.trim()) {
      appStore.showWarning(t('admin.videoAccounts.validation.discordTokenRequired'))
      return
    }
    if (!validateMidjourneyDiscordFields()) return
  } else {
    if (!form.base_url.trim()) {
      appStore.showWarning(t('admin.videoAccounts.validation.baseUrlRequired'))
      return
    }
    if (!isEdit.value && !form.api_key.trim()) {
      appStore.showWarning(t('admin.videoAccounts.validation.apiKeyRequired'))
      return
    }
  }
  testing.value = true
  testResult.value = null
  try {
    const res = await mediaAccountsAPI.testDraft({
      modality: form.modality,
      adapter_type: form.adapter_type,
      base_url: isMidjourneyDiscord.value ? '' : form.base_url.trim(),
      api_key: form.api_key.trim() || undefined,
      account_id: isEdit.value && !form.api_key.trim() ? props.account?.id : undefined,
      extra: isMidjourneyDiscord.value ? buildDiscordExtraPayload() : undefined
    })
    testResult.value = res
    if (res.ok) {
      appStore.showSuccess(
        t('admin.videoAccounts.test.passedToast', { latency: res.latency_ms ?? 0 })
      )
    } else {
      appStore.showWarning(res.message || t('admin.videoAccounts.test.failed'))
    }
  } catch (error) {
    const msg = extractApiErrorMessage(error, t('admin.videoAccounts.test.failed'))
    testResult.value = {
      ok: false,
      latency_ms: 0,
      http_status: 0,
      message: msg
    }
    appStore.showError(msg)
  } finally {
    testing.value = false
  }
}

async function handleSubmit() {
  if (!form.name.trim()) {
    appStore.showWarning(t('admin.videoAccounts.validation.nameRequired'))
    return
  }
  if (isMidjourneyDiscord.value) {
    if (!isEdit.value && !form.api_key.trim()) {
      appStore.showWarning(t('admin.videoAccounts.validation.discordTokenRequired'))
      return
    }
    if (!validateMidjourneyDiscordFields()) return
  } else {
    if (!form.base_url.trim()) {
      appStore.showWarning(t('admin.videoAccounts.validation.baseUrlRequired'))
      return
    }
    if (!isEdit.value && !form.api_key.trim()) {
      appStore.showWarning(t('admin.videoAccounts.validation.apiKeyRequired'))
      return
    }
  }
  const supportedModels = buildSupportedModelsPayload()
  if (supportedModels.length === 0) {
    appStore.showWarning(t('admin.videoAccounts.validation.modelsRequired'))
    return
  }

  saving.value = true
  try {
    const defaultConcurrency = isMidjourneyDiscord.value ? 3 : 5
    const commonPayload = {
      name: form.name.trim(),
      modality: form.modality,
      adapter_type: form.adapter_type,
      base_url: isMidjourneyDiscord.value ? '' : form.base_url.trim(),
      supported_models: supportedModels,
      concurrency_limit: Math.max(1, Math.floor(Number(form.concurrency_limit) || defaultConcurrency)),
      priority: Math.max(1, Math.floor(Number(form.priority) || 50)),
      weight: Math.max(1, Math.floor(Number(form.weight) || 100)),
      rate_multiplier: Math.max(0.001, Number(form.rate_multiplier) || 1.0),
      output_storage_rule: isMidjourneyDiscord.value ? 'follow_global' : form.output_storage_rule,
      status: form.status,
      schedulable: form.schedulable,
      notes: form.notes.trim(),
      extra: isMidjourneyDiscord.value ? buildDiscordExtraPayload() : undefined,
      group_ids: [...form.group_ids]
    }

    let saved: MediaAccount
    if (isEdit.value && props.account) {
      saved = await mediaAccountsAPI.update(props.account.id, {
        ...commonPayload,
        api_key: form.api_key.trim() || undefined
      })
    } else {
      saved = await mediaAccountsAPI.create({
        ...commonPayload,
        api_key: form.api_key.trim()
      })
    }

    emit('saved', saved)
    emit('close')
  } catch (error) {
    appStore.showError(
      extractApiErrorMessage(
        error,
        isEdit.value
          ? t('admin.videoAccounts.messages.updateFailed')
          : t('admin.videoAccounts.messages.createFailed')
      )
    )
  } finally {
    saving.value = false
  }
}

function handleClose() {
  if (saving.value) return
  emit('close')
}

function formatHost(url: string): string {
  try {
    return new URL(url).host
  } catch {
    return url
  }
}

function imageResolutionRangeBadge(resolutions: string[]): string {
  if (resolutions.length === 0) return ''
  if (resolutions.length === 1) return resolutions[0]
  return `${resolutions[0]}–${resolutions[resolutions.length - 1]}`
}

function formatResolutionChip(res: string): string {
  return res.endsWith('p') ? res : res.toUpperCase()
}

function billingModeLabel(mode: string): string {
  if (mode === 'per_second') return t('admin.videoAccounts.billingMode.perSecond')
  if (mode === 'per_image_pixel_tier') return t('admin.videoAccounts.billingMode.perImagePixelTier')
  if (mode === 'per_request') return t('admin.videoAccounts.billingMode.perRequest')
  return t('admin.videoAccounts.billingMode.token')
}

function billingModeBadgeClass(mode: string): string {
  if (mode === 'per_second') {
    return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
  }
  if (mode === 'per_image_pixel_tier') {
    return 'bg-sky-50 text-sky-700 dark:bg-sky-900/30 dark:text-sky-300'
  }
  if (mode === 'per_request') {
    return 'bg-purple-50 text-purple-700 dark:bg-purple-900/30 dark:text-purple-300'
  }
  return 'bg-indigo-50 text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-300'
}

function adapterDisplayName(adapter: MediaAdapterMeta): string {
  if (form.modality === 'image' && adapter.type === 'maitoken') {
    return t('admin.videoAccounts.imageAdapters.maitoken.name')
  }
  if (form.modality === 'image' && adapter.type === 'maitoken_seedream_eco') {
    return t('admin.videoAccounts.imageAdapters.maitoken_seedream_eco.name')
  }
  if (form.modality === 'image' && adapter.type === 'oairegbox') {
    return t('admin.videoAccounts.imageAdapters.oairegbox.name')
  }
  if (form.modality === 'image' && adapter.type === 'midjourney_discord') {
    return t('admin.videoAccounts.imageAdapters.midjourney_discord.name')
  }
  if (form.modality === 'audio' && adapter.type === 'maitoken') {
    return t('admin.videoAccounts.audioAdapters.maitoken.name')
  }
  if (form.modality === 'audio' && adapter.type === 'apimart') {
    return t('admin.videoAccounts.audioAdapters.apimart.name')
  }
  const key = `admin.videoAccounts.adapters.${adapter.type}.name`
  return te(key) ? t(key) : adapter.name
}

function adapterDescription(adapter: MediaAdapterMeta): string {
  if (form.modality === 'image' && adapter.type === 'maitoken') {
    return t('admin.videoAccounts.imageAdapters.maitoken.description')
  }
  if (form.modality === 'image' && adapter.type === 'maitoken_seedream_eco') {
    return t('admin.videoAccounts.imageAdapters.maitoken_seedream_eco.description')
  }
  if (form.modality === 'image' && adapter.type === 'oairegbox') {
    return t('admin.videoAccounts.imageAdapters.oairegbox.description')
  }
  if (form.modality === 'image' && adapter.type === 'midjourney_discord') {
    return t('admin.videoAccounts.imageAdapters.midjourney_discord.description')
  }
  if (form.modality === 'audio' && adapter.type === 'maitoken') {
    return t('admin.videoAccounts.audioAdapters.maitoken.description')
  }
  if (form.modality === 'audio' && adapter.type === 'apimart') {
    return t('admin.videoAccounts.audioAdapters.apimart.description')
  }
  const key = `admin.videoAccounts.adapters.${adapter.type}.description`
  return te(key) ? t(key) : adapter.description
}

function adapterCardClass(type: MediaAdapterType): string {
  const selected = form.adapter_type === type
  if (!selected) {
    return 'border-gray-200 bg-white hover:border-gray-300 dark:border-dark-700 dark:bg-dark-800 dark:hover:border-dark-600'
  }
  if (type === 'seedance_official') {
    return 'border-indigo-500 bg-indigo-50/50 ring-1 ring-indigo-500/30 dark:border-indigo-400 dark:bg-indigo-950/30'
  }
  if (type === 'maitoken_sdj') {
    return 'border-sky-500 bg-sky-50/50 ring-1 ring-sky-500/30 dark:border-sky-400 dark:bg-sky-950/30'
  }
  if (type === 'maitoken_kling') {
    return 'border-violet-500 bg-violet-50/50 ring-1 ring-violet-500/30 dark:border-violet-400 dark:bg-violet-950/30'
  }
  if (type === 'nskeven') {
    return 'border-cyan-500 bg-cyan-50/50 ring-1 ring-cyan-500/30 dark:border-cyan-400 dark:bg-cyan-950/30'
  }
  if (type === 'vipprompt') {
    return 'border-fuchsia-500 bg-fuchsia-50/50 ring-1 ring-fuchsia-500/30 dark:border-fuchsia-400 dark:bg-fuchsia-950/30'
  }
  if (type === 'maitoken') {
    return 'border-emerald-500 bg-emerald-50/50 ring-1 ring-emerald-500/30 dark:border-emerald-400 dark:bg-emerald-950/30'
  }
  if (type === 'maitoken_seedream_eco') {
    return 'border-orange-500 bg-orange-50/50 ring-1 ring-orange-500/30 dark:border-orange-400 dark:bg-orange-950/30'
  }
  if (type === 'oairegbox') {
    return 'border-teal-500 bg-teal-50/50 ring-1 ring-teal-500/30 dark:border-teal-400 dark:bg-teal-950/30'
  }
  if (type === 'midjourney_discord') {
    return 'border-purple-500 bg-purple-50/50 ring-1 ring-purple-500/30 dark:border-purple-400 dark:bg-purple-950/30'
  }
  if (type === 'apimart') {
    return 'border-rose-500 bg-rose-50/50 ring-1 ring-rose-500/30 dark:border-rose-400 dark:bg-rose-950/30'
  }
  return 'border-amber-500 bg-amber-50/50 ring-1 ring-amber-500/30 dark:border-amber-400 dark:bg-amber-950/30'
}

function adapterDotClass(type: MediaAdapterType): string {
  if (type === 'seedance_official') return 'bg-indigo-500'
  if (type === 'maitoken_sdj') return 'bg-sky-500'
  if (type === 'maitoken_kling') return 'bg-violet-500'
  if (type === 'nskeven') return 'bg-cyan-500'
  if (type === 'vipprompt') return 'bg-fuchsia-500'
  if (type === 'maitoken') return 'bg-emerald-500'
  if (type === 'maitoken_seedream_eco') return 'bg-orange-500'
  if (type === 'oairegbox') return 'bg-teal-500'
  if (type === 'midjourney_discord') return 'bg-purple-500'
  if (type === 'apimart') return 'bg-rose-500'
  return 'bg-amber-500'
}

function adapterCheckClass(type: MediaAdapterType): string {
  if (type === 'seedance_official') return 'bg-indigo-600 text-white'
  if (type === 'maitoken_sdj') return 'bg-sky-600 text-white'
  if (type === 'maitoken_kling') return 'bg-violet-600 text-white'
  if (type === 'nskeven') return 'bg-cyan-600 text-white'
  if (type === 'vipprompt') return 'bg-fuchsia-600 text-white'
  if (type === 'maitoken') return 'bg-emerald-600 text-white'
  if (type === 'maitoken_seedream_eco') return 'bg-orange-600 text-white'
  if (type === 'oairegbox') return 'bg-teal-600 text-white'
  if (type === 'midjourney_discord') return 'bg-purple-600 text-white'
  if (type === 'apimart') return 'bg-rose-600 text-white'
  return 'bg-amber-500 text-white'
}

function adapterBadgeClass(type: MediaAdapterType): string {
  if (type === 'seedance_official') {
    return 'bg-indigo-100/80 text-indigo-700 dark:bg-indigo-900/40 dark:text-indigo-300'
  }
  if (type === 'maitoken_sdj') {
    return 'bg-sky-100/80 text-sky-700 dark:bg-sky-900/40 dark:text-sky-300'
  }
  if (type === 'maitoken_kling') {
    return 'bg-violet-100/80 text-violet-700 dark:bg-violet-900/40 dark:text-violet-300'
  }
  if (type === 'nskeven') {
    return 'bg-cyan-100/80 text-cyan-700 dark:bg-cyan-900/40 dark:text-cyan-300'
  }
  if (type === 'vipprompt') {
    return 'bg-fuchsia-100/80 text-fuchsia-700 dark:bg-fuchsia-900/40 dark:text-fuchsia-300'
  }
  if (type === 'maitoken') {
    return 'bg-emerald-100/80 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
  }
  if (type === 'maitoken_seedream_eco') {
    return 'bg-orange-100/80 text-orange-700 dark:bg-orange-900/40 dark:text-orange-300'
  }
  if (type === 'oairegbox') {
    return 'bg-teal-100/80 text-teal-700 dark:bg-teal-900/40 dark:text-teal-300'
  }
  if (type === 'midjourney_discord') {
    return 'bg-purple-100/80 text-purple-700 dark:bg-purple-900/40 dark:text-purple-300'
  }
  if (type === 'apimart') {
    return 'bg-rose-100/80 text-rose-700 dark:bg-rose-900/40 dark:text-rose-300'
  }
  return 'bg-amber-100/80 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
}
</script>
