<template>
  <div class="notFoundPage">
    <div class="notFoundCard">
      <span class="statusCode">404</span>
      <h1>页面不存在</h1>
      <p>你访问的页面可能已移动或不再对外开放。</p>
      <div class="actions">
        <button type="button" class="secondaryBtn" @click="goBack">返回上一页</button>
        <RouterLink to="/" class="primaryBtn">返回首页</RouterLink>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { RouterLink, useRouter } from 'vue-router'

const router = useRouter()

function goBack(): void {
  router.back()
}
</script>

<style scoped>
.notFoundPage {
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  background: #fafafa;
  color: #0e1116;
  color-scheme: light;
  font-family: 'SF Pro Display', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', -apple-system, BlinkMacSystemFont, system-ui, sans-serif;
}

.notFoundCard {
  width: min(420px, 100%);
  padding: 40px 32px;
  border-radius: 20px;
  background: #ffffff;
  border: 1px solid #e7eaef;
  text-align: center;
}

.statusCode {
  display: inline-block;
  font-family: 'SF Mono', ui-monospace, Menlo, monospace;
  font-size: 13px;
  font-weight: 600;
  letter-spacing: 0.08em;
  color: #15a362;
  padding: 4px 10px;
  border-radius: 999px;
  background: #eef8f2;
}

.notFoundCard h1 {
  margin: 16px 0 8px;
  font-size: 24px;
  font-weight: 700;
  letter-spacing: -0.025em;
}

.notFoundCard p {
  margin: 0;
  font-size: 14px;
  line-height: 1.6;
  color: #626b7a;
}

.actions {
  margin-top: 28px;
  display: flex;
  justify-content: center;
  gap: 10px;
}

.primaryBtn,
.secondaryBtn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 40px;
  padding: 0 18px;
  border-radius: 999px;
  font-size: 13.5px;
  font-weight: 600;
  text-decoration: none;
  cursor: pointer;
}

.primaryBtn {
  background: #0e1116;
  color: #ffffff;
  border: 0;
}

.primaryBtn:hover {
  background: #222732;
}

.secondaryBtn {
  background: #ffffff;
  color: #1f2530;
  border: 1px solid #dce1e9;
}

.secondaryBtn:hover {
  background: #f5f6f8;
}
</style>
