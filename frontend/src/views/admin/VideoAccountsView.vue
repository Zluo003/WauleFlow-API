<template>
  <AppLayout>
    <div class="space-y-5">
      <!-- Top Segmented Switcher: LLM Accounts | Video Accounts | Image Accounts -->
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div
          class="inline-flex items-center rounded-xl border border-gray-200/80 bg-gray-100/90 p-1 dark:border-dark-700 dark:bg-dark-800"
          role="tablist"
        >
          <button
            type="button"
            role="tab"
            :aria-selected="false"
            class="inline-flex items-center gap-2 rounded-lg px-3.5 py-1.5 text-sm font-medium text-gray-600 transition-all hover:text-gray-900 dark:text-gray-400 dark:hover:text-white"
            @click="router.push('/admin/accounts')"
          >
            <Icon name="globe" size="sm" />
            <span>{{ t('admin.videoAccounts.switcher.llmAccounts') }}</span>
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeModality === 'video'"
            class="inline-flex items-center gap-2 rounded-lg px-3.5 py-1.5 text-sm transition-all"
            :class="
              activeModality === 'video'
                ? 'bg-white font-semibold text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-400'
                : 'font-medium text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
            "
            @click="activeModality !== 'video' && router.push('/admin/video-accounts')"
          >
            <Icon name="play" size="sm" />
            <span>{{ t('admin.videoAccounts.switcher.videoAccounts') }}</span>
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeModality === 'image'"
            class="inline-flex items-center gap-2 rounded-lg px-3.5 py-1.5 text-sm transition-all"
            :class="
              activeModality === 'image'
                ? 'bg-white font-semibold text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-400'
                : 'font-medium text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
            "
            @click="activeModality !== 'image' && router.push('/admin/image-accounts')"
          >
            <Icon name="sparkles" size="sm" />
            <span>{{ t('admin.videoAccounts.switcher.imageAccounts') }}</span>
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeModality === 'audio'"
            class="inline-flex items-center gap-2 rounded-lg px-3.5 py-1.5 text-sm transition-all"
            :class="
              activeModality === 'audio'
                ? 'bg-white font-semibold text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-400'
                : 'font-medium text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'
            "
            @click="activeModality !== 'audio' && router.push('/admin/audio-accounts')"
          >
            <Icon name="microphone" size="sm" />
            <span>{{ t('admin.videoAccounts.switcher.audioAccounts') }}</span>
          </button>
        </div>

        <div class="flex items-center gap-2 text-xs text-gray-500 dark:text-gray-400">
          <span>
            {{
              activeModality === 'image'
                ? t('admin.videoAccounts.summary.imageTotalAndActive', {
                    total: pagination.total,
                    covered: coveredModelsCount,
                    modelTotal: coverageCapsules.length
                  })
                : activeModality === 'audio'
                  ? t('admin.videoAccounts.summary.audioTotalAndActive', {
                      total: pagination.total,
                      covered: coveredModelsCount,
                      modelTotal: coverageCapsules.length
                    })
                  : t('admin.videoAccounts.summary.totalAndActive', {
                      total: pagination.total,
                      covered: coveredModelsCount,
                      modelTotal: coverageCapsules.length
                    })
            }}
          </span>
        </div>
      </div>

      <!-- Unified Yingzo Pool Notice -->
      <div
        class="flex items-center gap-2.5 rounded-xl border border-sky-200/80 bg-sky-50/70 px-3.5 py-2.5 text-xs text-sky-900 dark:border-sky-800/50 dark:bg-sky-950/30 dark:text-sky-200"
      >
        <Icon name="infoCircle" size="sm" class="shrink-0 text-sky-600 dark:text-sky-400" />
        <span>
          {{
            activeModality === 'image'
              ? t('admin.videoAccounts.poolNotice.image')
              : activeModality === 'audio'
                ? t('admin.videoAccounts.poolNotice.audio')
                : t('admin.videoAccounts.poolNotice.video')
          }}
        </span>
      </div>

      <!-- Compact Model Provider Coverage Strip -->
      <div class="card p-3.5">
        <div class="mb-2.5 flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <span class="text-xs font-semibold uppercase tracking-wide text-gray-500 dark:text-gray-400">
              {{
                activeModality === 'image'
                  ? t('admin.videoAccounts.coverage.imageTitle')
                  : activeModality === 'audio'
                    ? t('admin.videoAccounts.coverage.audioTitle')
                    : t('admin.videoAccounts.coverage.title')
              }}
            </span>
            <span
              v-if="filters.logical_model"
              class="inline-flex items-center gap-1 rounded-full bg-primary-50 px-2 py-0.5 text-[11px] font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
            >
              {{ t('admin.videoAccounts.coverage.filtering', { model: activeFilterModelLabel }) }}
              <button
                type="button"
                class="ml-0.5 rounded-full hover:text-primary-900 dark:hover:text-white"
                @click="toggleModelFilter(filters.logical_model)"
              >
                <Icon name="x" size="xs" />
              </button>
            </span>
          </div>
          <span class="text-[11px] text-gray-400 dark:text-gray-500">
            {{ t('admin.videoAccounts.coverage.clickHint') }}
          </span>
        </div>

        <div class="flex flex-wrap gap-2">
          <button
            v-for="item in coverageCapsules"
            :key="item.logical_model"
            type="button"
            class="group inline-flex items-center gap-2 rounded-xl border px-3 py-1.5 text-left text-xs transition-all"
            :class="coverageCapsuleClass(item)"
            :title="item.logical_model"
            @click="toggleModelFilter(item.logical_model)"
          >
            <span class="relative flex h-2 w-2 shrink-0">
              <span
                v-if="item.active_accounts > 0"
                class="absolute inline-flex h-full w-full animate-ping rounded-full bg-emerald-400 opacity-60"
              ></span>
              <span
                class="relative inline-flex h-2 w-2 rounded-full"
                :class="item.active_accounts > 0 ? 'bg-emerald-500' : 'bg-gray-300 dark:bg-dark-500'"
              ></span>
            </span>
            <span
              class="font-medium"
              :class="
                item.active_accounts > 0 || filters.logical_model === item.logical_model
                  ? 'text-gray-900 dark:text-white'
                  : 'text-gray-500 dark:text-gray-400'
              "
            >
              {{ item.shortLabel }}
            </span>
            <span class="text-gray-300 dark:text-dark-600">·</span>
            <span
              class="font-medium"
              :class="
                item.active_accounts > 0
                  ? 'text-emerald-700 dark:text-emerald-400'
                  : 'text-gray-400 dark:text-gray-500'
              "
            >
              {{
                item.active_accounts > 0
                  ? t('admin.videoAccounts.coverage.providersCount', {
                      count: item.active_accounts
                    })
                  : t('admin.videoAccounts.coverage.noProvider')
              }}
            </span>
          </button>
        </div>
      </div>

      <!-- Filter Toolbar + Table Card -->
      <div class="card overflow-hidden">
        <div
          class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 p-4 dark:border-dark-700"
        >
          <div class="flex flex-1 flex-wrap items-center gap-2.5">
            <!-- Search -->
            <div class="relative w-full sm:w-64">
              <Icon
                name="search"
                size="sm"
                class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400"
              />
              <input
                v-model="filters.search"
                type="text"
                class="input pl-9 text-sm"
                :placeholder="t('admin.videoAccounts.filters.searchPlaceholder')"
                @input="handleSearchInput"
                @keyup.enter="applyFilters"
              />
            </div>

            <!-- Adapter Filter -->
            <div v-if="adapterFilterOptions.length > 2" class="w-full sm:w-44">
              <Select
                v-model="filters.adapter_type"
                :options="adapterFilterOptions"
                @change="applyFilters"
              />
            </div>

            <!-- Group Filter -->
            <div v-if="groupFilterOptions.length > 1" class="w-full sm:w-44">
              <Select
                v-model="filters.group_id"
                :options="groupFilterOptions"
                @change="applyFilters"
              />
            </div>

            <!-- Status Filter -->
            <div class="w-full sm:w-36">
              <Select
                v-model="filters.status"
                :options="statusFilterOptions"
                @change="applyFilters"
              />
            </div>
          </div>

          <div class="flex items-center gap-2.5">
            <button
              type="button"
              class="btn btn-secondary"
              :disabled="loading"
              :title="t('common.refresh')"
              @click="loadAccounts"
            >
              <Icon name="refresh" size="sm" :class="loading ? 'animate-spin' : ''" />
            </button>
            <button
              type="button"
              class="btn btn-primary inline-flex items-center gap-1.5"
              @click="openCreateModal"
            >
              <Icon name="plus" size="sm" />
              <span>
                {{
                  activeModality === 'image'
                    ? t('admin.videoAccounts.actions.addImageAccount')
                    : activeModality === 'audio'
                      ? t('admin.videoAccounts.actions.addAudioAccount')
                      : t('admin.videoAccounts.actions.addVideoAccount')
                }}
              </span>
            </button>
          </div>
        </div>

        <!-- Data Table -->
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 dark:divide-dark-700">
            <thead class="bg-gray-50/80 dark:bg-dark-900/50">
              <tr>
                <th
                  class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400"
                >
                  {{ t('admin.videoAccounts.columns.account') }}
                </th>
                <th
                  class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400"
                >
                  {{ t('admin.videoAccounts.columns.adapter') }}
                </th>
                <th
                  class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400"
                >
                  {{ t('admin.videoAccounts.columns.models') }}
                </th>
                <th
                  class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400"
                >
                  {{ t('admin.videoAccounts.columns.groups') }}
                </th>
                <th
                  class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400"
                >
                  {{ t('admin.videoAccounts.columns.scheduling') }}
                </th>
                <th
                  class="px-4 py-3 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400"
                >
                  {{ t('admin.videoAccounts.columns.health') }}
                </th>
                <th
                  class="px-4 py-3 text-right text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400"
                >
                  {{ t('common.actions') }}
                </th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-700/70 dark:bg-dark-800">
              <tr v-if="loading && accounts.length === 0">
                <td colspan="7" class="px-4 py-12 text-center text-sm text-gray-500 dark:text-gray-400">
                  <div class="inline-flex items-center gap-2">
                    <span
                      class="h-4 w-4 animate-spin rounded-full border-2 border-primary-600 border-t-transparent"
                    ></span>
                    <span>{{ t('common.loading') }}</span>
                  </div>
                </td>
              </tr>

              <tr v-else-if="accounts.length === 0">
                <td colspan="7" class="px-4 py-12 text-center">
                  <div class="mx-auto flex max-w-sm flex-col items-center">
                    <div
                      class="flex h-11 w-11 items-center justify-center rounded-2xl bg-gray-100 text-gray-400 dark:bg-dark-700 dark:text-gray-500"
                    >
                      <Icon
                        :name="
                          activeModality === 'image'
                            ? 'sparkles'
                            : activeModality === 'audio'
                              ? 'microphone'
                              : 'play'
                        "
                        size="md"
                      />
                    </div>
                    <p class="mt-3 text-sm font-medium text-gray-900 dark:text-white">
                      {{
                        activeModality === 'image'
                          ? t('admin.videoAccounts.empty.imageTitle')
                          : activeModality === 'audio'
                            ? t('admin.videoAccounts.empty.audioTitle')
                            : t('admin.videoAccounts.empty.title')
                      }}
                    </p>
                    <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                      {{
                        activeModality === 'image'
                          ? t('admin.videoAccounts.empty.imageDescription')
                          : activeModality === 'audio'
                            ? t('admin.videoAccounts.empty.audioDescription')
                            : t('admin.videoAccounts.empty.description')
                      }}
                    </p>
                    <button
                      type="button"
                      class="btn btn-primary btn-sm mt-4 inline-flex items-center gap-1.5"
                      @click="openCreateModal"
                    >
                      <Icon name="plus" size="sm" />
                      <span>
                        {{
                          activeModality === 'image'
                            ? t('admin.videoAccounts.actions.addImageAccount')
                            : activeModality === 'audio'
                              ? t('admin.videoAccounts.actions.addAudioAccount')
                              : t('admin.videoAccounts.actions.addVideoAccount')
                        }}
                      </span>
                    </button>
                  </div>
                </td>
              </tr>

              <tr
                v-for="row in accounts"
                v-else
                :key="row.id"
                class="transition-colors hover:bg-gray-50/70 dark:hover:bg-dark-700/40"
              >
                <!-- Account Name & Notes -->
                <td class="px-4 py-3.5 align-top">
                  <div class="flex items-center gap-2">
                    <span class="font-medium text-gray-900 dark:text-white">
                      {{ row.name }}
                    </span>
                    <span class="font-mono text-[11px] text-gray-400 dark:text-gray-500">
                      #{{ row.id }}
                    </span>
                  </div>
                  <div
                    v-if="row.notes"
                    class="mt-0.5 max-w-[220px] truncate text-xs text-gray-500 dark:text-gray-400"
                    :title="row.notes"
                  >
                    {{ row.notes }}
                  </div>
                  <div class="mt-1 flex items-center gap-2 text-[11px] text-gray-400 dark:text-gray-500">
                    <span v-if="row.api_key_masked" class="font-mono">{{ row.api_key_masked }}</span>
                    <span v-if="row.last_used_at">
                      · {{ t('admin.videoAccounts.lastUsed', { time: formatRelativeTime(row.last_used_at) }) }}
                    </span>
                  </div>
                </td>

                <!-- Adapter Badge & Host -->
                <td class="whitespace-nowrap px-4 py-3.5 align-top">
                  <span
                    class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium"
                    :class="adapterBadgeClass(row.adapter_type)"
                  >
                    <span
                      class="h-1.5 w-1.5 rounded-full"
                      :class="adapterDotClass(row.adapter_type)"
                    ></span>
                    {{ adapterLabel(row.adapter_type) }}
                  </span>
                  <template v-if="row.adapter_type === 'midjourney_discord'">
                    <div
                      v-if="discordServerChannelSummary(row)"
                      class="mt-1.5 max-w-[230px] truncate font-mono text-[11px] text-gray-500 dark:text-gray-400"
                      :title="discordTargetTooltip(row)"
                    >
                      {{ discordServerChannelSummary(row) }}
                    </div>
                    <div class="mt-1 flex items-center gap-1">
                      <span
                        class="inline-flex max-w-[210px] items-center truncate rounded-md px-1.5 py-0.5 font-mono text-[10px] font-medium"
                        :class="
                          discordProxySummary(row)
                            ? 'bg-purple-50 text-purple-700 dark:bg-purple-900/30 dark:text-purple-300'
                            : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
                        "
                        :title="discordProxySummary(row) || t('admin.videoAccounts.discord.directConnection')"
                      >
                        {{
                          discordProxySummary(row)
                            ? `${t('admin.videoAccounts.discord.proxyPrefix')}: ${discordProxySummary(row)}`
                            : t('admin.videoAccounts.discord.directConnection')
                        }}
                      </span>
                    </div>
                  </template>
                  <div
                    v-else
                    class="mt-1.5 max-w-[190px] truncate font-mono text-xs text-gray-500 dark:text-gray-400"
                    :title="row.base_url"
                  >
                    {{ formatHost(row.base_url) }}
                  </div>
                </td>

                <!-- Bound Logical Models -->
                <td class="px-4 py-3.5 align-top">
                  <div class="flex max-w-xs flex-wrap gap-1.5">
                    <span
                      v-for="binding in enabledBindings(row)"
                      :key="binding.logical_model"
                      class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-gray-50 px-2 py-0.5 text-xs text-gray-700 dark:border-dark-600 dark:bg-dark-700/70 dark:text-gray-200"
                      :title="modelBindingTooltip(binding)"
                    >
                      <span class="font-medium">{{ shortModelLabel(binding.logical_model) }}</span>
                      <span
                        v-if="hasCustomUpstreamModel(binding)"
                        class="rounded bg-indigo-100/80 px-1 py-0.2 font-mono text-[10px] text-indigo-700 dark:bg-indigo-900/40 dark:text-indigo-300"
                      >
                        → {{ binding.upstream_model }}
                      </span>
                      <span
                        v-if="resolutionBadgeText(binding)"
                        class="rounded px-1 py-0.2 text-[10px]"
                        :class="
                          isResolutionRestricted(binding)
                            ? 'bg-amber-100/80 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
                            : 'bg-sky-100/80 text-sky-700 dark:bg-sky-900/40 dark:text-sky-300'
                        "
                      >
                        {{ resolutionBadgeText(binding) }}
                      </span>
                    </span>
                    <span
                      v-if="enabledBindings(row).length === 0"
                      class="text-xs text-gray-400 dark:text-gray-500"
                    >
                      -
                    </span>
                  </div>
                </td>

                <!-- Assigned Groups -->
                <td class="px-4 py-3.5 align-top">
                  <AccountGroupsCell
                    v-if="rowGroups(row).length > 0"
                    :groups="rowGroups(row)"
                    :max-display="3"
                  />
                  <span
                    v-else
                    class="inline-flex items-center rounded-md bg-gray-100 px-2 py-0.5 text-[11px] font-medium text-gray-500 dark:bg-dark-700 dark:text-gray-400"
                    :title="t('admin.videoAccounts.groups.defaultPoolTooltip')"
                  >
                    {{ t('admin.videoAccounts.groups.defaultPool') }}
                  </span>
                </td>

                <!-- Concurrency & Priority/Weight/Rate -->
                <td class="whitespace-nowrap px-4 py-3.5 align-top">
                  <div
                    class="flex items-center gap-2"
                    :title="
                      row.adapter_type === 'midjourney_discord' && row.active_tasks >= row.concurrency_limit
                        ? t('admin.videoAccounts.discord.queueFullHint')
                        : undefined
                    "
                  >
                    <span
                      class="font-mono text-xs font-semibold"
                      :class="
                        row.active_tasks >= row.concurrency_limit
                          ? 'text-amber-600 dark:text-amber-400'
                          : 'text-gray-900 dark:text-white'
                      "
                    >
                      {{ row.active_tasks ?? 0 }} / {{ row.concurrency_limit }}
                    </span>
                    <div class="h-1.5 w-14 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
                      <div
                        class="h-full rounded-full transition-all"
                        :class="
                          row.active_tasks >= row.concurrency_limit
                            ? 'bg-amber-500'
                            : 'bg-primary-500'
                        "
                        :style="{ width: `${concurrencyPercent(row)}%` }"
                      ></div>
                    </div>
                  </div>
                  <div class="mt-1.5 font-mono text-xs text-gray-500 dark:text-gray-400">
                    <template v-if="row.adapter_type === 'midjourney_discord'">
                      P{{ row.priority }} · W{{ row.weight }}
                    </template>
                    <template v-else>
                      P{{ row.priority }} · W{{ row.weight }} · {{ formatRate(row.rate_multiplier) }}
                    </template>
                  </div>
                  <div class="mt-1.5">
                    <span
                      class="inline-flex items-center rounded-md px-1.5 py-0.5 text-[10px] font-medium"
                      :class="
                        row.adapter_type === 'midjourney_discord'
                          ? 'bg-purple-50 text-purple-700 ring-1 ring-inset ring-purple-200 dark:bg-purple-900/30 dark:text-purple-300 dark:ring-purple-800/60'
                          : row.output_storage_rule === 'forward_url'
                            ? 'bg-sky-50 text-sky-700 ring-1 ring-inset ring-sky-200 dark:bg-sky-900/30 dark:text-sky-300 dark:ring-sky-800/60'
                            : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
                      "
                    >
                      {{
                        row.adapter_type === 'midjourney_discord'
                          ? t('admin.videoAccounts.storageRules.forceOss')
                          : row.output_storage_rule === 'forward_url'
                            ? t('admin.videoAccounts.storageRules.forwardUrl')
                            : t('admin.videoAccounts.storageRules.followGlobal')
                      }}
                    </span>
                  </div>
                </td>

                <!-- Health & Schedulable Toggle -->
                <td class="px-4 py-3.5 align-top">
                  <div class="flex items-center gap-2.5">
                    <Toggle
                      :model-value="row.schedulable"
                      :class="togglingRowIds.has(row.id) ? 'pointer-events-none opacity-60' : ''"
                      @update:model-value="(val) => handleToggleSchedulable(row, val)"
                    />
                    <span
                      class="inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium"
                      :class="healthBadgeClass(row)"
                    >
                      {{ healthLabel(row) }}
                    </span>
                  </div>

                  <div
                    v-if="isCoolingDown(row)"
                    class="mt-1.5 flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400"
                  >
                    <Icon name="clock" size="xs" />
                    <span>{{ cooldownRemainingText(row) }}</span>
                    <button
                      type="button"
                      class="underline decoration-dotted hover:text-amber-800 dark:hover:text-amber-200"
                      @click="handleClearCooldown(row)"
                    >
                      {{ t('admin.videoAccounts.actions.clearCooldown') }}
                    </button>
                  </div>

                  <div
                    v-if="row.last_error"
                    class="mt-1 max-w-[220px] truncate text-xs text-red-600 dark:text-red-400"
                    :title="row.last_error"
                  >
                    {{ row.last_error }}
                  </div>
                </td>

                <!-- Row Actions -->
                <td class="whitespace-nowrap px-4 py-3.5 text-right align-top">
                  <div class="flex flex-col items-end gap-1.5">
                    <div class="inline-flex items-center gap-1">
                      <button
                        type="button"
                        class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-xs font-medium text-gray-700 transition-colors hover:bg-gray-50 disabled:opacity-50 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600"
                        :disabled="testingRowIds.has(row.id)"
                        @click="handleRowTest(row)"
                      >
                        <span
                          v-if="testingRowIds.has(row.id)"
                          class="h-3 w-3 animate-spin rounded-full border-2 border-current border-t-transparent"
                        ></span>
                        <Icon v-else name="bolt" size="xs" />
                        <span>{{ t('admin.videoAccounts.actions.test') }}</span>
                      </button>

                      <button
                        type="button"
                        class="rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-gray-100 hover:text-gray-900 dark:text-gray-400 dark:hover:bg-dark-700 dark:hover:text-white"
                        :title="t('common.edit')"
                        @click="openEditModal(row)"
                      >
                        <Icon name="edit" size="sm" />
                      </button>

                      <button
                        type="button"
                        class="rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-red-50 hover:text-red-600 dark:text-gray-400 dark:hover:bg-red-900/20 dark:hover:text-red-400"
                        :title="t('common.delete')"
                        @click="openDeleteConfirm(row)"
                      >
                        <Icon name="trash" size="sm" />
                      </button>
                    </div>

                    <!-- Inline Latency Feedback Badge -->
                    <div
                      v-if="rowTestResults[row.id]"
                      class="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 font-mono text-[11px]"
                      :class="
                        rowTestResults[row.id].ok
                          ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                          : 'bg-red-50 text-red-700 dark:bg-red-900/30 dark:text-red-300'
                      "
                      :title="rowTestResults[row.id].message"
                    >
                      <Icon
                        :name="rowTestResults[row.id].ok ? 'checkCircle' : 'exclamationCircle'"
                        size="xs"
                      />
                      <span v-if="rowTestResults[row.id].ok">
                        {{ rowTestResults[row.id].latency_ms }} ms
                      </span>
                      <span v-else class="max-w-[140px] truncate">
                        {{ rowTestResults[row.id].message || t('admin.videoAccounts.test.failed') }}
                      </span>
                    </div>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.pageSize"
          @update:page="handlePageChange"
          @update:pageSize="handlePageSizeChange"
        />
      </div>
    </div>

    <!-- Create / Edit Modal -->
    <VideoAccountModal
      :show="showModal"
      :account="editingAccount"
      :catalog="catalog"
      :groups="groups"
      :default-modality="activeModality"
      @close="closeModal"
      @saved="handleAccountSaved"
    />

    <!-- Delete Confirmation Dialog -->
    <ConfirmDialog
      :show="showDeleteDialog"
      :title="
        activeModality === 'image'
          ? t('admin.videoAccounts.dialogs.deleteImageTitle')
          : activeModality === 'audio'
            ? t('admin.videoAccounts.dialogs.deleteAudioTitle')
            : t('admin.videoAccounts.dialogs.deleteTitle')
      "
      :message="
        activeModality === 'image'
          ? t('admin.videoAccounts.dialogs.deleteImageMessage', {
              name: deletingAccount?.name || ''
            })
          : activeModality === 'audio'
            ? t('admin.videoAccounts.dialogs.deleteAudioMessage', {
                name: deletingAccount?.name || ''
              })
            : t('admin.videoAccounts.dialogs.deleteMessage', {
                name: deletingAccount?.name || ''
              })
      "
      :confirm-text="t('common.delete')"
      :cancel-text="t('common.cancel')"
      :danger="true"
      @confirm="confirmDelete"
      @cancel="showDeleteDialog = false"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import Pagination from '@/components/common/Pagination.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import AccountGroupsCell from '@/components/account/AccountGroupsCell.vue'
import VideoAccountModal from '@/components/admin/account/VideoAccountModal.vue'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import { supportsImagePricingPlatform } from './groupsImagePricing'
import type { AdminGroup, Group, GroupPlatform } from '@/types'
import {
  DEFAULT_AUDIO_MODELS,
  DEFAULT_IMAGE_MODELS,
  DEFAULT_VIDEO_MODELS,
  defaultCatalogForModality,
  mediaAccountsAPI,
  type MediaAccount,
  type MediaAccountSupportedModel,
  type MediaAccountsCatalogResponse,
  type MediaAdapterType,
  type MediaModality,
  type MediaModelCoverageItem,
  type TestMediaAccountResponse
} from '@/api/admin/mediaAccounts'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatRelativeTime } from '@/utils/format'

const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const appStore = useAppStore()

const activeModality = computed<MediaModality>(() => {
  if (route.meta?.modality === 'image' || route.query?.modality === 'image') return 'image'
  if (route.meta?.modality === 'audio' || route.query?.modality === 'audio') return 'audio'
  return 'video'
})

const catalog = ref<MediaAccountsCatalogResponse>(defaultCatalogForModality(activeModality.value))

const loading = ref(false)
const accounts = ref<MediaAccount[]>([])
const modelCoverage = ref<MediaModelCoverageItem[]>([])
const groups = ref<AdminGroup[]>([])

const filters = reactive({
  search: '',
  adapter_type: '',
  logical_model: '',
  group_id: '',
  status: ''
})

const pagination = reactive({
  page: 1,
  pageSize: 20,
  total: 0
})

const showModal = ref(false)
const editingAccount = ref<MediaAccount | null>(null)
const showDeleteDialog = ref(false)
const deletingAccount = ref<MediaAccount | null>(null)

const togglingRowIds = reactive(new Set<number>())
const testingRowIds = reactive(new Set<number>())
const rowTestResults = reactive<Record<number, TestMediaAccountResponse>>({})

let searchTimer: ReturnType<typeof setTimeout> | null = null

const SHORT_MODEL_LABELS: Record<string, string> = {
  'doubao-seedance-2-0-260128': 'Seedance 2.0',
  'doubao-seedance-2-0-fast-260128': '2.0 Fast',
  'doubao-seedance-2-0-mini-260615': '2.0 Mini',
  'doubao-seedance-2-5-260628': '2.5',
  'doubao-seedance-2-5-flash-261115': '2.5 Flash',
  'seedance-2.6': '2.6',
  'seedance-2.6-flash': '2.6 Flash',
  'seedance-2.6-eco': '2.6 特价',
  'seedance-2.6-flash-eco': '2.6 Flash 特价',
  happywan: 'HappyWan',
  'happywan-prime': 'HappyWan Prime',
  'happywan-eco': 'HappyWan 特价',
  'happywan-prime-eco': 'HappyWan Prime 特价',
  'magi-2': 'Magi-2',
  'magi-2.5-eco': 'Magi-2.5 特价',
  'kling-4.5-preview': 'Kling 4.5',
  'kling-4.5-preview-eco': 'Kling 4.5 特价',
  'muse-video-2.0': 'Muse 2.0',
  'seedream-5.5': 'Seedream 5.5',
  'muse-image-2.0': 'Muse Image 2.0',
  'midjourney-v9': 'Midjourney V9',
  'seed-audio-1.5': 'Seed Audio 1.5',
  'suno-v6': 'Suno V6',
  'suno-v6.1': 'Suno V6.1'
}

const currentModels = computed(() => {
  if (activeModality.value === 'image') {
    return catalog.value.image_models.length ? catalog.value.image_models : DEFAULT_IMAGE_MODELS
  }
  if (activeModality.value === 'audio') {
    return catalog.value.audio_models.length ? catalog.value.audio_models : DEFAULT_AUDIO_MODELS
  }
  return catalog.value.video_models.length ? catalog.value.video_models : DEFAULT_VIDEO_MODELS
})

const currentAdapters = computed(() => {
  if (activeModality.value === 'image') return catalog.value.image_adapters
  if (activeModality.value === 'audio') return catalog.value.audio_adapters
  return catalog.value.video_adapters
})

const modelSpecMap = computed(() => new Map(currentModels.value.map((m) => [m.id, m])))

interface CoverageCapsule extends MediaModelCoverageItem {
  shortLabel: string
}

const coverageCapsules = computed<CoverageCapsule[]>(() => {
  const byModel = new Map(modelCoverage.value.map((c) => [c.logical_model, c]))
  return currentModels.value.map((spec) => {
    const item = byModel.get(spec.id)
    return {
      logical_model: spec.id,
      label: item?.label || spec.label,
      shortLabel: SHORT_MODEL_LABELS[spec.id] || spec.label,
      active_accounts: item?.active_accounts ?? 0,
      adapters: item?.adapters ?? []
    }
  })
})

const coveredModelsCount = computed(
  () => coverageCapsules.value.filter((c) => c.active_accounts > 0).length
)

const activeFilterModelLabel = computed(() => {
  if (!filters.logical_model) return ''
  return shortModelLabel(filters.logical_model)
})

const adapterFilterOptions = computed<SelectOption[]>(() => [
  { value: '', label: t('admin.videoAccounts.filters.allAdapters') },
  ...currentAdapters.value.map((adapter) => ({
    value: adapter.type,
    label: adapterLabel(adapter.type)
  }))
])

const groupMap = computed(() => new Map(groups.value.map((g) => [g.id, g])))

const groupFilterOptions = computed<SelectOption[]>(() => {
  const candidates = groups.value.filter((g) => {
    if (activeModality.value === 'image') {
      return g.platform === 'midjourney' || g.platform === 'composite' || supportsImagePricingPlatform(g.platform)
    }
    return g.platform === 'composite' || (g.platform !== 'midjourney' && supportsImagePricingPlatform(g.platform))
  })
  return [
    { value: '', label: t('admin.videoAccounts.filters.allGroups') },
    ...candidates.map((g) => ({
      value: String(g.id),
      label: g.name
    }))
  ]
})

const statusFilterOptions = computed<SelectOption[]>(() => [
  { value: '', label: t('admin.videoAccounts.filters.allStatuses') },
  { value: 'active', label: t('admin.videoAccounts.status.active') },
  { value: 'disabled', label: t('admin.videoAccounts.status.disabled') }
])

async function loadCatalog() {
  try {
    catalog.value = await mediaAccountsAPI.getCatalog(activeModality.value)
  } catch {
    catalog.value = defaultCatalogForModality(activeModality.value)
  }
}

async function loadGroups() {
  try {
    const data = await adminAPI.groups.getAll()
    groups.value = Array.isArray(data) ? data : []
  } catch {
    groups.value = []
  }
}

async function loadAccounts() {
  loading.value = true
  try {
    const groupId = filters.group_id ? Number(filters.group_id) : undefined
    const res = await mediaAccountsAPI.list({
      modality: activeModality.value,
      adapter_type: filters.adapter_type || undefined,
      logical_model: filters.logical_model || undefined,
      group_id: groupId && Number.isFinite(groupId) && groupId > 0 ? groupId : undefined,
      status: filters.status || undefined,
      search: filters.search.trim() || undefined,
      page: pagination.page,
      page_size: pagination.pageSize
    })
    accounts.value = res.items
    pagination.total = res.total
    modelCoverage.value = res.model_coverage
  } catch (error) {
    appStore.showError(
      extractApiErrorMessage(error, t('admin.videoAccounts.messages.loadFailed'))
    )
  } finally {
    loading.value = false
  }
}

function handleSearchInput() {
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    pagination.page = 1
    void loadAccounts()
  }, 300)
}

function applyFilters() {
  pagination.page = 1
  void loadAccounts()
}

function toggleModelFilter(logicalModel: string) {
  filters.logical_model = filters.logical_model === logicalModel ? '' : logicalModel
  pagination.page = 1
  void loadAccounts()
}

function handlePageChange(page: number) {
  pagination.page = page
  void loadAccounts()
}

function handlePageSizeChange(pageSize: number) {
  pagination.pageSize = pageSize
  pagination.page = 1
  void loadAccounts()
}

function openCreateModal() {
  editingAccount.value = null
  showModal.value = true
}

function openEditModal(row: MediaAccount) {
  editingAccount.value = row
  showModal.value = true
}

function closeModal() {
  showModal.value = false
  editingAccount.value = null
}

function handleAccountSaved(saved: MediaAccount) {
  const wasEdit = Boolean(editingAccount.value)
  const savedModality: MediaModality =
    saved.modality === 'image' ? 'image' : saved.modality === 'audio' ? 'audio' : 'video'
  if (wasEdit) {
    appStore.showSuccess(
      savedModality === 'image'
        ? t('admin.videoAccounts.messages.updateImageSuccess')
        : savedModality === 'audio'
          ? t('admin.videoAccounts.messages.updateAudioSuccess')
          : t('admin.videoAccounts.messages.updateSuccess')
    )
    void loadAccounts()
    return
  }

  appStore.showSuccess(
    savedModality === 'image'
      ? t('admin.videoAccounts.messages.createImageSuccess')
      : savedModality === 'audio'
        ? t('admin.videoAccounts.messages.createAudioSuccess')
        : t('admin.videoAccounts.messages.createSuccess')
  )
  if (savedModality !== activeModality.value) {
    const targetPath =
      savedModality === 'image'
        ? '/admin/image-accounts'
        : savedModality === 'audio'
          ? '/admin/audio-accounts'
          : '/admin/video-accounts'
    void router.push(targetPath)
  } else {
    void loadAccounts()
  }
}

async function handleToggleSchedulable(row: MediaAccount, nextVal: boolean) {
  if (togglingRowIds.has(row.id)) return
  togglingRowIds.add(row.id)
  try {
    const updated = await mediaAccountsAPI.updateStatus(row.id, {
      schedulable: nextVal,
      status: nextVal && row.status === 'disabled' ? 'active' : undefined
    })
    const idx = accounts.value.findIndex((item) => item.id === row.id)
    if (idx >= 0) accounts.value[idx] = updated
    appStore.showSuccess(
      nextVal
        ? t('admin.videoAccounts.messages.schedulableEnabled')
        : t('admin.videoAccounts.messages.schedulableDisabled')
    )
    void loadAccounts()
  } catch (error) {
    appStore.showError(
      extractApiErrorMessage(error, t('admin.videoAccounts.messages.statusUpdateFailed'))
    )
  } finally {
    togglingRowIds.delete(row.id)
  }
}

async function handleClearCooldown(row: MediaAccount) {
  if (togglingRowIds.has(row.id)) return
  togglingRowIds.add(row.id)
  try {
    const updated = await mediaAccountsAPI.updateStatus(row.id, { clear_cooldown: true })
    const idx = accounts.value.findIndex((item) => item.id === row.id)
    if (idx >= 0) accounts.value[idx] = updated
    appStore.showSuccess(t('admin.videoAccounts.messages.cooldownCleared'))
    void loadAccounts()
  } catch (error) {
    appStore.showError(
      extractApiErrorMessage(error, t('admin.videoAccounts.messages.statusUpdateFailed'))
    )
  } finally {
    togglingRowIds.delete(row.id)
  }
}

async function handleRowTest(row: MediaAccount) {
  if (testingRowIds.has(row.id)) return
  testingRowIds.add(row.id)
  try {
    const res = await mediaAccountsAPI.testById(row.id)
    rowTestResults[row.id] = res
    if (res.ok) {
      appStore.showSuccess(
        t('admin.videoAccounts.test.passedToast', { latency: res.latency_ms ?? 0 })
      )
    } else {
      appStore.showWarning(res.message || t('admin.videoAccounts.test.failed'))
    }
  } catch (error) {
    const msg = extractApiErrorMessage(error, t('admin.videoAccounts.test.failed'))
    rowTestResults[row.id] = {
      ok: false,
      latency_ms: 0,
      http_status: 0,
      message: msg
    }
    appStore.showError(msg)
  } finally {
    testingRowIds.delete(row.id)
  }
}

function openDeleteConfirm(row: MediaAccount) {
  deletingAccount.value = row
  showDeleteDialog.value = true
}

async function confirmDelete() {
  if (!deletingAccount.value) return
  const target = deletingAccount.value
  showDeleteDialog.value = false
  try {
    await mediaAccountsAPI.remove(target.id)
    appStore.showSuccess(
      activeModality.value === 'image'
        ? t('admin.videoAccounts.messages.deleteImageSuccess')
        : activeModality.value === 'audio'
          ? t('admin.videoAccounts.messages.deleteAudioSuccess')
          : t('admin.videoAccounts.messages.deleteSuccess')
    )
    deletingAccount.value = null
    await loadAccounts()
  } catch (error) {
    appStore.showError(
      extractApiErrorMessage(error, t('admin.videoAccounts.messages.deleteFailed'))
    )
  }
}

function shortModelLabel(logicalModel: string): string {
  return SHORT_MODEL_LABELS[logicalModel] || modelSpecMap.value.get(logicalModel)?.label || logicalModel
}

function enabledBindings(row: MediaAccount): MediaAccountSupportedModel[] {
  return (row.supported_models ?? []).filter((m) => m.enabled !== false)
}

// 组装供 AccountGroupsCell 渲染的分组列表：优先使用后端返回摘要并由全局分组元数据补全
function rowGroups(row: MediaAccount): Group[] {
  const summaries = Array.isArray(row.groups) ? row.groups : []
  if (summaries.length > 0) {
    return summaries.map((item) => {
      const full = groupMap.value.get(item.id)
      if (full) return full
      return {
        id: item.id,
        name: item.name,
        platform: item.platform as GroupPlatform,
        subscription_type: 'standard',
        rate_multiplier: 1
      } as Group
    })
  }
  const ids = Array.isArray(row.group_ids) ? row.group_ids : []
  return ids
    .map((id) => groupMap.value.get(id))
    .filter((g): g is AdminGroup => Boolean(g))
}

function hasCustomUpstreamModel(binding: MediaAccountSupportedModel): boolean {
  const up = binding.upstream_model?.trim() || ''
  return up !== '' && up !== binding.logical_model
}

function isResolutionRestricted(binding: MediaAccountSupportedModel): boolean {
  const spec = modelSpecMap.value.get(binding.logical_model)
  if (!spec || !Array.isArray(binding.allowed_resolutions) || binding.allowed_resolutions.length === 0) {
    return false
  }
  return binding.allowed_resolutions.length < spec.resolutions.length
}

function resolutionBadgeText(binding: MediaAccountSupportedModel): string {
  const spec = modelSpecMap.value.get(binding.logical_model)
  const list =
    Array.isArray(binding.allowed_resolutions) && binding.allowed_resolutions.length > 0
      ? binding.allowed_resolutions
      : spec?.resolutions ?? []
  if (list.length === 0) return ''
  // Image modality always displays allowed resolution tiers (e.g. 1K / 1.5K / 2K) cleanly
  if (activeModality.value === 'image') {
    return list.join(' / ')
  }
  if (!isResolutionRestricted(binding)) return ''
  return list.join('/')
}

function modelBindingTooltip(binding: MediaAccountSupportedModel): string {
  const parts = [binding.logical_model]
  if (hasCustomUpstreamModel(binding)) parts.push(`→ ${binding.upstream_model}`)
  if (binding.allowed_resolutions?.length) parts.push(`[${binding.allowed_resolutions.join(', ')}]`)
  return parts.join(' ')
}

function concurrencyPercent(row: MediaAccount): number {
  const limit = Math.max(1, row.concurrency_limit || 1)
  return Math.min(100, Math.round(((row.active_tasks ?? 0) / limit) * 100))
}

function formatRate(rate: number): string {
  const val = Number.isFinite(rate) ? rate : 1
  return `${Number(val.toFixed(2))}x`
}

function formatHost(url: string): string {
  try {
    const parsed = new URL(url)
    return parsed.pathname && parsed.pathname !== '/'
      ? `${parsed.host}${parsed.pathname}`
      : parsed.host
  } catch {
    return url
  }
}

// 精简展示超长 Discord Snowflake ID，悬停 tooltip 中保留完整值
function shortenSnowflake(id: string): string {
  const trimmed = id.trim()
  if (trimmed.length <= 10) return trimmed
  return `${trimmed.slice(0, 4)}…${trimmed.slice(-4)}`
}

function discordServerChannelSummary(row: MediaAccount): string {
  const serverId = typeof row.extra?.server_id === 'string' ? row.extra.server_id.trim() : ''
  const channelId = typeof row.extra?.channel_id === 'string' ? row.extra.channel_id.trim() : ''
  if (!serverId && !channelId) return ''
  return `${shortenSnowflake(serverId || '-')} / ${shortenSnowflake(channelId || '-')}`
}

function discordTargetTooltip(row: MediaAccount): string {
  const serverId = typeof row.extra?.server_id === 'string' ? row.extra.server_id.trim() : '-'
  const channelId = typeof row.extra?.channel_id === 'string' ? row.extra.channel_id.trim() : '-'
  return `${t('admin.videoAccounts.discord.serverLabel')}: ${serverId} / ${t('admin.videoAccounts.discord.channelLabel')}: ${channelId}`
}

// 列表页代理地址脱敏展示（隐藏用户名密码，仅显示协议与主机端口）
function discordProxySummary(row: MediaAccount): string {
  const raw = typeof row.extra?.proxy_url === 'string' ? row.extra.proxy_url.trim() : ''
  if (!raw) return ''
  const schemeMatch = /^(https?|socks5h?):\/\//i.exec(raw)
  if (!schemeMatch) return raw
  try {
    const scheme = schemeMatch[1].toLowerCase()
    const normalized = raw.replace(/^(https?|socks5h?):\/\//i, 'http://')
    const parsed = new URL(normalized)
    return parsed.host ? `${scheme}://${parsed.host}` : ''
  } catch {
    return ''
  }
}

function isCoolingDown(row: MediaAccount): boolean {
  if (!row.temp_unschedulable_until) return false
  return new Date(row.temp_unschedulable_until).getTime() > Date.now()
}

function cooldownRemainingText(row: MediaAccount): string {
  if (!row.temp_unschedulable_until) return ''
  const diffSec = Math.max(
    1,
    Math.ceil((new Date(row.temp_unschedulable_until).getTime() - Date.now()) / 1000)
  )
  if (diffSec < 60) {
    return t('admin.videoAccounts.cooldownSeconds', { seconds: diffSec })
  }
  return t('admin.videoAccounts.cooldownMinutes', { minutes: Math.ceil(diffSec / 60) })
}

function healthLabel(row: MediaAccount): string {
  if (row.status === 'disabled') return t('admin.videoAccounts.status.disabled')
  if (isCoolingDown(row)) return t('admin.videoAccounts.status.coolingDown')
  if (!row.schedulable) return t('admin.videoAccounts.status.paused')
  return t('admin.videoAccounts.status.active')
}

function healthBadgeClass(row: MediaAccount): string {
  if (row.status === 'disabled') {
    return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-400'
  }
  if (isCoolingDown(row)) {
    return 'bg-amber-100 text-amber-800 dark:bg-amber-900/30 dark:text-amber-300'
  }
  if (!row.schedulable) {
    return 'bg-slate-100 text-slate-700 dark:bg-slate-800 dark:text-slate-300'
  }
  return 'bg-emerald-100 text-emerald-800 dark:bg-emerald-900/30 dark:text-emerald-300'
}

function adapterLabel(type: MediaAdapterType): string {
  if (activeModality.value === 'image' && type === 'maitoken') {
    return t('admin.videoAccounts.imageAdapters.maitoken.shortName')
  }
  if (activeModality.value === 'image' && type === 'maitoken_seedream_eco') {
    return t('admin.videoAccounts.imageAdapters.maitoken_seedream_eco.shortName')
  }
  if (activeModality.value === 'image' && type === 'oairegbox') {
    return t('admin.videoAccounts.imageAdapters.oairegbox.shortName')
  }
  if (activeModality.value === 'image' && type === 'midjourney_discord') {
    return t('admin.videoAccounts.imageAdapters.midjourney_discord.shortName')
  }
  if (activeModality.value === 'audio' && type === 'maitoken') {
    return t('admin.videoAccounts.audioAdapters.maitoken.shortName')
  }
  if (activeModality.value === 'audio' && type === 'apimart') {
    return t('admin.videoAccounts.audioAdapters.apimart.shortName')
  }
  const key = `admin.videoAccounts.adapters.${type}.name`
  if (te(key)) return t(key)
  return currentAdapters.value.find((a) => a.type === type)?.name || type
}

function adapterBadgeClass(type: MediaAdapterType): string {
  if (type === 'seedance_official') {
    return 'bg-indigo-50 text-indigo-700 ring-1 ring-inset ring-indigo-200 dark:bg-indigo-900/30 dark:text-indigo-300 dark:ring-indigo-800/60'
  }
  if (type === 'maitoken_sdj') {
    return 'bg-sky-50 text-sky-700 ring-1 ring-inset ring-sky-200 dark:bg-sky-900/30 dark:text-sky-300 dark:ring-sky-800/60'
  }
  if (type === 'maitoken_kling') {
    return 'bg-violet-50 text-violet-700 ring-1 ring-inset ring-violet-200 dark:bg-violet-900/30 dark:text-violet-300 dark:ring-violet-800/60'
  }
  if (type === 'nskeven') {
    return 'bg-cyan-50 text-cyan-700 ring-1 ring-inset ring-cyan-200 dark:bg-cyan-900/30 dark:text-cyan-300 dark:ring-cyan-800/60'
  }
  if (type === 'vipprompt') {
    return 'bg-fuchsia-50 text-fuchsia-700 ring-1 ring-inset ring-fuchsia-200 dark:bg-fuchsia-900/30 dark:text-fuchsia-300 dark:ring-fuchsia-800/60'
  }
  if (type === 'maitoken') {
    return 'bg-emerald-50 text-emerald-700 ring-1 ring-inset ring-emerald-200 dark:bg-emerald-900/30 dark:text-emerald-300 dark:ring-emerald-800/60'
  }
  if (type === 'maitoken_seedream_eco') {
    return 'bg-orange-50 text-orange-700 ring-1 ring-inset ring-orange-200 dark:bg-orange-900/30 dark:text-orange-300 dark:ring-orange-800/60'
  }
  if (type === 'oairegbox') {
    return 'bg-teal-50 text-teal-700 ring-1 ring-inset ring-teal-200 dark:bg-teal-900/30 dark:text-teal-300 dark:ring-teal-800/60'
  }
  if (type === 'midjourney_discord') {
    return 'bg-purple-50 text-purple-700 ring-1 ring-inset ring-purple-200 dark:bg-purple-900/30 dark:text-purple-300 dark:ring-purple-800/60'
  }
  if (type === 'apimart') {
    return 'bg-rose-50 text-rose-700 ring-1 ring-inset ring-rose-200 dark:bg-rose-900/30 dark:text-rose-300 dark:ring-rose-800/60'
  }
  return 'bg-amber-50 text-amber-700 ring-1 ring-inset ring-amber-200 dark:bg-amber-900/30 dark:text-amber-300 dark:ring-amber-800/60'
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

function coverageCapsuleClass(item: CoverageCapsule): string {
  const isSelected = filters.logical_model === item.logical_model
  if (isSelected) {
    return 'border-primary-500 bg-primary-50/80 ring-1 ring-primary-500/30 dark:border-primary-400 dark:bg-primary-900/25'
  }
  if (item.active_accounts > 0) {
    return 'border-gray-200 bg-white hover:border-emerald-300 hover:bg-emerald-50/30 dark:border-dark-700 dark:bg-dark-800 dark:hover:border-emerald-700/60'
  }
  return 'border-dashed border-gray-200 bg-gray-50/70 hover:border-gray-300 dark:border-dark-700 dark:bg-dark-900/40 dark:hover:border-dark-600'
}

watch(activeModality, () => {
  filters.search = ''
  filters.adapter_type = ''
  filters.logical_model = ''
  filters.group_id = ''
  filters.status = ''
  pagination.page = 1
  for (const key of Object.keys(rowTestResults)) {
    delete rowTestResults[Number(key)]
  }
  void loadCatalog()
  void loadAccounts()
})

onMounted(() => {
  void loadCatalog()
  void loadGroups()
  void loadAccounts()
})

onBeforeUnmount(() => {
  if (searchTimer) clearTimeout(searchTimer)
})
</script>
