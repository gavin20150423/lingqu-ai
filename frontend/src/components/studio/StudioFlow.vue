<template>
  <svg class="flow" aria-hidden="true" viewBox="0 0 800 200" preserveAspectRatio="none">
    <defs>
      <linearGradient id="flow-spectrum">
        <stop stop-color="#4673fa" stop-opacity="0"/>
        <stop offset=".27" stop-color="#44bdff"/>
        <stop offset=".45" stop-color="#69fff2"/>
        <stop offset=".65" stop-color="#769bff"/>
        <stop offset=".84" stop-color="#af83ff"/>
        <stop offset="1" stop-color="#7466ff"/>
      </linearGradient>
      <filter id="haze" x="-40%" y="-80%" width="180%" height="260%"><feGaussianBlur stdDeviation="15"/></filter>
    </defs>
    <g stroke="url(#flow-spectrum)" fill="none">
      <g filter="url(#haze)" opacity=".46" stroke-width="14">
        <path v-for="n in 5" :key="n" :d="curve(n/6)"/>
      </g>
      <path v-for="n in 76" :key="n" :d="curve(n/76)" :opacity=".24 + .42 * Math.cos(n/13)**2" stroke-width=".86"/>
      <path v-for="n in 8" :key="'p'+n" class="pulse" :d="curve(n/9)" stroke-width="2.1"
        :style="{ animationDelay: -n*1.87+'s', animationDuration: (5+n/3)+'s' }"/>
    </g>
    <circle v-for="n in 115" :key="n" :cx="120+(n*329.3)%680" :cy="(n*n*27.3)%200"
      :r="n%9===0 ? 1.45 : .65" fill="#bcddff" :opacity="(n%8+1)*.081" />
  </svg>
</template>
<script setup lang="ts">
function curve(t: number) {
  const h = Math.sin(t*Math.PI)
  return `M0 ${126+82*t} C180 ${153+25*t},220 ${10+187*t},365 ${98+55*t-47*h} S570 ${265-385*t},720 ${47+116*t-84*h} S820 ${108+160*t},870 104`
}
</script>
<style scoped>
.flow { position:absolute; right:0; top:0; width:72%; height:100%; pointer-events:none; mask-image:linear-gradient(90deg,transparent,#000 32%) }
.pulse { stroke-dasharray:4 1020; stroke-linecap:round; animation:travel linear infinite }
@keyframes travel { to { stroke-dashoffset:-1024 } }
@media(max-width:620px) { .flow { width:95%; opacity:.55; mask-image:linear-gradient(90deg,transparent 10%,black 92%) } }
</style>
