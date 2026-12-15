<template>
  <header class="siteHeader">
    <div class="headerInner">
      <RouterLink to="/" class="brandLink" aria-label="WauleFlow 首页">
        <span class="brandMark">
          <img src="/wauleflow/logo.svg" alt="WauleFlow" class="brandLogo" />
        </span>
        <span class="brandName">WauleFlow</span>
      </RouterLink>

      <nav class="desktopNav" aria-label="主导航">
        <RouterLink to="/#features" class="navLink">产品特性</RouterLink>
        <RouterLink to="/#previs" class="navLink">白模预演</RouterLink>
        <RouterLink to="/#workflow" class="navLink">工作流</RouterLink>
        <RouterLink
          to="/download"
          class="navLink"
          :class="{ active: isDownloadPage }"
        >
          下载客户端
        </RouterLink>
      </nav>

      <div class="headerActions">
        <RouterLink
          v-if="isDownloadPage"
          to="/"
          class="ghostAction"
        >
          返回产品介绍
        </RouterLink>
        <RouterLink
          v-else
          to="/download"
          class="primaryAction"
        >
          <span>下载客户端</span>
          <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true">
            <path d="M8 2.5v8.25m0 0L4.5 7.25M8 10.75l3.5-3.5M3 13.5h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </RouterLink>

        <button
          type="button"
          class="mobileToggle"
          :aria-expanded="mobileMenuOpen"
          aria-label="切换导航菜单"
          @click="mobileMenuOpen = !mobileMenuOpen"
        >
          <svg v-if="!mobileMenuOpen" width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <path d="M4 7h16M4 12h16M4 17h16" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" />
          </svg>
          <svg v-else width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <path d="M6 6l12 12M18 6L6 18" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" />
          </svg>
        </button>
      </div>
    </div>

    <div v-if="mobileMenuOpen" class="mobileNav">
      <RouterLink to="/#features" class="mobileLink" @click="mobileMenuOpen = false">产品特性</RouterLink>
      <RouterLink to="/#previs" class="mobileLink" @click="mobileMenuOpen = false">白模预演</RouterLink>
      <RouterLink to="/#workflow" class="mobileLink" @click="mobileMenuOpen = false">工作流</RouterLink>
      <RouterLink to="/download" class="mobileLink" @click="mobileMenuOpen = false">下载客户端</RouterLink>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { RouterLink, useRoute } from 'vue-router'

const route = useRoute()
const mobileMenuOpen = ref(false)
const isDownloadPage = computed(() => route.path === '/download')
</script>

<style scoped>
.siteHeader {
  position: sticky;
  top: 0;
  z-index: 40;
  background: rgba(255, 255, 255, 0.86);
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
  border-bottom: 1px solid #eceef2;
}

.headerInner {
  max-width: 1160px;
  margin: 0 auto;
  padding: 0 28px;
  height: 68px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
}

.brandLink {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  color: #0e1116;
  text-decoration: none;
}

.brandMark {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border-radius: 8px;
  background: #f4f5f7;
  border: 1px solid #e6e8ec;
}

.brandLogo {
  width: 19px;
  height: 19px;
  object-fit: contain;
}

.brandName {
  font-size: 16px;
  font-weight: 700;
  letter-spacing: -0.03em;
  color: #0e1116;
}

.desktopNav {
  display: flex;
  align-items: center;
  gap: 28px;
}

.navLink {
  font-size: 14px;
  font-weight: 500;
  color: #555e6d;
  text-decoration: none;
  transition: color 0.16s ease;
}

.navLink:hover,
.navLink.active {
  color: #0e1116;
}

.headerActions {
  display: flex;
  align-items: center;
  gap: 10px;
}

.primaryAction,
.ghostAction {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 38px;
  padding: 0 16px;
  border-radius: 999px;
  font-size: 13.5px;
  font-weight: 600;
  text-decoration: none;
  transition: background-color 0.16s ease, border-color 0.16s ease, color 0.16s ease, transform 0.16s ease;
}

.primaryAction {
  background: #0e1116;
  color: #ffffff;
}

.primaryAction:hover {
  background: #222732;
}

.ghostAction {
  background: #ffffff;
  color: #0e1116;
  border: 1px solid #dfe3ea;
}

.ghostAction:hover {
  background: #f6f7f9;
  border-color: #cfd5df;
}

.mobileToggle {
  display: none;
  align-items: center;
  justify-content: center;
  width: 38px;
  height: 38px;
  border-radius: 10px;
  border: 1px solid #e5e8ee;
  background: #ffffff;
  color: #0e1116;
  cursor: pointer;
}

.mobileNav {
  display: none;
  flex-direction: column;
  padding: 12px 24px 20px;
  background: #ffffff;
  border-top: 1px solid #eceef2;
}

.mobileLink {
  padding: 11px 4px;
  font-size: 15px;
  font-weight: 500;
  color: #1f2530;
  text-decoration: none;
  border-bottom: 1px solid #f2f4f7;
}

.mobileLink:last-child {
  border-bottom: 0;
}

@media (max-width: 768px) {
  .headerInner {
    padding: 0 20px;
    height: 62px;
  }

  .desktopNav {
    display: none;
  }

  .mobileToggle {
    display: inline-flex;
  }

  .mobileNav {
    display: flex;
  }
}
</style>
