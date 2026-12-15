<template>
  <div class="siteShell">
    <siteHeader />

    <main>
      <!-- Hero -->
      <section class="heroSection">
        <div class="container heroInner">
          <div class="heroEyebrow">
            <span class="statusDot" aria-hidden="true"></span>
            <span>AI 影像创作工作台 · 本地工作区 × 统一多模态网关</span>
          </div>

          <h1 class="heroTitle">
            从剧本、分镜到成片，<br />
            在同一张画布里发生。
          </h1>

          <p class="heroSubtitle">
            WauleFlow 将可视化节点画布、3D 白模预演、会动手的智能 Agent 与统一多模态模型融于一个安静的桌面工作台。灵感、素材与镜头上下文，自始至终保持相连。
          </p>

          <div class="heroActions">
            <RouterLink to="/download" class="ctaPrimary">
              <span>{{ downloadCtaLabel }}</span>
              <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                <path d="M3.5 8h9m0 0L9 4.5M12.5 8L9 11.5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
            </RouterLink>
            <a href="#features" class="ctaSecondary">浏览核心特性</a>
          </div>

          <div class="heroMeta">
            <span>支持 macOS (Apple Silicon) · Windows (x64)</span>
            <span class="metaDivider" aria-hidden="true"></span>
            <span>本地工作区管理 · 应用内自动更新</span>
          </div>

          <!-- 真实客户端视窗预览 -->
          <div class="showcaseStage">
            <div class="showcaseToolbar" role="tablist" aria-label="产品界面预览切换">
              <div class="showcaseTabs">
                <button
                  v-for="(tab, index) in showcaseTabs"
                  :key="tab.id"
                  type="button"
                  role="tab"
                  class="showcaseTab"
                  :class="{ active: activeShowcaseIndex === index }"
                  :aria-selected="activeShowcaseIndex === index"
                  @click="activeShowcaseIndex = index"
                >
                  <span class="tabIndex">0{{ index + 1 }}</span>
                  <span>{{ tab.label }}</span>
                </button>
              </div>
              <button
                type="button"
                class="expandButton"
                @click="openLightbox(activeShowcase)"
              >
                <span>查看大图</span>
                <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                  <path d="M9.5 2.5h4v4m0-4L8.75 7.25M6.5 13.5h-4v-4m0 4l4.75-4.75" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              </button>
            </div>

            <div class="windowFrame" @click="openLightbox(activeShowcase)">
              <img
                :key="activeShowcase.src"
                :src="`/wauleflow/${activeShowcase.src}`"
                :alt="activeShowcase.alt"
                class="windowImage"
              />
            </div>

            <div class="showcaseCaption">
              <strong>{{ activeShowcase.title }}</strong>
              <span>{{ activeShowcase.caption }}</span>
            </div>
          </div>
        </div>
      </section>

      <!-- 核心产品特性 -->
      <section id="features" class="featuresSection">
        <div class="container">
          <div class="sectionHead">
            <span class="sectionKicker">CORE CAPABILITIES</span>
            <h2 class="sectionTitle">把整套创作系统，<br />收进一个专注的窗口。</h2>
            <p class="sectionLead">
              告别在剧本软件、绘图工具、视频模型与网盘之间来回搬运素材。WauleFlow 围绕真实影像制作链路设计每一项能力。
            </p>
          </div>

          <div class="featureGrid">
            <article
              v-for="item in coreFeatures"
              :key="item.number"
              class="featureCard"
            >
              <div class="featureCardTop">
                <span class="featureNumber">{{ item.number }}</span>
                <span class="featureTag">{{ item.tag }}</span>
              </div>
              <h3 class="featureTitle">{{ item.title }}</h3>
              <p class="featureBody">{{ item.description }}</p>
              <ul class="featureList">
                <li v-for="point in item.points" :key="point">
                  <span class="pointDot" aria-hidden="true"></span>
                  <span>{{ point }}</span>
                </li>
              </ul>
            </article>
          </div>
        </div>
      </section>

      <!-- 深度展示 01：白模预演 -->
      <section id="previs" class="spotlightSection">
        <div class="container spotlightGrid">
          <div class="spotlightCopy">
            <span class="sectionKicker">01 · WAULEDIRECTOR PREVIS</span>
            <h2 class="spotlightTitle">先看见镜头，<br />再投入生成。</h2>
            <p class="spotlightDesc">
              内置 3D 白模预演工作台。无需切换专业三维软件，直接按剧本搭建场景空间、调整时间天气与光照、编排人物走位和多机位焦段，提前锁定空间关系与镜头调度。
            </p>

            <div class="spotlightSteps" role="tablist" aria-label="白模预演视角切换">
              <button
                v-for="(item, index) in previsViews"
                :key="item.id"
                type="button"
                role="tab"
                class="stepButton"
                :class="{ active: activePrevisIndex === index }"
                :aria-selected="activePrevisIndex === index"
                @click="activePrevisIndex = index"
              >
                <span class="stepNum">0{{ index + 1 }}</span>
                <div class="stepText">
                  <strong>{{ item.title }}</strong>
                  <span>{{ item.summary }}</span>
                </div>
              </button>
            </div>
          </div>

          <div class="spotlightVisual">
            <button
              type="button"
              class="visualFrame"
              :aria-label="`放大查看：${activePrevis.title}`"
              @click="openLightbox(activePrevis)"
            >
              <img
                :key="activePrevis.src"
                :src="`/wauleflow/${activePrevis.src}`"
                :alt="activePrevis.alt"
                loading="lazy"
              />
            </button>
            <div class="visualFoot">
              <span>{{ activePrevis.caption }}</span>
              <span class="clickHint">点击放大</span>
            </div>
          </div>
        </div>
      </section>

      <!-- 深度展示 02：多模态节点与 Agent 协同 -->
      <section id="workflow" class="spotlightSection altSurface">
        <div class="container spotlightGrid reversed">
          <div class="spotlightVisual">
            <button
              type="button"
              class="visualFrame"
              :aria-label="`放大查看：${activeWorkflow.title}`"
              @click="openLightbox(activeWorkflow)"
            >
              <img
                :key="activeWorkflow.src"
                :src="`/wauleflow/${activeWorkflow.src}`"
                :alt="activeWorkflow.alt"
                loading="lazy"
              />
            </button>
            <div class="visualFoot">
              <span>{{ activeWorkflow.caption }}</span>
              <span class="clickHint">点击放大</span>
            </div>
          </div>

          <div class="spotlightCopy">
            <span class="sectionKicker">02 · CANVAS × AGENT</span>
            <h2 class="spotlightTitle">节点编排与 Agent，<br />共享同一份上下文。</h2>
            <p class="spotlightDesc">
              从分集剧本、角色三视图、场景参考到视频生成与音轨分离，每个节点都可以被连线复用。右侧 Agent 实时读懂画布与本地文档，提出风险确认并直接执行。
            </p>

            <div class="spotlightSteps" role="tablist" aria-label="工作流界面切换">
              <button
                v-for="(item, index) in workflowViews"
                :key="item.id"
                type="button"
                role="tab"
                class="stepButton"
                :class="{ active: activeWorkflowIndex === index }"
                :aria-selected="activeWorkflowIndex === index"
                @click="activeWorkflowIndex = index"
              >
                <span class="stepNum">0{{ index + 1 }}</span>
                <div class="stepText">
                  <strong>{{ item.title }}</strong>
                  <span>{{ item.summary }}</span>
                </div>
              </button>
            </div>
          </div>
        </div>
      </section>

      <!-- 创作链路四阶段 -->
      <section class="pipelineSection">
        <div class="container">
          <div class="sectionHead compact">
            <span class="sectionKicker">END-TO-END FLOW</span>
            <h2 class="sectionTitle">一条可追溯、可随时返工的影像工作流。</h2>
          </div>

          <div class="pipelineGrid">
            <div v-for="stage in pipelineStages" :key="stage.step" class="pipelineItem">
              <span class="pipelineStep">{{ stage.step }}</span>
              <h3>{{ stage.title }}</h3>
              <p>{{ stage.body }}</p>
            </div>
          </div>
        </div>
      </section>

      <!-- 底部下载收束 -->
      <section class="closingSection">
        <div class="container">
          <div class="closingCard">
            <div class="closingCopy">
              <span class="sectionKicker">GET WAULEFLOW</span>
              <h2>准备好开始下一支作品了吗？</h2>
              <p>下载 WauleFlow 桌面客户端，登录团队或个人账号即可使用统一多模态模型、本地工作区与自动更新服务。</p>
            </div>
            <div class="closingActions">
              <RouterLink to="/download" class="ctaPrimary">
                <span>前往下载页</span>
                <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                  <path d="M3.5 8h9m0 0L9 4.5M12.5 8L9 11.5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              </RouterLink>
              <span class="closingNote">支持 macOS Apple Silicon · Windows x64</span>
            </div>
          </div>
        </div>
      </section>
    </main>

    <siteFooter />

    <!-- 灯箱预览 -->
    <div
      v-if="lightboxItem"
      class="lightboxBackdrop"
      role="dialog"
      aria-modal="true"
      :aria-label="lightboxItem.title"
      @click.self="closeLightbox"
    >
      <div class="lightboxDialog">
        <div class="lightboxHeader">
          <div class="lightboxMeta">
            <strong>{{ lightboxItem.title }}</strong>
            <span>{{ lightboxItem.caption }}</span>
          </div>
          <button type="button" class="lightboxClose" aria-label="关闭大图预览" @click="closeLightbox">
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" aria-hidden="true">
              <path d="M6 6l12 12M18 6L6 18" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" />
            </svg>
          </button>
        </div>
        <img :src="`/wauleflow/${lightboxItem.src}`" :alt="lightboxItem.alt" class="lightboxImage" />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import siteHeader from '@/components/site/siteHeader.vue'
import siteFooter from '@/components/site/siteFooter.vue'

interface VisualItem {
  id: string
  label?: string
  title: string
  summary?: string
  caption: string
  src: string
  alt: string
}

const showcaseTabs: VisualItem[] = [
  {
    id: 'canvas-agent',
    label: '画布 × Agent',
    title: '画布资产与智能 Agent 同屏协作',
    caption: '角色三视图、场景参考图与右侧 Agent 共享同一工作区上下文，核对设定与生成策略一步到位。',
    src: 'canvasAgent.webp',
    alt: 'WauleFlow 可视化画布与 Agent 协同界面'
  },
  {
    id: 'previs-timeline',
    label: '3D 白模预演',
    title: 'WauleDirector 3D 场景与多机位时间轴',
    caption: '在同一场景中排布人物走位、路径轨迹与多机位构图，边播放时间轴边实时监看镜头画面。',
    src: 'trumanMapTimeline.webp',
    alt: 'WauleDirector 白模预演时间轴与多机位监看界面'
  },
  {
    id: 'video-node',
    label: '视频生成节点',
    title: '多模态视频生成与音频工作流',
    caption: '通过引用标签直接绑定角色与场景资产，在同一节点完成参数配置、片段重拍、提音轨与逐帧拉片。',
    src: 'videoGenerationNode.webp',
    alt: 'WauleFlow 视频生成与音频节点界面'
  },
  {
    id: 'document-mode',
    label: '剧本与文档',
    title: '本地工作区剧本编辑与画布无缝切换',
    caption: '顶部一键在「画布」与「文档」视图间切换，剧本拆解、资产清单与正式提示词集中管理。',
    src: 'canvasDocument.webp',
    alt: 'WauleFlow 工作区文档与剧本协同界面'
  }
]

const coreFeatures = [
  {
    number: '01',
    tag: 'VISUAL CANVAS',
    title: '可视化多模态画布',
    description: '将文本、图片、视频、音频、逐帧拉片与 3D 导演台抽象为可连线节点，清晰呈现每一镜的来龙去脉。',
    points: [
      '支持图片局部涂抹重画、调整光线、多视角与分格切图',
      '视频节点内置片段重拍、截取片段、分离音视频与逐帧拉片',
      '支持画布分组、多画布管理与本地工作区文件直读直写'
    ]
  },
  {
    number: '02',
    tag: 'WAULEDIRECTOR',
    title: '3D 白模预演与分镜',
    description: '在调用昂贵视频模型前，先在轻量化 3D 白模空间中验证景别、人物走位、光照与多机位衔接。',
    points: [
      '自由搭建场景空间，实时调节时间、天气与光照氛围',
      '可视化编排人物走位路径、台词动作与多机位分镜时间轴',
      '一键导出白模预演视频与分镜参考图回流至画布继续生成'
    ]
  },
  {
    number: '03',
    tag: 'AGENT + MCP',
    title: '会动手的智能 Agent',
    description: '内嵌于创作工作区的专业协作者，不只提供对话建议，更能读取工作区、调用工具并操作画布。',
    points: [
      '直接引用画布节点输出、全局素材库与本地剧本 Markdown',
      '批量拆解剧本、核对角色道具一致性并生成规范提示词',
      '支持 MCP 协议与可扩展插件体系，按需接入外部工具链'
    ]
  },
  {
    number: '04',
    tag: 'GATEWAY & TEAM',
    title: '统一云端网关与协同',
    description: '通过统一账号接入多模态模型服务与团队空间，个人创作与多人制片都能顺畅运转。',
    points: [
      '统一调度主流文本、图像、视频与语音模型，实时预估费用',
      '支持团队共享素材库、成员权限划分与统一额度结算',
      '多设备协同自动选路：同局域网高速直传，跨网自动云端中转'
    ]
  }
]

const previsViews: VisualItem[] = [
  {
    id: 'world',
    title: '场景空间与资产搭景',
    summary: '在世界面板管理建筑、植被、天气与时间光照，或直接用自然语言调整布景。',
    caption: 'WauleDirector 世界面板 · 资产层级、空间天气与光照控制',
    src: 'trumanMapWorld.webp',
    alt: 'WauleDirector 3D 场景搭建与世界属性面板'
  },
  {
    id: 'timeline',
    title: '时间轴走位与分镜编排',
    summary: '在统一时间轴编排群演、人物轨迹、台词动作与镜头切换，实时预览全片节奏。',
    caption: 'WauleDirector 时间轴 · 人物路径、分镜切点与双机位监看',
    src: 'trumanMapTimeline.webp',
    alt: 'WauleDirector 时间轴与路径走位编排'
  },
  {
    id: 'shot',
    title: '焦段构图与过肩拍监看',
    summary: '随时切换 30mm、45mm、85mm 等机位焦段，核对景深构图与角色朝向。',
    caption: 'WauleDirector 机位监看 · 过肩镜头构图与台词对齐',
    src: 'trumanMapShot.webp',
    alt: 'WauleDirector 过肩拍分镜实时监看界面'
  }
]

const workflowViews: VisualItem[] = [
  {
    id: 'nodes',
    title: '覆盖全流程的内置节点库',
    summary: '文本、图片、视频、音频、逐帧拉片、3D 导演台与白模预演按需添加到画布。',
    caption: '画布节点菜单 · 10+ 种多模态与预演创作节点开箱即用',
    src: 'canvasNodeMenu.webp',
    alt: 'WauleFlow 画布节点添加菜单'
  },
  {
    id: 'generation',
    title: '资产绑定与精准视频生成',
    summary: '在提示词栏直接引用多个角色与场景资产卡片，锁定主体一致性并控制分辨率与时长。',
    caption: '视频生成节点 · 多资产引用标签、模型参数与独立音频轨道',
    src: 'videoGenerationNode.webp',
    alt: 'WauleFlow 视频生成节点提示词与资产引用'
  },
  {
    id: 'document',
    title: '剧本、清单与画布同源管理',
    summary: '左侧工作区文件树直连本地项目目录，Markdown 分集剧本与画布互为依据。',
    caption: '工作区文档视图 · 富文本/原文双模式与 Agent 实时审阅',
    src: 'canvasDocument.webp',
    alt: 'WauleFlow 工作区文档编辑界面'
  }
]

const pipelineStages = [
  {
    step: '01',
    title: '剧本与资产设定',
    body: '在本地工作区整理分集剧本，用图片节点生成并固定角色三视图、场景与关键道具。'
  },
  {
    step: '02',
    title: '3D 白模预演',
    body: '通过 WauleDirector 搭景、走位并确立多机位分镜，先验证空间逻辑与镜头节奏。'
  },
  {
    step: '03',
    title: '多模态连线生成',
    body: '将预演小样、首尾帧与角色资产接入视频/音频生成节点，批量产出镜头素材。'
  },
  {
    step: '04',
    title: '精修、拉片与协作',
    body: '在节点内直接进行片段重拍、音视频分离与逐帧拉片，并同步给团队成员继续迭代。'
  }
]

const activeShowcaseIndex = ref(0)
const activePrevisIndex = ref(0)
const activeWorkflowIndex = ref(0)
const lightboxItem = ref<VisualItem | null>(null)

const activeShowcase = computed(() => showcaseTabs[activeShowcaseIndex.value] ?? showcaseTabs[0])
const activePrevis = computed(() => previsViews[activePrevisIndex.value] ?? previsViews[0])
const activeWorkflow = computed(() => workflowViews[activeWorkflowIndex.value] ?? workflowViews[0])

const downloadCtaLabel = computed(() => {
  if (typeof navigator === 'undefined') return '下载客户端'
  const ua = `${navigator.userAgent} ${navigator.platform || ''}`.toLowerCase()
  if (ua.includes('mac')) return '下载 macOS 客户端'
  if (ua.includes('win')) return '下载 Windows 客户端'
  return '下载桌面客户端'
})

function openLightbox(item: VisualItem) {
  lightboxItem.value = item
  document.body.style.overflow = 'hidden'
}

function closeLightbox() {
  lightboxItem.value = null
  document.body.style.overflow = ''
}

function handleKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && lightboxItem.value) {
    closeLightbox()
  }
}

onMounted(() => {
  document.addEventListener('keydown', handleKeydown)
})

onBeforeUnmount(() => {
  document.removeEventListener('keydown', handleKeydown)
  document.body.style.overflow = ''
})
</script>

<style scoped>
.siteShell {
  min-height: 100vh;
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

.container {
  max-width: 1160px;
  margin: 0 auto;
  padding: 0 28px;
}

/* Hero */
.heroSection {
  padding: 88px 0 96px;
  background: radial-gradient(60% 42% at 50% 0%, rgba(21, 163, 98, 0.055) 0%, rgba(255, 255, 255, 0) 100%), #ffffff;
}

.heroInner {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
}

.heroEyebrow {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 6px 14px;
  border-radius: 999px;
  background: #f5f7f6;
  border: 1px solid #e4e9e6;
  font-size: 12.5px;
  font-weight: 500;
  color: #3f4a57;
}

.statusDot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #15a362;
  box-shadow: 0 0 0 3px rgba(21, 163, 98, 0.16);
}

.heroTitle {
  margin: 28px 0 0;
  max-width: 820px;
  font-size: clamp(38px, 5.4vw, 62px);
  font-weight: 700;
  line-height: 1.12;
  letter-spacing: -0.035em;
  color: #0e1116;
}

.heroSubtitle {
  margin: 22px 0 0;
  max-width: 630px;
  font-size: 17px;
  line-height: 1.7;
  color: #555e6d;
}

.heroActions {
  margin-top: 34px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  flex-wrap: wrap;
}

.ctaPrimary,
.ctaSecondary {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  height: 46px;
  padding: 0 24px;
  border-radius: 999px;
  font-size: 14.5px;
  font-weight: 600;
  text-decoration: none;
  transition: background-color 0.16s ease, border-color 0.16s ease, transform 0.16s ease, box-shadow 0.16s ease;
}

.ctaPrimary {
  background: #0e1116;
  color: #ffffff;
  box-shadow: 0 8px 20px -10px rgba(14, 17, 22, 0.45);
}

.ctaPrimary:hover {
  background: #222732;
  transform: translateY(-1px);
}

.ctaSecondary {
  background: #ffffff;
  color: #1c222c;
  border: 1px solid #dde1e8;
}

.ctaSecondary:hover {
  background: #f6f7f9;
  border-color: #cbd1dc;
}

.heroMeta {
  margin-top: 22px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  font-size: 12.5px;
  color: #7c8594;
  flex-wrap: wrap;
}

.metaDivider {
  width: 3px;
  height: 3px;
  border-radius: 50%;
  background: #c5ccd6;
}

/* Showcase Stage */
.showcaseStage {
  width: 100%;
  margin-top: 56px;
  padding: 16px;
  border-radius: 22px;
  background: #f6f7f9;
  border: 1px solid #e7eaef;
  text-align: left;
}

.showcaseToolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;
  flex-wrap: wrap;
}

.showcaseTabs {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.showcaseTab {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 34px;
  padding: 0 13px;
  border-radius: 999px;
  border: 1px solid transparent;
  background: transparent;
  color: #5a6372;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.16s ease, color 0.16s ease, border-color 0.16s ease;
}

.showcaseTab:hover {
  color: #0e1116;
  background: rgba(255, 255, 255, 0.7);
}

.showcaseTab.active {
  background: #ffffff;
  color: #0e1116;
  border-color: #e2e6ec;
  box-shadow: 0 2px 6px rgba(14, 17, 22, 0.05);
}

.tabIndex {
  font-family: 'SF Mono', ui-monospace, Menlo, monospace;
  font-size: 11px;
  color: #15a362;
  font-weight: 600;
}

.expandButton {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 34px;
  padding: 0 12px;
  border-radius: 999px;
  border: 1px solid #e2e6ec;
  background: #ffffff;
  color: #4b5463;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  transition: color 0.16s ease, border-color 0.16s ease;
}

.expandButton:hover {
  color: #0e1116;
  border-color: #cbd2dd;
}

.windowFrame {
  position: relative;
  overflow: hidden;
  border-radius: 14px;
  background: #14171c;
  border: 1px solid rgba(14, 17, 22, 0.1);
  box-shadow: 0 24px 60px -28px rgba(14, 17, 22, 0.24), 0 4px 14px -4px rgba(14, 17, 22, 0.08);
  cursor: zoom-in;
}

.windowImage {
  display: block;
  width: 100%;
  aspect-ratio: 16 / 8.2;
  object-fit: cover;
  object-position: center top;
}

.showcaseCaption {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 16px;
  padding: 14px 6px 2px;
  flex-wrap: wrap;
}

.showcaseCaption strong {
  font-size: 14px;
  font-weight: 600;
  color: #0e1116;
}

.showcaseCaption span {
  font-size: 13px;
  color: #626b7a;
}

/* Section shared */
.sectionHead {
  max-width: 680px;
}

.sectionHead.compact {
  max-width: 620px;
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

.sectionTitle {
  margin: 14px 0 0;
  font-size: clamp(28px, 3.6vw, 42px);
  font-weight: 700;
  line-height: 1.18;
  letter-spacing: -0.03em;
  color: #0e1116;
}

.sectionLead {
  margin: 16px 0 0;
  font-size: 15.5px;
  line-height: 1.72;
  color: #555e6d;
}

/* Features Grid */
.featuresSection {
  padding: 96px 0;
  background: #fafafa;
  border-top: 1px solid #eceef2;
  border-bottom: 1px solid #eceef2;
}

.featureGrid {
  margin-top: 48px;
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 20px;
}

.featureCard {
  padding: 32px;
  border-radius: 18px;
  background: #ffffff;
  border: 1px solid #e8ebf0;
  transition: border-color 0.18s ease, box-shadow 0.18s ease, transform 0.18s ease;
}

.featureCard:hover {
  border-color: #d6dce5;
  box-shadow: 0 14px 36px -24px rgba(14, 17, 22, 0.16);
  transform: translateY(-2px);
}

.featureCardTop {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.featureNumber {
  font-family: 'SF Mono', ui-monospace, Menlo, monospace;
  font-size: 12px;
  font-weight: 600;
  color: #15a362;
}

.featureTag {
  font-family: 'SF Mono', ui-monospace, Menlo, monospace;
  font-size: 11px;
  letter-spacing: 0.06em;
  color: #7c8594;
}

.featureTitle {
  margin: 18px 0 10px;
  font-size: 21px;
  font-weight: 700;
  letter-spacing: -0.02em;
  color: #0e1116;
}

.featureBody {
  margin: 0;
  font-size: 14.5px;
  line-height: 1.7;
  color: #555e6d;
}

.featureList {
  margin: 22px 0 0;
  padding: 18px 0 0;
  list-style: none;
  border-top: 1px solid #f0f2f5;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.featureList li {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  font-size: 13.5px;
  line-height: 1.55;
  color: #3f4856;
}

.pointDot {
  flex-shrink: 0;
  margin-top: 7px;
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: #15a362;
}

/* Spotlights */
.spotlightSection {
  padding: 104px 0;
  background: #ffffff;
}

.spotlightSection.altSurface {
  background: #fafafa;
  border-top: 1px solid #eceef2;
  border-bottom: 1px solid #eceef2;
}

.spotlightGrid {
  display: grid;
  grid-template-columns: minmax(0, 0.88fr) minmax(0, 1.12fr);
  gap: 56px;
  align-items: center;
}

.spotlightGrid.reversed {
  grid-template-columns: minmax(0, 1.12fr) minmax(0, 0.88fr);
}

.spotlightTitle {
  margin: 14px 0 0;
  font-size: clamp(28px, 3.2vw, 38px);
  font-weight: 700;
  line-height: 1.18;
  letter-spacing: -0.03em;
  color: #0e1116;
}

.spotlightDesc {
  margin: 16px 0 0;
  font-size: 15px;
  line-height: 1.74;
  color: #555e6d;
}

.spotlightSteps {
  margin-top: 28px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.stepButton {
  display: flex;
  align-items: flex-start;
  gap: 14px;
  width: 100%;
  padding: 14px 16px;
  border-radius: 14px;
  border: 1px solid transparent;
  background: transparent;
  text-align: left;
  cursor: pointer;
  transition: background-color 0.16s ease, border-color 0.16s ease;
}

.stepButton:hover {
  background: #f5f6f8;
}

.spotlightSection.altSurface .stepButton:hover {
  background: #f0f2f5;
}

.stepButton.active {
  background: #ffffff;
  border-color: #dfe4ec;
  box-shadow: 0 6px 20px -14px rgba(14, 17, 22, 0.18);
}

.spotlightSection:not(.altSurface) .stepButton.active {
  background: #f6f8f7;
  border-color: #d6e9de;
}

.stepNum {
  flex-shrink: 0;
  margin-top: 2px;
  font-family: 'SF Mono', ui-monospace, Menlo, monospace;
  font-size: 12px;
  font-weight: 600;
  color: #8a94a3;
}

.stepButton.active .stepNum {
  color: #15a362;
}

.stepText {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.stepText strong {
  font-size: 14.5px;
  font-weight: 600;
  color: #0e1116;
}

.stepText span {
  font-size: 13px;
  line-height: 1.6;
  color: #626b7a;
}

.spotlightVisual {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.visualFrame {
  display: block;
  width: 100%;
  padding: 10px;
  border-radius: 18px;
  border: 1px solid #e6e9ef;
  background: #f5f6f8;
  cursor: zoom-in;
  transition: border-color 0.18s ease, box-shadow 0.18s ease;
}

.visualFrame:hover {
  border-color: #cfd6e0;
  box-shadow: 0 20px 50px -30px rgba(14, 17, 22, 0.24);
}

.visualFrame img {
  display: block;
  width: 100%;
  aspect-ratio: 16 / 9.2;
  object-fit: cover;
  border-radius: 11px;
}

.visualFoot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 0 4px;
  font-size: 12.5px;
  color: #6e7786;
}

.clickHint {
  color: #15a362;
  font-weight: 500;
}

/* Pipeline */
.pipelineSection {
  padding: 96px 0 88px;
  background: #ffffff;
}

.pipelineGrid {
  margin-top: 44px;
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 24px;
  padding-top: 32px;
  border-top: 1px solid #e8ebf0;
}

.pipelineItem {
  display: flex;
  flex-direction: column;
}

.pipelineStep {
  font-family: 'SF Mono', ui-monospace, Menlo, monospace;
  font-size: 12px;
  font-weight: 600;
  color: #15a362;
}

.pipelineItem h3 {
  margin: 14px 0 8px;
  font-size: 17px;
  font-weight: 700;
  letter-spacing: -0.02em;
  color: #0e1116;
}

.pipelineItem p {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.7;
  color: #5c6575;
}

/* Closing CTA */
.closingSection {
  padding: 0 0 96px;
  background: #ffffff;
}

.closingCard {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 36px;
  padding: 48px 52px;
  border-radius: 24px;
  background: #f5f6f8;
  border: 1px solid #e6e9ef;
}

.closingCopy {
  max-width: 560px;
}

.closingCopy h2 {
  margin: 12px 0 0;
  font-size: clamp(24px, 3vw, 34px);
  font-weight: 700;
  letter-spacing: -0.03em;
  color: #0e1116;
}

.closingCopy p {
  margin: 12px 0 0;
  font-size: 14.5px;
  line-height: 1.7;
  color: #555e6d;
}

.closingActions {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 10px;
  flex-shrink: 0;
}

.closingNote {
  font-size: 12px;
  color: #7c8594;
}

/* Lightbox */
.lightboxBackdrop {
  position: fixed;
  inset: 0;
  z-index: 60;
  background: rgba(14, 17, 22, 0.72);
  backdrop-filter: blur(8px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 28px;
}

.lightboxDialog {
  width: min(1180px, 100%);
  max-height: 92vh;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px;
  border-radius: 18px;
  background: #ffffff;
  box-shadow: 0 32px 80px rgba(0, 0, 0, 0.3);
}

.lightboxHeader {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 2px 4px;
}

.lightboxMeta {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.lightboxMeta strong {
  font-size: 15px;
  font-weight: 600;
  color: #0e1116;
}

.lightboxMeta span {
  font-size: 12.5px;
  color: #646e7d;
}

.lightboxClose {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  border-radius: 10px;
  border: 1px solid #e5e8ee;
  background: #ffffff;
  color: #1f2530;
  cursor: pointer;
}

.lightboxClose:hover {
  background: #f4f5f7;
}

.lightboxImage {
  display: block;
  width: 100%;
  max-height: calc(92vh - 96px);
  object-fit: contain;
  border-radius: 10px;
  background: #14171c;
}

@media (max-width: 960px) {
  .spotlightGrid,
  .spotlightGrid.reversed {
    grid-template-columns: 1fr;
    gap: 32px;
  }

  .spotlightGrid.reversed .spotlightCopy {
    order: -1;
  }

  .pipelineGrid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .closingCard {
    flex-direction: column;
    align-items: flex-start;
    padding: 36px 28px;
  }

  .closingActions {
    align-items: flex-start;
  }
}

@media (max-width: 720px) {
  .container {
    padding: 0 20px;
  }

  .heroSection {
    padding: 56px 0 64px;
  }

  .heroSubtitle {
    font-size: 15.5px;
  }

  .showcaseStage {
    margin-top: 36px;
    padding: 12px;
  }

  .featuresSection,
  .spotlightSection,
  .pipelineSection {
    padding: 68px 0;
  }

  .featureGrid,
  .pipelineGrid {
    grid-template-columns: 1fr;
  }

  .featureCard {
    padding: 24px;
  }
}
</style>
