<template>
  <div class="productWindow" :class="{ compact }">
    <div class="windowBar"><div class="trafficLights"><i></i><i></i><i></i></div><span class="windowProject"><flowIcon name="folder" :size="12" /> 遇见长安 / 创作工作区</span><span class="windowSaved"><i></i> 已保存到本地</span></div>
    <div class="windowBody"><img :key="current.src" :src="`/wauleflow/${current.src}`" :alt="current.alt" :loading="eager ? 'eager' : 'lazy'" width="3156" height="1604" /><button class="windowExpand" aria-label="放大产品界面" @click="$emit('expand', current.src)"><flowIcon name="expand" :size="15" /></button><div class="windowCaption"><span class="captionDot"></span>{{ current.label }}<span>真实客户端界面</span></div></div>
    <div v-if="!compact" class="windowTabs"><button v-for="(view, index) in views" :key="view.src" :class="{ selected: active === index }" @click="active = index"><flowIcon :name="view.icon" :size="14" />{{ view.label }}</button><span>WAULEFLOW WORKSPACE</span></div>
  </div>
</template>
<script setup lang="ts">
import { computed, ref } from 'vue'
import flowIcon from './flowIcon.vue'
const props = withDefaults(defineProps<{ initial?: number; compact?: boolean; eager?: boolean }>(), { initial: 0, compact: false, eager: false })
defineEmits<{ expand: [src: string] }>()
const active = ref(props.initial)
const views = [
 { src: 'canvasAgent.webp', label: '画布 × Agent', alt: 'WauleFlow实际客户端中的人物参考节点连线与智能Agent侧边栏', icon: 'nodes' },
 { src: 'trumanMapShot.webp', label: 'WauleDirector 白模预演', alt: 'WauleDirector古城场景、机位视窗与人物演绎时间轴', icon: 'cube' },
 { src: 'videoGenerationNode.webp', label: '视频生成工作流', alt: 'WauleFlow中互相连接的图片、视频生成和音频素材节点', icon: 'film' },
]
const current = computed(() => views[active.value] || views[0])
</script>

<style scoped>
.productWindow{position:relative;display:flex;flex-direction:column;min-height:0;border:1px solid rgba(220,235,255,.18);background:#0b1018;color:#d8e3ef;overflow:hidden;font-family:Manrope,sans-serif}.productWindow.compact .windowTabs{display:none}.windowBar{display:flex;align-items:center;gap:14px;height:32px;padding:0 12px;background:#151d28;color:#8e9cac;font-size:8px}.trafficLights{display:flex;gap:4px}.trafficLights i{width:6px;height:6px;border-radius:50%;background:#f26f62}.trafficLights i:nth-child(2){background:#f4c45d}.trafficLights i:nth-child(3){background:#69ca83}.windowProject{display:flex;align-items:center;gap:5px}.windowSaved{display:flex;align-items:center;gap:5px;margin-left:auto}.windowSaved i,.statusLight{width:5px;height:5px;border-radius:50%;background:#85e3aa;box-shadow:0 0 0 4px rgba(133,227,170,.1)}.windowBody{position:relative;flex:1;min-height:0;background:#0b1018}.windowBody img{display:block;width:100%;height:100%;object-fit:cover;object-position:center}.windowExpand{position:absolute;right:10px;top:10px;display:grid;place-items:center;width:27px;height:27px;border:1px solid rgba(255,255,255,.2);background:rgba(11,16,24,.7);color:#e7edf4;cursor:pointer}.windowCaption{position:absolute;bottom:10px;left:12px;display:flex;align-items:center;gap:7px;padding:6px 8px;background:rgba(7,12,18,.73);color:#e6eef7;font:8px 'DM Mono',monospace}.windowCaption>span:last-child{color:#8c9aaa}.captionDot{width:5px;height:5px;border-radius:50%;background:#8ce3a9}.windowTabs{display:flex;gap:5px;align-items:center;padding:6px;background:#121b25;color:#93a2b3;font-size:8px}.windowTabs button{display:flex;align-items:center;gap:5px;border:1px solid transparent;background:transparent;color:#93a2b3;padding:6px 7px;cursor:pointer;font:8px 'DM Mono',monospace}.windowTabs button.selected{border-color:rgba(255,255,255,.16);color:#e4edf7;background:#1c2937}.windowTabs>span{margin-left:auto;font-size:7px;color:#667789}
</style>
