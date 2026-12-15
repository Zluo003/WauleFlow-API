<template>
  <div class="shotEditor">
    <div class="monitorBar"><span><i></i> DIRECTOR'S MONITOR</span><span>遇见长安 / SEQUENCE 01</span><span>24 FPS · 16:9</span></div>
    <div class="monitorFrame">
      <img :key="currentShot.image" :src="`/wauleflow/${currentShot.image}`" :alt="currentShot.label" :style="{ transform: `scale(${1.02 + progress * .001}) translateX(${-progress * .018}%)` }" />
      <div class="frameShade"></div>
      <span class="frameCorner topLeft"></span><span class="frameCorner topRight"></span><span class="frameCorner bottomLeft"></span><span class="frameCorner bottomRight"></span>
      <div class="monitorTitle"><span>PREVIS → STORYBOARD → VIDEO</span><strong>把下一镜，<br />留在同一个故事里。</strong></div>
      <span class="shotMeta">{{ currentShot.lens }}<br />{{ currentShot.motion }}</span>
      <div class="frameTime"><i></i> 00:00:{{ String(Math.floor(progress / 8)).padStart(2, '0') }}:{{ String(Math.floor(progress * 3) % 24).padStart(2, '0') }}</div>
      <span class="monitorDisclaimer">预演画面 · 本地动效演示</span>
    </div>
    <div class="editControls"><button :aria-label="playing ? '暂停镜头演示' : '播放镜头演示'" @click="playing = !playing"><flowIcon :name="playing ? 'pause' : 'play'" :size="16" /></button><span>0{{ active + 1 }} / 03</span><input v-model.number="progress" type="range" min="0" max="100" aria-label="拖动镜头播放进度" /><b>{{ currentShot.label }}</b><flowIcon name="film" :size="16" /></div>
    <div class="shotTimeline"><button v-for="(item,index) in shots" :key="item.label" :class="{ selected: active === index }" @click="selectShot(index)"><img :src="`/wauleflow/${item.image}`" :alt="item.label" /><span><b>0{{ index + 1 }}</b>{{ item.label }}<small>{{ item.lens }}</small></span><i v-if="active === index" :style="{ left: `${progress}%` }"></i></button></div>
    <div class="shotFlow"><span>剧本</span><i>→</i><span>白模分镜</span><i>→</i><span>首尾帧</span><i>→</i><span>视频生成</span><b>一个镜头，一条可追溯的创作链。</b></div>
  </div>
</template>
<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref } from 'vue'
import flowIcon from './flowIcon.vue'
const shots = [
  { image: 'aerialFrame.webp', label: '古城 / 建立空间', lens: '24 MM', motion: 'AERIAL · 鸟瞰' },
  { image: 'streetFrame.webp', label: '相遇 / 人物走位', lens: '35 MM', motion: 'DOLLY · 推进' },
  { image: 'templeFrame.webp', label: '庙门 / 场景衔接', lens: '50 MM', motion: 'PAN · 横移' },
]
const active = ref(1)
const progress = ref(24)
const playing = ref(true)
const currentShot = computed(() => shots[active.value])
let timer: ReturnType<typeof setInterval> | undefined
let visible = true
const selectShot = (index: number) => { active.value = index; progress.value = 0 }
onMounted(() => {
  if (matchMedia('(prefers-reduced-motion: reduce)').matches) playing.value = false
  timer = setInterval(() => {
    visible = !document.hidden
    if (!playing.value || !visible) return
    progress.value += .35
    if (progress.value >= 100) { progress.value = 0; active.value = (active.value + 1) % shots.length }
  }, 50)
})
onBeforeUnmount(() => clearInterval(timer))
</script>
<style scoped>
.shotEditor{background:#12100e;color:#ede4d6;overflow:hidden;border:1px solid #e7c27c33;font-family:Manrope,system-ui,sans-serif}.monitorBar{display:flex;justify-content:space-between;align-items:center;padding:13px 20px;font:9px 'DM Mono',monospace;letter-spacing:.08em;color:#a89c8a}.monitorBar i,.frameTime i{display:inline-block;width:5px;height:5px;border-radius:50%;background:#e7c27c;margin-right:8px;box-shadow:0 0 12px #e7c27c66}.monitorFrame{position:relative;height:310px;overflow:hidden;background:#272923}.monitorFrame>img{width:100%;height:100%;object-fit:cover;object-position:center 55%;will-change:transform;transition:opacity .4s;filter:brightness(.65) saturate(.72);animation:shotIn .6s ease both}.frameShade{position:absolute;inset:0;background:linear-gradient(90deg,#0d0e0bbd,transparent 70%),linear-gradient(0deg,#11100edd,transparent 30%)}.monitorTitle{position:absolute;left:40px;top:50%;transform:translateY(-50%)}.monitorTitle>span{font:9px 'DM Mono',monospace;color:#e7c27c;letter-spacing:.1em}.monitorTitle strong{display:block;font:500 clamp(24px,3vw,45px)/1.3 system-ui,sans-serif;letter-spacing:-.05em;margin-top:20px}.frameCorner{position:absolute;width:18px;height:18px;border-color:#e7c27c66;border-style:solid}.topLeft{top:18px;left:18px;border-width:1px 0 0 1px}.topRight{top:18px;right:18px;border-width:1px 1px 0 0}.bottomLeft{bottom:18px;left:18px;border-width:0 0 1px 1px}.bottomRight{bottom:18px;right:18px;border-width:0 1px 1px 0}.shotMeta{position:absolute;right:36px;top:30px;font:9px/1.8 'DM Mono',monospace;text-align:right;color:#e4e6d9}.frameTime{position:absolute;right:36px;bottom:30px;font:13px 'DM Mono',monospace;color:#e7c27c}.monitorDisclaimer{position:absolute;left:36px;bottom:28px;font-size:9px;color:#b9b9ac}.editControls{display:flex;align-items:center;gap:14px;padding:12px 20px;border-bottom:1px solid #e7c27c22;font:9px 'DM Mono',monospace;color:#b0a38f}.editControls>button{display:grid;place-items:center;width:30px;height:30px;background:#e7c27c;color:#1c1710;border:0;cursor:pointer}.editControls input{flex:1;min-width:50px;accent-color:#e7c27c;cursor:ew-resize;height:2px}.editControls b{font-weight:400}.shotTimeline{display:grid;grid-template-columns:repeat(3,1fr);gap:8px;padding:14px 20px}.shotTimeline button{position:relative;display:flex;align-items:center;gap:12px;min-width:0;padding:0;border:1px solid #fff2;background:#211e18;color:#b9ae9c;cursor:pointer;text-align:left;overflow:hidden}.shotTimeline button.selected{border-color:#e7c27c;color:#f4ead7}.shotTimeline img{width:90px;height:60px;object-fit:cover;filter:saturate(.6)}.shotTimeline span{font-size:10px;display:flex;flex-direction:column;gap:3px}.shotTimeline b{font:8px 'DM Mono',monospace;color:#e7c27c}.shotTimeline small{font:8px 'DM Mono',monospace;color:#867b6c}.shotTimeline i{position:absolute;height:100%;top:0;width:1px;background:#f8e4ae;box-shadow:0 0 8px #f8e4ae88;pointer-events:none}.shotFlow{display:flex;align-items:center;gap:14px;padding:4px 20px 18px;font-size:10px;color:#a99b84}.shotFlow i{color:#e7c27c;font-style:normal}.shotFlow b{margin-left:auto;font-size:9px;font-weight:400;color:#746b5c}@keyframes shotIn{from{opacity:.3}to{opacity:1}}@media(max-width:620px){.monitorBar{font-size:7px;padding:12px}.monitorBar>span:nth-child(2){display:none}.monitorFrame{height:240px}.monitorTitle{left:28px}.monitorTitle>span{font-size:7px}.shotMeta{right:25px;font-size:7px}.shotTimeline{padding:10px;gap:5px}.shotTimeline button{display:block}.shotTimeline img{width:100%;height:52px}.shotTimeline span{padding:7px;font-size:8px}.shotTimeline small{display:none}.shotFlow{gap:9px;padding:6px 12px 16px;font-size:9px}.shotFlow b,.editControls>b,.editControls>svg{display:none}.frameTime{font-size:10px;right:25px}.monitorDisclaimer{font-size:8px;left:25px}.editControls{padding:10px 12px}}
</style>
