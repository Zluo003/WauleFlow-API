<template>
  <AppLayout>
    <div class="mx-auto max-w-7xl space-y-6">
      <!-- Header & Tab Switch -->
      <div class="card p-6">
        <div class="flex flex-wrap items-start justify-between gap-4">
          <div class="space-y-1.5">
            <div class="flex flex-wrap items-center gap-2.5">
              <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
                客户端下载与升级服务
              </h2>
              <span
                v-if="overview?.oss_enabled"
                class="inline-flex items-center gap-1.5 rounded-full bg-emerald-100 px-2.5 py-0.5 text-xs font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
              >
                <span class="h-1.5 w-1.5 rounded-full bg-emerald-500"></span>
                独立 OSS 已启用 · {{ overview.oss_bucket }}
              </span>
              <span
                v-else
                class="inline-flex items-center gap-1.5 rounded-full bg-amber-100 px-2.5 py-0.5 text-xs font-medium text-amber-800 dark:bg-amber-900/30 dark:text-amber-300"
              >
                <span class="h-1.5 w-1.5 rounded-full bg-amber-500"></span>
                尚未启用客户端专用 OSS
              </span>
            </div>
            <p class="text-sm text-gray-500 dark:text-gray-400">
              统一托管 <strong class="font-medium text-gray-700 dark:text-gray-200">macOS（Apple Silicon）</strong>
              与 <strong class="font-medium text-gray-700 dark:text-gray-200">Windows（x64）</strong>
              安装包与应用内自动升级产物；所有文件独立存放于客户端专用 OSS Bucket，绝不复用素材加速存储。
            </p>
          </div>

          <div class="flex flex-wrap items-center gap-2.5">
            <a
              :href="downloadPageUrl"
              target="_blank"
              rel="noopener noreferrer"
              class="btn btn-secondary text-sm"
            >
              打开下载页 ↗
            </a>
            <button
              type="button"
              class="btn btn-secondary text-sm"
              :disabled="loading"
              @click="loadAll"
            >
              刷新
            </button>
          </div>
        </div>

        <!-- Public URLs Quick Copy -->
        <div class="mt-4 grid grid-cols-1 gap-3 md:grid-cols-2">
          <div class="flex items-center justify-between gap-2 rounded-lg border border-gray-200 bg-gray-50 px-3 py-2 text-xs dark:border-dark-700 dark:bg-dark-800/60">
            <div class="min-w-0">
              <div class="text-[11px] text-gray-500 dark:text-gray-400">公开下载页地址</div>
              <div class="truncate font-mono text-gray-800 dark:text-gray-200">{{ downloadPageUrl }}</div>
            </div>
            <button
              type="button"
              class="shrink-0 rounded-md border border-gray-200 bg-white px-2.5 py-1 text-xs font-medium text-gray-700 hover:bg-gray-100 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600"
              @click="copyText(downloadPageUrl, '下载页地址已复制')"
            >
              复制
            </button>
          </div>
          <div class="flex items-center justify-between gap-2 rounded-lg border border-gray-200 bg-gray-50 px-3 py-2 text-xs dark:border-dark-700 dark:bg-dark-800/60">
            <div class="min-w-0">
              <div class="text-[11px] text-gray-500 dark:text-gray-400">客户端自动升级源地址（Update Base URL）</div>
              <div class="truncate font-mono text-gray-800 dark:text-gray-200">{{ updateFeedUrl }}</div>
            </div>
            <button
              type="button"
              class="shrink-0 rounded-md border border-gray-200 bg-white px-2.5 py-1 text-xs font-medium text-gray-700 hover:bg-gray-100 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600"
              @click="copyText(updateFeedUrl, '升级源地址已复制')"
            >
              复制
            </button>
          </div>
        </div>

        <!-- Tabs -->
        <div class="mt-5 border-t border-gray-100 pt-4 dark:border-dark-700">
          <div class="inline-flex rounded-xl bg-gray-100 p-1 dark:bg-dark-700">
            <button
              type="button"
              :class="[
                'rounded-lg px-4 py-2 text-sm font-medium transition-all',
                activeTab === 'releases'
                  ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-800 dark:text-white'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'
              ]"
              @click="activeTab = 'releases'"
            >
              版本发布与分发管理
            </button>
            <button
              type="button"
              :class="[
                'rounded-lg px-4 py-2 text-sm font-medium transition-all',
                activeTab === 'oss'
                  ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-800 dark:text-white'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'
              ]"
              @click="activeTab = 'oss'"
            >
              客户端专用 OSS 存储配置
            </button>
          </div>
        </div>
      </div>

      <div v-if="loading" class="flex items-center justify-center py-20">
        <div class="h-8 w-8 animate-spin rounded-full border-b-2 border-primary-600"></div>
      </div>

      <!-- ==================== Tab 1: 版本发布与分发管理 ==================== -->
      <template v-else-if="activeTab === 'releases'">
        <!-- OSS Not Ready Notice -->
        <div
          v-if="!overview?.oss_enabled"
          class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-200 bg-amber-50 px-5 py-4 text-sm text-amber-900 dark:border-amber-800/60 dark:bg-amber-900/20 dark:text-amber-200"
        >
          <div>
            请先在「客户端专用 OSS 存储配置」中配置并启用独立的阿里云 OSS Bucket，之后即可上传安装包和升级包。
          </div>
          <button
            type="button"
            class="rounded-lg bg-amber-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-amber-700"
            @click="activeTab = 'oss'"
          >
            前往配置专用 OSS
          </button>
        </div>

        <!-- Two Target Status Cards -->
        <div class="grid grid-cols-1 gap-6 lg:grid-cols-2">
          <div
            v-for="targetMeta in targetMetaList"
            :key="targetMeta.target"
            class="card flex flex-col justify-between p-6"
          >
            <div>
              <div class="flex flex-wrap items-start justify-between gap-3">
                <div>
                  <div class="flex items-center gap-2">
                    <h3 class="text-base font-semibold text-gray-900 dark:text-white">
                      {{ targetMeta.label }}
                    </h3>
                    <span class="rounded bg-gray-100 px-2 py-0.5 font-mono text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                      {{ targetMeta.target }}
                    </span>
                  </div>
                  <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                    {{ targetMeta.subtitle }}
                  </p>
                </div>

                <span
                  v-if="getActiveRelease(targetMeta.target)"
                  class="inline-flex items-center rounded-full bg-emerald-100 px-2.5 py-0.5 font-mono text-xs font-semibold text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
                >
                  v{{ getActiveRelease(targetMeta.target)?.version }}
                </span>
                <span
                  v-else
                  class="inline-flex items-center rounded-full bg-gray-100 px-2.5 py-0.5 text-xs font-medium text-gray-500 dark:bg-dark-700 dark:text-gray-400"
                >
                  尚未发布
                </span>
              </div>

              <!-- Active release detail -->
              <div
                v-if="getActiveRelease(targetMeta.target)"
                class="mt-4 space-y-2 rounded-lg border border-gray-100 bg-gray-50/70 p-3.5 text-xs dark:border-dark-700 dark:bg-dark-800/50"
              >
                <div class="flex items-center justify-between gap-2">
                  <span class="text-gray-500 dark:text-gray-400">完整安装包</span>
                  <span class="truncate font-mono text-gray-800 dark:text-gray-200">
                    <template v-if="getActiveRelease(targetMeta.target)?.installer">
                      {{ getActiveRelease(targetMeta.target)?.installer?.filename }}
                      ({{ formatBytes(getActiveRelease(targetMeta.target)?.installer?.size_bytes) }})
                    </template>
                    <template v-else>未上传</template>
                  </span>
                </div>
                <div class="flex items-center justify-between gap-2">
                  <span class="text-gray-500 dark:text-gray-400">应用内热升级</span>
                  <span class="truncate font-mono text-gray-800 dark:text-gray-200">
                    <template v-if="getActiveRelease(targetMeta.target)?.updater">
                      {{ getActiveRelease(targetMeta.target)?.updater?.archive.filename }}
                      ({{ formatBytes(getActiveRelease(targetMeta.target)?.updater?.archive.size_bytes) }})
                    </template>
                    <template v-else>未配置</template>
                  </span>
                </div>
                <div class="flex items-center justify-between gap-2">
                  <span class="text-gray-500 dark:text-gray-400">发布时间</span>
                  <span class="text-gray-700 dark:text-gray-300">
                    {{ formatDateTime(getActiveRelease(targetMeta.target)?.published_at) }}
                  </span>
                </div>
              </div>
              <div
                v-else
                class="mt-4 rounded-lg border border-dashed border-gray-200 p-4 text-center text-xs text-gray-400 dark:border-dark-700 dark:text-gray-500"
              >
                暂无对外生效版本，请在下方上传安装包或升级包并发布。
              </div>
            </div>

            <!-- Toggles & Quick Actions -->
            <div class="mt-5 flex flex-wrap items-center justify-between gap-4 border-t border-gray-100 pt-4 dark:border-dark-700">
              <div class="flex flex-wrap items-center gap-4 text-xs">
                <label class="inline-flex items-center gap-2 text-gray-700 dark:text-gray-300">
                  <Toggle
                    :model-value="Boolean(getTargetCatalog(targetMeta.target)?.download_enabled)"
                    :disabled="togglingTarget === targetMeta.target"
                    @update:model-value="(val) => handleToggleTarget(targetMeta.target, Boolean(val), Boolean(getTargetCatalog(targetMeta.target)?.update_enabled))"
                  />
                  <span>公开下载</span>
                </label>
                <label class="inline-flex items-center gap-2 text-gray-700 dark:text-gray-300">
                  <Toggle
                    :model-value="Boolean(getTargetCatalog(targetMeta.target)?.update_enabled)"
                    :disabled="togglingTarget === targetMeta.target"
                    @update:model-value="(val) => handleToggleTarget(targetMeta.target, Boolean(getTargetCatalog(targetMeta.target)?.download_enabled), Boolean(val))"
                  />
                  <span>自动升级</span>
                </label>
              </div>

              <div class="flex items-center gap-2">
                <a
                  v-if="getActiveRelease(targetMeta.target)?.installer && overview?.oss_enabled && getTargetCatalog(targetMeta.target)?.download_enabled"
                  :href="`/api/v1/client-releases/download/${targetMeta.target}`"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="rounded-lg border border-gray-200 px-3 py-1.5 text-xs font-medium text-gray-700 hover:bg-gray-50 dark:border-dark-600 dark:text-gray-200 dark:hover:bg-dark-700"
                >
                  测试下载
                </a>
                <button
                  type="button"
                  class="rounded-lg bg-primary-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-primary-700"
                  @click="selectTargetForPublish(targetMeta.target)"
                >
                  发布该平台版本
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- Publish New Release Card -->
        <div ref="publishCardRef" class="card p-6">
          <div class="flex flex-wrap items-start justify-between gap-4 border-b border-gray-100 pb-4 dark:border-dark-700">
            <div>
              <h3 class="text-base font-semibold text-gray-900 dark:text-white">
                上传安装包 / 升级包并发布新版本
              </h3>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                支持一键导入构建目录下的全部文件（自动解析 <code class="rounded bg-gray-100 px-1 dark:bg-dark-700">*-update.json</code> 与 <code class="rounded bg-gray-100 px-1 dark:bg-dark-700">*-checksum.json</code>）。优先浏览器单文件直传独立 OSS（不分片、不依赖 ETag），若 Bucket 未配 CORS 或网络受阻将自动降级为网关 4MB 分片中继。
              </p>
            </div>
            <button
              type="button"
              class="btn btn-secondary text-xs"
              :disabled="publishing"
              @click="resetPublishForm"
            >
              清空表单
            </button>
          </div>

          <!-- Quick Multi-file Drop / Picker -->
          <div
            class="mt-5 rounded-xl border-2 border-dashed p-5 text-center transition-colors"
            :class="
              draggingBundle
                ? 'border-primary-500 bg-primary-50/50 dark:bg-primary-900/10'
                : 'border-gray-200 bg-gray-50/60 dark:border-dark-600 dark:bg-dark-800/40'
            "
            @dragover.prevent="draggingBundle = true"
            @dragleave.prevent="draggingBundle = false"
            @drop.prevent="handleBundleDrop"
          >
            <p class="text-sm font-medium text-gray-700 dark:text-gray-200">
              拖拽或一键选择构建产物文件（支持同时选 .dmg / .pkg / .exe、.tar.zst、*-update.json、*-checksum.json、*.patch）
            </p>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              页面将自动按文件类型归类，并读取 update.json 填充目标平台、版本号与构建 Hash
            </p>
            <label class="mt-3 inline-flex cursor-pointer items-center gap-2 rounded-lg bg-white px-4 py-2 text-xs font-medium text-gray-700 shadow-sm ring-1 ring-gray-200 hover:bg-gray-50 dark:bg-dark-700 dark:text-gray-200 dark:ring-dark-600 dark:hover:bg-dark-600">
              <span>批量选择构建产物文件</span>
              <input
                type="file"
                multiple
                class="hidden"
                :disabled="publishing"
                @change="handleBundleInputChange"
              />
            </label>
          </div>

          <!-- Form Fields -->
          <div class="mt-6 grid grid-cols-1 gap-5 md:grid-cols-3">
            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                目标平台
              </label>
              <select
                v-model="publishForm.target"
                class="input text-sm"
                :disabled="publishing"
                @change="clearUploadedCache"
              >
                <option value="macos-arm64">macOS Apple Silicon (macos-arm64)</option>
                <option value="win-x64">Windows x64 (win-x64)</option>
              </select>
            </div>

            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                版本号（X.Y.Z）
              </label>
              <input
                v-model="publishForm.version"
                type="text"
                class="input font-mono text-sm"
                placeholder="例如：0.16.48"
                :disabled="publishing"
                @input="clearUploadedCache"
              />
            </div>

            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                构建 Hash（升级包必填）
              </label>
              <input
                v-model="publishForm.hash"
                type="text"
                class="input font-mono text-sm"
                placeholder="选择 *-update.json 自动填入"
                :disabled="publishing"
              />
            </div>
          </div>

          <!-- Artifact Slots -->
          <div class="mt-6 grid grid-cols-1 gap-5 lg:grid-cols-2">
            <!-- Installer Slot -->
            <div class="rounded-xl border border-gray-200 p-4 dark:border-dark-700">
              <div class="flex items-center justify-between gap-2">
                <div>
                  <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
                    1. 完整安装包（供下载页下载）
                  </h4>
                  <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                    {{
                      publishForm.target === 'macos-arm64'
                        ? '支持 .dmg 或公证 .pkg（Apple Silicon）'
                        : '支持 .exe 安装程序（Windows x64）'
                    }}
                  </p>
                </div>
                <label class="cursor-pointer rounded-lg border border-gray-200 px-3 py-1.5 text-xs font-medium text-gray-700 hover:bg-gray-50 dark:border-dark-600 dark:text-gray-200 dark:hover:bg-dark-700">
                  选择文件
                  <input
                    type="file"
                    class="hidden"
                    :accept="publishForm.target === 'macos-arm64' ? '.dmg,.pkg' : '.exe'"
                    :disabled="publishing"
                    @change="handleInstallerFileChange"
                  />
                </label>
              </div>

              <div v-if="installerFile" class="mt-3 rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800/60">
                <div class="flex items-center justify-between gap-2">
                  <span class="truncate font-mono font-medium text-gray-800 dark:text-gray-100">
                    {{ installerFile.name }}
                  </span>
                  <button
                    type="button"
                    class="text-red-500 hover:underline"
                    :disabled="publishing"
                    @click="removeInstallerFile"
                  >
                    移除
                  </button>
                </div>
                <div class="mt-1 flex items-center justify-between text-gray-500 dark:text-gray-400">
                  <span>大小：{{ formatBytes(installerFile.size) }}</span>
                  <span v-if="uploadedInstaller" class="font-medium text-emerald-600 dark:text-emerald-400">
                    已落盘 OSS ({{ uploadedInstaller.transport === 'relay' ? '网关中继' : '直传' }})
                  </span>
                </div>
              </div>
              <div v-else class="mt-3 text-xs text-gray-400 dark:text-gray-500">
                暂未选择安装包（若仅发布热升级包可留空）
              </div>
            </div>

            <!-- Updater Archive & Metadata Slot -->
            <div class="rounded-xl border border-gray-200 p-4 dark:border-dark-700">
              <div class="flex items-center justify-between gap-2">
                <div>
                  <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
                    2. 应用内自动升级产物（.tar.zst）
                  </h4>
                  <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                    {{
                      publishForm.target === 'macos-arm64'
                        ? '需 stable-macos-arm64-*.tar.zst + stable-macos-arm64-checksum.json'
                        : '需 stable-win-x64-*.tar.zst（可附带 *.patch 增量补丁）'
                    }}
                  </p>
                </div>
                <label class="cursor-pointer rounded-lg border border-gray-200 px-3 py-1.5 text-xs font-medium text-gray-700 hover:bg-gray-50 dark:border-dark-600 dark:text-gray-200 dark:hover:bg-dark-700">
                  选择归档
                  <input
                    type="file"
                    class="hidden"
                    accept=".zst"
                    :disabled="publishing"
                    @change="handleArchiveFileChange"
                  />
                </label>
              </div>

              <div v-if="archiveFile" class="mt-3 rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800/60">
                <div class="flex items-center justify-between gap-2">
                  <span class="truncate font-mono font-medium text-gray-800 dark:text-gray-100">
                    {{ archiveFile.name }}
                  </span>
                  <button
                    type="button"
                    class="text-red-500 hover:underline"
                    :disabled="publishing"
                    @click="removeArchiveFile"
                  >
                    移除
                  </button>
                </div>
                <div class="mt-1 flex items-center justify-between text-gray-500 dark:text-gray-400">
                  <span>大小：{{ formatBytes(archiveFile.size) }}</span>
                  <span v-if="uploadedArchive" class="font-medium text-emerald-600 dark:text-emerald-400">
                    已落盘 OSS ({{ uploadedArchive.transport === 'relay' ? '网关中继' : '直传' }})
                  </span>
                </div>
              </div>
              <div v-else class="mt-3 text-xs text-gray-400 dark:text-gray-500">
                暂未选择升级归档（若仅发布首次下载安装包可留空）
              </div>

              <!-- Metadata JSON Badges & Pickers -->
              <div class="mt-3 flex flex-wrap items-center gap-2 border-t border-gray-100 pt-3 text-xs dark:border-dark-700">
                <label class="cursor-pointer rounded border border-gray-200 px-2.5 py-1 text-gray-700 hover:bg-gray-50 dark:border-dark-600 dark:text-gray-300 dark:hover:bg-dark-700">
                  导入 update.json
                  <input type="file" class="hidden" accept=".json" :disabled="publishing" @change="handleUpdateJsonChange" />
                </label>
                <span v-if="publishForm.updateJson" class="text-emerald-600 dark:text-emerald-400">
                  ✓ 已载入 update.json
                </span>

                <label class="cursor-pointer rounded border border-gray-200 px-2.5 py-1 text-gray-700 hover:bg-gray-50 dark:border-dark-600 dark:text-gray-300 dark:hover:bg-dark-700">
                  导入 checksum.json
                  <input type="file" class="hidden" accept=".json" :disabled="publishing" @change="handleChecksumJsonChange" />
                </label>
                <span v-if="publishForm.checksumJson" class="text-emerald-600 dark:text-emerald-400">
                  ✓ 已载入 checksum.json
                </span>

                <label class="cursor-pointer rounded border border-gray-200 px-2.5 py-1 text-gray-700 hover:bg-gray-50 dark:border-dark-600 dark:text-gray-300 dark:hover:bg-dark-700">
                  添加 .patch 补丁 ({{ patchFiles.length }})
                  <input type="file" multiple class="hidden" accept=".patch" :disabled="publishing" @change="handlePatchFilesChange" />
                </label>
              </div>

              <div v-if="patchFiles.length > 0" class="mt-2 space-y-1">
                <div
                  v-for="(pf, idx) in patchFiles"
                  :key="pf.name + '-' + idx"
                  class="flex items-center justify-between rounded bg-gray-50 px-2.5 py-1 text-[11px] dark:bg-dark-800/60"
                >
                  <span class="truncate font-mono text-gray-700 dark:text-gray-300">
                    {{ pf.name }} ({{ formatBytes(pf.size) }})
                  </span>
                  <button
                    type="button"
                    class="ml-2 text-red-500 hover:underline"
                    :disabled="publishing"
                    @click="removePatchFile(idx)"
                  >
                    移除
                  </button>
                </div>
              </div>
            </div>
          </div>

          <!-- Release Notes & Submit -->
          <div class="mt-5">
            <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
              更新说明（展示于公开下载页与版本历史）
            </label>
            <textarea
              v-model="publishForm.releaseNotes"
              rows="3"
              class="input text-sm"
              placeholder="例如：修复导出视频跳动问题，新增 WauleDirector 白模预演与技能导出功能..."
              :disabled="publishing"
            ></textarea>
          </div>

          <!-- Upload Progress Banner -->
          <div
            v-if="uploadProgressState"
            class="mt-4 rounded-xl border border-primary-200 bg-primary-50/60 p-4 dark:border-primary-800/50 dark:bg-primary-900/20"
          >
            <div class="flex items-center justify-between text-xs font-medium text-primary-900 dark:text-primary-200">
              <span class="truncate">
                正在处理：{{ uploadProgressState.filename }} · {{ uploadProgressLabel }}
              </span>
              <span class="font-mono">{{ uploadProgressState.percent }}%</span>
            </div>
            <div class="mt-2 h-2 w-full overflow-hidden rounded-full bg-primary-100 dark:bg-dark-700">
              <div
                class="h-full rounded-full bg-primary-600 transition-all duration-150"
                :style="{ width: `${uploadProgressState.percent}%` }"
              ></div>
            </div>
          </div>

          <div class="mt-5 flex flex-wrap items-center justify-between gap-4 border-t border-gray-100 pt-4 dark:border-dark-700">
            <label class="inline-flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
              <input
                v-model="publishForm.setActive"
                type="checkbox"
                class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500"
                :disabled="publishing"
              />
              <span>发布后立即设为当前对外生效版本</span>
            </label>

            <button
              type="button"
              class="btn btn-primary text-sm"
              :disabled="publishing || !overview?.oss_enabled"
              @click="handlePublishRelease"
            >
              <span v-if="publishing">正在上传并发布...</span>
              <span v-else>上传到独立 OSS 并发布版本</span>
            </button>
          </div>
        </div>

        <!-- Release History Table -->
        <div class="card overflow-hidden">
          <div class="flex flex-wrap items-center justify-between gap-4 border-b border-gray-100 px-6 py-4 dark:border-dark-700">
            <div>
              <h3 class="text-base font-semibold text-gray-900 dark:text-white">
                版本历史与回滚管理
              </h3>
              <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                可一键切换对外生效版本，或删除不再需要的过期历史版本记录（当前生效版本不可删除；删除记录不清理底层 OSS 归档）。
              </p>
            </div>
            <div class="inline-flex rounded-lg bg-gray-100 p-1 dark:bg-dark-700">
              <button
                v-for="targetMeta in targetMetaList"
                :key="targetMeta.target"
                type="button"
                :class="[
                  'rounded-md px-3 py-1.5 text-xs font-medium transition-colors',
                  historyTarget === targetMeta.target
                    ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-800 dark:text-white'
                    : 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'
                ]"
                @click="historyTarget = targetMeta.target"
              >
                {{ targetMeta.shortLabel }} ({{ getTargetCatalog(targetMeta.target)?.releases.length || 0 }})
              </button>
            </div>
          </div>

          <div v-if="historyReleases.length === 0" class="p-10 text-center text-sm text-gray-400 dark:text-gray-500">
            当前平台暂无历史版本记录。
          </div>

          <div v-else class="divide-y divide-gray-100 dark:divide-dark-700">
            <div
              v-for="rec in historyReleases"
              :key="rec.id"
              class="flex flex-wrap items-start justify-between gap-4 px-6 py-4"
            >
              <div class="min-w-0 flex-1 space-y-1.5">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="font-mono text-sm font-semibold text-gray-900 dark:text-white">
                    v{{ rec.version }}
                  </span>
                  <span
                    v-if="rec.id === historyActiveReleaseId"
                    class="rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
                  >
                    当前生效
                  </span>
                  <span
                    v-if="rec.hash"
                    class="rounded bg-gray-100 px-1.5 py-0.5 font-mono text-[11px] text-gray-600 dark:bg-dark-700 dark:text-gray-300"
                  >
                    hash: {{ rec.hash }}
                  </span>
                  <span class="text-xs text-gray-400 dark:text-gray-500">
                    {{ formatDateTime(rec.published_at) }}
                  </span>
                </div>

                <div class="flex flex-wrap gap-x-5 gap-y-1 text-xs text-gray-600 dark:text-gray-300">
                  <span v-if="rec.installer">
                    安装包：<code class="font-mono">{{ rec.installer.filename }}</code> ({{ formatBytes(rec.installer.size_bytes) }})
                  </span>
                  <span v-if="rec.updater">
                    升级归档：<code class="font-mono">{{ rec.updater.archive.filename }}</code>
                    <template v-if="rec.updater.patches?.length">
                      · {{ rec.updater.patches.length }} 个补丁
                    </template>
                  </span>
                </div>

                <p
                  v-if="rec.release_notes"
                  class="whitespace-pre-line text-xs text-gray-500 dark:text-gray-400"
                >
                  {{ rec.release_notes }}
                </p>
              </div>

              <div class="flex shrink-0 items-center gap-2">
                <button
                  v-if="rec.id !== historyActiveReleaseId"
                  type="button"
                  class="btn btn-secondary text-xs"
                  :disabled="activatingId === rec.id || deletingId === rec.id"
                  @click="handleSetActiveRelease(rec.target, rec.id)"
                >
                  {{ activatingId === rec.id ? '切换中...' : '设为生效版本' }}
                </button>
                <button
                  v-if="rec.id !== historyActiveReleaseId"
                  type="button"
                  class="rounded-lg border border-red-200 px-3 py-1.5 text-xs font-medium text-red-600 transition-colors hover:bg-red-50 disabled:cursor-not-allowed disabled:opacity-50 dark:border-red-900/60 dark:text-red-400 dark:hover:bg-red-900/20"
                  :disabled="activatingId === rec.id || deletingId === rec.id"
                  @click="requestDeleteRelease(rec)"
                >
                  {{ deletingId === rec.id ? '删除中...' : '删除' }}
                </button>
              </div>
            </div>
          </div>
        </div>
      </template>

      <!-- ==================== Tab 2: 客户端专用 OSS 存储配置 ==================== -->
      <form v-else class="space-y-6" @submit.prevent="handleSaveOSSConfig">
        <div class="rounded-xl border border-blue-200 bg-blue-50/70 px-5 py-4 text-sm text-blue-900 dark:border-blue-800/50 dark:bg-blue-900/20 dark:text-blue-200">
          <strong>独立存储隔离说明：</strong>本页面配置专用于客户端安装包与热升级产物的阿里云 OSS Bucket，持久化于独立设置键
          <code class="mx-1 rounded bg-blue-100 px-1.5 py-0.5 font-mono text-xs dark:bg-blue-900/50">client_release_oss_config</code>，
          与「OSS 加速存储（素材中转 Bucket）」完全隔离，互不影响。
        </div>

        <!-- Enable Toggle -->
        <div class="card p-6">
          <div class="flex flex-wrap items-center justify-between gap-4">
            <div>
              <h3 class="text-base font-semibold text-gray-900 dark:text-white">
                启用客户端专用 OSS 存储
              </h3>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                开启后支持上传安装包/升级包到该独立 Bucket，并对外提供下载与自动升级服务。
              </p>
            </div>
            <div class="flex items-center gap-3">
              <span class="text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ ossForm.enabled ? '已启用' : '已禁用' }}
              </span>
              <Toggle v-model="ossForm.enabled" />
            </div>
          </div>
        </div>

        <!-- Credentials & Bucket -->
        <div class="card">
          <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
            <h3 class="text-base font-semibold text-gray-900 dark:text-white">
              独立 Bucket 与访问凭证
            </h3>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              建议使用专用于客户端分发的 RAM 子账号与独立 Bucket（仅需该 Bucket 的读写权限，无需删除权限）。
            </p>
          </div>
          <div class="grid grid-cols-1 gap-5 p-6 md:grid-cols-2">
            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                Region（地域）
              </label>
              <input
                v-model="ossForm.region"
                type="text"
                class="input font-mono text-sm"
                placeholder="例如：oss-cn-hangzhou 或 cn-hangzhou"
              />
            </div>

            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                独立 Bucket 名称
              </label>
              <input
                v-model="ossForm.bucket"
                type="text"
                class="input font-mono text-sm"
                placeholder="例如：wauleflow-client-releases"
              />
            </div>

            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                AccessKey ID
              </label>
              <input
                v-model="ossForm.access_key_id"
                type="text"
                autocomplete="off"
                class="input font-mono text-sm"
                placeholder="LTAI..."
              />
            </div>

            <div>
              <div class="mb-1.5 flex items-center justify-between gap-2">
                <label class="block text-sm font-medium text-gray-700 dark:text-gray-300">
                  AccessKey Secret
                </label>
                <span
                  v-if="ossSecretConfigured"
                  class="text-xs text-emerald-600 dark:text-emerald-400"
                >
                  已安全加密保存 {{ ossMaskedSecret }}
                </span>
              </div>
              <div class="relative">
                <input
                  v-model="ossForm.access_key_secret"
                  :type="showOssSecret ? 'text' : 'password'"
                  autocomplete="new-password"
                  class="input pr-16 font-mono text-sm"
                  :placeholder="ossSecretConfigured ? '留空表示保持已保存的 Secret 不变' : '输入 AccessKey Secret'"
                />
                <button
                  type="button"
                  class="absolute inset-y-0 right-2 px-2 text-xs text-gray-500 hover:text-gray-700 dark:text-gray-400"
                  @click="showOssSecret = !showOssSecret"
                >
                  {{ showOssSecret ? '隐藏' : '显示' }}
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- Endpoints & Distribution -->
        <div class="card">
          <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
            <h3 class="text-base font-semibold text-gray-900 dark:text-white">
              端点与分发域名设置
            </h3>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              私有 Bucket 留空「公开/CDN 下载域名」即可自动签发带文件名的限时预签名 URL；若绑定了公开读 CDN/自定义域名可直接填写。
            </p>
          </div>
          <div class="grid grid-cols-1 gap-5 p-6 md:grid-cols-2">
            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                外网 Endpoint（可选，默认按 Region 自动拼接）
              </label>
              <input
                v-model="ossForm.endpoint"
                type="text"
                class="input font-mono text-sm"
                placeholder="例如：oss-cn-hangzhou.aliyuncs.com"
              />
            </div>

            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                ECS 内网 Endpoint（可选，同地域服务器推荐）
              </label>
              <input
                v-model="ossForm.internal_endpoint"
                type="text"
                class="input font-mono text-sm"
                placeholder="例如：oss-cn-hangzhou-internal.aliyuncs.com"
              />
            </div>

            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                对象存储前缀（Object Prefix）
              </label>
              <input
                v-model="ossForm.object_prefix"
                type="text"
                class="input font-mono text-sm"
                placeholder="client-releases"
              />
            </div>

            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                公开 / CDN 下载基础域名（可选）
              </label>
              <input
                v-model="ossForm.public_base_url"
                type="text"
                class="input font-mono text-sm"
                placeholder="留空使用私有 Bucket 预签名 URL；如 https://dl.example.com"
              />
            </div>

            <div>
              <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300">
                传输加速 Endpoint
              </label>
              <input
                v-model="ossForm.accelerate_endpoint"
                type="text"
                class="input font-mono text-sm"
                placeholder="oss-accelerate.aliyuncs.com"
              />
            </div>

            <div class="flex flex-wrap items-center gap-6 pt-6 text-sm">
              <label class="inline-flex items-center gap-2 text-gray-700 dark:text-gray-300">
                <Toggle v-model="ossForm.uplink_accelerate_enabled" />
                <span>上行传输加速</span>
              </label>
              <label class="inline-flex items-center gap-2 text-gray-700 dark:text-gray-300">
                <Toggle v-model="ossForm.downlink_accelerate_enabled" />
                <span>下行传输加速</span>
              </label>
            </div>
          </div>
        </div>

        <!-- Three-Stage Probe Results -->
        <div class="card p-6">
          <div class="flex flex-wrap items-center justify-between gap-4">
            <div>
              <h3 class="text-base font-semibold text-gray-900 dark:text-white">
                连通性三通道探测
              </h3>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                向该独立 Bucket 的 <code class="font-mono">{{ ossForm.object_prefix || 'client-releases' }}/_probe/</code> 写入极小探测对象，验证服务端直连、上行预签名与下行读取。
              </p>
            </div>
            <div class="flex items-center gap-2.5">
              <button
                type="button"
                class="btn btn-secondary text-sm"
                :disabled="testingOss || savingOss"
                @click="handleTestOSSConnection"
              >
                {{ testingOss ? '正在探测...' : '测试连通性' }}
              </button>
              <button
                type="submit"
                class="btn btn-primary text-sm"
                :disabled="savingOss || testingOss"
              >
                {{ savingOss ? '保存中...' : '保存客户端 OSS 配置' }}
              </button>
            </div>
          </div>

          <div v-if="ossTestResult" class="mt-5 grid grid-cols-1 gap-4 md:grid-cols-3">
            <div
              v-for="stage in probeStages"
              :key="stage.key"
              class="rounded-xl border border-gray-200 p-4 dark:border-dark-700"
            >
              <div class="flex items-center justify-between gap-2">
                <span class="text-sm font-medium text-gray-900 dark:text-white">{{ stage.title }}</span>
                <span
                  class="rounded-full px-2 py-0.5 text-xs font-medium"
                  :class="channelBadgeClass(ossTestResult.channels[stage.key]?.status)"
                >
                  {{ channelStatusText(ossTestResult.channels[stage.key]?.status) }}
                </span>
              </div>
              <div class="mt-2 truncate font-mono text-[11px] text-gray-500 dark:text-gray-400">
                {{ ossTestResult.channels[stage.key]?.endpoint || '-' }}
              </div>
              <div v-if="ossTestResult.channels[stage.key]?.latency_ms !== undefined" class="mt-1 text-xs text-gray-500">
                耗时：{{ ossTestResult.channels[stage.key]?.latency_ms }} ms
              </div>
              <p
                v-if="ossTestResult.channels[stage.key]?.message"
                class="mt-1.5 text-xs text-gray-600 dark:text-gray-300"
              >
                {{ ossTestResult.channels[stage.key]?.message }}
              </p>
            </div>
          </div>
        </div>
      </form>
    </div>

    <ConfirmDialog
      :show="Boolean(pendingDeleteRelease)"
      title="删除过期历史版本"
      :message="deleteConfirmMessage"
      confirm-text="确认删除"
      cancel-text="取消"
      :danger="true"
      @confirm="confirmDeleteRelease"
      @cancel="pendingDeleteRelease = null"
    />

    <TotpStepUpDialog :controller="ossStepUp" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import Toggle from '@/components/common/Toggle.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { isStepUpCancelled, useStepUp } from '@/composables/useStepUp'
import { useAppStore } from '@/stores'
import { adminAPI } from '@/api/admin'
import {
  defaultClientReleaseOSSConfig,
  type ClientReleaseAdminOverview,
  type ClientReleaseOSSConfig,
  type ClientReleaseRecord,
  type ClientTarget,
  type ClientTargetCatalog,
  type CompleteClientReleaseUploadResponse,
  type PublishClientReleaseRequest,
  type ReleaseUploadProgress,
  type UpdateClientReleaseOSSConfigRequest
} from '@/api/admin/clientReleases'
import type { AliyunOSSTestResponse, OSSChannelKey, OSSChannelStatus } from '@/api/admin/storage'

const appStore = useAppStore()
const ossStepUp = useStepUp()

const activeTab = ref<'releases' | 'oss'>('releases')
const loading = ref(true)
const overview = ref<ClientReleaseAdminOverview | null>(null)
const togglingTarget = ref<ClientTarget | null>(null)
const activatingId = ref<string | null>(null)
const deletingId = ref<string | null>(null)
const pendingDeleteRelease = ref<ClientReleaseRecord | null>(null)
const historyTarget = ref<ClientTarget>('macos-arm64')
const publishCardRef = ref<HTMLElement | null>(null)

const targetMetaList: Array<{
  target: ClientTarget
  label: string
  shortLabel: string
  subtitle: string
}> = [
  {
    target: 'macos-arm64',
    label: 'macOS（Apple Silicon）',
    shortLabel: 'macOS Apple Silicon',
    subtitle: 'M1 / M2 / M3 / M4 苹果芯片 · .dmg/.pkg 安装包与 .app.tar.zst 应用内热升级'
  },
  {
    target: 'win-x64',
    label: 'Windows（x64）',
    shortLabel: 'Windows x64',
    subtitle: 'Windows 10/11 64 位 · .exe 安装包与 .tar.zst / .patch 应用内热升级'
  }
]

// ==================== Release Publish Form State ====================

const draggingBundle = ref(false)
const publishing = ref(false)
const publishForm = reactive({
  target: 'macos-arm64' as ClientTarget,
  version: '',
  hash: '',
  releaseNotes: '',
  updateJson: '',
  checksumJson: '',
  setActive: true
})

const installerFile = ref<File | null>(null)
const archiveFile = ref<File | null>(null)
const patchFiles = ref<File[]>([])

const uploadedInstaller = ref<CompleteClientReleaseUploadResponse | null>(null)
const uploadedArchive = ref<CompleteClientReleaseUploadResponse | null>(null)
const uploadedPatches = ref<Map<string, CompleteClientReleaseUploadResponse>>(new Map())

const uploadProgressState = ref<{
  filename: string
  phase: ReleaseUploadProgress['phase']
  percent: number
  transport?: 'direct' | 'relay'
} | null>(null)

const uploadProgressLabel = computed(() => {
  const s = uploadProgressState.value
  if (!s) return ''
  if (s.phase === 'hashing') return '正在本地计算 SHA-256 校验值'
  if (s.phase === 'completing') {
    return s.transport === 'relay' ? '正在合并分片并核验 OSS 对象' : '正在核验独立 OSS 对象'
  }
  return s.transport === 'relay'
    ? '经网关 4MB 分片中继写入独立 OSS'
    : '浏览器单文件直传独立 OSS'
})

// ==================== Dedicated OSS Form State ====================

const ossForm = reactive<ClientReleaseOSSConfig>(defaultClientReleaseOSSConfig())
const ossSecretConfigured = ref(false)
const ossMaskedSecret = ref('')
const showOssSecret = ref(false)
const savingOss = ref(false)
const testingOss = ref(false)
const ossTestResult = ref<AliyunOSSTestResponse | null>(null)

const probeStages: Array<{ key: OSSChannelKey; title: string }> = [
  { key: 'server', title: '1. 服务端读写通道' },
  { key: 'uplink', title: '2. 上行预签名通道' },
  { key: 'downlink', title: '3. 下行读取通道' }
]

const originBase = computed(() => {
  if (typeof window === 'undefined') return ''
  return window.location.origin
})
const downloadPageUrl = computed(() => `${originBase.value}/download`)
const updateFeedUrl = computed(() => `${originBase.value}/api/v1/client-releases/updates`)

const historyReleases = computed<ClientReleaseRecord[]>(() => {
  return getTargetCatalog(historyTarget.value)?.releases ?? []
})

const historyActiveReleaseId = computed(() => {
  return getTargetCatalog(historyTarget.value)?.active_release_id || ''
})

const deleteConfirmMessage = computed(() => {
  const rec = pendingDeleteRelease.value
  if (!rec) return ''
  const hashPart = rec.hash ? `（hash: ${rec.hash}）` : ''
  return `确认删除 ${rec.target} 的过期版本 v${rec.version}${hashPart} 吗？删除仅移除该历史版本记录，不影响当前生效版本，底层 OSS 文件将保留不物理删除。`
})

function getTargetCatalog(target: ClientTarget): ClientTargetCatalog | undefined {
  return overview.value?.targets?.[target]
}

function getActiveRelease(target: ClientTarget): ClientReleaseRecord | undefined {
  const cat = getTargetCatalog(target)
  if (!cat || !cat.active_release_id) return undefined
  return cat.releases.find((item) => item.id === cat.active_release_id)
}

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let val = bytes
  let idx = 0
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  return `${val.toFixed(idx === 0 ? 0 : 2)} ${units[idx]}`
}

function formatDateTime(iso?: string): string {
  if (!iso) return '-'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-CN', { hour12: false })
}

function extractErrorMessage(error: unknown, fallback: string): string {
  const err = error as {
    response?: { data?: { message?: string; detail?: string } }
    message?: string
  }
  return err?.response?.data?.message || err?.response?.data?.detail || err?.message || fallback
}

async function copyText(text: string, successMessage: string): Promise<void> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      const el = document.createElement('textarea')
      el.value = text
      el.style.position = 'fixed'
      el.style.opacity = '0'
      document.body.appendChild(el)
      el.select()
      document.execCommand('copy')
      document.body.removeChild(el)
    }
    appStore.showSuccess(successMessage)
  } catch {
    appStore.showError('复制失败，请手动选中文本复制')
  }
}

function applyOssConfig(cfg: ClientReleaseOSSConfig): void {
  ossForm.enabled = cfg.enabled
  ossForm.region = cfg.region
  ossForm.bucket = cfg.bucket
  ossForm.access_key_id = cfg.access_key_id
  ossForm.access_key_secret = ''
  ossForm.endpoint = cfg.endpoint
  ossForm.internal_endpoint = cfg.internal_endpoint
  ossForm.accelerate_endpoint = cfg.accelerate_endpoint
  ossForm.uplink_accelerate_enabled = cfg.uplink_accelerate_enabled
  ossForm.downlink_accelerate_enabled = cfg.downlink_accelerate_enabled
  ossForm.object_prefix = cfg.object_prefix || 'client-releases'
  ossForm.public_base_url = cfg.public_base_url
  ossForm.presign_put_expiry_seconds = cfg.presign_put_expiry_seconds
  ossForm.presign_get_expiry_seconds = cfg.presign_get_expiry_seconds
  ossForm.multipart_threshold_bytes = cfg.multipart_threshold_bytes
  ossSecretConfigured.value = Boolean(cfg.secret_configured)
  ossMaskedSecret.value = cfg.masked_access_key_secret || ''
}

function buildOssPayload(): UpdateClientReleaseOSSConfigRequest {
  const payload: UpdateClientReleaseOSSConfigRequest = {
    enabled: ossForm.enabled,
    region: ossForm.region.trim(),
    bucket: ossForm.bucket.trim(),
    access_key_id: ossForm.access_key_id.trim(),
    endpoint: ossForm.endpoint.trim(),
    internal_endpoint: ossForm.internal_endpoint.trim(),
    accelerate_endpoint: ossForm.accelerate_endpoint.trim(),
    uplink_accelerate_enabled: ossForm.uplink_accelerate_enabled,
    downlink_accelerate_enabled: ossForm.downlink_accelerate_enabled,
    object_prefix: ossForm.object_prefix.trim() || 'client-releases',
    public_base_url: ossForm.public_base_url.trim(),
    presign_put_expiry_seconds: Math.max(
      300,
      Math.floor(Number(ossForm.presign_put_expiry_seconds) || 1800)
    ),
    presign_get_expiry_seconds: Math.max(
      300,
      Math.floor(Number(ossForm.presign_get_expiry_seconds) || 3600)
    ),
    multipart_threshold_bytes: Math.max(
      4 * 1024 * 1024,
      Math.floor(Number(ossForm.multipart_threshold_bytes) || 16 * 1024 * 1024)
    )
  }
  if (ossForm.access_key_secret.trim()) {
    payload.access_key_secret = ossForm.access_key_secret.trim()
  }
  return payload
}

async function loadAll(): Promise<void> {
  loading.value = true
  try {
    const [ov, ossCfg] = await Promise.all([
      adminAPI.clientReleases.getOverview(),
      adminAPI.clientReleases.getOSSConfig()
    ])
    overview.value = ov
    applyOssConfig(ossCfg)
  } catch (error) {
    appStore.showError(extractErrorMessage(error, '加载客户端分发配置失败'))
  } finally {
    loading.value = false
  }
}

async function handleSaveOSSConfig(): Promise<void> {
  savingOss.value = true
  try {
    const updated = await ossStepUp.run(() =>
      adminAPI.clientReleases.updateOSSConfig(buildOssPayload())
    )
    applyOssConfig(updated)
    overview.value = await adminAPI.clientReleases.getOverview()
    appStore.showSuccess('客户端专用 OSS 配置已保存')
  } catch (error) {
    if (isStepUpCancelled(error)) return
    appStore.showError(extractErrorMessage(error, '保存客户端专用 OSS 配置失败'))
  } finally {
    savingOss.value = false
  }
}

async function handleTestOSSConnection(): Promise<void> {
  testingOss.value = true
  try {
    const res = await adminAPI.clientReleases.testOSSConfig(buildOssPayload())
    ossTestResult.value = res
    if (res.ok) {
      appStore.showSuccess(res.message || '独立 OSS 三通道连通性探测全部通过')
    } else {
      appStore.showWarning(res.message || '部分通道探测失败，请检查下方详情')
    }
  } catch (error) {
    appStore.showError(extractErrorMessage(error, '连通性探测失败'))
  } finally {
    testingOss.value = false
  }
}

function channelStatusText(status?: OSSChannelStatus): string {
  if (status === 'ok') return '通过'
  if (status === 'error') return '失败'
  if (status === 'skipped') return '跳过'
  return '未测'
}

function channelBadgeClass(status?: OSSChannelStatus): string {
  if (status === 'ok') {
    return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
  }
  if (status === 'error') {
    return 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300'
  }
  return 'bg-amber-100 text-amber-800 dark:bg-amber-900/30 dark:text-amber-300'
}

// ==================== Publish Helpers ====================

function selectTargetForPublish(target: ClientTarget): void {
  publishForm.target = target
  historyTarget.value = target
  clearUploadedCache()
  publishCardRef.value?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

function clearUploadedCache(): void {
  uploadedInstaller.value = null
  uploadedArchive.value = null
  uploadedPatches.value = new Map()
}

function resetPublishForm(): void {
  publishForm.version = ''
  publishForm.hash = ''
  publishForm.releaseNotes = ''
  publishForm.updateJson = ''
  publishForm.checksumJson = ''
  publishForm.setActive = true
  installerFile.value = null
  archiveFile.value = null
  patchFiles.value = []
  uploadProgressState.value = null
  clearUploadedCache()
}

function tryExtractVersionFromFilename(name: string): string {
  const m = name.match(/(?:^|[-_v])(\d+\.\d+\.\d+)(?:[-_.]|$)/)
  return m ? m[1] : ''
}

async function ingestUpdateJsonFile(file: File): Promise<void> {
  const text = (await file.text()).trim()
  const parsed = JSON.parse(text) as Record<string, unknown>
  publishForm.updateJson = text
  if (parsed.platform === 'win' && parsed.arch === 'x64') {
    publishForm.target = 'win-x64'
  } else if (parsed.platform === 'macos' && parsed.arch === 'arm64') {
    publishForm.target = 'macos-arm64'
  }
  if (typeof parsed.version === 'string' && parsed.version.trim()) {
    publishForm.version = parsed.version.trim()
  }
  if (typeof parsed.hash === 'string' && parsed.hash.trim()) {
    publishForm.hash = parsed.hash.trim()
  }
}

async function ingestChecksumJsonFile(file: File): Promise<void> {
  const text = (await file.text()).trim()
  const parsed = JSON.parse(text) as Record<string, unknown>
  publishForm.checksumJson = text
  if (!publishForm.hash && typeof parsed.hash === 'string' && parsed.hash.trim()) {
    publishForm.hash = parsed.hash.trim()
  }
}

async function ingestMultipleFiles(files: FileList | File[]): Promise<void> {
  const list = Array.from(files)
  if (list.length === 0) return

  // 先解析 JSON 清单，以便提前确定目标平台与版本号
  for (const f of list) {
    const lower = f.name.toLowerCase()
    try {
      if (lower.endsWith('-update.json') || lower === 'update.json') {
        await ingestUpdateJsonFile(f)
      } else if (lower.endsWith('-checksum.json') || lower === 'checksum.json') {
        await ingestChecksumJsonFile(f)
      }
    } catch (error) {
      appStore.showError(`解析 ${f.name} 失败：${extractErrorMessage(error, 'JSON 格式无效')}`)
    }
  }

  for (const f of list) {
    const lower = f.name.toLowerCase()
    if (lower.endsWith('.dmg') || lower.endsWith('.pkg')) {
      publishForm.target = 'macos-arm64'
      installerFile.value = f
      uploadedInstaller.value = null
      if (!publishForm.version) {
        publishForm.version = tryExtractVersionFromFilename(f.name)
      }
    } else if (lower.endsWith('.exe')) {
      publishForm.target = 'win-x64'
      installerFile.value = f
      uploadedInstaller.value = null
      if (!publishForm.version) {
        publishForm.version = tryExtractVersionFromFilename(f.name)
      }
    } else if (lower.endsWith('.tar.zst')) {
      if (lower.startsWith('stable-win-x64-')) publishForm.target = 'win-x64'
      else if (lower.startsWith('stable-macos-arm64-')) publishForm.target = 'macos-arm64'
      archiveFile.value = f
      uploadedArchive.value = null
    } else if (lower.endsWith('.patch')) {
      if (!patchFiles.value.some((existing) => existing.name === f.name)) {
        patchFiles.value = [...patchFiles.value, f]
      }
    }
  }
}

function handleBundleDrop(ev: DragEvent): void {
  draggingBundle.value = false
  if (publishing.value) return
  if (ev.dataTransfer?.files?.length) {
    void ingestMultipleFiles(ev.dataTransfer.files)
  }
}

function handleBundleInputChange(ev: Event): void {
  const input = ev.target as HTMLInputElement
  if (input.files?.length) {
    void ingestMultipleFiles(input.files)
  }
  input.value = ''
}

function handleInstallerFileChange(ev: Event): void {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  if (f) {
    installerFile.value = f
    uploadedInstaller.value = null
    if (!publishForm.version) {
      publishForm.version = tryExtractVersionFromFilename(f.name)
    }
  }
  input.value = ''
}

function removeInstallerFile(): void {
  installerFile.value = null
  uploadedInstaller.value = null
}

function handleArchiveFileChange(ev: Event): void {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  if (f) {
    archiveFile.value = f
    uploadedArchive.value = null
  }
  input.value = ''
}

function removeArchiveFile(): void {
  archiveFile.value = null
  uploadedArchive.value = null
}

async function handleUpdateJsonChange(ev: Event): Promise<void> {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  if (f) {
    try {
      await ingestUpdateJsonFile(f)
      appStore.showSuccess(`已载入 ${f.name}`)
    } catch (error) {
      appStore.showError(`解析 update.json 失败：${extractErrorMessage(error, 'JSON 格式无效')}`)
    }
  }
  input.value = ''
}

async function handleChecksumJsonChange(ev: Event): Promise<void> {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  if (f) {
    try {
      await ingestChecksumJsonFile(f)
      appStore.showSuccess(`已载入 ${f.name}`)
    } catch (error) {
      appStore.showError(`解析 checksum.json 失败：${extractErrorMessage(error, 'JSON 格式无效')}`)
    }
  }
  input.value = ''
}

function handlePatchFilesChange(ev: Event): void {
  const input = ev.target as HTMLInputElement
  if (input.files?.length) {
    const incoming = Array.from(input.files)
    const next = [...patchFiles.value]
    for (const f of incoming) {
      if (!next.some((item) => item.name === f.name)) {
        next.push(f)
      }
    }
    patchFiles.value = next
  }
  input.value = ''
}

function removePatchFile(index: number): void {
  const target = patchFiles.value[index]
  if (target) {
    uploadedPatches.value.delete(target.name)
  }
  patchFiles.value = patchFiles.value.filter((_, idx) => idx !== index)
}

async function handlePublishRelease(): Promise<void> {
  const version = publishForm.version.trim()
  if (!/^\d+\.\d+\.\d+$/.test(version)) {
    appStore.showError('请填写符合 X.Y.Z 格式的版本号（例如 0.16.48）')
    return
  }
  if (!installerFile.value && !archiveFile.value) {
    appStore.showError('请至少选择完整安装包或应用内升级归档（.tar.zst）之一')
    return
  }
  if (archiveFile.value && !publishForm.hash.trim()) {
    appStore.showError('发布升级归档需要构建 Hash（请导入对应的 *-update.json 或手动填写）')
    return
  }
  if (
    archiveFile.value &&
    publishForm.target === 'macos-arm64' &&
    !publishForm.checksumJson.trim() &&
    !(installerFile.value?.name.toLowerCase().endsWith('.pkg'))
  ) {
    appStore.showError('macOS Apple Silicon 的 .tar.zst 升级包必须附带 stable-macos-arm64-checksum.json')
    return
  }

  publishing.value = true
  try {
    // 1. Upload installer if needed
    let installerMeta = uploadedInstaller.value
    if (installerFile.value && !installerMeta) {
      installerMeta = await adminAPI.clientReleases.uploadArtifact({
        target: publishForm.target,
        version,
        file: installerFile.value,
        onProgress: (p) => {
          uploadProgressState.value = {
            filename: installerFile.value!.name,
            phase: p.phase,
            percent: p.percent,
            transport: p.transport
          }
        }
      })
      uploadedInstaller.value = installerMeta
    }

    // 2. Upload updater archive & patches if needed
    let archiveMeta = uploadedArchive.value
    if (archiveFile.value && !archiveMeta) {
      archiveMeta = await adminAPI.clientReleases.uploadArtifact({
        target: publishForm.target,
        version,
        file: archiveFile.value,
        onProgress: (p) => {
          uploadProgressState.value = {
            filename: archiveFile.value!.name,
            phase: p.phase,
            percent: p.percent,
            transport: p.transport
          }
        }
      })
      uploadedArchive.value = archiveMeta
    }

    const patchAssets: Array<{
      filename: string
      object_key: string
      size_bytes: number
      sha256: string
    }> = []
    if (archiveFile.value && patchFiles.value.length > 0) {
      for (const pf of patchFiles.value) {
        let pm = uploadedPatches.value.get(pf.name)
        if (!pm) {
          pm = await adminAPI.clientReleases.uploadArtifact({
            target: publishForm.target,
            version,
            file: pf,
            onProgress: (p) => {
              uploadProgressState.value = {
                filename: pf.name,
                phase: p.phase,
                percent: p.percent,
                transport: p.transport
              }
            }
          })
          uploadedPatches.value.set(pf.name, pm)
        }
        patchAssets.push({
          filename: pm.filename,
          object_key: pm.object_key,
          size_bytes: pm.size_bytes,
          sha256: pm.sha256
        })
      }
    }

    const payload: PublishClientReleaseRequest = {
      target: publishForm.target,
      version,
      hash: publishForm.hash.trim() || undefined,
      release_notes: publishForm.releaseNotes.trim() || undefined,
      set_active: publishForm.setActive
    }
    if (installerMeta) {
      payload.installer = {
        filename: installerMeta.filename,
        object_key: installerMeta.object_key,
        size_bytes: installerMeta.size_bytes,
        sha256: installerMeta.sha256
      }
    }
    if (archiveMeta) {
      payload.updater = {
        archive: {
          filename: archiveMeta.filename,
          object_key: archiveMeta.object_key,
          size_bytes: archiveMeta.size_bytes,
          sha256: archiveMeta.sha256
        },
        checksum_json: publishForm.checksumJson.trim() || undefined,
        update_json: publishForm.updateJson.trim() || undefined,
        patches: patchAssets
      }
    }

    await adminAPI.clientReleases.publishRelease(payload)
    historyTarget.value = publishForm.target
    overview.value = await adminAPI.clientReleases.getOverview()
    resetPublishForm()
    appStore.showSuccess(`已成功发布 ${payload.target} v${payload.version}`)
  } catch (error) {
    appStore.showError(extractErrorMessage(error, '上传或发布版本失败'))
  } finally {
    publishing.value = false
    uploadProgressState.value = null
  }
}

async function handleToggleTarget(
  target: ClientTarget,
  downloadEnabled: boolean,
  updateEnabled: boolean
): Promise<void> {
  togglingTarget.value = target
  try {
    const updated = await adminAPI.clientReleases.updateTargetToggles(target, {
      download_enabled: downloadEnabled,
      update_enabled: updateEnabled
    })
    if (overview.value?.targets) {
      overview.value.targets[target] = updated
    }
    appStore.showSuccess('分发开关已更新')
  } catch (error) {
    appStore.showError(extractErrorMessage(error, '更新分发开关失败'))
  } finally {
    togglingTarget.value = null
  }
}

async function handleSetActiveRelease(target: ClientTarget, releaseId: string): Promise<void> {
  activatingId.value = releaseId
  try {
    const updated = await adminAPI.clientReleases.setActiveRelease(target, releaseId)
    if (overview.value?.targets) {
      overview.value.targets[target] = updated
    }
    appStore.showSuccess('已切换当前对外生效版本')
  } catch (error) {
    appStore.showError(extractErrorMessage(error, '切换生效版本失败'))
  } finally {
    activatingId.value = null
  }
}

function requestDeleteRelease(rec: ClientReleaseRecord): void {
  if (rec.id === historyActiveReleaseId.value) return
  pendingDeleteRelease.value = rec
}

async function confirmDeleteRelease(): Promise<void> {
  const rec = pendingDeleteRelease.value
  if (!rec) return
  pendingDeleteRelease.value = null
  deletingId.value = rec.id
  try {
    const updated = await adminAPI.clientReleases.deleteRelease(rec.target, rec.id)
    if (overview.value?.targets) {
      overview.value.targets[rec.target] = updated
    }
    appStore.showSuccess(`已删除过期版本 v${rec.version}`)
  } catch (error) {
    appStore.showError(extractErrorMessage(error, '删除过期版本失败'))
  } finally {
    deletingId.value = null
  }
}

onMounted(() => {
  void loadAll()
})
</script>
