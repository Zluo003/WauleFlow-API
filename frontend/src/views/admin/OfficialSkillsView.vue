<template>
  <AppLayout>
    <div class="mx-auto max-w-7xl space-y-6">
      <!-- Header & Summary -->
      <div class="card p-6">
        <div class="flex flex-wrap items-start justify-between gap-4">
          <div class="space-y-1.5">
            <div class="flex flex-wrap items-center gap-2.5">
              <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
                {{ t('admin.officialSkills.title') }}
              </h2>
              <span
                class="inline-flex items-center rounded-full bg-primary-50 px-2.5 py-0.5 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
              >
                {{ t('admin.officialSkills.summary.total', { count: items.length }) }}
              </span>
              <span
                class="inline-flex items-center rounded-full bg-emerald-50 px-2.5 py-0.5 text-xs font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
              >
                {{ t('admin.officialSkills.summary.enabled', { count: enabledCount }) }}
              </span>
              <span
                v-if="recommendedCount > 0"
                class="inline-flex items-center rounded-full bg-amber-50 px-2.5 py-0.5 text-xs font-medium text-amber-700 dark:bg-amber-900/30 dark:text-amber-300"
              >
                {{ t('admin.officialSkills.summary.recommended', { count: recommendedCount }) }}
              </span>
            </div>
            <p class="text-sm text-gray-500 dark:text-gray-400">
              {{ t('admin.officialSkills.description') }}
            </p>
            <p class="inline-flex items-center gap-1.5 text-xs text-gray-400 dark:text-gray-500">
              <Icon name="infoCircle" size="xs" class="shrink-0" />
              <span>{{ t('admin.officialSkills.endpointNotice') }}</span>
            </p>
          </div>

          <div class="flex flex-wrap items-center gap-2.5">
            <button
              type="button"
              class="btn btn-secondary inline-flex items-center gap-1.5 text-sm"
              :disabled="loading"
              @click="loadSkills"
            >
              <Icon name="refresh" size="sm" :class="loading ? 'animate-spin' : ''" />
              <span>{{ t('common.refresh') }}</span>
            </button>
            <button
              type="button"
              class="btn btn-secondary inline-flex items-center gap-1.5 text-sm"
              @click="openBatchModal"
            >
              <Icon name="upload" size="sm" />
              <span>{{ t('admin.officialSkills.actions.batchImport') }}</span>
            </button>
            <button
              type="button"
              class="btn btn-primary inline-flex items-center gap-1.5 text-sm"
              @click="openCreateModal"
            >
              <Icon name="plus" size="sm" />
              <span>{{ t('admin.officialSkills.actions.create') }}</span>
            </button>
          </div>
        </div>

        <!-- Filters -->
        <div class="mt-5 flex flex-wrap items-center gap-3 border-t border-gray-100 pt-4 dark:border-dark-700">
          <div class="relative min-w-[220px] flex-1">
            <Icon
              name="search"
              size="sm"
              class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400"
            />
            <input
              v-model="filters.search"
              type="text"
              class="input pl-9 text-sm"
              :placeholder="t('admin.officialSkills.filters.searchPlaceholder')"
              @input="handleSearchInput"
              @keyup.enter="loadSkills"
            />
          </div>

          <select
            v-model="filters.category"
            class="input w-full text-sm sm:w-44"
            @change="loadSkills"
          >
            <option value="">{{ t('admin.officialSkills.filters.allCategories') }}</option>
            <option v-for="cat in categoryOptions" :key="cat" :value="cat">
              {{ cat }}
            </option>
          </select>

          <select
            v-model="filters.status"
            class="input w-full text-sm sm:w-36"
            @change="loadSkills"
          >
            <option value="">{{ t('admin.officialSkills.filters.allStatuses') }}</option>
            <option value="enabled">{{ t('admin.officialSkills.filters.statusEnabled') }}</option>
            <option value="disabled">{{ t('admin.officialSkills.filters.statusDisabled') }}</option>
          </select>

          <button
            v-if="hasActiveFilters"
            type="button"
            class="btn btn-secondary text-sm"
            @click="resetFilters"
          >
            {{ t('admin.officialSkills.filters.reset') }}
          </button>
        </div>
      </div>

      <!-- Table Card -->
      <div class="card overflow-hidden">
        <div v-if="loading && items.length === 0" class="flex items-center justify-center py-20">
          <div class="h-8 w-8 animate-spin rounded-full border-b-2 border-primary-600"></div>
        </div>

        <div v-else-if="items.length === 0" class="px-6 py-16 text-center">
          <div
            class="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-primary-50 text-primary-600 dark:bg-primary-900/30 dark:text-primary-400"
          >
            <Icon name="sparkles" size="lg" />
          </div>
          <h3 class="mt-4 text-sm font-semibold text-gray-900 dark:text-white">
            {{
              hasActiveFilters
                ? t('admin.officialSkills.empty.filteredTitle')
                : t('admin.officialSkills.empty.title')
            }}
          </h3>
          <p class="mx-auto mt-1.5 max-w-md text-xs text-gray-500 dark:text-gray-400">
            {{
              hasActiveFilters
                ? t('admin.officialSkills.empty.filteredDescription')
                : t('admin.officialSkills.empty.description')
            }}
          </p>
          <div class="mt-5 flex flex-wrap justify-center gap-2.5">
            <button
              v-if="hasActiveFilters"
              type="button"
              class="btn btn-secondary text-sm"
              @click="resetFilters"
            >
              {{ t('admin.officialSkills.filters.reset') }}
            </button>
            <template v-else>
              <button
                type="button"
                class="btn btn-secondary inline-flex items-center gap-1.5 text-sm"
                @click="openBatchModal"
              >
                <Icon name="upload" size="sm" />
                <span>{{ t('admin.officialSkills.actions.batchImport') }}</span>
              </button>
              <button
                type="button"
                class="btn btn-primary inline-flex items-center gap-1.5 text-sm"
                @click="openCreateModal"
              >
                <Icon name="plus" size="sm" />
                <span>{{ t('admin.officialSkills.actions.create') }}</span>
              </button>
            </template>
          </div>
        </div>

        <div v-else class="overflow-x-auto">
          <table class="w-full text-left text-sm">
            <thead
              class="border-b border-gray-100 bg-gray-50/80 text-xs font-medium text-gray-500 dark:border-dark-700 dark:bg-dark-800/60 dark:text-gray-400"
            >
              <tr>
                <th class="px-5 py-3">{{ t('admin.officialSkills.columns.skill') }}</th>
                <th class="px-4 py-3 whitespace-nowrap">{{ t('admin.officialSkills.columns.category') }}</th>
                <th class="px-4 py-3 whitespace-nowrap">{{ t('admin.officialSkills.columns.package') }}</th>
                <th class="px-4 py-3 whitespace-nowrap">{{ t('admin.officialSkills.columns.updated') }}</th>
                <th class="px-4 py-3 whitespace-nowrap">{{ t('admin.officialSkills.columns.status') }}</th>
                <th class="px-5 py-3 text-right whitespace-nowrap">{{ t('admin.officialSkills.columns.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr
                v-for="item in items"
                :key="item.id"
                class="transition-colors hover:bg-gray-50/60 dark:hover:bg-dark-800/40"
              >
                <!-- Skill Info -->
                <td class="px-5 py-4 align-top">
                  <div class="max-w-md space-y-1">
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="font-semibold text-gray-900 dark:text-white">
                        {{ item.display_name || item.slug }}
                      </span>
                      <span
                        v-if="item.recommended"
                        class="inline-flex items-center gap-1 rounded-full bg-amber-100 px-2 py-0.5 text-[11px] font-medium text-amber-800 dark:bg-amber-900/40 dark:text-amber-300"
                      >
                        <Icon name="sparkles" size="xs" />
                        {{ t('admin.officialSkills.badges.recommended') }}
                      </span>
                      <code
                        class="rounded bg-gray-100 px-1.5 py-0.5 font-mono text-[11px] text-gray-600 dark:bg-dark-700 dark:text-gray-300"
                      >
                        {{ item.slug }}
                      </code>
                    </div>
                    <p
                      v-if="item.description"
                      class="line-clamp-2 text-xs text-gray-500 dark:text-gray-400"
                      :title="item.description"
                    >
                      {{ item.description }}
                    </p>
                    <p
                      v-if="item.changelog"
                      class="line-clamp-1 text-[11px] text-gray-400 dark:text-gray-500"
                      :title="item.changelog"
                    >
                      {{ t('admin.officialSkills.meta.changelogPrefix') }}{{ item.changelog }}
                    </p>
                  </div>
                </td>

                <!-- Category -->
                <td class="px-4 py-4 align-top whitespace-nowrap">
                  <span
                    v-if="item.category"
                    class="inline-flex items-center rounded-full bg-indigo-50 px-2.5 py-0.5 text-xs font-medium text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-300"
                  >
                    {{ item.category }}
                  </span>
                  <span v-else class="text-xs text-gray-400 dark:text-gray-500">
                    {{ t('admin.officialSkills.badges.uncategorized') }}
                  </span>
                </td>

                <!-- Version & Package -->
                <td class="px-4 py-4 align-top whitespace-nowrap">
                  <div class="space-y-1">
                    <div class="flex items-center gap-2">
                      <span
                        class="inline-flex items-center rounded-md bg-emerald-50 px-2 py-0.5 font-mono text-xs font-semibold text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
                      >
                        v{{ item.version }}
                      </span>
                      <span class="text-xs text-gray-500 dark:text-gray-400">
                        {{ t('admin.officialSkills.meta.filesCount', { count: item.file_count }) }}
                        · {{ formatBytes(item.package_size) }}
                      </span>
                    </div>
                    <button
                      v-if="item.content_sha256"
                      type="button"
                      class="inline-flex items-center gap-1 rounded bg-gray-100 px-1.5 py-0.5 font-mono text-[11px] text-gray-600 transition-colors hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-300 dark:hover:bg-dark-600"
                      :title="`${t('admin.officialSkills.actions.copySha')}: ${item.content_sha256}`"
                      @click="copySha(item.content_sha256)"
                    >
                      <span>{{ shortSha(item.content_sha256) }}</span>
                      <Icon name="copy" size="xs" />
                    </button>
                  </div>
                </td>

                <!-- Order & Updated -->
                <td class="px-4 py-4 align-top whitespace-nowrap text-xs">
                  <div class="font-mono text-gray-700 dark:text-gray-300">
                    {{ t('admin.officialSkills.meta.sortOrder', { order: item.sort_order }) }}
                  </div>
                  <div class="mt-1 text-gray-400 dark:text-gray-500">
                    {{ formatDateTime(item.updated_at) }}
                  </div>
                </td>

                <!-- Enabled Toggle -->
                <td class="px-4 py-4 align-top whitespace-nowrap">
                  <div class="flex items-center gap-2">
                    <Toggle
                      :model-value="item.enabled"
                      :disabled="togglingIds.has(item.id)"
                      @update:model-value="(val) => handleToggleEnabled(item, Boolean(val))"
                    />
                    <span
                      class="text-xs font-medium"
                      :class="
                        item.enabled
                          ? 'text-emerald-600 dark:text-emerald-400'
                          : 'text-gray-400 dark:text-gray-500'
                      "
                    >
                      {{
                        item.enabled
                          ? t('admin.officialSkills.badges.enabled')
                          : t('admin.officialSkills.badges.disabled')
                      }}
                    </span>
                  </div>
                </td>

                <!-- Row Actions -->
                <td class="px-5 py-4 text-right align-top whitespace-nowrap">
                  <div class="inline-flex items-center gap-1.5">
                    <button
                      type="button"
                      class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-2.5 py-1.5 text-xs font-medium text-gray-700 transition-colors hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600"
                      @click="openEditModal(item)"
                    >
                      <Icon name="edit" size="xs" />
                      <span>{{ t('admin.officialSkills.actions.editOrPublish') }}</span>
                    </button>
                    <button
                      type="button"
                      class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-2.5 py-1.5 text-xs font-medium text-gray-700 transition-colors hover:bg-gray-50 disabled:opacity-50 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600"
                      :disabled="downloadingIds.has(item.id)"
                      @click="handleDownload(item)"
                    >
                      <Icon name="download" size="xs" />
                      <span>{{ t('admin.officialSkills.actions.download') }}</span>
                    </button>
                    <button
                      type="button"
                      class="inline-flex items-center gap-1 rounded-lg border border-red-200 bg-white px-2.5 py-1.5 text-xs font-medium text-red-600 transition-colors hover:bg-red-50 dark:border-red-900/50 dark:bg-dark-700 dark:text-red-400 dark:hover:bg-red-900/20"
                      @click="requestDelete(item)"
                    >
                      <Icon name="trash" size="xs" />
                      <span>{{ t('admin.officialSkills.actions.delete') }}</span>
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>

    <!-- Shared category presets datalist -->
    <datalist id="official-skill-category-presets">
      <option v-for="preset in categoryPresets" :key="preset" :value="preset" />
    </datalist>

    <!-- Create / Edit & Publish Modal -->
    <BaseDialog
      :show="modalVisible"
      :title="
        modalMode === 'edit'
          ? t('admin.officialSkills.modal.editTitle')
          : t('admin.officialSkills.modal.createTitle')
      "
      width="wide"
      @close="closeModal"
    >
      <div v-if="modalLoading" class="flex flex-col items-center justify-center gap-3 py-16">
        <div class="h-8 w-8 animate-spin rounded-full border-b-2 border-primary-600"></div>
        <p class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.officialSkills.modal.loadingDetail') }}
        </p>
      </div>

      <form v-else id="official-skill-form" class="space-y-6" @submit.prevent="handleSubmit">
        <!-- Skill Content Section (Top Priority for Drop-and-Auto-Fill) -->
        <div class="space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
              {{ t('admin.officialSkills.modal.contentSection') }}
            </h4>

            <div class="inline-flex rounded-lg bg-gray-100 p-1 text-xs dark:bg-dark-700">
              <button
                v-if="modalMode === 'edit'"
                type="button"
                class="rounded-md px-3 py-1.5 font-medium transition-colors"
                :class="
                  contentMode === 'keep'
                    ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-800 dark:text-white'
                    : 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'
                "
                @click="contentMode = 'keep'"
              >
                {{ t('admin.officialSkills.modal.contentModes.keep') }}
              </button>
              <button
                type="button"
                class="rounded-md px-3 py-1.5 font-medium transition-colors"
                :class="
                  contentMode === 'upload'
                    ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-800 dark:text-white'
                    : 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'
                "
                @click="contentMode = 'upload'"
              >
                {{
                  modalMode === 'edit'
                    ? t('admin.officialSkills.modal.contentModes.editUpload')
                    : t('admin.officialSkills.modal.contentModes.upload')
                }}
              </button>
              <button
                type="button"
                class="rounded-md px-3 py-1.5 font-medium transition-colors"
                :class="
                  contentMode === 'editor'
                    ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-800 dark:text-white'
                    : 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'
                "
                @click="contentMode = 'editor'"
              >
                {{
                  modalMode === 'edit'
                    ? t('admin.officialSkills.modal.contentModes.editEditor')
                    : t('admin.officialSkills.modal.contentModes.editor')
                }}
              </button>
            </div>
          </div>

          <!-- Current Package Overview (Edit Mode) -->
          <div
            v-if="modalMode === 'edit' && editingDetail"
            class="rounded-xl border border-gray-200 bg-gray-50/70 p-3.5 text-xs dark:border-dark-600 dark:bg-dark-800/50"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="font-mono text-gray-700 dark:text-gray-200">
                {{
                  t('admin.officialSkills.modal.hints.currentPackage', {
                    version: editingDetail.version,
                    count: editingDetail.file_count,
                    size: formatBytes(editingDetail.package_size),
                    sha: shortSha(editingDetail.content_sha256)
                  })
                }}
              </span>
              <button
                v-if="editingDetail.files.length > 0"
                type="button"
                class="font-medium text-primary-600 hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300"
                @click="filesExpanded = !filesExpanded"
              >
                {{
                  filesExpanded
                    ? t('admin.officialSkills.actions.hideFiles')
                    : t('admin.officialSkills.actions.showFiles', { count: editingDetail.files.length })
                }}
              </button>
            </div>

            <div
              v-if="filesExpanded && editingDetail.files.length > 0"
              class="mt-3 max-h-40 space-y-1 overflow-y-auto border-t border-gray-200 pt-2.5 dark:border-dark-600"
            >
              <div
                v-for="entry in editingDetail.files"
                :key="entry.path"
                class="flex items-center justify-between gap-4 font-mono text-[11px] text-gray-600 dark:text-gray-300"
              >
                <span class="truncate">{{ entry.path }}</span>
                <span class="shrink-0 text-gray-400">{{ formatBytes(entry.size) }}</span>
              </div>
            </div>
          </div>

          <!-- Keep existing package hint -->
          <div
            v-if="modalMode === 'edit' && contentMode === 'keep' && editingDetail"
            class="rounded-xl border border-emerald-200 bg-emerald-50/60 px-4 py-3 text-xs text-emerald-800 dark:border-emerald-800/60 dark:bg-emerald-900/20 dark:text-emerald-200"
          >
            {{
              t('admin.officialSkills.modal.hints.keepPackage', {
                version: editingDetail.version,
                count: editingDetail.file_count,
                size: formatBytes(editingDetail.package_size)
              })
            }}
          </div>

          <!-- Upload Mode -->
          <div v-else-if="contentMode === 'upload'" class="space-y-3">
            <div
              class="flex flex-col items-center justify-center rounded-xl border-2 border-dashed px-6 py-7 text-center transition-colors"
              :class="
                dragActive
                  ? 'border-primary-500 bg-primary-50/60 dark:border-primary-400 dark:bg-primary-900/20'
                  : 'border-primary-200 bg-primary-50/20 hover:border-primary-400 dark:border-dark-600 dark:bg-dark-800/40 dark:hover:border-primary-500/60'
              "
              @dragover.prevent="dragActive = true"
              @dragleave.prevent="dragActive = false"
              @drop.prevent="handleFileDrop"
            >
              <input
                ref="fileInputRef"
                type="file"
                accept=".zip,.md,application/zip,text/markdown"
                class="hidden"
                @change="handleFileSelect"
              />
              <Icon name="upload" size="lg" class="text-primary-500 dark:text-primary-400" />
              <p class="mt-2.5 text-xs font-medium text-gray-800 dark:text-gray-100">
                {{ t('admin.officialSkills.modal.hints.uploadDrop') }}
              </p>
              <p class="mt-1 max-w-lg text-[11px] text-gray-500 dark:text-gray-400">
                {{ t('admin.officialSkills.modal.hints.uploadDesc') }}
              </p>

              <div class="mt-4 flex flex-wrap items-center justify-center gap-2">
                <button
                  type="button"
                  class="btn btn-secondary text-xs"
                  :disabled="parsingPackage"
                  @click="triggerFilePicker"
                >
                  {{
                    selectedFile
                      ? t('admin.officialSkills.actions.replaceFile')
                      : t('admin.officialSkills.actions.selectFile')
                  }}
                </button>
                <button
                  v-if="selectedFile"
                  type="button"
                  class="rounded-lg border border-red-200 px-3 py-1.5 text-xs font-medium text-red-600 hover:bg-red-50 dark:border-red-900/50 dark:text-red-400 dark:hover:bg-red-900/20"
                  :disabled="parsingPackage"
                  @click="clearSelectedFile"
                >
                  {{ t('admin.officialSkills.actions.clearFile') }}
                </button>
              </div>

              <div
                v-if="selectedFile"
                class="mt-3 inline-flex items-center gap-1.5 rounded-full bg-primary-50 px-3 py-1 font-mono text-xs text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
              >
                <Icon name="document" size="xs" />
                <span>
                  {{
                    t('admin.officialSkills.modal.hints.selectedFile', {
                      name: selectedFile.name,
                      size: formatBytes(selectedFile.size)
                    })
                  }}
                </span>
              </div>
            </div>

            <!-- Parsing spinner -->
            <div
              v-if="parsingPackage"
              class="flex items-center gap-2.5 rounded-xl border border-primary-200 bg-primary-50/50 px-4 py-3 text-xs text-primary-700 dark:border-primary-800/60 dark:bg-primary-900/20 dark:text-primary-300"
            >
              <span class="h-3.5 w-3.5 animate-spin rounded-full border-2 border-current border-t-transparent"></span>
              <span>{{ t('admin.officialSkills.modal.hints.parsingPackage') }}</span>
            </div>

            <!-- Parse error banner -->
            <div
              v-else-if="parseError"
              class="flex items-start gap-2 rounded-xl border border-red-200 bg-red-50/70 px-4 py-3 text-xs text-red-700 dark:border-red-800/60 dark:bg-red-900/20 dark:text-red-300"
            >
              <Icon name="exclamationTriangle" size="sm" class="mt-0.5 shrink-0" />
              <span>{{ t('admin.officialSkills.modal.hints.parseFailedPrefix') }}{{ parseError }}</span>
            </div>

            <!-- Parsed preview & warnings -->
            <div v-else-if="parsedPreview" class="space-y-2.5">
              <div
                class="rounded-xl border border-emerald-200 bg-emerald-50/60 p-3.5 text-xs dark:border-emerald-800/60 dark:bg-emerald-900/20"
              >
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <span class="font-mono text-emerald-800 dark:text-emerald-200">
                    {{
                      t('admin.officialSkills.modal.hints.parsedPackageSummary', {
                        count: parsedPreview.file_count,
                        size: formatBytes(parsedPreview.package_size),
                        sha: shortSha(parsedPreview.content_sha256)
                      })
                    }}
                  </span>
                  <button
                    v-if="parsedPreview.files.length > 0"
                    type="button"
                    class="font-medium text-emerald-700 hover:text-emerald-800 dark:text-emerald-300 dark:hover:text-emerald-200"
                    @click="parsedFilesExpanded = !parsedFilesExpanded"
                  >
                    {{
                      parsedFilesExpanded
                        ? t('admin.officialSkills.actions.hideFiles')
                        : t('admin.officialSkills.actions.showFiles', { count: parsedPreview.files.length })
                    }}
                  </button>
                </div>

                <div
                  v-if="parsedFilesExpanded && parsedPreview.files.length > 0"
                  class="mt-2.5 max-h-36 space-y-1 overflow-y-auto border-t border-emerald-200/80 pt-2 dark:border-emerald-800/60"
                >
                  <div
                    v-for="entry in parsedPreview.files"
                    :key="entry.path"
                    class="flex items-center justify-between gap-4 font-mono text-[11px] text-emerald-900/80 dark:text-emerald-200/90"
                  >
                    <span class="truncate">{{ entry.path }}</span>
                    <span class="shrink-0 text-emerald-700/70 dark:text-emerald-300/70">
                      {{ formatBytes(entry.size) }}
                    </span>
                  </div>
                </div>
              </div>

              <!-- Create mode: existing slug conflict + one-click switch to update -->
              <div
                v-if="modalMode === 'create' && parsedPreview.existing_id"
                class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-200 bg-amber-50/80 px-4 py-3 text-xs text-amber-900 dark:border-amber-800/60 dark:bg-amber-900/20 dark:text-amber-200"
              >
                <div class="flex items-start gap-2">
                  <Icon name="exclamationTriangle" size="sm" class="mt-0.5 shrink-0" />
                  <span>
                    {{
                      t('admin.officialSkills.modal.hints.existingConflictHint', {
                        slug: parsedPreview.slug,
                        version: parsedPreview.existing_version || '1.0.0'
                      })
                    }}
                  </span>
                </div>
                <button
                  type="button"
                  class="shrink-0 rounded-lg bg-amber-600 px-3 py-1.5 text-xs font-medium text-white transition-colors hover:bg-amber-700"
                  @click="switchCreateToUpdateExisting"
                >
                  {{ t('admin.officialSkills.actions.switchToUpdateExisting') }}
                </button>
              </div>

              <!-- Edit mode: slug mismatch warning -->
              <div
                v-if="
                  modalMode === 'edit' &&
                  editingDetail &&
                  parsedPreview.slug &&
                  parsedPreview.slug !== editingDetail.slug
                "
                class="flex items-start gap-2 rounded-xl border border-red-200 bg-red-50/80 px-4 py-3 text-xs text-red-700 dark:border-red-800/60 dark:bg-red-900/20 dark:text-red-300"
              >
                <Icon name="exclamationTriangle" size="sm" class="mt-0.5 shrink-0" />
                <span>
                  {{
                    t('admin.officialSkills.modal.hints.editSlugMismatchWarning', {
                      parsedSlug: parsedPreview.slug,
                      currentSlug: editingDetail.slug
                    })
                  }}
                </span>
              </div>

              <!-- Edit mode: same version hint -->
              <div
                v-else-if="
                  modalMode === 'edit' &&
                  editingDetail &&
                  parsedPreview.version &&
                  parsedPreview.version === editingDetail.version
                "
                class="flex items-start gap-2 rounded-xl border border-blue-200 bg-blue-50/70 px-4 py-3 text-xs text-blue-800 dark:border-blue-800/60 dark:bg-blue-900/20 dark:text-blue-200"
              >
                <Icon name="infoCircle" size="sm" class="mt-0.5 shrink-0" />
                <span>
                  {{
                    t('admin.officialSkills.modal.hints.editSameVersionHint', {
                      version: editingDetail.version
                    })
                  }}
                </span>
              </div>
            </div>
          </div>

          <!-- Inline SKILL.md Editor Mode -->
          <div v-else class="space-y-2.5">
            <div
              v-if="modalMode === 'edit' && editingDetail && editingDetail.file_count > 1"
              class="flex items-start gap-2 rounded-xl border border-amber-200 bg-amber-50/70 px-3.5 py-2.5 text-xs text-amber-800 dark:border-amber-800/60 dark:bg-amber-900/20 dark:text-amber-200"
            >
              <Icon name="exclamationTriangle" size="sm" class="mt-0.5 shrink-0" />
              <span>
                {{
                  t('admin.officialSkills.modal.hints.multiFileWarning', {
                    count: editingDetail.file_count
                  })
                }}
              </span>
            </div>

            <div class="flex items-center justify-between gap-2">
              <label class="text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.officialSkills.modal.fields.skillMd') }}
                <span class="text-red-500">*</span>
              </label>
              <button
                type="button"
                class="text-xs font-medium text-primary-600 hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300"
                @click="insertSkillTemplate"
              >
                {{ t('admin.officialSkills.actions.insertTemplate') }}
              </button>
            </div>

            <textarea
              v-model="form.skill_md"
              rows="12"
              spellcheck="false"
              class="input font-mono text-xs leading-relaxed"
              :placeholder="t('admin.officialSkills.modal.placeholders.skillMd')"
            ></textarea>
          </div>
        </div>

        <!-- Basic Metadata -->
        <div class="space-y-4 border-t border-gray-100 pt-5 dark:border-dark-700">
          <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('admin.officialSkills.modal.basicSection') }}
          </h4>

          <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
            <div>
              <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.officialSkills.modal.fields.displayName') }}
              </label>
              <input
                v-model="form.display_name"
                type="text"
                class="input text-sm"
                :placeholder="t('admin.officialSkills.modal.placeholders.displayName')"
              />
            </div>

            <div>
              <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.officialSkills.modal.fields.slug') }}
              </label>
              <input
                v-model="form.slug"
                type="text"
                class="input font-mono text-sm"
                :placeholder="t('admin.officialSkills.modal.placeholders.slug')"
              />
              <p class="mt-1 text-[11px] text-gray-500 dark:text-gray-400">
                {{
                  modalMode === 'edit'
                    ? t('admin.officialSkills.modal.hints.slugEdit')
                    : t('admin.officialSkills.modal.hints.slugCreate')
                }}
              </p>
            </div>

            <div>
              <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.officialSkills.modal.fields.category') }}
              </label>
              <input
                v-model="form.category"
                type="text"
                list="official-skill-category-presets"
                class="input text-sm"
                :placeholder="t('admin.officialSkills.modal.placeholders.category')"
              />
            </div>

            <div>
              <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.officialSkills.modal.fields.version') }}
                <span class="text-red-500">*</span>
              </label>
              <div class="flex items-center gap-2">
                <input
                  v-model="form.version"
                  type="text"
                  class="input font-mono text-sm"
                  :placeholder="t('admin.officialSkills.modal.placeholders.version')"
                  required
                />
                <button
                  v-if="modalMode === 'edit'"
                  type="button"
                  class="btn btn-secondary shrink-0 px-2.5 py-2 font-mono text-xs"
                  @click="bumpPatchVersion"
                >
                  {{ t('admin.officialSkills.actions.bumpPatch') }}
                </button>
              </div>
              <p v-if="modalMode === 'edit'" class="mt-1 text-[11px] text-gray-500 dark:text-gray-400">
                {{ t('admin.officialSkills.modal.hints.versionBump') }}
              </p>
            </div>

            <div>
              <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.officialSkills.modal.fields.sortOrder') }}
              </label>
              <input
                v-model.number="form.sort_order"
                type="number"
                step="1"
                class="input font-mono text-sm"
              />
              <p class="mt-1 text-[11px] text-gray-500 dark:text-gray-400">
                {{ t('admin.officialSkills.modal.hints.sortOrder') }}
              </p>
            </div>

            <div class="flex flex-wrap items-center gap-6 pt-5">
              <label class="inline-flex items-center gap-2.5 text-xs font-medium text-gray-700 dark:text-gray-300">
                <Toggle
                  :model-value="form.enabled"
                  @update:model-value="form.enabled = Boolean($event)"
                />
                <span>{{ t('admin.officialSkills.modal.fields.enabled') }}</span>
              </label>
              <label class="inline-flex items-center gap-2.5 text-xs font-medium text-gray-700 dark:text-gray-300">
                <Toggle
                  :model-value="form.recommended"
                  @update:model-value="form.recommended = Boolean($event)"
                />
                <span>{{ t('admin.officialSkills.modal.fields.recommended') }}</span>
              </label>
            </div>

            <div class="md:col-span-2">
              <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.officialSkills.modal.fields.description') }}
              </label>
              <textarea
                v-model="form.description"
                rows="2"
                class="input text-sm"
                :placeholder="t('admin.officialSkills.modal.placeholders.description')"
              ></textarea>
            </div>

            <div class="md:col-span-2">
              <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.officialSkills.modal.fields.changelog') }}
              </label>
              <textarea
                v-model="form.changelog"
                rows="2"
                class="input text-sm"
                :placeholder="t('admin.officialSkills.modal.placeholders.changelog')"
              ></textarea>
            </div>
          </div>
        </div>
      </form>

      <template #footer>
        <div class="flex items-center justify-end gap-2.5">
          <button
            type="button"
            class="btn btn-secondary"
            :disabled="modalSubmitting"
            @click="closeModal"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            type="submit"
            form="official-skill-form"
            class="btn btn-primary inline-flex items-center gap-1.5"
            :disabled="modalLoading || modalSubmitting || parsingPackage"
          >
            <span
              v-if="modalSubmitting"
              class="h-3.5 w-3.5 animate-spin rounded-full border-2 border-white border-t-transparent"
            ></span>
            <span>
              {{
                modalSubmitting
                  ? t('common.saving')
                  : modalMode === 'create'
                    ? t('admin.officialSkills.modal.submitCreate')
                    : contentMode === 'keep'
                      ? t('admin.officialSkills.modal.submitEdit')
                      : t('admin.officialSkills.modal.submitPublish')
              }}
            </span>
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Batch Import Modal -->
    <BaseDialog
      :show="batchModalVisible"
      :title="t('admin.officialSkills.batch.title')"
      width="extra-wide"
      :close-on-escape="!batchImporting"
      @close="closeBatchModal"
    >
      <div class="space-y-4">
        <!-- Multi-file Drop Zone -->
        <div
          class="flex flex-col items-center justify-center rounded-xl border-2 border-dashed px-6 py-6 text-center transition-colors"
          :class="
            batchDragActive
              ? 'border-primary-500 bg-primary-50/60 dark:border-primary-400 dark:bg-primary-900/20'
              : 'border-gray-300 bg-gray-50/60 hover:border-primary-400 dark:border-dark-600 dark:bg-dark-800/40 dark:hover:border-primary-500/60'
          "
          @dragover.prevent="batchDragActive = true"
          @dragleave.prevent="batchDragActive = false"
          @drop.prevent="handleBatchDrop"
        >
          <input
            ref="batchFileInputRef"
            type="file"
            multiple
            accept=".zip,.md,application/zip,text/markdown"
            class="hidden"
            @change="handleBatchFileSelect"
          />
          <Icon name="upload" size="lg" class="text-primary-500 dark:text-primary-400" />
          <p class="mt-2 text-xs font-medium text-gray-800 dark:text-gray-100">
            {{ t('admin.officialSkills.batch.dropTitle') }}
          </p>
          <p class="mt-1 max-w-2xl text-[11px] text-gray-500 dark:text-gray-400">
            {{ t('admin.officialSkills.batch.dropDesc') }}
          </p>
          <div class="mt-3">
            <button
              type="button"
              class="btn btn-secondary text-xs"
              :disabled="batchImporting"
              @click="triggerBatchFilePicker"
            >
              {{ t('admin.officialSkills.actions.selectMultipleFiles') }}
            </button>
          </div>
        </div>

        <!-- Batch Controls & Summary -->
        <div
          v-if="batchRows.length > 0"
          class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-gray-200 bg-gray-50/70 px-4 py-3 text-xs dark:border-dark-600 dark:bg-dark-800/50"
        >
          <div class="space-y-1">
            <label class="inline-flex items-center gap-2.5 font-medium text-gray-800 dark:text-gray-200">
              <Toggle
                :model-value="batchOverwriteExisting"
                :disabled="batchImporting"
                @update:model-value="handleBatchOverwriteToggle(Boolean($event))"
              />
              <span>{{ t('admin.officialSkills.batch.overwriteExisting') }}</span>
            </label>
            <p class="text-[11px] text-gray-500 dark:text-gray-400">
              {{ t('admin.officialSkills.batch.overwriteExistingHint') }}
            </p>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <span class="rounded-full bg-gray-200/80 px-2.5 py-0.5 font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-200">
              {{ t('admin.officialSkills.batch.summaryTotal', { count: batchRows.length }) }}
            </span>
            <span class="rounded-full bg-emerald-100 px-2.5 py-0.5 font-medium text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300">
              {{ t('admin.officialSkills.batch.summaryCreate', { count: batchCreateCount }) }}
            </span>
            <span class="rounded-full bg-blue-100 px-2.5 py-0.5 font-medium text-blue-700 dark:bg-blue-900/40 dark:text-blue-300">
              {{ t('admin.officialSkills.batch.summaryUpdate', { count: batchUpdateCount }) }}
            </span>
            <span
              v-if="batchFailedCount > 0"
              class="rounded-full bg-red-100 px-2.5 py-0.5 font-medium text-red-700 dark:bg-red-900/40 dark:text-red-300"
            >
              {{ t('admin.officialSkills.batch.summaryFailed', { count: batchFailedCount }) }}
            </span>
            <button
              type="button"
              class="ml-1 text-xs font-medium text-primary-600 hover:text-primary-700 disabled:opacity-50 dark:text-primary-400"
              :disabled="batchImporting"
              @click="toggleBatchSelectAll"
            >
              {{
                allImportableSelected
                  ? t('admin.officialSkills.actions.unselectAll')
                  : t('admin.officialSkills.actions.selectAll')
              }}
            </button>
            <button
              type="button"
              class="text-xs font-medium text-gray-500 hover:text-red-600 disabled:opacity-50 dark:text-gray-400 dark:hover:text-red-400"
              :disabled="batchImporting"
              @click="clearBatchRows"
            >
              {{ t('admin.officialSkills.actions.clearList') }}
            </button>
          </div>
        </div>

        <!-- Batch Preview & Inline Edit Table -->
        <div
          v-if="batchRows.length > 0"
          class="max-h-[420px] overflow-auto rounded-xl border border-gray-200 dark:border-dark-600"
        >
          <table class="w-full text-left text-xs">
            <thead
              class="sticky top-0 z-10 border-b border-gray-200 bg-gray-50 text-[11px] font-medium text-gray-500 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-400"
            >
              <tr>
                <th class="w-10 px-3 py-2.5 text-center"></th>
                <th class="px-3 py-2.5">{{ t('admin.officialSkills.batch.columns.fileAndStatus') }}</th>
                <th class="px-3 py-2.5">{{ t('admin.officialSkills.batch.columns.skill') }}</th>
                <th class="w-36 px-3 py-2.5">{{ t('admin.officialSkills.batch.columns.category') }}</th>
                <th class="w-28 px-3 py-2.5">{{ t('admin.officialSkills.batch.columns.version') }}</th>
                <th class="w-16 px-2 py-2.5 text-center">{{ t('admin.officialSkills.batch.columns.recommended') }}</th>
                <th class="w-14 px-2 py-2.5 text-right">{{ t('admin.officialSkills.batch.columns.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr
                v-for="row in batchRows"
                :key="row.uid"
                class="align-top transition-colors hover:bg-gray-50/50 dark:hover:bg-dark-800/30"
              >
                <td class="px-3 py-3 text-center">
                  <input
                    v-model="row.selected"
                    type="checkbox"
                    class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500 disabled:opacity-40"
                    :disabled="batchImporting || !isBatchRowSelectable(row)"
                  />
                </td>

                <!-- File & Status -->
                <td class="max-w-[230px] px-3 py-2.5">
                  <div class="truncate font-mono text-gray-800 dark:text-gray-200" :title="row.file.name">
                    {{ row.file.name }}
                  </div>
                  <div class="mt-1 flex flex-wrap items-center gap-1.5">
                    <span
                      v-if="row.parseStatus === 'parsing'"
                      class="inline-flex items-center gap-1 rounded-full bg-gray-100 px-2 py-0.5 text-[11px] font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300"
                    >
                      <span class="h-2.5 w-2.5 animate-spin rounded-full border border-current border-t-transparent"></span>
                      {{ t('admin.officialSkills.batch.status.parsing') }}
                    </span>
                    <span
                      v-else-if="row.parseStatus === 'error'"
                      class="inline-flex items-center rounded-full bg-red-100 px-2 py-0.5 text-[11px] font-medium text-red-700 dark:bg-red-900/40 dark:text-red-300"
                    >
                      {{ t('admin.officialSkills.batch.status.parseError') }}
                    </span>
                    <span
                      v-else-if="row.existing_id && !batchOverwriteExisting"
                      class="inline-flex items-center rounded-full bg-gray-100 px-2 py-0.5 text-[11px] font-medium text-gray-500 dark:bg-dark-700 dark:text-gray-400"
                    >
                      {{ t('admin.officialSkills.batch.status.willSkip') }}
                    </span>
                    <span
                      v-else-if="row.existing_id"
                      class="inline-flex items-center rounded-full bg-blue-100 px-2 py-0.5 text-[11px] font-medium text-blue-700 dark:bg-blue-900/40 dark:text-blue-300"
                    >
                      {{
                        t('admin.officialSkills.batch.status.update', {
                          version: row.existing_version || '1.0.0'
                        })
                      }}
                    </span>
                    <span
                      v-else
                      class="inline-flex items-center rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300"
                    >
                      {{ t('admin.officialSkills.batch.status.create') }}
                    </span>

                    <!-- Import Runtime Status Badge -->
                    <span
                      v-if="row.importStatus === 'importing'"
                      class="inline-flex items-center gap-1 rounded-full bg-primary-100 px-2 py-0.5 text-[11px] font-medium text-primary-700 dark:bg-primary-900/40 dark:text-primary-300"
                    >
                      <span class="h-2.5 w-2.5 animate-spin rounded-full border border-current border-t-transparent"></span>
                      {{ t('admin.officialSkills.batch.status.importing') }}
                    </span>
                    <span
                      v-else-if="row.importStatus === 'success'"
                      class="inline-flex items-center gap-0.5 rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300"
                    >
                      <Icon name="check" size="xs" />
                      {{ t('admin.officialSkills.batch.status.imported') }}
                    </span>
                    <span
                      v-else-if="row.importStatus === 'skipped'"
                      class="inline-flex items-center rounded-full bg-gray-100 px-2 py-0.5 text-[11px] font-medium text-gray-500 dark:bg-dark-700 dark:text-gray-400"
                    >
                      {{ t('admin.officialSkills.batch.status.skipped') }}
                    </span>
                    <span
                      v-else-if="row.importStatus === 'error'"
                      class="inline-flex items-center rounded-full bg-red-100 px-2 py-0.5 text-[11px] font-medium text-red-700 dark:bg-red-900/40 dark:text-red-300"
                    >
                      {{ t('admin.officialSkills.batch.status.importError') }}
                    </span>
                  </div>
                  <p
                    v-if="row.parseError || row.importError"
                    class="mt-1 break-words text-[11px] text-red-600 dark:text-red-400"
                  >
                    {{ row.importError || row.parseError }}
                  </p>
                </td>

                <!-- Display Name & Slug -->
                <td class="min-w-[200px] px-3 py-2.5">
                  <template v-if="row.parseStatus === 'ready'">
                    <input
                      v-model="row.display_name"
                      type="text"
                      class="input py-1 text-xs"
                      :disabled="batchImporting || row.importStatus === 'success'"
                    />
                    <div class="mt-1 flex flex-wrap items-center gap-2 text-[11px] text-gray-500 dark:text-gray-400">
                      <code class="rounded bg-gray-100 px-1.5 py-0.5 font-mono dark:bg-dark-700">
                        {{ row.slug }}
                      </code>
                      <span>
                        {{ t('admin.officialSkills.meta.filesCount', { count: row.file_count }) }}
                        · {{ formatBytes(row.package_size) }}
                      </span>
                    </div>
                  </template>
                  <span v-else class="text-gray-400">-</span>
                </td>

                <!-- Category -->
                <td class="px-3 py-2.5">
                  <input
                    v-if="row.parseStatus === 'ready'"
                    v-model="row.category"
                    type="text"
                    list="official-skill-category-presets"
                    class="input py-1 text-xs"
                    :disabled="batchImporting || row.importStatus === 'success'"
                  />
                  <span v-else class="text-gray-400">-</span>
                </td>

                <!-- Version -->
                <td class="px-3 py-2.5">
                  <input
                    v-if="row.parseStatus === 'ready'"
                    v-model="row.version"
                    type="text"
                    class="input py-1 font-mono text-xs"
                    :disabled="batchImporting || row.importStatus === 'success'"
                  />
                  <span v-else class="text-gray-400">-</span>
                </td>

                <!-- Recommended -->
                <td class="px-2 py-3 text-center">
                  <input
                    v-if="row.parseStatus === 'ready'"
                    v-model="row.recommended"
                    type="checkbox"
                    class="h-4 w-4 rounded border-gray-300 text-amber-500 focus:ring-amber-500 disabled:opacity-40"
                    :disabled="batchImporting || row.importStatus === 'success'"
                  />
                  <span v-else class="text-gray-400">-</span>
                </td>

                <!-- Remove Row -->
                <td class="px-2 py-2.5 text-right">
                  <button
                    type="button"
                    class="rounded p-1 text-gray-400 transition-colors hover:bg-red-50 hover:text-red-600 disabled:opacity-40 dark:hover:bg-red-900/20 dark:hover:text-red-400"
                    :disabled="batchImporting"
                    :title="t('admin.officialSkills.actions.clearFile')"
                    @click="removeBatchRow(row.uid)"
                  >
                    <Icon name="x" size="sm" />
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <template #footer>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="text-xs text-gray-500 dark:text-gray-400">
            <span v-if="batchImporting">
              {{
                t('admin.officialSkills.batch.progressRunning', {
                  current: batchProgress.current,
                  total: batchProgress.total
                })
              }}
            </span>
            <span v-else-if="batchProgress.done">
              {{
                t('admin.officialSkills.batch.progressDone', {
                  success: batchProgress.success,
                  failed: batchProgress.failed
                })
              }}
            </span>
          </div>

          <div class="flex items-center gap-2.5">
            <button
              type="button"
              class="btn btn-secondary"
              :disabled="batchImporting"
              @click="closeBatchModal"
            >
              {{ t('admin.officialSkills.batch.closeButton') }}
            </button>
            <button
              type="button"
              class="btn btn-primary inline-flex items-center gap-1.5"
              :disabled="batchImporting || batchParsingCount > 0 || batchSelectedImportableRows.length === 0"
              @click="handleBatchImportSubmit"
            >
              <span
                v-if="batchImporting"
                class="h-3.5 w-3.5 animate-spin rounded-full border-2 border-white border-t-transparent"
              ></span>
              <span>
                {{
                  batchImporting
                    ? t('admin.officialSkills.batch.importingButton')
                    : t('admin.officialSkills.batch.submitImport', {
                        count: batchSelectedImportableRows.length
                      })
                }}
              </span>
            </button>
          </div>
        </div>
      </template>
    </BaseDialog>

    <!-- Delete Confirmation Dialog -->
    <ConfirmDialog
      :show="deleteConfirmVisible"
      :title="t('admin.officialSkills.confirmDelete.title')"
      :message="deleteConfirmMessage"
      :confirm-text="t('admin.officialSkills.confirmDelete.confirmText')"
      danger
      @confirm="confirmDelete"
      @cancel="cancelDelete"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import {
  adminAPI,
  type CreateOfficialSkillPayload,
  type OfficialSkillDetail,
  type OfficialSkillItem,
  type OfficialSkillParsedPreview,
  type UpdateOfficialSkillPayload
} from '@/api/admin'
import { extractApiErrorMessage } from '@/utils/apiError'

const MAX_PACKAGE_BYTES = 20 * 1024 * 1024
const BATCH_PARSE_CONCURRENCY = 3

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const items = ref<OfficialSkillItem[]>([])
const knownCategories = ref<string[]>([])
const togglingIds = reactive(new Set<number>())
const downloadingIds = reactive(new Set<number>())

const filters = reactive({
  search: '',
  category: '',
  status: '' as '' | 'enabled' | 'disabled'
})

let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null

const hasActiveFilters = computed(
  () => Boolean(filters.search.trim() || filters.category || filters.status)
)

const enabledCount = computed(() => items.value.filter((item) => item.enabled).length)
const recommendedCount = computed(() => items.value.filter((item) => item.recommended).length)

const categoryOptions = computed(() => {
  const set = new Set<string>(knownCategories.value)
  for (const item of items.value) {
    const cat = item.category.trim()
    if (cat) set.add(cat)
  }
  return Array.from(set).sort((a, b) => a.localeCompare(b))
})

const categoryPresets = computed(() => [
  t('admin.officialSkills.categoryPresets.directing'),
  t('admin.officialSkills.categoryPresets.cinematography'),
  t('admin.officialSkills.categoryPresets.artDirection'),
  t('admin.officialSkills.categoryPresets.screenwriting'),
  t('admin.officialSkills.categoryPresets.editing'),
  t('admin.officialSkills.categoryPresets.audio'),
  t('admin.officialSkills.categoryPresets.vfx'),
  t('admin.officialSkills.categoryPresets.general')
])

// Create / Edit Modal state
type ContentMode = 'keep' | 'upload' | 'editor'
const modalVisible = ref(false)
const modalMode = ref<'create' | 'edit'>('create')
const modalLoading = ref(false)
const modalSubmitting = ref(false)
const editingDetail = ref<OfficialSkillDetail | null>(null)
const contentMode = ref<ContentMode>('upload')
const filesExpanded = ref(false)
const dragActive = ref(false)
const selectedFile = ref<File | null>(null)
const fileInputRef = ref<HTMLInputElement | null>(null)
const parsingPackage = ref(false)
const parseError = ref('')
const parsedPreview = ref<OfficialSkillParsedPreview | null>(null)
const parsedFilesExpanded = ref(false)
let singleParseSeq = 0

const form = reactive({
  display_name: '',
  slug: '',
  category: '',
  version: '1.0.0',
  sort_order: 0,
  enabled: true,
  recommended: false,
  description: '',
  changelog: '',
  skill_md: ''
})

// Batch Import Modal state
interface BatchImportRow {
  uid: string
  file: File
  parseStatus: 'parsing' | 'ready' | 'error'
  parseError: string
  importStatus: 'idle' | 'importing' | 'success' | 'skipped' | 'error'
  importError: string
  selected: boolean
  slug: string
  display_name: string
  description: string
  category: string
  version: string
  changelog: string
  recommended: boolean
  sort_order: number
  file_count: number
  package_size: number
  content_sha256: string
  existing_id?: number
  existing_version?: string
}

const batchModalVisible = ref(false)
const batchDragActive = ref(false)
const batchOverwriteExisting = ref(true)
const batchImporting = ref(false)
const batchRows = ref<BatchImportRow[]>([])
const batchFileInputRef = ref<HTMLInputElement | null>(null)
const batchProgress = reactive({
  current: 0,
  total: 0,
  success: 0,
  failed: 0,
  done: false
})
let batchUidCounter = 0

const batchParsingCount = computed(
  () => batchRows.value.filter((row) => row.parseStatus === 'parsing').length
)

const batchCreateCount = computed(
  () => batchRows.value.filter((row) => row.parseStatus === 'ready' && !row.existing_id).length
)

const batchUpdateCount = computed(
  () => batchRows.value.filter((row) => row.parseStatus === 'ready' && Boolean(row.existing_id)).length
)

const batchFailedCount = computed(
  () =>
    batchRows.value.filter((row) => row.parseStatus === 'error' || row.importStatus === 'error')
      .length
)

function isBatchRowSelectable(row: BatchImportRow): boolean {
  if (row.parseStatus !== 'ready' || row.importStatus === 'success') return false
  if (row.existing_id && !batchOverwriteExisting.value) return false
  return true
}

const batchSelectableRows = computed(() =>
  batchRows.value.filter((row) => isBatchRowSelectable(row))
)

const batchSelectedImportableRows = computed(() =>
  batchRows.value.filter((row) => row.selected && isBatchRowSelectable(row))
)

const allImportableSelected = computed(
  () =>
    batchSelectableRows.value.length > 0 &&
    batchSelectableRows.value.every((row) => row.selected)
)

// Delete confirmation state
const deleteConfirmVisible = ref(false)
const deletingItem = ref<OfficialSkillItem | null>(null)

const deleteConfirmMessage = computed(() => {
  const target = deletingItem.value
  if (!target) return ''
  return t('admin.officialSkills.confirmDelete.message', {
    name: target.display_name || target.slug,
    slug: target.slug,
    version: target.version
  })
})

function formatBytes(bytes: number | undefined): string {
  const value = Number(bytes ?? 0)
  if (!Number.isFinite(value) || value <= 0) return '0 B'
  if (value < 1024) return `${value} B`
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`
  return `${(value / (1024 * 1024)).toFixed(2)} MB`
}

function formatDateTime(raw: string | undefined): string {
  if (!raw) return '-'
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return raw
  return d.toLocaleString()
}

function shortSha(sha: string | undefined): string {
  const normalized = (sha ?? '').trim()
  if (normalized.length <= 12) return normalized
  return normalized.slice(0, 12)
}

async function copySha(sha: string) {
  try {
    await navigator.clipboard.writeText(sha)
    appStore.showSuccess(t('admin.officialSkills.messages.shaCopied'))
  } catch {
    appStore.showError(t('admin.officialSkills.messages.copyFailed'))
  }
}

async function loadSkills() {
  loading.value = true
  try {
    const enabledFilter =
      filters.status === 'enabled' ? true : filters.status === 'disabled' ? false : undefined
    const res = await adminAPI.officialSkills.list({
      search: filters.search.trim() || undefined,
      category: filters.category || undefined,
      enabled: enabledFilter
    })
    items.value = res.items
    const mergedCategories = new Set(knownCategories.value)
    for (const item of res.items) {
      if (item.category.trim()) mergedCategories.add(item.category.trim())
    }
    knownCategories.value = Array.from(mergedCategories)
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.officialSkills.messages.loadFailed')))
  } finally {
    loading.value = false
  }
}

function handleSearchInput() {
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer)
  }
  searchDebounceTimer = setTimeout(() => {
    searchDebounceTimer = null
    loadSkills()
  }, 300)
}

function resetFilters() {
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer)
    searchDebounceTimer = null
  }
  filters.search = ''
  filters.category = ''
  filters.status = ''
  loadSkills()
}

function resetForm() {
  singleParseSeq += 1
  form.display_name = ''
  form.slug = ''
  form.category = ''
  form.version = '1.0.0'
  form.sort_order = 0
  form.enabled = true
  form.recommended = false
  form.description = ''
  form.changelog = ''
  form.skill_md = ''
  selectedFile.value = null
  dragActive.value = false
  filesExpanded.value = false
  parsingPackage.value = false
  parseError.value = ''
  parsedPreview.value = null
  parsedFilesExpanded.value = false
  if (fileInputRef.value) {
    fileInputRef.value.value = ''
  }
}

function openCreateModal() {
  modalMode.value = 'create'
  editingDetail.value = null
  resetForm()
  contentMode.value = 'upload'
  modalLoading.value = false
  modalVisible.value = true
}

async function openEditModal(item: OfficialSkillItem) {
  modalMode.value = 'edit'
  editingDetail.value = null
  resetForm()
  contentMode.value = 'keep'
  modalLoading.value = true
  modalVisible.value = true
  try {
    const detail = await adminAPI.officialSkills.getById(item.id)
    editingDetail.value = detail
    form.display_name = detail.display_name
    form.slug = detail.slug
    form.category = detail.category
    form.version = detail.version || '1.0.0'
    form.sort_order = detail.sort_order
    form.enabled = detail.enabled
    form.recommended = detail.recommended
    form.description = detail.description
    form.changelog = detail.changelog
    form.skill_md = detail.skill_md
  } catch (error) {
    appStore.showError(
      extractApiErrorMessage(error, t('admin.officialSkills.messages.detailLoadFailed'))
    )
    modalVisible.value = false
  } finally {
    modalLoading.value = false
  }
}

async function switchCreateToUpdateExisting() {
  const preview = parsedPreview.value
  if (!preview?.existing_id) return
  const keptFile = selectedFile.value
  const keptPreview = preview
  modalLoading.value = true
  try {
    const detail = await adminAPI.officialSkills.getById(preview.existing_id)
    modalMode.value = 'edit'
    editingDetail.value = detail
    contentMode.value = 'upload'
    selectedFile.value = keptFile
    parsedPreview.value = keptPreview

    // 优先采用新包解析值，未在包内填写的元数据保留线上已有值
    form.slug = detail.slug
    form.display_name = keptPreview.display_name || detail.display_name
    form.description = keptPreview.description || detail.description
    form.category = keptPreview.category || detail.category
    form.version = keptPreview.version || detail.version || '1.0.0'
    form.changelog = keptPreview.changelog || detail.changelog
    form.enabled = detail.enabled
    form.recommended = keptPreview.recommended || detail.recommended
    form.sort_order = keptPreview.sort_order !== 0 ? keptPreview.sort_order : detail.sort_order
    form.skill_md = keptPreview.skill_md || detail.skill_md

    appStore.showSuccess(
      t('admin.officialSkills.messages.switchedToUpdate', { slug: detail.slug })
    )
  } catch (error) {
    appStore.showError(
      extractApiErrorMessage(error, t('admin.officialSkills.messages.detailLoadFailed'))
    )
  } finally {
    modalLoading.value = false
  }
}

function closeModal() {
  if (modalSubmitting.value) return
  singleParseSeq += 1
  modalVisible.value = false
}

function bumpPatchVersion() {
  const current = form.version.trim()
  const match = current.match(/^(\d+)\.(\d+)\.(\d+)(.*)$/)
  if (match) {
    const patch = Number(match[3]) + 1
    form.version = `${match[1]}.${match[2]}.${patch}${match[4]}`
    return
  }
  const twoPart = current.match(/^(\d+)\.(\d+)$/)
  if (twoPart) {
    form.version = `${twoPart[1]}.${twoPart[2]}.1`
    return
  }
  form.version = '1.0.1'
}

function triggerFilePicker() {
  fileInputRef.value?.click()
}

function validatePackageFile(file: File): string | null {
  const lowerName = file.name.toLowerCase()
  if (!lowerName.endsWith('.zip') && !lowerName.endsWith('.md')) {
    return t('admin.officialSkills.messages.fileTypeInvalid')
  }
  if (file.size > MAX_PACKAGE_BYTES) {
    return t('admin.officialSkills.messages.fileTooLarge')
  }
  return null
}

async function parseSingleSelectedFile(file: File) {
  const seq = ++singleParseSeq
  parsingPackage.value = true
  parseError.value = ''
  parsedPreview.value = null
  parsedFilesExpanded.value = false
  try {
    const preview = await adminAPI.officialSkills.parsePackage(file)
    if (seq !== singleParseSeq) return
    parsedPreview.value = preview
    form.skill_md = preview.skill_md

    if (modalMode.value === 'create') {
      form.display_name = preview.display_name || preview.slug
      form.slug = preview.slug
      form.description = preview.description
      form.category = preview.category
      form.version = preview.version || '1.0.0'
      form.changelog = preview.changelog
      form.recommended = preview.recommended
      form.sort_order = preview.sort_order
      appStore.showSuccess(t('admin.officialSkills.messages.parseSuccessFilled'))
    } else if (editingDetail.value) {
      if (preview.version && preview.version !== editingDetail.value.version) {
        form.version = preview.version
      }
      if (preview.changelog && (!form.changelog || form.changelog === editingDetail.value.changelog)) {
        form.changelog = preview.changelog
      }
    }
  } catch (error) {
    if (seq !== singleParseSeq) return
    parseError.value = extractApiErrorMessage(error, t('admin.officialSkills.messages.saveFailed'))
  } finally {
    if (seq === singleParseSeq) {
      parsingPackage.value = false
    }
  }
}

function validateAndAssignFile(file: File | null | undefined) {
  if (!file) return
  const validationErr = validatePackageFile(file)
  if (validationErr) {
    appStore.showError(validationErr)
    return
  }
  selectedFile.value = file
  void parseSingleSelectedFile(file)
}

function handleFileSelect(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  validateAndAssignFile(file)
}

function handleFileDrop(event: DragEvent) {
  dragActive.value = false
  const file = event.dataTransfer?.files?.[0]
  validateAndAssignFile(file)
}

function clearSelectedFile() {
  singleParseSeq += 1
  selectedFile.value = null
  parsingPackage.value = false
  parseError.value = ''
  parsedPreview.value = null
  parsedFilesExpanded.value = false
  if (fileInputRef.value) {
    fileInputRef.value.value = ''
  }
}

function insertSkillTemplate() {
  const slug = form.slug.trim() || 'my-official-skill'
  const desc =
    form.description.trim() || 'Describe clearly when agents should invoke this official skill.'
  const title = form.display_name.trim() || slug
  form.skill_md = [
    '---',
    `name: ${slug}`,
    `description: ${desc}`,
    '---',
    '',
    `# ${title}`,
    '',
    '## Instructions',
    '1. Review the current project context before taking action.',
    '2. Follow the workflow steps and verify output quality.',
    ''
  ].join('\n')
}

async function handleSubmit() {
  if (modalSubmitting.value || parsingPackage.value) return
  const version = form.version.trim()
  if (!version) {
    appStore.showError(t('admin.officialSkills.messages.versionRequired'))
    return
  }

  if (contentMode.value === 'upload' && !selectedFile.value) {
    appStore.showError(t('admin.officialSkills.messages.fileRequired'))
    return
  }
  if (contentMode.value === 'editor' && !form.skill_md.trim()) {
    appStore.showError(t('admin.officialSkills.messages.skillMdRequired'))
    return
  }

  modalSubmitting.value = true
  try {
    if (modalMode.value === 'create') {
      const payload: CreateOfficialSkillPayload = {
        slug: form.slug.trim() || undefined,
        display_name: form.display_name.trim() || undefined,
        description: form.description.trim() || undefined,
        category: form.category.trim(),
        version,
        changelog: form.changelog,
        enabled: form.enabled,
        recommended: form.recommended,
        sort_order: Number.isFinite(form.sort_order) ? Math.trunc(form.sort_order) : 0
      }
      if (contentMode.value === 'upload' && selectedFile.value) {
        payload.file = selectedFile.value
      } else {
        payload.skill_md = form.skill_md
      }
      await adminAPI.officialSkills.create(payload)
      appStore.showSuccess(t('admin.officialSkills.messages.createSuccess'))
    } else if (editingDetail.value) {
      const payload: UpdateOfficialSkillPayload = {
        slug: form.slug.trim() || editingDetail.value.slug,
        display_name: form.display_name.trim(),
        description: form.description.trim(),
        category: form.category.trim(),
        version,
        changelog: form.changelog,
        enabled: form.enabled,
        recommended: form.recommended,
        sort_order: Number.isFinite(form.sort_order) ? Math.trunc(form.sort_order) : 0
      }
      if (contentMode.value === 'upload' && selectedFile.value) {
        payload.file = selectedFile.value
      } else if (contentMode.value === 'editor') {
        payload.skill_md = form.skill_md
      }
      await adminAPI.officialSkills.update(editingDetail.value.id, payload)
      appStore.showSuccess(t('admin.officialSkills.messages.updateSuccess'))
    }

    modalVisible.value = false
    await loadSkills()
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('admin.officialSkills.messages.saveFailed')))
  } finally {
    modalSubmitting.value = false
  }
}

// ==================== Batch Import Handlers ====================

function resetBatchProgress() {
  batchProgress.current = 0
  batchProgress.total = 0
  batchProgress.success = 0
  batchProgress.failed = 0
  batchProgress.done = false
}

function openBatchModal() {
  batchRows.value = []
  batchOverwriteExisting.value = true
  batchDragActive.value = false
  resetBatchProgress()
  if (batchFileInputRef.value) {
    batchFileInputRef.value.value = ''
  }
  batchModalVisible.value = true
}

function closeBatchModal() {
  if (batchImporting.value) return
  batchModalVisible.value = false
}

function triggerBatchFilePicker() {
  batchFileInputRef.value?.click()
}

function handleBatchFileSelect(event: Event) {
  const input = event.target as HTMLInputElement
  const files = input.files ? Array.from(input.files) : []
  if (files.length > 0) {
    void enqueueBatchFiles(files)
  }
  input.value = ''
}

function handleBatchDrop(event: DragEvent) {
  batchDragActive.value = false
  const files = event.dataTransfer?.files ? Array.from(event.dataTransfer.files) : []
  if (files.length > 0) {
    void enqueueBatchFiles(files)
  }
}

async function enqueueBatchFiles(files: File[]) {
  resetBatchProgress()
  const newRows: BatchImportRow[] = []

  for (const file of files) {
    const uid = `batch-${++batchUidCounter}`
    const validationErr = validatePackageFile(file)
    if (validationErr) {
      newRows.push({
        uid,
        file,
        parseStatus: 'error',
        parseError: validationErr,
        importStatus: 'idle',
        importError: '',
        selected: false,
        slug: '',
        display_name: '',
        description: '',
        category: '',
        version: '1.0.0',
        changelog: '',
        recommended: false,
        sort_order: 0,
        file_count: 0,
        package_size: file.size,
        content_sha256: ''
      })
      continue
    }

    newRows.push({
      uid,
      file,
      parseStatus: 'parsing',
      parseError: '',
      importStatus: 'idle',
      importError: '',
      selected: false,
      slug: '',
      display_name: '',
      description: '',
      category: '',
      version: '1.0.0',
      changelog: '',
      recommended: false,
      sort_order: 0,
      file_count: 0,
      package_size: file.size,
      content_sha256: ''
    })
  }

  batchRows.value = [...batchRows.value, ...newRows]

  const parseQueue = newRows.filter((row) => row.parseStatus === 'parsing')
  let cursor = 0
  const runWorker = async () => {
    while (cursor < parseQueue.length) {
      const target = parseQueue[cursor++]
      try {
        const preview = await adminAPI.officialSkills.parsePackage(target.file)
        const liveRow = batchRows.value.find((item) => item.uid === target.uid)
        if (!liveRow) continue
        liveRow.parseStatus = 'ready'
        liveRow.parseError = ''
        liveRow.slug = preview.slug
        liveRow.display_name = preview.display_name || preview.slug
        liveRow.description = preview.description
        liveRow.category = preview.category
        liveRow.version = preview.version || '1.0.0'
        liveRow.changelog = preview.changelog
        liveRow.recommended = preview.recommended
        liveRow.sort_order = preview.sort_order
        liveRow.file_count = preview.file_count
        liveRow.package_size = preview.package_size
        liveRow.content_sha256 = preview.content_sha256
        liveRow.existing_id = preview.existing_id
        liveRow.existing_version = preview.existing_version
        liveRow.selected = !preview.existing_id || batchOverwriteExisting.value
      } catch (error) {
        const liveRow = batchRows.value.find((item) => item.uid === target.uid)
        if (!liveRow) continue
        liveRow.parseStatus = 'error'
        liveRow.parseError = extractApiErrorMessage(
          error,
          t('admin.officialSkills.messages.saveFailed')
        )
        liveRow.selected = false
      }
    }
  }

  const workerCount = Math.min(BATCH_PARSE_CONCURRENCY, parseQueue.length)
  await Promise.all(Array.from({ length: workerCount }, () => runWorker()))
}

function handleBatchOverwriteToggle(enabled: boolean) {
  batchOverwriteExisting.value = enabled
  for (const row of batchRows.value) {
    if (row.parseStatus !== 'ready' || row.importStatus === 'success') continue
    if (row.existing_id) {
      row.selected = enabled
    }
  }
}

function toggleBatchSelectAll() {
  const nextVal = !allImportableSelected.value
  for (const row of batchSelectableRows.value) {
    row.selected = nextVal
  }
}

function removeBatchRow(uid: string) {
  if (batchImporting.value) return
  batchRows.value = batchRows.value.filter((row) => row.uid !== uid)
}

function clearBatchRows() {
  if (batchImporting.value) return
  batchRows.value = []
  resetBatchProgress()
}

async function handleBatchImportSubmit() {
  if (batchImporting.value || batchParsingCount.value > 0) return
  const targets = batchSelectedImportableRows.value
  if (targets.length === 0) return

  batchImporting.value = true
  batchProgress.current = 0
  batchProgress.total = targets.length
  batchProgress.success = 0
  batchProgress.failed = 0
  batchProgress.done = false

  for (const row of batchRows.value) {
    if (row.parseStatus === 'ready' && row.existing_id && !batchOverwriteExisting.value && row.importStatus === 'idle') {
      row.importStatus = 'skipped'
    }
  }

  try {
    for (const row of targets) {
      batchProgress.current += 1
      row.importStatus = 'importing'
      row.importError = ''
      try {
        const version = row.version.trim() || '1.0.0'
        if (row.existing_id && batchOverwriteExisting.value) {
          await adminAPI.officialSkills.update(row.existing_id, {
            slug: row.slug,
            display_name: row.display_name.trim() || row.slug,
            description: row.description.trim(),
            category: row.category.trim(),
            version,
            changelog: row.changelog,
            recommended: row.recommended,
            sort_order: Number.isFinite(row.sort_order) ? Math.trunc(row.sort_order) : 0,
            file: row.file
          })
        } else {
          await adminAPI.officialSkills.create({
            slug: row.slug || undefined,
            display_name: row.display_name.trim() || undefined,
            description: row.description.trim() || undefined,
            category: row.category.trim(),
            version,
            changelog: row.changelog,
            enabled: true,
            recommended: row.recommended,
            sort_order: Number.isFinite(row.sort_order) ? Math.trunc(row.sort_order) : 0,
            file: row.file
          })
        }
        row.importStatus = 'success'
        row.selected = false
        batchProgress.success += 1
      } catch (error) {
        row.importStatus = 'error'
        row.importError = extractApiErrorMessage(
          error,
          t('admin.officialSkills.messages.saveFailed')
        )
        batchProgress.failed += 1
      }
    }

    batchProgress.done = true
    await loadSkills()

    if (batchProgress.failed === 0) {
      appStore.showSuccess(
        t('admin.officialSkills.messages.batchImportAllSuccess', {
          count: batchProgress.success
        })
      )
    } else {
      appStore.showError(
        t('admin.officialSkills.messages.batchImportPartial', {
          success: batchProgress.success,
          failed: batchProgress.failed
        })
      )
    }
  } finally {
    batchImporting.value = false
  }
}

async function handleToggleEnabled(item: OfficialSkillItem, enabled: boolean) {
  if (togglingIds.has(item.id)) return
  togglingIds.add(item.id)
  try {
    const updated = await adminAPI.officialSkills.setEnabled(item.id, enabled)
    item.enabled = updated.enabled
    item.updated_at = updated.updated_at || item.updated_at
    appStore.showSuccess(
      updated.enabled
        ? t('admin.officialSkills.messages.enabledSuccess')
        : t('admin.officialSkills.messages.disabledSuccess')
    )
    if (filters.status) {
      await loadSkills()
    }
  } catch (error) {
    appStore.showError(
      extractApiErrorMessage(error, t('admin.officialSkills.messages.toggleFailed'))
    )
  } finally {
    togglingIds.delete(item.id)
  }
}

async function handleDownload(item: OfficialSkillItem) {
  if (downloadingIds.has(item.id)) return
  downloadingIds.add(item.id)
  try {
    const { blob, filename } = await adminAPI.officialSkills.download(item.id)
    const objectUrl = URL.createObjectURL(blob)
    try {
      const link = document.createElement('a')
      link.href = objectUrl
      link.download = filename || `${item.slug}-${item.version}.zip`
      document.body.appendChild(link)
      link.click()
      document.body.removeChild(link)
    } finally {
      URL.revokeObjectURL(objectUrl)
    }
    appStore.showSuccess(t('admin.officialSkills.messages.downloadSuccess'))
  } catch (error) {
    appStore.showError(
      extractApiErrorMessage(error, t('admin.officialSkills.messages.downloadFailed'))
    )
  } finally {
    downloadingIds.delete(item.id)
  }
}

function requestDelete(item: OfficialSkillItem) {
  deletingItem.value = item
  deleteConfirmVisible.value = true
}

function cancelDelete() {
  deleteConfirmVisible.value = false
  deletingItem.value = null
}

async function confirmDelete() {
  const target = deletingItem.value
  deleteConfirmVisible.value = false
  deletingItem.value = null
  if (!target) return
  try {
    await adminAPI.officialSkills.remove(target.id)
    appStore.showSuccess(t('admin.officialSkills.messages.deleteSuccess'))
    await loadSkills()
  } catch (error) {
    appStore.showError(
      extractApiErrorMessage(error, t('admin.officialSkills.messages.deleteFailed'))
    )
  }
}

onMounted(() => {
  loadSkills()
})

onUnmounted(() => {
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer)
    searchDebounceTimer = null
  }
})
</script>
