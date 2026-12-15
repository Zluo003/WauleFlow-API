<template>
  <footer class="siteFooter">
    <div class="footerInner">
      <div class="footerTop">
        <div class="footerBrand">
          <RouterLink to="/" class="brandRow">
            <span class="brandMark">
              <img src="/wauleflow/logo.svg" alt="WauleFlow" class="brandLogo" />
            </span>
            <span class="brandTitle">WauleFlow</span>
          </RouterLink>
          <p class="brandDesc">
            面向创作者的 AI 影像创作工作台。把画布工作流、3D 白模预演、智能 Agent 与多模态模型收进同一方桌面窗口。
          </p>
        </div>

        <div class="footerColumns">
          <div class="footerCol">
            <span class="colTitle">产品</span>
            <RouterLink to="/#features">核心特性</RouterLink>
            <RouterLink to="/#previs">白模预演</RouterLink>
            <RouterLink to="/#workflow">创作工作流</RouterLink>
          </div>
          <div class="footerCol">
            <span class="colTitle">客户端</span>
            <RouterLink to="/download">下载桌面端</RouterLink>
            <RouterLink to="/download#install-guide">安装与更新说明</RouterLink>
          </div>
          <div class="footerCol">
            <span class="colTitle">系统</span>
            <RouterLink to="/admin">管理后台</RouterLink>
          </div>
        </div>
      </div>

      <div class="footerBottom">
        <span>© 2026 WauleFlow. 保留所有权利。</span>
        <span class="footerTagline">Creative work, in one flow.</span>
      </div>
    </div>
  </footer>
</template>

<script setup lang="ts">
import { RouterLink } from 'vue-router'
</script>

<style scoped>
.siteFooter {
  background: #fafafa;
  border-top: 1px solid #eceef2;
  color: #555e6d;
}

.footerInner {
  max-width: 1160px;
  margin: 0 auto;
  padding: 56px 28px 36px;
}

.footerTop {
  display: flex;
  justify-content: space-between;
  gap: 48px;
  padding-bottom: 40px;
  border-bottom: 1px solid #eaedf2;
}

.footerBrand {
  max-width: 360px;
}

.brandRow {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  text-decoration: none;
  color: #0e1116;
}

.brandMark {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border-radius: 7px;
  background: #ffffff;
  border: 1px solid #e6e8ec;
}

.brandLogo {
  width: 17px;
  height: 17px;
  object-fit: contain;
}

.brandTitle {
  font-size: 15px;
  font-weight: 700;
  letter-spacing: -0.02em;
}

.brandDesc {
  margin: 14px 0 0;
  font-size: 13.5px;
  line-height: 1.7;
  color: #667080;
}

.footerColumns {
  display: flex;
  gap: 64px;
}

.footerCol {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.colTitle {
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 0.04em;
  color: #0e1116;
  margin-bottom: 4px;
}

.footerCol a {
  font-size: 13.5px;
  color: #5c6575;
  text-decoration: none;
  transition: color 0.16s ease;
}

.footerCol a:hover {
  color: #0e1116;
}

.footerBottom {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding-top: 24px;
  font-size: 12.5px;
  color: #7c8594;
}

.footerTagline {
  font-family: 'SF Mono', ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 11.5px;
  letter-spacing: 0.02em;
}

@media (max-width: 768px) {
  .footerInner {
    padding: 44px 20px 28px;
  }

  .footerTop {
    flex-direction: column;
    gap: 32px;
  }

  .footerColumns {
    gap: 36px;
    flex-wrap: wrap;
  }

  .footerBottom {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>
