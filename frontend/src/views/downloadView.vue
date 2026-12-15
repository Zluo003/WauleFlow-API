<template>
  <div class="downloadPage">
    <header class="downloadHeader">
      <a class="brand" href="/home">
        <img class="brandLogo" src="/wauleflow/logo.svg" alt="WauleFlow" />
        <strong>WauleFlow</strong>
      </a>
      <a class="backLink" href="/home">返回首页 <span>↗</span></a>
    </header>

    <main class="downloadMain">
      <div class="downloadIntro">
        <span class="eyebrow">WAULEFLOW / DESKTOP CLIENTS</span>
        <h1>把整套创作系统，<em>带在身边。</em></h1>
        <p>WauleFlow 客户端把画布、Agent、多模态模型与本地工作区放进同一个安静的窗口，并支持应用内自动更新。</p>
      </div>

      <div v-if="loadError" class="statusBanner errorBanner">
        <span>版本信息暂时无法加载（{{ loadError }}）</span>
        <button type="button" class="retryBtn" @click="loadLatest">重试</button>
      </div>

      <div class="platformGrid">
        <article
          v-for="card in platformCards"
          :key="card.target"
          class="platformItem"
          :class="{ featured: card.featured }"
        >
          <div class="platformTop">
            <span>{{ card.number }}</span>
            <span>{{ card.badge }}</span>
          </div>

          <div class="platformIcon" :class="card.iconClass"><i></i><i></i><i></i></div>

          <div class="titleRow">
            <h2>{{ card.name }}</h2>
            <span v-if="card.release?.available && card.release.version" class="versionTag">
              v{{ card.release.version }}
            </span>
          </div>
          <p>{{ card.body }}</p>

          <div class="actionRow">
            <a
              v-if="card.release?.available && card.release.download_url"
              class="downloadButton"
              :href="card.release.download_url"
            >
              <span>{{ card.downloadLabel }}</span>
              <span class="arrow">↓</span>
            </a>
            <span v-else class="downloadButton disabled">
              <span>{{ loading ? '正在读取版本...' : '暂未发布' }}</span>
              <span class="arrow">—</span>
            </span>
          </div>

          <div class="metaBlock">
            <small>{{ card.archMeta }}</small>
            <small v-if="card.release?.available">
              {{ card.release.filename }} · {{ formatBytes(card.release.size_bytes) }}
              <template v-if="card.release.published_at">
                · {{ formatDate(card.release.published_at) }}
              </template>
            </small>
            <small v-else-if="!loading">
              当前平台安装包尚未上线，请稍后再试
            </small>

            <div v-if="card.release?.available && card.release.sha256" class="checksumRow">
              <span class="checksumText" :title="card.release.sha256">
                SHA-256: {{ card.release.sha256.slice(0, 16) }}…{{ card.release.sha256.slice(-8) }}
              </span>
              <button
                type="button"
                class="copyChecksumBtn"
                @click="copyChecksum(card.release.sha256!, card.target)"
              >
                {{ copiedTarget === card.target ? '已复制' : '复制校验值' }}
              </button>
            </div>
          </div>

          <div v-if="card.release?.available && card.release.release_notes" class="notesBox">
            <span class="notesLabel">RELEASE NOTES</span>
            <p class="notesBody">{{ card.release.release_notes }}</p>
          </div>
        </article>
      </div>

      <div class="downloadNote">
        <span>macOS Apple Silicon &amp; Windows x64 官方直链分发</span>
        <span class="noteLine"></span>
        <span>安装后自动接入网关在线更新</span>
      </div>
    </main>

    <footer class="downloadFooter">
      <span>© 2026 WauleFlow</span>
      <span>Creative work, in one flow.</span>
    </footer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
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
    number: string
    name: string
    badge: string
    body: string
    archMeta: string
    downloadLabel: string
    iconClass: string
    featured: boolean
    release?: PublicClientReleaseTarget
  }>
>(() => {
  const mac = latest.value?.macos_arm64
  const win = latest.value?.win_x64
  return [
    {
      target: 'macos-arm64',
      number: '01',
      name: 'macOS',
      badge: preferredTarget === 'macos-arm64' ? 'RECOMMENDED · APPLE SILICON' : 'APPLE SILICON',
      body: '为 M 系列苹果芯片原生打造的桌面工作台，支持应用内一键热升级。',
      archMeta: 'macOS 13+ · Apple Silicon (M1 / M2 / M3 / M4)',
      downloadLabel: mac?.kind === 'pkg' ? '下载 macOS 安装包 (.pkg)' : '下载 macOS 安装包 (.dmg)',
      iconClass: 'macIcon',
      featured: preferredTarget === 'macos-arm64',
      release: mac
    },
    {
      target: 'win-x64',
      number: '02',
      name: 'Windows',
      badge: preferredTarget === 'win-x64' ? 'RECOMMENDED · WINDOWS X64' : 'WINDOWS X64',
      body: '让完整画布工作流、多模态生成与团队协作在 Windows 设备上保持一致体验。',
      archMeta: 'Windows 10 / 11 · 64 位 (x64)',
      downloadLabel: '下载 Windows 安装包 (.exe)',
      iconClass: 'windowsIcon',
      featured: preferredTarget === 'win-x64',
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
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

async function copyChecksum(sha256: string, target: ClientTarget): Promise<void> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(sha256)
    } else {
      const el = document.createElement('textarea')
      el.value = sha256
      el.style.position = 'fixed'
      el.style.opacity = '0'
      document.body.appendChild(el)
      el.select()
      document.execCommand('copy')
      document.body.removeChild(el)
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
@import url('https://fonts.googleapis.com/css2?family=DM+Mono:wght@400;500&family=Manrope:wght@400;500;600;700;800&display=swap');

.downloadPage {
  min-height: 100vh;
  box-sizing: border-box;
  color: #f4f5ef;
  background: #0c0d0c;
  font-family: Manrope, system-ui, sans-serif;
}

.downloadPage *,
.downloadPage *::before,
.downloadPage *::after {
  box-sizing: border-box;
}

.downloadHeader,
.downloadMain,
.downloadFooter {
  width: min(1180px, calc(100% - 64px));
  margin: 0 auto;
}

.downloadHeader {
  display: flex;
  justify-content: space-between;
  align-items: center;
  height: 84px;
  border-bottom: 1px solid rgba(244, 245, 239, 0.14);
}

.brand,
.backLink {
  color: inherit;
  text-decoration: none;
}

.brand {
  display: inline-flex;
  align-items: center;
  gap: 12px;
  font-size: 18px;
  letter-spacing: -0.06em;
}

.brandLogo {
  display: block;
  width: 28px;
  height: 28px;
  object-fit: contain;
  filter: invert(1);
}

.backLink {
  color: #9b9e94;
  font: 10px 'DM Mono', monospace;
  text-transform: uppercase;
}

.backLink span {
  margin-left: 8px;
  color: #b9ff6b;
  font-size: 17px;
}

.downloadMain {
  padding: 90px 0 110px;
}

.eyebrow,
.platformTop,
.downloadNote,
.downloadFooter,
.platformItem small,
.notesLabel {
  color: #9b9e94;
  font: 10px 'DM Mono', monospace;
  letter-spacing: 0.1em;
  text-transform: uppercase;
}

.downloadIntro {
  max-width: 760px;
}

.downloadIntro h1 {
  margin: 28px 0 20px;
  font-size: clamp(50px, 7.6vw, 98px);
  line-height: 0.94;
  letter-spacing: -0.08em;
}

.downloadIntro h1 em {
  color: #b9ff6b;
  font-style: normal;
}

.downloadIntro p {
  max-width: 520px;
  color: #9b9e94;
  font-size: 15px;
  line-height: 1.7;
}

.statusBanner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  margin-top: 32px;
  padding: 12px 16px;
  border: 1px solid rgba(255, 138, 128, 0.35);
  background: rgba(255, 138, 128, 0.08);
  color: #ffb4ad;
  font-size: 12px;
}

.retryBtn {
  border: 1px solid rgba(244, 245, 239, 0.25);
  background: transparent;
  color: #f4f5ef;
  padding: 4px 12px;
  font: 11px 'DM Mono', monospace;
  cursor: pointer;
}

.platformGrid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  margin-top: 84px;
  border-top: 1px solid rgba(244, 245, 239, 0.14);
}

.platformItem {
  display: flex;
  flex-direction: column;
  min-height: 410px;
  padding: 28px 36px 28px 0;
  border-right: 1px solid rgba(244, 245, 239, 0.14);
}

.platformItem:not(:first-child) {
  padding-left: 36px;
  padding-right: 0;
}

.platformItem:last-child {
  border-right: 0;
}

.platformTop {
  display: flex;
  justify-content: space-between;
  gap: 12px;
}

.platformTop span:last-child {
  color: #b9ff6b;
  font-size: 9px;
}

.platformIcon {
  display: flex;
  align-items: end;
  gap: 4px;
  height: 52px;
  margin-top: 56px;
}

.platformIcon i {
  display: block;
  width: 8px;
  background: #b9ff6b;
  transform: skew(-20deg);
}

.macIcon i:nth-child(1) {
  height: 22px;
}

.macIcon i:nth-child(2) {
  height: 42px;
}

.macIcon i:nth-child(3) {
  height: 32px;
}

.windowsIcon i {
  height: 34px;
}

.windowsIcon i:nth-child(2) {
  height: 46px;
  opacity: 0.7;
}

.windowsIcon i:nth-child(3) {
  height: 26px;
  opacity: 0.45;
}

.titleRow {
  display: flex;
  align-items: baseline;
  gap: 12px;
  margin: 26px 0 10px;
}

.platformItem h2 {
  margin: 0;
  font-size: 28px;
  letter-spacing: -0.05em;
}

.versionTag {
  padding: 3px 8px;
  border: 1px solid rgba(185, 255, 107, 0.35);
  color: #b9ff6b;
  font: 11px 'DM Mono', monospace;
}

.platformItem p {
  margin: 0;
  color: #9b9e94;
  font-size: 13px;
  line-height: 1.65;
}

.actionRow {
  margin-top: 28px;
}

.downloadButton {
  display: inline-flex;
  gap: 20px;
  align-items: center;
  padding: 13px 16px 13px 18px;
  background: #b9ff6b;
  color: #10130f;
  font-size: 12px;
  font-weight: 800;
  text-decoration: none;
  transition: transform 0.15s ease, opacity 0.15s ease;
}

.downloadButton:hover:not(.disabled) {
  transform: translateY(-1px);
  opacity: 0.92;
}

.downloadButton.disabled {
  background: rgba(244, 245, 239, 0.1);
  color: #829087;
  cursor: not-allowed;
}

.downloadButton .arrow {
  font-size: 16px;
  line-height: 1;
}

.metaBlock {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 24px;
}

.platformItem small {
  display: block;
  font-size: 10px;
  letter-spacing: 0.06em;
  text-transform: none;
}

.checksumRow {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 4px;
}

.checksumText {
  color: #7c847d;
  font: 10px 'DM Mono', monospace;
}

.copyChecksumBtn {
  border: 1px solid rgba(244, 245, 239, 0.18);
  background: transparent;
  color: #d6dcd3;
  padding: 2px 8px;
  font: 10px 'DM Mono', monospace;
  cursor: pointer;
}

.copyChecksumBtn:hover {
  border-color: #b9ff6b;
  color: #b9ff6b;
}

.notesBox {
  margin-top: 22px;
  padding-top: 16px;
  border-top: 1px solid rgba(244, 245, 239, 0.1);
}

.notesLabel {
  display: block;
  margin-bottom: 6px;
  font-size: 9px;
}

.notesBody {
  margin: 0;
  color: #b8bcb2;
  font-size: 12px;
  line-height: 1.65;
  white-space: pre-line;
}

.downloadNote {
  display: flex;
  align-items: center;
  gap: 14px;
  margin-top: 36px;
}

.noteLine {
  width: 46px;
  height: 1px;
  background: rgba(244, 245, 239, 0.2);
}

.downloadFooter {
  display: flex;
  justify-content: space-between;
  padding: 24px 0 30px;
  border-top: 1px solid rgba(244, 245, 239, 0.14);
}

@media (max-width: 780px) {
  .downloadHeader,
  .downloadMain,
  .downloadFooter {
    width: min(100% - 40px, 560px);
  }

  .downloadMain {
    padding-top: 64px;
  }

  .platformGrid {
    grid-template-columns: 1fr;
    margin-top: 56px;
  }

  .platformItem,
  .platformItem:not(:first-child) {
    min-height: 300px;
    padding: 28px 0;
    border-right: 0;
    border-bottom: 1px solid rgba(244, 245, 239, 0.14);
  }

  .platformItem:last-child {
    border-bottom: 0;
  }

  .platformIcon {
    margin-top: 36px;
  }

  .downloadNote {
    flex-direction: column;
    align-items: flex-start;
  }

  .downloadFooter {
    flex-direction: column;
    gap: 10px;
  }
}
</style>
