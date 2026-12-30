<template>
  <AppLayout>
    <div class="mx-auto max-w-7xl space-y-6">
      <!-- Header & Global Actions -->
      <div class="card p-6">
        <div class="flex flex-wrap items-start justify-between gap-4">
          <div class="space-y-1.5">
            <div class="flex flex-wrap items-center gap-2.5">
              <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
                WauleFlow 模型价格配置中心
              </h2>
              <span
                class="inline-flex items-center rounded-full bg-emerald-100 px-2.5 py-0.5 text-xs font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
              >
                统一人民币（CNY / ¥）
              </span>
            </div>
            <p class="text-sm text-gray-500 dark:text-gray-400">
              所有等级共享 <code class="rounded bg-gray-100 px-1.5 py-0.5 text-xs dark:bg-dark-700">yingzo</code>
              模型账号池；按优先级
              <strong class="font-medium text-gray-700 dark:text-gray-200">SVIP &gt; VIP &gt; yingzo（默认）</strong>
              自动匹配价目表。团队主账号与全体活跃团队成员统一按团队主账号的最高等级计费。
              <strong class="font-medium text-gray-700 dark:text-gray-200">模型开关对全等级统一生效：关闭后客户端无法获取该模型，也无法调用。</strong>
            </p>
            <p v-if="updatedAtLabel" class="text-xs text-gray-400 dark:text-gray-500">
              最近保存：{{ updatedAtLabel }}
            </p>
          </div>

          <div class="flex flex-wrap items-center gap-2.5">
            <router-link
              to="/admin/users"
              class="btn btn-secondary text-sm"
            >
              前往分配用户分组 / 等级
            </router-link>
            <router-link
              to="/admin/channels/pricing"
              class="btn btn-secondary text-sm"
            >
              前往渠道官方定价
            </router-link>
            <button
              type="button"
              class="btn btn-secondary text-sm"
              :disabled="loading || saving"
              @click="loadData"
            >
              刷新
            </button>
            <button
              type="button"
              class="btn btn-primary text-sm"
              :disabled="loading || saving"
              @click="handleSave"
            >
              <span v-if="saving">保存中...</span>
              <span v-else>{{ dirty ? '保存全部配置 *' : '保存全部配置' }}</span>
            </button>
          </div>
        </div>

        <!-- Tier Tabs & Batch Discount Fill -->
        <div class="mt-5 flex flex-wrap items-center justify-between gap-4 border-t border-gray-100 pt-4 dark:border-dark-700">
          <div class="inline-flex rounded-xl bg-gray-100 p-1 dark:bg-dark-700">
            <button
              v-for="tab in tierTabs"
              :key="tab.value"
              type="button"
              :class="[
                'flex items-center gap-2 rounded-lg px-4 py-2 text-sm font-medium transition-all',
                activeTier === tab.value
                  ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-800 dark:text-white'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white'
              ]"
              @click="activeTier = tab.value"
            >
              <span :class="['h-2 w-2 rounded-full', tab.dotClass]"></span>
              <span>{{ tab.label }}</span>
              <span
                v-if="tierGroupIdMap[tab.value]"
                class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-500 dark:bg-dark-700 dark:text-gray-400"
              >
                #{{ tierGroupIdMap[tab.value] }}
              </span>
            </button>
          </div>

          <!-- Discount quick fill for VIP / SVIP -->
          <div
            v-if="activeTier !== 'yingzo'"
            class="flex flex-wrap items-center gap-2 rounded-lg border border-amber-200 bg-amber-50/70 px-3 py-1.5 text-xs dark:border-amber-800/60 dark:bg-amber-900/20"
          >
            <span class="font-medium text-amber-800 dark:text-amber-200">
              按 yingzo 默认档比例填充：
            </span>
            <input
              v-model.number="discountRatio"
              type="number"
              min="0.01"
              max="2"
              step="0.05"
              class="w-20 rounded border border-amber-300 bg-white px-2 py-1 text-center text-xs text-gray-900 focus:border-primary-500 focus:outline-none dark:border-amber-700 dark:bg-dark-800 dark:text-white"
            />
            <span class="text-amber-700 dark:text-amber-300">倍</span>
            <button
              type="button"
              class="rounded-md bg-amber-600 px-2.5 py-1 font-medium text-white transition-colors hover:bg-amber-700"
              @click="applyDiscountFromDefault"
            >
              一键填充当前档
            </button>
          </div>
        </div>
      </div>

      <!-- Loading -->
      <div v-if="loading" class="flex items-center justify-center py-20">
        <div class="h-8 w-8 animate-spin rounded-full border-b-2 border-primary-600"></div>
      </div>

      <!-- Modality Sub-tabs -->
      <div v-else class="space-y-4">
        <!-- ==================== 客户端外部 LLM API 密钥开放控制 ==================== -->
        <div class="card p-5">
          <div class="flex flex-wrap items-start justify-between gap-4">
            <div class="space-y-1">
              <div class="flex flex-wrap items-center gap-2">
                <h3 class="text-base font-semibold text-gray-900 dark:text-white">
                  客户端外部 LLM API 密钥（Codex / WorkBuddy / Claude Code / Gemini CLI）
                </h3>
                <span class="inline-flex items-center rounded-full bg-blue-100 px-2.5 py-0.5 text-xs font-medium text-blue-700 dark:bg-blue-900/30 dark:text-blue-300">
                  复用上方 WauleFlow 价格与 VIP/SVIP 折扣
                </span>
              </div>
              <p class="text-xs text-gray-500 dark:text-gray-400">
                仅当对应默认分组已开启且在下方完成了 LLM 价格配置时，客户端「设置 → 账号 → API 密钥」才会自动签发并显示脱敏密钥；关闭开关将同步停用对应默认分组并立即隐藏客户端密钥。
              </p>
            </div>

            <div class="flex items-center gap-3 rounded-xl border border-gray-200 bg-gray-50/80 px-3.5 py-2.5 dark:border-dark-600 dark:bg-dark-700/40">
              <div class="space-y-0.5">
                <div class="text-xs font-medium text-gray-800 dark:text-gray-200">
                  仅充值过一次的用户可用
                </div>
                <div class="text-[11px] text-gray-500 dark:text-gray-400">
                  开启后未充值用户不解锁外部密钥（团队成员按主账号判定）
                </div>
              </div>
              <Toggle
                :model-value="clientApiKeysConfig.require_recharged"
                @update:model-value="setClientApiKeysRequireRecharged"
              />
            </div>
          </div>

          <div class="mt-4 grid grid-cols-1 gap-3 md:grid-cols-3">
            <div
              v-for="card in clientApiKeyCards"
              :key="card.slot"
              class="flex flex-col justify-between rounded-xl border p-4 transition-colors"
              :class="
                card.enabled && card.effectivePriceConfigured
                  ? 'border-emerald-200 bg-emerald-50/40 dark:border-emerald-800/60 dark:bg-emerald-900/10'
                  : 'border-gray-200 bg-gray-50/60 dark:border-dark-600 dark:bg-dark-700/30'
              "
            >
              <div class="space-y-2.5">
                <div class="flex items-center justify-between gap-2">
                  <div class="flex items-center gap-2">
                    <span class="text-sm font-semibold text-gray-900 dark:text-white">
                      {{ card.label }}
                    </span>
                    <code class="rounded bg-gray-200/70 px-1.5 py-0.5 text-[11px] text-gray-700 dark:bg-dark-600 dark:text-gray-300">
                      {{ card.groupName }}
                    </code>
                    <span
                      v-if="card.groupId > 0"
                      class="text-[11px] text-gray-400 dark:text-gray-500"
                    >
                      #{{ card.groupId }}
                    </span>
                  </div>
                  <Toggle
                    :model-value="card.enabled"
                    :disabled="!card.groupExists || (!card.enabled && !card.effectivePriceConfigured)"
                    @update:model-value="(val) => setClientApiKeySlotEnabled(card.slot, val)"
                  />
                </div>

                <div class="flex flex-wrap items-center gap-1.5 text-[11px]">
                  <span
                    class="inline-flex items-center rounded-full px-2 py-0.5 font-medium"
                    :class="
                      card.effectivePriceConfigured
                        ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
                        : 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
                    "
                  >
                    {{ card.effectivePriceConfigured ? `已配置价格 · ${card.effectivePricedCount} 模型` : '未配置价格 · 不可开启' }}
                  </span>
                  <span
                    class="inline-flex items-center rounded-full px-2 py-0.5 font-medium"
                    :class="
                      card.groupActive
                        ? 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300'
                        : 'bg-gray-200 text-gray-600 dark:bg-dark-600 dark:text-gray-300'
                    "
                  >
                    {{ card.groupActive ? '分组运行中' : '分组未启用' }}
                  </span>
                  <span
                    v-if="card.groupExists"
                    class="inline-flex items-center rounded-full bg-gray-100 px-2 py-0.5 text-gray-600 dark:bg-dark-700 dark:text-gray-300"
                  >
                    活跃账号 {{ card.activeAccounts }}
                  </span>
                </div>

                <p v-if="!card.groupExists" class="text-[11px] leading-relaxed text-red-600 dark:text-red-400">
                  {{ card.reason }}
                </p>
                <p v-else-if="!card.effectivePriceConfigured" class="text-[11px] leading-relaxed text-amber-700 dark:text-amber-300">
                  请先在「渠道官方定价」设置人民币单价，或在下方「LLM 模型倍率」为 {{ card.label }} 模型设置倍率后再开启。
                </p>
                <p v-else-if="card.enabled && card.activeAccounts === 0" class="text-[11px] leading-relaxed text-amber-600 dark:text-amber-400">
                  提示：价格已就绪，请确认在「账号管理」中已为 {{ card.groupName }} 分组绑定对应平台账号。
                </p>
                <p v-else class="text-[11px] leading-relaxed text-gray-500 dark:text-gray-400">
                  {{ card.enabled ? '保存后客户端将向用户展示脱敏密钥并支持一键复制。' : '当前未开放，客户端不显示此平台密钥。' }}
                </p>
              </div>
            </div>
          </div>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="inline-flex rounded-xl border border-gray-200 bg-white p-1 shadow-sm dark:border-dark-700 dark:bg-dark-800">
            <button
              v-for="section in sectionTabs"
              :key="section.value"
              type="button"
              :class="[
                'rounded-lg px-4 py-2 text-sm font-medium transition-colors',
                activeSection === section.value
                  ? 'bg-primary-600 text-white'
                  : 'text-gray-600 hover:bg-gray-100 hover:text-gray-900 dark:text-gray-300 dark:hover:bg-dark-700 dark:hover:text-white'
              ]"
              @click="activeSection = section.value"
            >
              {{ section.label }}
              <span
                :class="[
                  'ml-1.5 rounded-full px-1.5 py-0.5 text-xs',
                  activeSection === section.value
                    ? 'bg-white/20 text-white'
                    : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
                ]"
              >
                {{ section.count }}
              </span>
            </button>
          </div>

          <div class="flex items-center gap-2">
            <input
              v-model="searchQuery"
              type="text"
              class="input w-64 text-sm"
              placeholder="搜索模型 ID 或名称..."
            />
          </div>
        </div>

        <!-- ==================== Section 1: LLM 倍率配置 ==================== -->
        <div v-show="activeSection === 'llm'" class="card overflow-hidden">
          <div class="border-b border-gray-100 p-5 dark:border-dark-700">
            <div class="flex flex-wrap items-end justify-between gap-4">
              <div class="space-y-1">
                <h3 class="text-base font-semibold text-gray-900 dark:text-white">
                  LLM 倍率配置（{{ activeTierLabel }}）
                </h3>
                <p class="text-xs text-gray-500 dark:text-gray-400">
                  实际扣费 = 渠道官方原价（人民币） × 模型倍率；单个模型未填独立倍率时，自动使用当前等级默认倍率。
                </p>
              </div>

              <div class="flex flex-wrap items-center gap-3">
                <div class="flex items-center gap-2 rounded-lg border border-gray-200 bg-gray-50 px-3 py-2 dark:border-dark-600 dark:bg-dark-700/50">
                  <label class="whitespace-nowrap text-xs font-medium text-gray-700 dark:text-gray-300">
                    等级默认倍率
                  </label>
                  <input
                    :value="currentTierConfig.llm.default_multiplier"
                    type="number"
                    min="0"
                    step="0.05"
                    class="w-24 rounded border border-gray-300 bg-white px-2 py-1 text-right text-sm font-medium text-gray-900 focus:border-primary-500 focus:outline-none dark:border-dark-600 dark:bg-dark-800 dark:text-white"
                    @input="onDefaultMultiplierInput($event)"
                  />
                  <span class="text-xs text-gray-500 dark:text-gray-400">×</span>
                </div>

                <div class="flex items-center gap-2">
                  <input
                    v-model="newLLMModelId"
                    type="text"
                    class="input w-56 text-sm"
                    placeholder="添加自定义 LLM 模型 ID"
                    @keyup.enter="handleAddLLMModel"
                  />
                  <button
                    type="button"
                    class="btn btn-secondary whitespace-nowrap text-sm"
                    @click="handleAddLLMModel"
                  >
                    + 添加模型
                  </button>
                </div>
              </div>
            </div>
          </div>

          <div class="overflow-x-auto">
            <table class="w-full text-left text-sm">
              <thead class="border-b border-gray-100 bg-gray-50 text-xs uppercase text-gray-500 dark:border-dark-700 dark:bg-dark-700/40 dark:text-gray-400">
                <tr>
                  <th class="px-5 py-3">模型名称 / ID</th>
                  <th class="px-4 py-3">启用状态</th>
                  <th class="px-4 py-3">渠道官方原价（每百万 Token）</th>
                  <th class="px-4 py-3">独立倍率</th>
                  <th class="px-4 py-3">实际生效单价（每百万 Token）</th>
                  <th class="px-4 py-3 text-right">操作</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
                <tr
                  v-for="item in filteredLLMModels"
                  :key="item.id"
                  :class="[
                    'hover:bg-gray-50/70 dark:hover:bg-dark-700/30 transition-opacity',
                    !isModelEnabled('llm', item.id) ? 'bg-gray-50/60 opacity-60 dark:bg-dark-800/50' : ''
                  ]"
                >
                  <td class="px-5 py-3.5">
                    <div class="font-medium text-gray-900 dark:text-white">{{ item.label || item.id }}</div>
                    <div class="mt-0.5 flex items-center gap-2 text-xs text-gray-500 dark:text-gray-400">
                      <span class="font-mono">{{ item.id }}</span>
                      <span
                        v-if="item.platform"
                        class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] dark:bg-dark-700"
                      >
                        {{ item.platform }}
                      </span>
                    </div>
                  </td>
                  <td class="px-4 py-3.5">
                    <div class="flex items-center gap-2 whitespace-nowrap">
                      <Toggle
                        :model-value="isModelEnabled('llm', item.id)"
                        @update:model-value="setModelEnabled('llm', item.id, $event)"
                      />
                      <span
                        :class="[
                          'text-xs font-medium',
                          isModelEnabled('llm', item.id)
                            ? 'text-emerald-600 dark:text-emerald-400'
                            : 'text-gray-400 dark:text-gray-500'
                        ]"
                      >
                        {{ isModelEnabled('llm', item.id) ? '已开启' : '已关闭' }}
                      </span>
                    </div>
                  </td>
                  <td class="px-4 py-3.5">
                    <div v-if="item.channel_input_price_per_m !== undefined || item.channel_output_price_per_m !== undefined" class="space-y-0.5 text-xs">
                      <div class="text-gray-700 dark:text-gray-300">
                        输入：{{ formatCny6(item.channel_input_price_per_m) }} / 1M
                      </div>
                      <div class="text-gray-700 dark:text-gray-300">
                        输出：{{ formatCny6(item.channel_output_price_per_m) }} / 1M
                      </div>
                      <span
                        v-if="!item.has_explicit_channel_price"
                        class="inline-block text-[11px] text-amber-600 dark:text-amber-400"
                      >
                        来源：系统内置参考价（建议在渠道定价配置官方原价）
                      </span>
                    </div>
                    <div v-else class="text-xs text-amber-600 dark:text-amber-400">
                      未配置渠道原价，
                      <router-link to="/admin/channels/pricing" class="underline hover:text-amber-700">
                        去配置
                      </router-link>
                    </div>
                  </td>
                  <td class="px-4 py-3.5">
                    <div class="flex items-center gap-2">
                      <input
                        :value="getLLMModelMultiplierInput(item.id)"
                        type="number"
                        min="0"
                        step="0.05"
                        :placeholder="`默认 (${currentTierConfig.llm.default_multiplier})`"
                        class="input w-32 text-right font-mono text-sm"
                        @input="setLLMModelMultiplier(item.id, ($event.target as HTMLInputElement).value)"
                      />
                      <span class="text-xs text-gray-400">×</span>
                    </div>
                  </td>
                  <td class="px-4 py-3.5">
                    <div
                      v-if="item.channel_input_price_per_m !== undefined || item.channel_output_price_per_m !== undefined"
                      class="space-y-0.5 text-xs font-medium text-emerald-700 dark:text-emerald-400"
                    >
                      <div>
                        输入：{{ formatCny6(calcEffectiveLLMPrice(item.channel_input_price_per_m, item.id)) }} / 1M
                      </div>
                      <div>
                        输出：{{ formatCny6(calcEffectiveLLMPrice(item.channel_output_price_per_m, item.id)) }} / 1M
                      </div>
                    </div>
                    <span v-else class="text-xs text-gray-400">
                      倍率 {{ getEffectiveLLMMultiplier(item.id) }}×
                    </span>
                  </td>
                  <td class="px-4 py-3.5 text-right">
                    <button
                      v-if="hasCustomLLMMultiplier(item.id)"
                      type="button"
                      class="text-xs text-gray-500 hover:text-red-600 dark:text-gray-400 dark:hover:text-red-400"
                      @click="clearLLMModelMultiplier(item.id)"
                    >
                      恢复默认
                    </button>
                    <span v-else class="text-xs text-gray-400">跟随默认</span>
                  </td>
                </tr>
                <tr v-if="filteredLLMModels.length === 0">
                  <td colspan="6" class="px-5 py-10 text-center text-sm text-gray-400">
                    暂无匹配的 LLM 模型，可在右上角手动添加模型 ID
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <!-- ==================== Section 2: 图片模型定价（元/张） ==================== -->
        <div v-show="activeSection === 'image'" class="space-y-4">
          <div class="card p-5">
            <div class="flex flex-wrap items-end justify-between gap-4">
              <div class="space-y-1">
                <h3 class="text-base font-semibold text-gray-900 dark:text-white">
                  图片模型定价（{{ activeTierLabel }} · 元/张）
                </h3>
                <p class="text-xs text-gray-500 dark:text-gray-400">
                  常规生图模型按分辨率档位（1K / 2K / 3K / 4K / 8K）以生成图片张数计费。Seedream 5.5 支持 1K / 1.5K / 2K / 3K（1K 与 1.5K 共用 1K 档位，3K 按像素超 600 万单独计费；下游收费统一按此处逻辑模型价目表核算，不随上游官方/特价渠道变化），额外支持配置免费参考图数量与超额参考图单价；
                  <strong class="text-gray-700 dark:text-gray-200">透明图层提取按实际生成图层张数计费（每层 = 1 张对应分辨率生成图）</strong>；
                  <strong class="text-gray-700 dark:text-gray-200">Midjourney V9 按次计费（1K = 四宫格生图/次，4K = 选图放大/次）</strong>。
                </p>
              </div>
              <div class="flex flex-wrap items-center gap-2">
                <input
                  v-model="newImageModelId"
                  type="text"
                  class="input w-56 text-sm"
                  placeholder="添加自定义图片模型 ID"
                  @keyup.enter="handleAddImageModel"
                />
                <button
                  type="button"
                  class="btn btn-secondary whitespace-nowrap text-sm"
                  @click="handleAddImageModel"
                >
                  + 添加图片模型
                </button>
              </div>
            </div>
          </div>

          <div
            v-for="img in filteredImageModels"
            :key="img.id"
            class="card p-5 transition-opacity"
            :class="!isModelEnabled('image', img.id) ? 'opacity-70' : ''"
          >
            <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-100 pb-3 dark:border-dark-700">
              <div class="flex flex-wrap items-center gap-2.5">
                <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
                  {{ img.label || img.id }}
                </h4>
                <span class="rounded bg-gray-100 px-2 py-0.5 font-mono text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                  {{ img.id }}
                </span>
                <span
                  v-if="isMidjourneyImageModel(img.id)"
                  class="rounded-full bg-purple-100 px-2.5 py-0.5 text-xs font-medium text-purple-700 dark:bg-purple-900/30 dark:text-purple-300"
                >
                  按次计费（1K 四宫格生图 / 4K 选图放大）
                </span>
                <span
                  v-if="img.supports_ref_pricing"
                  class="rounded-full bg-indigo-100 px-2.5 py-0.5 text-xs font-medium text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-300"
                >
                  支持参考图张数计费
                </span>
                <span
                  v-if="img.supports_layer"
                  class="rounded-full bg-emerald-100 px-2.5 py-0.5 text-xs font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
                >
                  图层提取按生成张数计费（每层 1 张）
                </span>
              </div>
              <div class="flex items-center gap-2">
                <span
                  :class="[
                    'text-xs font-medium',
                    isModelEnabled('image', img.id)
                      ? 'text-emerald-600 dark:text-emerald-400'
                      : 'text-gray-400 dark:text-gray-500'
                  ]"
                >
                  {{ isModelEnabled('image', img.id) ? '已开启' : '已关闭（客户端不可用）' }}
                </span>
                <Toggle
                  :model-value="isModelEnabled('image', img.id)"
                  @update:model-value="setModelEnabled('image', img.id, $event)"
                />
              </div>
            </div>

            <div class="mt-4 grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
              <div
                v-for="res in img.resolutions"
                :key="`${img.id}-${res}`"
                class="rounded-lg border border-gray-200 bg-gray-50/70 p-3 dark:border-dark-600 dark:bg-dark-700/40"
              >
                <label class="mb-1.5 flex items-center justify-between gap-2 text-xs font-medium text-gray-700 dark:text-gray-300">
                  <span>{{ formatImagePriceLabel(img.id, res) }}</span>
                  <span class="shrink-0 text-gray-400">{{ formatImagePriceUnit(img.id) }}</span>
                </label>
                <div class="relative">
                  <span class="pointer-events-none absolute inset-y-0 left-3 flex items-center text-sm text-gray-400">¥</span>
                  <input
                    :value="getImageResolutionPrice(img.id, res)"
                    type="number"
                    min="0"
                    step="0.01"
                    class="input pl-7 text-right font-mono text-sm"
                    @input="setImageResolutionPrice(img.id, res, ($event.target as HTMLInputElement).value)"
                  />
                </div>
                <p
                  v-if="formatImagePriceSubHint(img.id, res)"
                  class="mt-1.5 text-[11px] text-gray-500 dark:text-gray-400"
                >
                  {{ formatImagePriceSubHint(img.id, res) }}
                </p>
              </div>
            </div>

            <!-- Seedream 5.5 Reference Image Pricing -->
            <div
              v-if="img.supports_ref_pricing"
              class="mt-4 grid grid-cols-1 gap-4 rounded-lg border border-indigo-200 bg-indigo-50/50 p-4 sm:grid-cols-2 dark:border-indigo-800/60 dark:bg-indigo-900/20"
            >
              <div>
                <label class="mb-1.5 flex items-center justify-between text-xs font-medium text-indigo-900 dark:text-indigo-200">
                  <span>免费参考图数量</span>
                  <span class="text-indigo-500 dark:text-indigo-300">张（超过此数量按张计费）</span>
                </label>
                <input
                  :value="getImageFreeRefImages(img.id)"
                  type="number"
                  min="0"
                  step="1"
                  class="input text-right font-mono text-sm"
                  @input="setImageFreeRefImages(img.id, ($event.target as HTMLInputElement).value)"
                />
              </div>
              <div>
                <label class="mb-1.5 flex items-center justify-between text-xs font-medium text-indigo-900 dark:text-indigo-200">
                  <span>超额参考图单价</span>
                  <span class="text-indigo-500 dark:text-indigo-300">元 / 张</span>
                </label>
                <div class="relative">
                  <span class="pointer-events-none absolute inset-y-0 left-3 flex items-center text-sm text-gray-400">¥</span>
                  <input
                    :value="getImageRefPrice(img.id)"
                    type="number"
                    min="0"
                    step="0.01"
                    class="input pl-7 text-right font-mono text-sm"
                    @input="setImageRefPrice(img.id, ($event.target as HTMLInputElement).value)"
                  />
                </div>
              </div>
            </div>
          </div>

          <!-- Fallback wildcard image pricing -->
          <div class="card p-5">
            <div class="mb-3 flex items-center justify-between">
              <div>
                <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
                  兜底默认图片定价（*）
                </h4>
                <p class="text-xs text-gray-500 dark:text-gray-400">
                  未单独配置价格的新增图片模型将自动按此处分辨率单价计费。
                </p>
              </div>
            </div>
            <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-5">
              <div
                v-for="res in allImageResolutions"
                :key="`wildcard-${res}`"
                class="rounded-lg border border-gray-200 bg-gray-50/70 p-3 dark:border-dark-600 dark:bg-dark-700/40"
              >
                <label class="mb-1.5 flex items-center justify-between text-xs font-medium text-gray-700 dark:text-gray-300">
                  <span>{{ res }}</span>
                  <span class="text-gray-400">元 / 张</span>
                </label>
                <div class="relative">
                  <span class="pointer-events-none absolute inset-y-0 left-3 flex items-center text-sm text-gray-400">¥</span>
                  <input
                    :value="getImageResolutionPrice('*', res)"
                    type="number"
                    min="0"
                    step="0.01"
                    class="input pl-7 text-right font-mono text-sm"
                    @input="setImageResolutionPrice('*', res, ($event.target as HTMLInputElement).value)"
                  />
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- ==================== Section 3: 视频模型定价（元/秒 · 元/次） ==================== -->
        <div v-show="activeSection === 'video'" class="space-y-4">
          <div class="card p-5">
            <div class="flex flex-wrap items-end justify-between gap-4">
              <div class="space-y-1">
                <h3 class="text-base font-semibold text-gray-900 dark:text-white">
                  视频模型定价（{{ activeTierLabel }} · 元/秒 · 元/次）
                </h3>
                <p class="text-xs text-gray-500 dark:text-gray-400">
                  常规视频模型按分辨率以秒为单位计费：
                  <strong class="text-gray-700 dark:text-gray-200">无参考视频</strong> = 输出秒数 × 无参考单价；
                  <strong class="text-gray-700 dark:text-gray-200">有参考视频</strong> = (输出秒数 + 四舍五入输入参考视频秒数) × 有参考单价；
                  标注「仅按输出秒数结算」的模型在含参考视频时仅按输出秒数 × 有参考单价结算；
                  <strong class="text-gray-700 dark:text-gray-200">特价视频模型</strong>支持在卡片右上角切换为「按次计费」（按分辨率单次固定单价结算，与时长无关，三档会员同步生效）。
                </p>
              </div>
              <div class="flex flex-wrap items-center gap-2">
                <input
                  v-model="newVideoModelId"
                  type="text"
                  class="input w-56 text-sm"
                  placeholder="添加自定义视频模型 ID"
                  @keyup.enter="handleAddVideoModel"
                />
                <button
                  type="button"
                  class="btn btn-secondary whitespace-nowrap text-sm"
                  @click="handleAddVideoModel"
                >
                  + 添加视频模型
                </button>
              </div>
            </div>
          </div>

          <div
            v-for="vid in filteredVideoModels"
            :key="vid.id"
            class="card overflow-hidden transition-opacity"
            :class="!isModelEnabled('video', vid.id) ? 'opacity-70' : ''"
          >
            <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-5 py-3.5 dark:border-dark-700">
              <div class="flex flex-wrap items-center gap-2.5">
                <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
                  {{ vid.label || vid.id }}
                </h4>
                <span class="rounded bg-gray-100 px-2 py-0.5 font-mono text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                  {{ vid.id }}
                </span>
                <span
                  v-if="vid.output_duration_only_billing && !isVideoPerRequestBilling(vid.id)"
                  class="rounded-full bg-sky-100 px-2.5 py-0.5 text-xs font-medium text-sky-700 dark:bg-sky-900/30 dark:text-sky-300"
                >
                  仅按输出秒数结算
                </span>
                <span
                  v-if="isVideoPerRequestBilling(vid.id)"
                  class="rounded-full bg-amber-100 px-2.5 py-0.5 text-xs font-medium text-amber-700 dark:bg-amber-900/30 dark:text-amber-300"
                >
                  按次计费（不随时长变化）
                </span>
                <span class="text-xs text-gray-400">支持分辨率：{{ vid.resolutions.map(formatVideoResLabel).join(' / ') }}</span>
              </div>
              <div class="flex flex-wrap items-center gap-3">
                <div
                  v-if="supportsPerRequestVideoModel(vid)"
                  class="inline-flex items-center rounded-lg border border-gray-200 bg-gray-100/80 p-0.5 text-xs dark:border-dark-600 dark:bg-dark-800"
                  role="group"
                  :aria-label="`${vid.label || vid.id} 计费方式`"
                >
                  <button
                    type="button"
                    class="rounded-md px-2.5 py-1 font-medium transition-colors"
                    :class="
                      !isVideoPerRequestBilling(vid.id)
                        ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                        : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'
                    "
                    @click="setVideoBillingMode(vid.id, 'per_second')"
                  >
                    按秒计费
                  </button>
                  <button
                    type="button"
                    class="rounded-md px-2.5 py-1 font-medium transition-colors"
                    :class="
                      isVideoPerRequestBilling(vid.id)
                        ? 'bg-amber-500 text-white shadow-sm'
                        : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'
                    "
                    @click="setVideoBillingMode(vid.id, 'per_request')"
                  >
                    按次计费
                  </button>
                </div>
                <div class="flex items-center gap-2">
                  <span
                    :class="[
                      'text-xs font-medium',
                      isModelEnabled('video', vid.id)
                        ? 'text-emerald-600 dark:text-emerald-400'
                        : 'text-gray-400 dark:text-gray-500'
                    ]"
                  >
                    {{ isModelEnabled('video', vid.id) ? '已开启' : '已关闭（客户端不可用）' }}
                  </span>
                  <Toggle
                    :model-value="isModelEnabled('video', vid.id)"
                    @update:model-value="setModelEnabled('video', vid.id, $event)"
                  />
                </div>
              </div>
            </div>

            <div class="overflow-x-auto">
              <table class="w-full text-left text-sm">
                <thead class="bg-gray-50 text-xs text-gray-500 dark:bg-dark-700/40 dark:text-gray-400">
                  <tr>
                    <th class="px-5 py-2.5">分辨率档位</th>
                    <th class="px-4 py-2.5">
                      {{ isVideoPerRequestBilling(vid.id) ? '无参考视频单价（元 / 次）' : '无参考视频单价（元 / 秒）' }}
                    </th>
                    <th class="px-4 py-2.5">
                      {{ isVideoPerRequestBilling(vid.id) ? '有参考视频单价（元 / 次）' : '有参考视频单价（元 / 秒）' }}
                    </th>
                    <th class="px-4 py-2.5">
                      {{ isVideoPerRequestBilling(vid.id) ? '示例参考（按次计费）' : '示例参考（生成 5 秒）' }}
                    </th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
                  <tr v-for="res in vid.resolutions" :key="`${vid.id}-${res}`">
                    <td class="px-5 py-3 font-medium text-gray-900 dark:text-white">
                      {{ formatVideoResLabel(res) }}
                    </td>
                    <td class="px-4 py-3">
                      <div class="relative max-w-[180px]">
                        <span class="pointer-events-none absolute inset-y-0 left-3 flex items-center text-sm text-gray-400">¥</span>
                        <input
                          :value="getVideoPrice(vid.id, res, 'without_video_ref')"
                          type="number"
                          min="0"
                          step="0.001"
                          class="input pl-7 text-right font-mono text-sm"
                          @input="setVideoPrice(vid.id, res, 'without_video_ref', ($event.target as HTMLInputElement).value)"
                        />
                      </div>
                    </td>
                    <td class="px-4 py-3">
                      <div class="relative max-w-[180px]">
                        <span class="pointer-events-none absolute inset-y-0 left-3 flex items-center text-sm text-gray-400">¥</span>
                        <input
                          :value="getVideoPrice(vid.id, res, 'with_video_ref')"
                          type="number"
                          min="0"
                          step="0.001"
                          class="input pl-7 text-right font-mono text-sm"
                          @input="setVideoPrice(vid.id, res, 'with_video_ref', ($event.target as HTMLInputElement).value)"
                        />
                      </div>
                    </td>
                    <td class="px-4 py-3 text-xs text-gray-500 dark:text-gray-400">
                      <template v-if="isVideoPerRequestBilling(vid.id)">
                        无参考：{{ formatVideoExampleCny(getVideoPrice(vid.id, res, 'without_video_ref')) }}/次
                        ·
                        含参考：{{ formatVideoExampleCny(getVideoPrice(vid.id, res, 'with_video_ref')) }}/次
                      </template>
                      <template v-else>
                        无参考：{{ formatVideoExampleCny(getVideoPrice(vid.id, res, 'without_video_ref') * 5) }}
                        ·
                        <template v-if="vid.output_duration_only_billing">
                          含参考(仅按输出5s)：{{ formatVideoExampleCny(getVideoPrice(vid.id, res, 'with_video_ref') * 5) }}
                        </template>
                        <template v-else>
                          含 5s 参考：{{ formatVideoExampleCny(getVideoPrice(vid.id, res, 'with_video_ref') * 10) }}
                        </template>
                      </template>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>

        <!-- ==================== Section 4: 音频模型定价（元/秒 · 元/次） ==================== -->
        <div v-show="activeSection === 'audio'" class="space-y-4">
          <div class="card p-5">
            <div class="flex flex-wrap items-end justify-between gap-4">
              <div class="space-y-1">
                <h3 class="text-base font-semibold text-gray-900 dark:text-white">
                  音频模型定价（{{ activeTierLabel }} · 元/秒 · 元/次）
                </h3>
                <p class="text-xs text-gray-500 dark:text-gray-400">
                  同时支持配音按秒计费与 AI 音乐按次计费，提交时预冻结、失败/取消 100% 全额退款：
                  <strong class="text-gray-700 dark:text-gray-200">按秒模型</strong>（如 Seed Audio 1.5 按实际输出整秒结算，区分无参考视频 / 含参考视频）；
                  <strong class="text-gray-700 dark:text-gray-200">按次模型</strong>（如 Suno V6 / V6.1 按单次请求固定单价结算，包含该次返回的全部音轨版本）。
                </p>
              </div>
              <div class="flex flex-wrap items-center gap-2">
                <input
                  v-model="newAudioModelId"
                  type="text"
                  class="input w-56 text-sm"
                  placeholder="添加自定义音频模型 ID"
                  @keyup.enter="handleAddAudioModel"
                />
                <button
                  type="button"
                  class="btn btn-secondary whitespace-nowrap text-sm"
                  @click="handleAddAudioModel"
                >
                  + 添加音频模型
                </button>
              </div>
            </div>
          </div>

          <div
            v-for="aud in filteredAudioModels"
            :key="aud.id"
            class="card overflow-hidden transition-opacity"
            :class="!isModelEnabled('audio', aud.id) ? 'opacity-70' : ''"
          >
            <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-5 py-3.5 dark:border-dark-700">
              <div class="flex flex-wrap items-center gap-2.5">
                <ModelIcon
                  v-if="aud.id.toLowerCase().includes('suno')"
                  :model="aud.id"
                  size="18px"
                  class="shrink-0"
                />
                <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
                  {{ aud.label || aud.id }}
                </h4>
                <span class="rounded bg-gray-100 px-2 py-0.5 font-mono text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                  {{ aud.id }}
                </span>
                <span
                  v-if="isPerRequestAudioModel(aud)"
                  class="rounded-full bg-rose-100 px-2.5 py-0.5 text-xs font-medium text-rose-700 dark:bg-rose-900/30 dark:text-rose-300"
                >
                  AI 音乐 · 按次计费
                </span>
                <span
                  v-if="aud.voice_count"
                  class="rounded-full bg-sky-100 px-2.5 py-0.5 text-xs font-medium text-sky-700 dark:bg-sky-900/30 dark:text-sky-300"
                >
                  {{ aud.voice_count }} 个官方音色
                </span>
                <span
                  v-if="aud.supports_voice_design"
                  class="rounded-full bg-violet-100 px-2.5 py-0.5 text-xs font-medium text-violet-700 dark:bg-violet-900/30 dark:text-violet-300"
                >
                  音色设计 / 多模态配音
                </span>
              </div>
              <div class="flex items-center gap-2">
                <span
                  :class="[
                    'text-xs font-medium',
                    isModelEnabled('audio', aud.id)
                      ? 'text-emerald-600 dark:text-emerald-400'
                      : 'text-gray-400 dark:text-gray-500'
                  ]"
                >
                  {{ isModelEnabled('audio', aud.id) ? '已开启' : '已关闭（客户端不可用）' }}
                </span>
                <Toggle
                  :model-value="isModelEnabled('audio', aud.id)"
                  @update:model-value="setModelEnabled('audio', aud.id, $event)"
                />
              </div>
            </div>

            <div class="overflow-x-auto">
              <table v-if="isPerRequestAudioModel(aud)" class="w-full text-left text-sm">
                <thead class="bg-gray-50 text-xs text-gray-500 dark:bg-dark-700/40 dark:text-gray-400">
                  <tr>
                    <th class="px-5 py-2.5">计费方式</th>
                    <th class="px-4 py-2.5">单次价格（元 / 次）</th>
                    <th class="px-4 py-2.5">适用场景与计费说明</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
                  <tr>
                    <td class="px-5 py-3 font-medium text-gray-900 dark:text-white">
                      按次生成（price_per_request）
                    </td>
                    <td class="px-4 py-3">
                      <div class="relative max-w-[180px]">
                        <span class="pointer-events-none absolute inset-y-0 left-3 flex items-center text-sm text-gray-400">¥</span>
                        <input
                          :value="getAudioPerRequestPrice(aud.id)"
                          type="number"
                          min="0"
                          step="0.01"
                          class="input pl-7 text-right font-mono text-sm"
                          @input="setAudioPerRequestPrice(aud.id, ($event.target as HTMLInputElement).value)"
                        />
                      </div>
                    </td>
                    <td class="px-4 py-3 text-xs text-gray-500 dark:text-gray-400">
                      灵感纯音乐 / 自定义歌词与风格生成歌曲（含本次返回的全部音轨）· 每次：¥{{ getAudioPerRequestPrice(aud.id).toFixed(2) }}
                    </td>
                  </tr>
                </tbody>
              </table>

              <table v-else class="w-full text-left text-sm">
                <thead class="bg-gray-50 text-xs text-gray-500 dark:bg-dark-700/40 dark:text-gray-400">
                  <tr>
                    <th class="px-5 py-2.5">计费档位</th>
                    <th class="px-4 py-2.5">单价（元 / 秒）</th>
                    <th class="px-4 py-2.5">适用场景与示例参考（输出 15 秒）</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
                  <tr>
                    <td class="px-5 py-3 font-medium text-gray-900 dark:text-white">
                      无参考视频（no_video）
                    </td>
                    <td class="px-4 py-3">
                      <div class="relative max-w-[180px]">
                        <span class="pointer-events-none absolute inset-y-0 left-3 flex items-center text-sm text-gray-400">¥</span>
                        <input
                          :value="getAudioPrice(aud.id, 'no_video')"
                          type="number"
                          min="0"
                          step="0.01"
                          class="input pl-7 text-right font-mono text-sm"
                          @input="setAudioPrice(aud.id, 'no_video', ($event.target as HTMLInputElement).value)"
                        />
                      </div>
                    </td>
                    <td class="px-4 py-3 text-xs text-gray-500 dark:text-gray-400">
                      文本朗读 / 音色设计 / 无视频配音 · 输出 15 秒：¥{{ (getAudioPrice(aud.id, 'no_video') * 15).toFixed(2) }}
                    </td>
                  </tr>
                  <tr>
                    <td class="px-5 py-3 font-medium text-gray-900 dark:text-white">
                      含参考视频（with_video）
                    </td>
                    <td class="px-4 py-3">
                      <div class="relative max-w-[180px]">
                        <span class="pointer-events-none absolute inset-y-0 left-3 flex items-center text-sm text-gray-400">¥</span>
                        <input
                          :value="getAudioPrice(aud.id, 'with_video')"
                          type="number"
                          min="0"
                          step="0.01"
                          class="input pl-7 text-right font-mono text-sm"
                          @input="setAudioPrice(aud.id, 'with_video', ($event.target as HTMLInputElement).value)"
                        />
                      </div>
                    </td>
                    <td class="px-4 py-3 text-xs text-gray-500 dark:text-gray-400">
                      多模态视频配音（带 video_urls）· 输出 15 秒：¥{{ (getAudioPrice(aud.id, 'with_video') * 15).toFixed(2) }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import Toggle from '@/components/common/Toggle.vue'
import ModelIcon from '@/components/common/ModelIcon.vue'
import { useAppStore } from '@/stores/app'
import {
  adminAPI,
  type YingzoAdminAudioModelItem,
  type YingzoAdminImageModelItem,
  type YingzoAdminLLMModelItem,
  type YingzoAdminVideoModelItem,
  type YingzoAudioModelPricing,
  type YingzoClientAPIKeyGroupStatus,
  type YingzoClientAPIKeysConfig,
  type YingzoPricingConfig,
  type YingzoTier,
  type YingzoTierGroupMeta,
  type YingzoTierPricingConfig
} from '@/api/admin'

const appStore = useAppStore()

const loading = ref(true)
const saving = ref(false)
const dirty = ref(false)
const activeTier = ref<YingzoTier>('yingzo')
const activeSection = ref<'llm' | 'image' | 'video' | 'audio'>('llm')
const searchQuery = ref('')
const discountRatio = ref(0.85)
const newLLMModelId = ref('')
const newImageModelId = ref('')
const newVideoModelId = ref('')
const newAudioModelId = ref('')

const allImageResolutions = ['1K', '2K', '3K', '4K', '8K']

const tierTabs: Array<{ value: YingzoTier; label: string; dotClass: string }> = [
  { value: 'yingzo', label: 'yingzo（默认）', dotClass: 'bg-emerald-500' },
  { value: 'vip', label: 'VIP 会员', dotClass: 'bg-amber-500' },
  { value: 'svip', label: 'SVIP 尊享', dotClass: 'bg-purple-500' }
]

const emptyTierConfig = (): YingzoTierPricingConfig => ({
  llm: { default_multiplier: 1, model_multipliers: {} },
  images: {},
  videos: {},
  audios: {}
})

const emptyClientApiKeysConfig = (): YingzoClientAPIKeysConfig => ({
  openai: { enabled: false },
  gemini: { enabled: false },
  claude: { enabled: false },
  require_recharged: false
})

const config = ref<YingzoPricingConfig>({
  version: 1,
  currency: 'CNY',
  tiers: {
    yingzo: emptyTierConfig(),
    vip: emptyTierConfig(),
    svip: emptyTierConfig()
  },
  disabled_models: {
    llm: [],
    images: [],
    videos: [],
    audios: []
  },
  client_api_keys: emptyClientApiKeysConfig()
})

const llmModels = ref<YingzoAdminLLMModelItem[]>([])
const imageModels = ref<YingzoAdminImageModelItem[]>([])
const videoModels = ref<YingzoAdminVideoModelItem[]>([])
const audioModels = ref<YingzoAdminAudioModelItem[]>([])
const tierGroups = ref<YingzoTierGroupMeta[]>([])
const clientApiKeyStatuses = ref<YingzoClientAPIKeyGroupStatus[]>([])

type ClientApiKeySlot = 'openai' | 'gemini' | 'claude'

const clientApiKeysConfig = computed<YingzoClientAPIKeysConfig>(() => {
  return config.value.client_api_keys ?? emptyClientApiKeysConfig()
})

function inferClientSlotForModel(modelId: string, platform?: string): ClientApiKeySlot | '' {
  const normPlatform = (platform || '').trim().toLowerCase()
  if (normPlatform === 'openai') return 'openai'
  if (normPlatform === 'gemini') return 'gemini'
  if (normPlatform === 'anthropic' || normPlatform === 'claude') return 'claude'

  let lower = (modelId || '').trim().toLowerCase()
  const slash = lower.lastIndexOf('/')
  if (slash >= 0 && slash < lower.length - 1) {
    const prefix = lower.slice(0, slash)
    if (prefix === 'openai') return 'openai'
    if (prefix === 'gemini' || prefix === 'google') return 'gemini'
    if (prefix === 'anthropic' || prefix === 'claude') return 'claude'
    lower = lower.slice(slash + 1)
  }
  if (lower.startsWith('claude')) return 'claude'
  if (lower.startsWith('gemini') || lower.startsWith('gemma')) return 'gemini'
  if (
    lower.startsWith('gpt-') ||
    lower.startsWith('gpt5') ||
    lower.startsWith('chatgpt') ||
    lower.startsWith('codex') ||
    lower.startsWith('o1') ||
    lower.startsWith('o3') ||
    lower.startsWith('o4')
  ) {
    return 'openai'
  }
  return ''
}

const clientApiKeyCards = computed(() => {
  const defaultMeta: Array<{ slot: ClientApiKeySlot; label: string; groupName: string }> = [
    { slot: 'openai', label: 'OpenAI', groupName: 'openai' },
    { slot: 'gemini', label: 'Gemini', groupName: 'gemini' },
    { slot: 'claude', label: 'Claude', groupName: 'claude' }
  ]
  const statusMap = new Map<string, YingzoClientAPIKeyGroupStatus>()
  for (const st of clientApiKeyStatuses.value) {
    statusMap.set(st.slot, st)
  }
  const yingzoTier = config.value.tiers.yingzo || emptyTierConfig()
  const disabledSet = new Set((config.value.disabled_models?.llm || []).map((m) => normalizeModelKey(m)))
  const defaultMult = Number(yingzoTier.llm.default_multiplier) || 0
  const explicitMults = yingzoTier.llm.model_multipliers || {}

  return defaultMeta.map((meta) => {
    const st = statusMap.get(meta.slot)
    const enabled = Boolean(clientApiKeysConfig.value[meta.slot]?.enabled)
    let draftPricedCount = 0
    const seen = new Set<string>()
    for (const item of llmModels.value) {
      const slot = inferClientSlotForModel(item.id, item.platform)
      if (slot !== meta.slot) continue
      const key = normalizeModelKey(item.id)
      if (!key || disabledSet.has(key) || seen.has(key)) continue
      seen.add(key)
      const explicitMult = explicitMults[key]
      const hasExplicitMult = typeof explicitMult === 'number' && Number.isFinite(explicitMult) && explicitMult > 0
      const effectiveMult = hasExplicitMult ? explicitMult : defaultMult
      const hasPositiveBase =
        (typeof item.channel_input_price_per_m === 'number' && item.channel_input_price_per_m > 0) ||
        (typeof item.channel_output_price_per_m === 'number' && item.channel_output_price_per_m > 0)
      const priced =
        (item.has_explicit_channel_price && effectiveMult > 0) ||
        hasExplicitMult ||
        (hasPositiveBase && defaultMult > 0 && defaultMult !== 1)
      if (priced) draftPricedCount++
    }
    for (const [k, mult] of Object.entries(explicitMults)) {
      const key = normalizeModelKey(k)
      if (!key || seen.has(key) || disabledSet.has(key)) continue
      if (inferClientSlotForModel(key) !== meta.slot) continue
      if (typeof mult === 'number' && Number.isFinite(mult) && mult > 0) {
        seen.add(key)
        draftPricedCount++
      }
    }
    const effectivePricedCount = Math.max(draftPricedCount, !dirty.value ? (st?.priced_model_count ?? 0) : 0)
    const effectivePriceConfigured = dirty.value
      ? draftPricedCount > 0
      : Boolean(st?.price_configured || draftPricedCount > 0)

    return {
      slot: meta.slot,
      label: st?.label || meta.label,
      groupName: st?.group_name || meta.groupName,
      groupId: st?.group_id ?? 0,
      groupExists: st ? st.group_exists : false,
      groupActive: st ? st.group_active : false,
      activeAccounts: st?.active_accounts ?? 0,
      reason: st?.reason || '',
      enabled,
      effectivePricedCount,
      effectivePriceConfigured
    }
  })
})

function setClientApiKeySlotEnabled(slot: ClientApiKeySlot, val: boolean) {
  if (!config.value.client_api_keys) {
    config.value.client_api_keys = emptyClientApiKeysConfig()
  }
  config.value.client_api_keys[slot] = { enabled: Boolean(val) }
  dirty.value = true
}

function setClientApiKeysRequireRecharged(val: boolean) {
  if (!config.value.client_api_keys) {
    config.value.client_api_keys = emptyClientApiKeysConfig()
  }
  config.value.client_api_keys.require_recharged = Boolean(val)
  dirty.value = true
}

const tierGroupIdMap = computed<Record<YingzoTier, number>>(() => {
  const map: Record<YingzoTier, number> = { yingzo: 0, vip: 0, svip: 0 }
  for (const g of tierGroups.value) {
    map[g.tier] = g.group_id
  }
  return map
})

const activeTierLabel = computed(() => {
  return tierTabs.find((t) => t.value === activeTier.value)?.label ?? activeTier.value
})

const updatedAtLabel = computed(() => {
  if (!config.value.updated_at) return ''
  const d = new Date(config.value.updated_at)
  return Number.isNaN(d.getTime()) ? config.value.updated_at : d.toLocaleString('zh-CN')
})

const currentTierConfig = computed<YingzoTierPricingConfig>(() => {
  return config.value.tiers[activeTier.value] ?? emptyTierConfig()
})

const sectionTabs = computed(() => {
  const llmEnabledCount = llmModels.value.filter((m) => isModelEnabled('llm', m.id)).length
  const imgEnabledCount = imageModels.value.filter((m) => isModelEnabled('image', m.id)).length
  const vidEnabledCount = videoModels.value.filter((m) => isModelEnabled('video', m.id)).length
  const audEnabledCount = audioModels.value.filter((m) => isModelEnabled('audio', m.id)).length
  return [
    { value: 'llm' as const, label: 'LLM 模型倍率', count: `${llmEnabledCount}/${llmModels.value.length}` },
    { value: 'image' as const, label: '图片模型（元/张）', count: `${imgEnabledCount}/${imageModels.value.length}` },
    { value: 'video' as const, label: '视频模型（元/秒）', count: `${vidEnabledCount}/${videoModels.value.length}` },
    { value: 'audio' as const, label: '音频模型（元/秒 · 元/次）', count: `${audEnabledCount}/${audioModels.value.length}` }
  ]
})

const normalizedSearch = computed(() => searchQuery.value.trim().toLowerCase())

const filteredLLMModels = computed(() => {
  const kw = normalizedSearch.value
  if (!kw) return llmModels.value
  return llmModels.value.filter(
    (m) => m.id.toLowerCase().includes(kw) || (m.label || '').toLowerCase().includes(kw)
  )
})

const filteredImageModels = computed(() => {
  const kw = normalizedSearch.value
  if (!kw) return imageModels.value
  return imageModels.value.filter(
    (m) => m.id.toLowerCase().includes(kw) || (m.label || '').toLowerCase().includes(kw)
  )
})

const filteredVideoModels = computed(() => {
  const kw = normalizedSearch.value
  if (!kw) return videoModels.value
  return videoModels.value.filter(
    (m) => m.id.toLowerCase().includes(kw) || (m.label || '').toLowerCase().includes(kw)
  )
})

const filteredAudioModels = computed(() => {
  const kw = normalizedSearch.value
  if (!kw) return audioModels.value
  return audioModels.value.filter(
    (m) => m.id.toLowerCase().includes(kw) || (m.label || '').toLowerCase().includes(kw)
  )
})

function formatCny6(val: number | undefined): string {
  if (val === undefined || !Number.isFinite(val)) return '-'
  const rounded = Math.round(val * 1_000_000) / 1_000_000
  const s = rounded.toFixed(6).replace(/0+$/, '')
  const parts = s.split('.')
  if (parts.length === 1) return `¥${parts[0]}.00`
  if (parts[1].length === 0) return `¥${parts[0]}.00`
  if (parts[1].length === 1) return `¥${parts[0]}.${parts[1]}0`
  return `¥${s}`
}

function formatVideoExampleCny(val: number): string {
  if (!Number.isFinite(val)) return '¥0.00'
  const rounded = Math.round(val * 1000) / 1000
  const normalized = Math.abs(rounded) < 1e-9 ? 0 : rounded
  const s = normalized.toFixed(3)
  return `¥${s.endsWith('0') ? s.slice(0, -1) : s}`
}

function formatVideoResLabel(res: string): string {
  return res.toLowerCase() === '4k' ? '4K' : res.toLowerCase()
}

// Midjourney V9 按次计费（1K = 四宫格生图/次，4K = 选图放大/次）
function isMidjourneyImageModel(modelId: string): boolean {
  return normalizeModelKey(modelId) === 'midjourney-v9'
}

function formatImagePriceLabel(modelId: string, res: string): string {
  if (isMidjourneyImageModel(modelId)) {
    const normalized = res.trim().toUpperCase()
    if (normalized === '1K') return '1K（四宫格生图/次）'
    if (normalized === '4K') return '4K（选图放大/次）'
    return `${res}（按次）`
  }
  if (normalizeModelKey(modelId) === 'seedream-5.5' && res === '1K') {
    return '1K / 1.5K 分辨率'
  }
  return `${res} 分辨率`
}

function formatImagePriceUnit(modelId: string): string {
  return isMidjourneyImageModel(modelId) ? '元 / 次' : '元 / 张'
}

function formatImagePriceSubHint(modelId: string, res: string): string {
  if (!isMidjourneyImageModel(modelId)) return ''
  const normalized = res.trim().toUpperCase()
  if (normalized === '1K') return '首轮生图生成 1K 四宫格单次价格'
  if (normalized === '4K') return '选定象限一键放大至 4K 单次价格'
  return ''
}

function normalizeModelKey(id: string): string {
  return id.trim().toLowerCase()
}

function getDisabledList(modality: 'llm' | 'image' | 'video' | 'audio'): string[] {
  if (!config.value.disabled_models) {
    config.value.disabled_models = { llm: [], images: [], videos: [], audios: [] }
  }
  const bucket =
    modality === 'llm'
      ? 'llm'
      : modality === 'image'
        ? 'images'
        : modality === 'video'
          ? 'videos'
          : 'audios'
  if (!Array.isArray(config.value.disabled_models[bucket])) {
    config.value.disabled_models[bucket] = []
  }
  return config.value.disabled_models[bucket]!
}

function isModelEnabled(modality: 'llm' | 'image' | 'video' | 'audio', modelId: string): boolean {
  const key = normalizeModelKey(modelId)
  if (!key) return true
  return !getDisabledList(modality).includes(key)
}

function setModelEnabled(
  modality: 'llm' | 'image' | 'video' | 'audio',
  modelId: string,
  enabled: boolean
) {
  const key = normalizeModelKey(modelId)
  if (!key) return
  if (!config.value.disabled_models) {
    config.value.disabled_models = { llm: [], images: [], videos: [], audios: [] }
  }
  const bucket =
    modality === 'llm'
      ? 'llm'
      : modality === 'image'
        ? 'images'
        : modality === 'video'
          ? 'videos'
          : 'audios'
  const current = Array.isArray(config.value.disabled_models[bucket]) ? config.value.disabled_models[bucket]! : []
  const next = enabled
    ? current.filter((item) => item !== key)
    : current.includes(key)
      ? current
      : [...current, key]
  config.value.disabled_models[bucket] = next
  dirty.value = true
}

function hasCustomLLMMultiplier(modelId: string): boolean {
  const key = normalizeModelKey(modelId)
  return Object.prototype.hasOwnProperty.call(currentTierConfig.value.llm.model_multipliers, key)
}

function getLLMModelMultiplierInput(modelId: string): string {
  const key = normalizeModelKey(modelId)
  const v = currentTierConfig.value.llm.model_multipliers[key]
  return typeof v === 'number' && Number.isFinite(v) ? String(v) : ''
}

function getEffectiveLLMMultiplier(modelId: string): number {
  const key = normalizeModelKey(modelId)
  const custom = currentTierConfig.value.llm.model_multipliers[key]
  if (typeof custom === 'number' && Number.isFinite(custom) && custom >= 0) {
    return custom
  }
  return currentTierConfig.value.llm.default_multiplier
}

function calcEffectiveLLMPrice(channelPrice: number | undefined, modelId: string): number | undefined {
  if (channelPrice === undefined || !Number.isFinite(channelPrice)) return undefined
  return channelPrice * getEffectiveLLMMultiplier(modelId)
}

function onDefaultMultiplierInput(e: Event) {
  const raw = (e.target as HTMLInputElement).value
  const parsed = Number(raw)
  if (Number.isFinite(parsed) && parsed >= 0) {
    currentTierConfig.value.llm.default_multiplier = parsed
    dirty.value = true
  }
}

function setLLMModelMultiplier(modelId: string, raw: string) {
  const key = normalizeModelKey(modelId)
  const trimmed = raw.trim()
  if (trimmed === '') {
    delete currentTierConfig.value.llm.model_multipliers[key]
    dirty.value = true
    return
  }
  const parsed = Number(trimmed)
  if (Number.isFinite(parsed) && parsed >= 0) {
    currentTierConfig.value.llm.model_multipliers[key] = parsed
    dirty.value = true
  }
}

function clearLLMModelMultiplier(modelId: string) {
  const key = normalizeModelKey(modelId)
  delete currentTierConfig.value.llm.model_multipliers[key]
  dirty.value = true
}

function ensureImageEntry(modelId: string) {
  const key = normalizeModelKey(modelId)
  if (!currentTierConfig.value.images[key]) {
    currentTierConfig.value.images[key] = { resolution_prices: {} }
  }
  if (!currentTierConfig.value.images[key].resolution_prices) {
    currentTierConfig.value.images[key].resolution_prices = {}
  }
  return currentTierConfig.value.images[key]
}

function getImageResolutionPrice(modelId: string, res: string): number {
  const key = normalizeModelKey(modelId)
  const cur = currentTierConfig.value.images[key]?.resolution_prices?.[res]
  if (typeof cur === 'number' && Number.isFinite(cur)) return cur
  const fallback = config.value.tiers.yingzo?.images?.[key]?.resolution_prices?.[res]
  if (typeof fallback === 'number' && Number.isFinite(fallback)) return fallback
  if (key === 'seedream-5.5') {
    const upper = res.trim().toUpperCase()
    if (upper === '1K') return 0.25
    if (upper === '2K') return 0.45
    if (upper === '3K') return 0.65
  }
  if (key === '*') {
    const upper = res.trim().toUpperCase()
    if (upper === '1K') return 0.3
    if (upper === '2K') return 0.5
    if (upper === '3K') return 0.7
    if (upper === '4K') return 0.9
    if (upper === '8K') return 1.8
  }
  return 0
}

function setImageResolutionPrice(modelId: string, res: string, raw: string) {
  const parsed = Number(raw)
  if (!Number.isFinite(parsed) || parsed < 0) return
  const entry = ensureImageEntry(modelId)
  entry.resolution_prices[res] = parsed
  dirty.value = true
}

function getImageRefPrice(modelId: string): number {
  const key = normalizeModelKey(modelId)
  const cur = currentTierConfig.value.images[key]?.ref_image_price
  if (typeof cur === 'number' && Number.isFinite(cur)) return cur
  const fallback = config.value.tiers.yingzo?.images?.[key]?.ref_image_price
  return typeof fallback === 'number' && Number.isFinite(fallback) ? fallback : 0.05
}

function setImageRefPrice(modelId: string, raw: string) {
  const parsed = Number(raw)
  if (!Number.isFinite(parsed) || parsed < 0) return
  const entry = ensureImageEntry(modelId)
  entry.ref_image_price = parsed
  dirty.value = true
}

function getImageFreeRefImages(modelId: string): number {
  const key = normalizeModelKey(modelId)
  const cur = currentTierConfig.value.images[key]?.free_ref_images
  if (typeof cur === 'number' && Number.isFinite(cur)) return Math.max(0, Math.floor(cur))
  const fallback = config.value.tiers.yingzo?.images?.[key]?.free_ref_images
  return typeof fallback === 'number' && Number.isFinite(fallback) ? Math.max(0, Math.floor(fallback)) : 0
}

function setImageFreeRefImages(modelId: string, raw: string) {
  const parsed = Math.floor(Number(raw))
  if (!Number.isFinite(parsed) || parsed < 0) return
  const entry = ensureImageEntry(modelId)
  entry.free_ref_images = parsed
  dirty.value = true
}

function ensureVideoEntry(modelId: string, tier: YingzoTier = activeTier.value) {
  const key = normalizeModelKey(modelId)
  const tierCfg = config.value.tiers[tier]
  if (!tierCfg.videos[key]) {
    tierCfg.videos[key] = { resolution_prices: {} }
  }
  if (!tierCfg.videos[key].resolution_prices) {
    tierCfg.videos[key].resolution_prices = {}
  }
  return tierCfg.videos[key]
}

function supportsPerRequestVideoModel(target: YingzoAdminVideoModelItem | string): boolean {
  if (typeof target !== 'string') {
    return Boolean(target.supports_per_request_billing) || normalizeModelKey(target.id).endsWith('-eco')
  }
  const key = normalizeModelKey(target)
  const meta = videoModels.value.find((m) => normalizeModelKey(m.id) === key)
  if (meta?.supports_per_request_billing) return true
  return key.endsWith('-eco')
}

function getVideoBillingMode(modelId: string): 'per_second' | 'per_request' {
  const key = normalizeModelKey(modelId)
  if (!supportsPerRequestVideoModel(key)) return 'per_second'
  const cur = currentTierConfig.value.videos[key]?.billing_mode
  if (cur === 'per_request' || cur === 'per_second') return cur
  const fallback = config.value.tiers.yingzo?.videos?.[key]?.billing_mode
  if (fallback === 'per_request') return 'per_request'
  return 'per_second'
}

function isVideoPerRequestBilling(modelId: string): boolean {
  return getVideoBillingMode(modelId) === 'per_request'
}

function setVideoBillingMode(modelId: string, mode: 'per_second' | 'per_request') {
  const key = normalizeModelKey(modelId)
  if (!supportsPerRequestVideoModel(key)) return
  // 同一特价模型的计费方式在三档会员同步生效，各档仍独立保留各自单价
  for (const tier of ['yingzo', 'vip', 'svip'] as YingzoTier[]) {
    const entry = ensureVideoEntry(key, tier)
    entry.billing_mode = mode
  }
  dirty.value = true
}

function getVideoPrice(
  modelId: string,
  res: string,
  field: 'without_video_ref' | 'with_video_ref'
): number {
  const key = normalizeModelKey(modelId)
  const nr = res.toLowerCase()
  const cur = currentTierConfig.value.videos[key]?.resolution_prices?.[nr]?.[field]
  if (typeof cur === 'number' && Number.isFinite(cur)) return cur
  const fallback = config.value.tiers.yingzo?.videos?.[key]?.resolution_prices?.[nr]?.[field]
  if (typeof fallback === 'number' && Number.isFinite(fallback)) return fallback
  return field === 'with_video_ref' ? 0.7 : 1.0
}

function setVideoPrice(
  modelId: string,
  res: string,
  field: 'without_video_ref' | 'with_video_ref',
  raw: string
) {
  const parsed = Number(raw)
  if (!Number.isFinite(parsed) || parsed < 0) return
  const nr = res.toLowerCase()
  const entry = ensureVideoEntry(modelId)
  if (!entry.resolution_prices[nr]) {
    entry.resolution_prices[nr] = {
      without_video_ref: getVideoPrice(modelId, nr, 'without_video_ref'),
      with_video_ref: getVideoPrice(modelId, nr, 'with_video_ref')
    }
  }
  entry.resolution_prices[nr][field] = parsed
  dirty.value = true
}

function isPerRequestAudioModel(target: YingzoAdminAudioModelItem | string): boolean {
  if (typeof target !== 'string') {
    if (target.billing_mode === 'per_request' || target.supports_music_generation) {
      return true
    }
    return normalizeModelKey(target.id).startsWith('suno-')
  }
  const key = normalizeModelKey(target)
  const meta = audioModels.value.find((m) => normalizeModelKey(m.id) === key)
  if (meta) {
    return meta.billing_mode === 'per_request' || Boolean(meta.supports_music_generation)
  }
  return key.startsWith('suno-')
}

function defaultAudioPerRequestPrice(modelId: string): number {
  const key = normalizeModelKey(modelId)
  if (key === 'suno-v6.1') return 1.0
  return 0.8
}

function ensureAudioEntry(modelId: string) {
  const key = normalizeModelKey(modelId)
  if (!currentTierConfig.value.audios) {
    currentTierConfig.value.audios = {}
  }
  if (!currentTierConfig.value.audios[key]) {
    if (isPerRequestAudioModel(modelId)) {
      currentTierConfig.value.audios[key] = {
        price_per_request: getAudioPerRequestPrice(modelId)
      }
    } else {
      currentTierConfig.value.audios[key] = {
        no_video: getAudioPrice(modelId, 'no_video'),
        with_video: getAudioPrice(modelId, 'with_video')
      }
    }
  }
  return currentTierConfig.value.audios[key]
}

function getAudioPerRequestPrice(modelId: string): number {
  const key = normalizeModelKey(modelId)
  const cur = currentTierConfig.value.audios?.[key]?.price_per_request
  if (typeof cur === 'number' && Number.isFinite(cur)) return cur
  const fallback = config.value.tiers.yingzo?.audios?.[key]?.price_per_request
  if (typeof fallback === 'number' && Number.isFinite(fallback)) return fallback
  return defaultAudioPerRequestPrice(modelId)
}

function setAudioPerRequestPrice(modelId: string, raw: string) {
  const parsed = Number(raw)
  if (!Number.isFinite(parsed) || parsed < 0) return
  const entry = ensureAudioEntry(modelId)
  entry.price_per_request = parsed
  dirty.value = true
}

function getAudioPrice(modelId: string, field: 'no_video' | 'with_video'): number {
  const key = normalizeModelKey(modelId)
  const cur = currentTierConfig.value.audios?.[key]?.[field]
  if (typeof cur === 'number' && Number.isFinite(cur)) return cur
  const fallback = config.value.tiers.yingzo?.audios?.[key]?.[field]
  if (typeof fallback === 'number' && Number.isFinite(fallback)) return fallback
  return field === 'with_video' ? 0.1 : 0.05
}

function setAudioPrice(modelId: string, field: 'no_video' | 'with_video', raw: string) {
  const parsed = Number(raw)
  if (!Number.isFinite(parsed) || parsed < 0) return
  const entry = ensureAudioEntry(modelId)
  entry[field] = parsed
  dirty.value = true
}

function handleAddLLMModel() {
  const id = newLLMModelId.value.trim()
  if (!id) return
  const lower = id.toLowerCase()
  if (!llmModels.value.some((m) => m.id.toLowerCase() === lower)) {
    llmModels.value.unshift({
      id,
      label: id,
      has_explicit_channel_price: false
    })
  }
  if (!hasCustomLLMMultiplier(id)) {
    currentTierConfig.value.llm.model_multipliers[lower] = currentTierConfig.value.llm.default_multiplier
  }
  newLLMModelId.value = ''
  dirty.value = true
}

function handleAddImageModel() {
  const id = newImageModelId.value.trim().toLowerCase()
  if (!id) return
  const isMj = id === 'midjourney-v9'
  const isSeedream55 = id === 'seedream-5.5'
  if (!imageModels.value.some((m) => m.id.toLowerCase() === id)) {
    imageModels.value.push({
      id,
      label: isMj ? 'Midjourney V9' : isSeedream55 ? 'Seedream 5.5' : id,
      resolutions: isMj ? ['1K', '4K'] : isSeedream55 ? ['1K', '2K', '3K'] : ['1K', '2K', '4K', '8K'],
      supports_ref_pricing: isSeedream55,
      supports_layer: isSeedream55
    })
  }
  const entry = ensureImageEntry(id)
  if (Object.keys(entry.resolution_prices).length === 0) {
    entry.resolution_prices = isMj
      ? { '1K': 0.3, '4K': 0.6 }
      : isSeedream55
        ? { '1K': 0.25, '2K': 0.45, '3K': 0.65 }
        : { '1K': 0.3, '2K': 0.5, '4K': 0.9, '8K': 1.8 }
  }
  if (isSeedream55) {
    if (entry.ref_image_price === undefined) entry.ref_image_price = 0.05
    if (entry.free_ref_images === undefined) entry.free_ref_images = 0
  }
  newImageModelId.value = ''
  dirty.value = true
}

function handleAddVideoModel() {
  const id = newVideoModelId.value.trim().toLowerCase()
  if (!id) return
  const isKlingEco = id === 'kling-4.5-preview-eco'
  const isHappyWanEco = id === 'happywan-eco'
  const isHappyWanPrimeEco = id === 'happywan-prime-eco'
  const isSeedance26Eco = id === 'seedance-2.6-eco'
  const isSeedance26FlashEco = id === 'seedance-2.6-flash-eco'
  const isMagi25Eco = id === 'magi-2.5-eco'
  const isEco =
    isKlingEco ||
    isHappyWanEco ||
    isHappyWanPrimeEco ||
    isSeedance26Eco ||
    isSeedance26FlashEco ||
    isMagi25Eco ||
    id.endsWith('-eco')
  if (!videoModels.value.some((m) => m.id.toLowerCase() === id)) {
    videoModels.value.push({
      id,
      label: isKlingEco
        ? 'Kling 4.5 Preview 特价'
        : isHappyWanEco
          ? 'HappyWan 特价'
          : isHappyWanPrimeEco
            ? 'HappyWan Prime 特价'
            : isSeedance26Eco
              ? 'Seedance 2.6 特价'
              : isSeedance26FlashEco
                ? 'Seedance 2.6 Flash 特价'
                : isMagi25Eco
                  ? 'Magi-2.5 特价'
                  : id,
      resolutions: isKlingEco
        ? ['480p', '1080p']
        : isHappyWanEco || isHappyWanPrimeEco || isSeedance26FlashEco
          ? ['480p', '720p', '1080p']
          : isSeedance26Eco
            ? ['720p', '1080p', '4k']
            : isMagi25Eco
              ? ['1080p']
              : ['480p', '720p', '1080p', '4k'],
      ...(isSeedance26Eco || isSeedance26FlashEco ? { output_duration_only_billing: true } : {}),
      ...(isEco ? { supports_per_request_billing: true } : {})
    })
  }
  const entry = ensureVideoEntry(id)
  if (Object.keys(entry.resolution_prices).length === 0) {
    entry.resolution_prices = isKlingEco
      ? {
          '480p': { without_video_ref: 0.25, with_video_ref: 0.25 },
          '1080p': { without_video_ref: 0.75, with_video_ref: 0.75 }
        }
      : isHappyWanEco
        ? {
            '480p': { without_video_ref: 0.15, with_video_ref: 0.15 },
            '720p': { without_video_ref: 0.3, with_video_ref: 0.3 },
            '1080p': { without_video_ref: 0.5, with_video_ref: 0.5 }
          }
        : isHappyWanPrimeEco
          ? {
              '480p': { without_video_ref: 0.12, with_video_ref: 0.12 },
              '720p': { without_video_ref: 0.24, with_video_ref: 0.24 },
              '1080p': { without_video_ref: 0.42, with_video_ref: 0.42 }
            }
          : isSeedance26Eco
            ? {
                '720p': { without_video_ref: 0.2, with_video_ref: 0.3 },
                '1080p': { without_video_ref: 0.7, with_video_ref: 1.4 },
                '4k': { without_video_ref: 1.2, with_video_ref: 2.4 }
              }
            : isSeedance26FlashEco
              ? {
                  '480p': { without_video_ref: 0.04, with_video_ref: 0.08 },
                  '720p': { without_video_ref: 0.06, with_video_ref: 0.12 },
                  '1080p': { without_video_ref: 0.25, with_video_ref: 0.5 }
                }
              : isMagi25Eco
                ? {
                    '1080p': { without_video_ref: 0.6, with_video_ref: 0.6 }
                  }
                : {
                    '480p': { without_video_ref: 0.7, with_video_ref: 0.5 },
                    '720p': { without_video_ref: 1.0, with_video_ref: 0.7 },
                    '1080p': { without_video_ref: 1.8, with_video_ref: 1.2 },
                    '4k': { without_video_ref: 3.2, with_video_ref: 2.2 }
                  }
  }
  newVideoModelId.value = ''
  dirty.value = true
}

function handleAddAudioModel() {
  const id = newAudioModelId.value.trim().toLowerCase()
  if (!id) return
  const isSuno = id.startsWith('suno-')
  if (!audioModels.value.some((m) => m.id.toLowerCase() === id)) {
    audioModels.value.push({
      id,
      label: id === 'suno-v6' ? 'Suno V6' : id === 'suno-v6.1' ? 'Suno V6.1' : id,
      billing_mode: isSuno ? 'per_request' : 'per_second',
      ...(isSuno ? { supports_music_generation: true } : {})
    })
  }
  ensureAudioEntry(id)
  newAudioModelId.value = ''
  dirty.value = true
}

function roundPrice(v: number, digits = 4): number {
  const factor = Math.pow(10, digits)
  return Math.round(v * factor) / factor
}

function applyDiscountFromDefault() {
  if (activeTier.value === 'yingzo') return
  const ratio = Number(discountRatio.value)
  if (!Number.isFinite(ratio) || ratio <= 0) {
    appStore.showError('请输入大于 0 的比例系数')
    return
  }
  const base = config.value.tiers.yingzo
  if (!base) return
  const target: YingzoTierPricingConfig = {
    llm: {
      default_multiplier: roundPrice(base.llm.default_multiplier * ratio, 4),
      model_multipliers: {}
    },
    images: {},
    videos: {},
    audios: {}
  }
  for (const [k, v] of Object.entries(base.llm.model_multipliers || {})) {
    target.llm.model_multipliers[k] = roundPrice(v * ratio, 4)
  }
  for (const [modelKey, img] of Object.entries(base.images || {})) {
    const resPrices: Record<string, number> = {}
    for (const [res, price] of Object.entries(img.resolution_prices || {})) {
      resPrices[res] = roundPrice(price * ratio, 2)
    }
    if (normalizeModelKey(modelKey) === 'seedream-5.5' && resPrices['3K'] === undefined) {
      resPrices['3K'] = roundPrice(0.65 * ratio, 2)
    }
    if (normalizeModelKey(modelKey) === '*' && resPrices['3K'] === undefined) {
      resPrices['3K'] = roundPrice(0.7 * ratio, 2)
    }
    target.images[modelKey] = {
      resolution_prices: resPrices,
      ...(img.ref_image_price !== undefined ? { ref_image_price: roundPrice(img.ref_image_price * ratio, 2) } : {}),
      ...(img.free_ref_images !== undefined ? { free_ref_images: img.free_ref_images } : {})
    }
  }
  for (const [modelKey, vid] of Object.entries(base.videos || {})) {
    const resPrices: Record<string, { without_video_ref: number; with_video_ref: number }> = {}
    for (const [res, p] of Object.entries(vid.resolution_prices || {})) {
      resPrices[res] = {
        without_video_ref: roundPrice(p.without_video_ref * ratio, 3),
        with_video_ref: roundPrice(p.with_video_ref * ratio, 3)
      }
    }
    target.videos[modelKey] = {
      ...(vid.billing_mode ? { billing_mode: vid.billing_mode } : {}),
      resolution_prices: resPrices
    }
  }
  for (const [modelKey, aud] of Object.entries(base.audios || {})) {
    const nextAud: YingzoAudioModelPricing = {}
    if (typeof aud.price_per_request === 'number' && Number.isFinite(aud.price_per_request)) {
      nextAud.price_per_request = roundPrice(aud.price_per_request * ratio, 2)
    }
    if (typeof aud.no_video === 'number' && Number.isFinite(aud.no_video)) {
      nextAud.no_video = roundPrice(aud.no_video * ratio, 4)
    }
    if (typeof aud.with_video === 'number' && Number.isFinite(aud.with_video)) {
      nextAud.with_video = roundPrice(aud.with_video * ratio, 4)
    }
    target.audios[modelKey] = nextAud
  }
  config.value.tiers[activeTier.value] = target
  dirty.value = true
  appStore.showSuccess(`已按 yingzo 默认档 × ${ratio} 填充 ${activeTierLabel.value}，请确认后点击「保存全部配置」`)
}

function hydrateConfig(raw: YingzoPricingConfig): YingzoPricingConfig {
  const tiers: Record<YingzoTier, YingzoTierPricingConfig> = {
    yingzo: emptyTierConfig(),
    vip: emptyTierConfig(),
    svip: emptyTierConfig()
  }
  for (const t of ['yingzo', 'vip', 'svip'] as YingzoTier[]) {
    const src = raw?.tiers?.[t]
    tiers[t] = {
      llm: {
        default_multiplier: typeof src?.llm?.default_multiplier === 'number' ? src.llm.default_multiplier : 1,
        model_multipliers: { ...(src?.llm?.model_multipliers || {}) }
      },
      images: JSON.parse(JSON.stringify(src?.images || {})),
      videos: JSON.parse(JSON.stringify(src?.videos || {})),
      audios: JSON.parse(JSON.stringify(src?.audios || {}))
    }
  }
  return {
    version: raw?.version || 1,
    currency: 'CNY',
    updated_at: raw?.updated_at,
    tiers,
    disabled_models: {
      llm: (raw?.disabled_models?.llm || []).map((id) => normalizeModelKey(id)).filter(Boolean),
      images: (raw?.disabled_models?.images || []).map((id) => normalizeModelKey(id)).filter(Boolean),
      videos: (raw?.disabled_models?.videos || []).map((id) => normalizeModelKey(id)).filter(Boolean),
      audios: (raw?.disabled_models?.audios || []).map((id) => normalizeModelKey(id)).filter(Boolean)
    },
    client_api_keys: {
      openai: { enabled: Boolean(raw?.client_api_keys?.openai?.enabled) },
      gemini: { enabled: Boolean(raw?.client_api_keys?.gemini?.enabled) },
      claude: { enabled: Boolean(raw?.client_api_keys?.claude?.enabled) },
      require_recharged: Boolean(raw?.client_api_keys?.require_recharged)
    }
  }
}

async function loadData() {
  loading.value = true
  try {
    const res = await adminAPI.yingzoPricing.getConfig()
    config.value = hydrateConfig(res.config)
    llmModels.value = res.llm_models || []
    imageModels.value = res.image_models || []
    videoModels.value = res.video_models || []
    audioModels.value = res.audio_models || []
    tierGroups.value = res.tier_groups || []
    clientApiKeyStatuses.value = res.client_api_key_statuses || []
    dirty.value = false
  } catch (error: unknown) {
    const msg =
      (error as { response?: { data?: { message?: string } }; message?: string })?.response?.data?.message ||
      (error as { message?: string })?.message ||
      '加载 WauleFlow 价格配置失败'
    appStore.showError(msg)
  } finally {
    loading.value = false
  }
}

async function handleSave() {
  saving.value = true
  try {
    const saved = await adminAPI.yingzoPricing.updateConfig(config.value)
    config.value = hydrateConfig(saved)
    dirty.value = false
    appStore.showSuccess('WauleFlow 模型价格配置已保存并立即生效')
    await loadData()
  } catch (error: unknown) {
    const msg =
      (error as { response?: { data?: { message?: string } }; message?: string })?.response?.data?.message ||
      (error as { message?: string })?.message ||
      '保存价格配置失败'
    appStore.showError(msg)
  } finally {
    saving.value = false
  }
}

onMounted(() => {
  loadData()
})
</script>
