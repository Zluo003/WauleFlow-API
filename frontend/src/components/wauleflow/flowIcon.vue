<template>
  <svg :width="size" :height="size" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path :d="paths[name] || paths.arrow" /></svg>
</template>
<script setup lang="ts">
withDefaults(defineProps<{ name: string; size?: number }>(), { size: 20 })
const paths: Record<string, string> = {
  arrow: 'M5 12h14m-5-5 5 5-5 5', upRight: 'M7 17 17 7M7 7h10v10', down: 'M12 4v16m-6-6 6 6 6-6',
  play: 'm9 5 11 7-11 7V5Z', pause: 'M8 5v14M16 5v14', close: 'm6 6 12 12M6 18 18 6',
  cube: 'm12 3 9 5v8l-9 5-9-5V8l9-5Zm0 10 9-5M12 13 3 8m9 5v8',
  spark: 'm12 3 2.5 6.5L21 12l-6.5 2.5L12 21l-2.5-6.5L3 12l6.5-2.5L12 3Z',
  nodes: 'M5 4h5v5H5V4Zm9 11h5v5h-5v-5ZM7.5 9v8h6.5M10 6.5h7v8.5',
  film: 'M3 4h18v16H3V4Zm4 0v16M17 4v16M3 8h4m-4 4h4m-4 4h4m10-8h4m-4 4h4m-4 4h4',
  people: 'M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2m20 0v-2a4 4 0 0 0-3-3.87M14 3.13a4 4 0 0 1 0 7.75M13 7a4 4 0 1 1-8 0 4 4 0 0 1 8 0Z',
  wifi: 'M3 9a15 15 0 0 1 18 0M6 12a10 10 0 0 1 12 0m-9 3a5 5 0 0 1 6 0m-3 3h.01',
  globe: 'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0ZM3 12h18M12 3c5 5 5 13 0 18-5-5-5-13 0-18Z',
  monitor: 'M3 3h18v13H3V3Zm5 18h8m-4-5v5', download: 'M12 3v12m-5-5 5 5 5-5M4 17v4h16v-4',
  check: 'm5 12 4 4L19 6', expand: 'M8 3H3v5m13-5h5v5M3 16v5h5m8 0h5v-5',
  folder: 'M3 5h6l2 3h10v12H3V5Z', camera: 'M3 6h12v12H3V6Zm12 5 6-4v10l-6-4',
  sun: 'M12 2v2m0 16v2M2 12h2m16 0h2M4.93 4.93l1.42 1.42m11.3 11.3 1.42 1.42M4.93 19.07l1.42-1.42m11.3-11.3 1.42-1.42M16 12a4 4 0 1 1-8 0 4 4 0 0 1 8 0Z',
  layers: 'm12 3 10 5-10 5L2 8l10-5ZM2 12l10 5 10-5M2 16l10 5 10-5',
  command: 'M9 7a3 3 0 1 0-3 3h12a3 3 0 1 0-3-3v10a3 3 0 1 0 3-3H6a3 3 0 1 0 3 3V7Z',
  volume: 'M11 4 5 9H2v6h3l6 5V4Zm5 4a6 6 0 0 1 0 8m3-11a10 10 0 0 1 0 14',
  mac: 'M15 5c1-1 1-3 1-3-2 0-3 2-3 3m7 11c-2 4-4 6-7 4-3 2-5 0-7-4S4 7 8 6c2-1 3 1 5 0 3-2 5 0 6 1-4 2-4 7 1 9Z',
  windows: 'm3 5 8-1v8H3V5Zm10-1 8-1v9h-8V4ZM3 14h8v8l-8-1v-7Zm10 0h8v9l-8-1v-8Z',
}
</script>
