<template>
  <div class="siteShell">
    <siteHeader />

    <main class="downloadMain">
      <div class="container">
        <div class="downloadHero">
          <span class="sectionKicker">WAULEFLOW DESKTOP</span>
          <h1>下载 WauleFlow 桌面客户端</h1>
          <p>
            完整的画布工作流、3D 白模预演、智能 Agent 与本地工作区，支持安装后接入官方网关自动更新。
          </p>
        </div>

        <div v-if="loadError" class="errorBanner" role="alert">
          <span>暂时无法读取最新版本信息（{{ loadError }}）</span>
          <button type="button" class="retryButton" @click="loadLatest">重试</button>
        </div>

        <div class="platformGrid">
          <article
            v-for="card in platformCards"
            :key="card.target"
            class="platformCard"
            :class="{ recommended: card.recommended }"
          >
            <div class="cardTop">
              <div class="osBadge">
                <svg
                  v-if="card.target === 'macos-arm64'"
                  width="22"
                  height="22"
                  viewBox="0 0 24 24"
                  fill="currentColor"
                  aria-hidden="true"
                >
                  <path d="M18.71 19.5c-.83 1.24-1.71 2.45-3.05 2.47-1.34.03-1.77-.79-3.29-.79-1.53 0-2 .77-3.27.82-1.31.05-2.3-1.32-3.14-2.53C4.25 17 2.94 12.45 4.7 9.39c.87-1.52 2.43-2.48 4.12-2.51 1.28-.02 2.5.87 3.29.87.78 0 2.26-1.07 3.81-.91.65.03 2.47.26 3.64 1.98-.09.06-2.17 1.28-2.15 3.81.03 3.02 2.65 4.03 2.68 4.04-.03.07-.42 1.44-1.38 2.83M15.97 6.33c.64-.78 1.08-1.86.96-2.94-.93.04-2.06.62-2.72 1.4-.58.68-1.1 1.79-.96 2.84 1.04.08 2.09-.52 2.72-1.3" />
                </svg>
                <svg
                  v-else
                  width="20"
                  height="20"
                  viewBox="0 0 24 24"
                  fill="currentColor"
                  aria-hidden="true"
                >
                  <path d="M3 5.55L10.35 4.5v7.05H3V5.55zm0 12.9l7.35 1.05v-7H3v5.95zm8.25 1.18L21 21v-8.45h-9.75v7.08zm0-15.26v7.18H21V3l-9.75 1.37z" />
                </svg>
              </div>
              <span v-if="card.recommended" class="recommendedPill">当前设备推荐</span>
              <span v-else class="archPill">{{ card.shortArch }}</span>
            </div>

            <div class="platformTitleRow">
              <h2>{{ card.name }}</h2>
              <span v-if="card.release?.available && card.release.version" class="versionBadge">
                v{{ card.release.version }}
              </span>
            </div>

            <p class="platformDesc">{{ card.description }}</p>

            <div class="downloadAction">
              <a
                v-if="card.release?.available && card.release.download_url"
                :href="card.release.download_url"
                class="downloadBtn"
                :class="{ primary: card.recommended }"
              >
                <span>{{ card.downloadLabel }}</span>
                <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                  <path d="M8 2.5v8.25m0 0L4.5 7.25M8 10.75l3.5-3.5M3 13.5h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              </a>
              <span v-else class="downloadBtn disabled">
                <span>{{ loading ? '正在读取最新版本…' : '当前平台暂未发布' }}</span>
              </span>
            </div>

            <div class="releaseMeta">
              <div class="metaLine">{{ card.requirement }}</div>

              <div v-if="loading" class="metaSkeleton" aria-hidden="true"></div>

              <template v-else-if="card.release?.available">
                <div class="metaLine fileMeta">
                  <span>{{ card.release.filename }}</span>
                  <span v-if="card.release.size_bytes">· {{ formatBytes(card.release.size_bytes) }}</span>
                  <span v-if="card.release.published_at">· {{ formatDate(card.release.published_at) }}</span>
                </div>

                <div v-if="card.release.sha256" class="checksumBar">
                  <span class="checksumCode" :title="card.release.sha256">
                    SHA-256: {{ card.release.sha256.slice(0, 14) }}…{{ card.release.sha256.slice(-8) }}
                  </span>
                  <button
                    type="button"
                    class="copyButton"
                    @click="copyChecksum(card.release.sha256!, card.target)"
                  >
                    {{ copiedTarget === card.target ? '已复制' : '复制' }}
                  </button>
                </div>
              </template>

              <div v-else class="metaLine muted">
                安装包发布后将自动显示在此处。
              </div>
            </div>

            <div v-if="card.release?.available && card.release.release_notes" class="notesBlock">
              <span class="notesTitle">更新说明</span>
              <p class="notesContent">{{ card.release.release_notes }}</p>
            </div>
          </article>
        </div>

        <!-- 安装与更新说明 -->
        <section id="install-guide" class="guideSection">
          <div class="guideHead">
            <span class="sectionKicker">INSTALLATION &amp; UPDATES</span>
            <h2>安装与更新说明</h2>
          </div>

          <div class="guideGrid">
            <div class="guideCard">
              <h3>macOS 安装指引</h3>
              <ul>
                <li>要求 macOS 14 及以上版本，适用于 M1 / M2 / M3 / M4 等 Apple Silicon 芯片设备。</li>
                <li>下载 `.dmg` 或 `.pkg` 后双击安装，将 WauleFlow 放入「应用程序」即可使用。</li>
                <li>应用数据保存在安装目录旁的独立数据目录中，覆盖升级不丢失本地配置与工作区项目。</li>
              </ul>
            </div>

            <div class="guideCard">
              <h3>Windows 安装与在线更新</h3>
              <ul>
                <li>要求 Windows 10 / 11 64 位系统（x64），运行窗口依赖系统自带 WebView2 组件。</li>
                <li>双击 `.exe` 安装向导完成安装，首次安装将自动下载并校验所需的运行环境。</li>
                <li>后续新版本发布时，可在客户端「设置 → 关于」中直接检查并应用增量更新。</li>
              </ul>
            </div>
          </div>
        </section>
      </div>
    </main>

    <siteFooter />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import siteHeader from '@/components/site/siteHeader.vue'
import siteFooter from '@/components/site/siteFooter.vue'
import {
  getPublicLatestClientReleases,
  type ClientTarget,
  type PublicClientReleasesResponse,
  type PublicClientReleaseTarget
} from '@/api/admin/clientReleases'

const loading = ref(true)
const loadError = ref('')
const latest = ref<PublicClientReleasesResponse | null>(null)
const copiedTarget = ref<ClientTarget | null>(null)

function detectPreferredTarget(): ClientTarget {
  if (typeof navigator === 'undefined') return 'macos-arm64'
  const ua = `${navigator.userAgent} ${navigator.platform || ''}`.toLowerCase()
  if (ua.includes('win')) return 'win-x64'
  return 'macos-arm64'
}

const preferredTarget = detectPreferredTarget()

const platformCards = computed<
  Array<{
    target: ClientTarget
    name: string
    shortArch: string
    description: string
    requirement: string
    downloadLabel: string
    recommended: boolean
    release?: PublicClientReleaseTarget
  }>
>(() => {
  const mac = latest.value?.macos_arm64
  const win = latest.value?.win_x64
  return [
    {
      target: 'macos-arm64',
      name: 'macOS',
      shortArch: 'Apple Silicon',
      description: '为 Apple Silicon 原生构建的桌面工作台，支持流畅画布缩放、白模预演与一键更新。',
      requirement: 'macOS 14+ · Apple Silicon (M 系列芯片)',
      downloadLabel: mac?.kind === 'pkg' ? '下载 macOS 安装包 (.pkg)' : '下载 macOS 安装包 (.dmg)',
      recommended: preferredTarget === 'macos-arm64',
      release: mac
    },
    {
      target: 'win-x64',
      name: 'Windows',
      shortArch: 'Windows x64',
      description: '提供完整的多模态节点工作流、3D 预演与团队协作能力，支持应用内自动检查更新。',
      requirement: 'Windows 10 / 11 · 64 位 (x64)',
      downloadLabel: '下载 Windows 安装包 (.exe)',
      recommended: preferredTarget === 'win-x64',
      release: win
    }
  ]
})

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return ''
  const units = ['B', 'KB', 'MB', 'GB']
  let val = bytes
  let idx = 0
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  return `${val.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`
}

function formatDate(iso?: string): string {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

async function copyChecksum(sha256: string, target: ClientTarget): Promise<void> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(sha256)
    } else {
      const textarea = document.createElement('textarea')
      textarea.value = sha256
      textarea.style.position = 'fixed'
      textarea.style.opacity = '0'
      document.body.appendChild(textarea)
      textarea.select()
      document.execCommand('copy')
      document.body.removeChild(textarea)
    }
    copiedTarget.value = target
    window.setTimeout(() => {
      if (copiedTarget.value === target) copiedTarget.value = null
    }, 2000)
  } catch {
    // 忽略剪贴板权限拒绝
  }
}

async function loadLatest(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    latest.value = await getPublicLatestClientReleases()
  } catch (error) {
    loadError.value = error instanceof Error ? error.message : '网络异常'
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void loadLatest()
})
</script>

<style scoped>
.siteShell {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  background: #ffffff;
  color: #0e1116;
  color-scheme: light;
  font-family: 'SF Pro Display', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', -apple-system, BlinkMacSystemFont, 'Inter', system-ui, sans-serif;
  -webkit-font-smoothing: antialiased;
}

.siteShell *,
.siteShell *::before,
.siteShell *::after {
  box-sizing: border-box;
}

.downloadMain {
  flex: 1;
  padding: 76px 0 96px;
}

.container {
  max-width: 1160px;
  margin: 0 auto;
  padding: 0 28px;
}

.downloadHero {
  max-width: 680px;
}

.sectionKicker {
  display: inline-block;
  font-family: 'SF Mono', ui-monospace, Menlo, monospace;
  font-size: 11.5px;
  font-weight: 600;
  letter-spacing: 0.08em;
  color: #15a362;
  text-transform: uppercase;
}

.downloadHero h1 {
  margin: 14px 0 0;
  font-size: clamp(34px, 4.6vw, 52px);
  font-weight: 700;
  line-height: 1.14;
  letter-spacing: -0.035em;
  color: #0e1116;
}

.downloadHero p {
  margin: 18px 0 0;
  font-size: 16px;
  line-height: 1.72;
  color: #555e6d;
}

.errorBanner {
  margin-top: 28px;
  padding: 14px 18px;
  border-radius: 14px;
  border: 1px solid #f2c8c4;
  background: #fff6f5;
  color: #b4342c;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  font-size: 13.5px;
}

.retryButton {
  padding: 6px 14px;
  border-radius: 999px;
  border: 1px solid #e6b3ae;
  background: #ffffff;
  color: #9f2a22;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}

.retryButton:hover {
  background: #fff0ee;
}

.platformGrid {
  margin-top: 44px;
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 24px;
}

.platformCard {
  display: flex;
  flex-direction: column;
  padding: 32px;
  border-radius: 20px;
  background: #f8f9fb;
  border: 1px solid #e6e9ef;
  transition: border-color 0.18s ease, box-shadow 0.18s ease;
}

.platformCard.recommended {
  background: #ffffff;
  border-color: #c7e6d5;
  box-shadow: 0 20px 48px -32px rgba(21, 163, 98, 0.25), 0 4px 14px -6px rgba(14, 17, 22, 0.05);
}

.cardTop {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.osBadge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 44px;
  height: 44px;
  border-radius: 12px;
  background: #f1f3f6;
  color: #0e1116;
  border: 1px solid #e4e7ed;
}

.platformCard.recommended .osBadge {
  background: #eef8f2;
  border-color: #d2eedf;
  color: #0e1116;
}

.recommendedPill {
  display: inline-flex;
  align-items: center;
  padding: 5px 11px;
  border-radius: 999px;
  background: #eaf7f0;
  color: #11824e;
  font-size: 12px;
  font-weight: 600;
}

.archPill {
  font-family: 'SF Mono', ui-monospace, Menlo, monospace;
  font-size: 11.5px;
  color: #7c8594;
}

.platformTitleRow {
  margin-top: 24px;
  display: flex;
  align-items: baseline;
  gap: 10px;
}

.platformTitleRow h2 {
  margin: 0;
  font-size: 26px;
  font-weight: 700;
  letter-spacing: -0.025em;
  color: #0e1116;
}

.versionBadge {
  padding: 2px 9px;
  border-radius: 999px;
  background: #eef2f6;
  color: #36404e;
  font-family: 'SF Mono', ui-monospace, Menlo, monospace;
  font-size: 12px;
  font-weight: 600;
}

.platformDesc {
  margin: 10px 0 0;
  font-size: 14.5px;
  line-height: 1.68;
  color: #555e6d;
}

.downloadAction {
  margin-top: 26px;
}

.downloadBtn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  width: 100%;
  height: 46px;
  padding: 0 20px;
  border-radius: 12px;
  border: 1px solid #d7dce4;
  background: #ffffff;
  color: #0e1116;
  font-size: 14.5px;
  font-weight: 600;
  text-decoration: none;
  transition: background-color 0.16s ease, border-color 0.16s ease, transform 0.16s ease;
}

.downloadBtn:hover:not(.disabled) {
  background: #f3f5f8;
  border-color: #c2c9d4;
  transform: translateY(-1px);
}

.downloadBtn.primary {
  background: #0e1116;
  border-color: #0e1116;
  color: #ffffff;
}

.downloadBtn.primary:hover {
  background: #222732;
  border-color: #222732;
}

.downloadBtn.disabled {
  background: #eef0f3;
  border-color: #e4e7ec;
  color: #8892a0;
  cursor: not-allowed;
}

.releaseMeta {
  margin-top: 22px;
  padding-top: 18px;
  border-top: 1px solid #e9ecf1;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.metaLine {
  font-size: 12.5px;
  color: #5f6877;
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.metaLine.fileMeta {
  font-family: 'SF Mono', ui-monospace, Menlo, monospace;
  font-size: 11.5px;
  color: #6b7483;
}

.metaLine.muted {
  color: #8a94a3;
}

.metaSkeleton {
  height: 16px;
  width: 65%;
  border-radius: 6px;
  background: #e9ecf1;
}

.checksumBar {
  margin-top: 4px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 10px;
  border-radius: 10px;
  background: #f2f4f7;
  border: 1px solid #e6e9ef;
}

.checksumCode {
  font-family: 'SF Mono', ui-monospace, Menlo, monospace;
  font-size: 11px;
  color: #555e6d;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.copyButton {
  flex-shrink: 0;
  padding: 3px 10px;
  border-radius: 7px;
  border: 1px solid #d7dce4;
  background: #ffffff;
  color: #1f2530;
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 0.16s ease, color 0.16s ease;
}

.copyButton:hover {
  border-color: #15a362;
  color: #15a362;
}

.notesBlock {
  margin-top: 18px;
  padding-top: 16px;
  border-top: 1px solid #e9ecf1;
}

.notesTitle {
  display: block;
  font-size: 12px;
  font-weight: 600;
  color: #0e1116;
  margin-bottom: 6px;
}

.notesContent {
  margin: 0;
  font-size: 13px;
  line-height: 1.65;
  color: #555e6d;
  white-space: pre-line;
}

/* Guide */
.guideSection {
  margin-top: 72px;
  padding-top: 56px;
  border-top: 1px solid #eceef2;
}

.guideHead h2 {
  margin: 12px 0 0;
  font-size: 26px;
  font-weight: 700;
  letter-spacing: -0.025em;
  color: #0e1116;
}

.guideGrid {
  margin-top: 28px;
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 24px;
}

.guideCard {
  padding: 26px 28px;
  border-radius: 16px;
  background: #fafafa;
  border: 1px solid #eceef2;
}

.guideCard h3 {
  margin: 0 0 14px;
  font-size: 16px;
  font-weight: 600;
  color: #0e1116;
}

.guideCard ul {
  margin: 0;
  padding-left: 18px;
  display: flex;
  flex-direction: column;
  gap: 9px;
}

.guideCard li {
  font-size: 13.5px;
  line-height: 1.65;
  color: #555e6d;
}

@media (max-width: 820px) {
  .container {
    padding: 0 20px;
  }

  .downloadMain {
    padding: 52px 0 68px;
  }

  .platformGrid,
  .guideGrid {
    grid-template-columns: 1fr;
  }

  .platformCard {
    padding: 24px;
  }
}
</style>
