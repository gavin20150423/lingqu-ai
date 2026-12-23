<template>
  <span class="cover" aria-hidden="true">
    <img v-if="image && image !== failed" :src="image" loading="lazy" alt="" referrerpolicy="no-referrer" @error="failed = image" />
    <svg v-else viewBox="0 0 400 164" preserveAspectRatio="xMidYMid slice" fill="none">
      <defs>
        <linearGradient :id="uid + '-sky'" x2="0" y2="1">
          <stop :stop-color="deep" />
          <stop offset=".42" :stop-color="base" />
          <stop offset=".76" :stop-color="light" />
        </linearGradient>
        <radialGradient :id="uid + '-glow'">
          <stop :stop-color="sun" stop-opacity=".95" />
          <stop offset=".48" :stop-color="light" stop-opacity=".5" />
          <stop offset="1" :stop-color="light" stop-opacity="0" />
        </radialGradient>
        <linearGradient :id="uid + '-moon'" x1=".8" y1="0" x2=".25" y2="1">
          <stop :stop-color="sun" />
          <stop offset=".48" :stop-color="light" />
          <stop offset="1" :stop-color="deep" />
        </linearGradient>
        <linearGradient :id="uid + '-sea'" x2=".18" y2="1">
          <stop :stop-color="light" />
          <stop offset=".45" :stop-color="base" />
          <stop offset="1" :stop-color="deep" />
        </linearGradient>
        <path :id="uid + '-pine'" d="M0 0l-3.5 10 1.7-.5L-5 15l2.6-.6L-7 22H7l-4.6-7.6 2.6.6-3.2-5.5 1.7.5z" />
      </defs>
      <rect width="400" height="164" :fill="paint('sky')" />
      <circle cx="299" cy="78" r="144" :fill="paint('glow')" />
      <g :fill="sun">
        <circle v-for="n in 36" :key="n" :cx="(n * 71) % 394" :cy="(n * n * 11) % 84" :r="n % 7 ? .7 : 1.2" :opacity="n % 3 ? .55 : 1" />
        <path d="M223 20q0 6 5 6-5 0-5 6 0-6-5-6 5 0 5-6M367 35q0 4 4 4-4 0-4 4 0-4-4-4 4 0 4-4" />
      </g>
      <g v-if="scene === 'alpine'">
        <circle cx="306" cy="63" r="33" :fill="sun" />
        <path d="M130 115l72-34 14 3 17-12 57 29 44-32 12 5 54-21v111H130z" :fill="base" opacity=".65" />
        <path d="M40 132l105-40 15 4 46-17 19 1 35-24 37 42 12 6 39-19 8 5 44-16v90H40z" :fill="base" />
        <path d="M225 80l35-24 37 42-31-22 3 8-14-13-17 6 10-9zM308 104l40-19 8 5 44-16-44 24-10-6z" :fill="sun" opacity=".8" />
        <path d="M0 118l94-21 101 9 26-8 32 10 14-7 38 10 95-20v73H0z" :fill="deep" opacity=".5" />
        <path d="M0 164V84l98 23 40 1 99 34 127-31 36-28v81z" :fill="deep" />
        <g :fill="deep">
          <use v-for="n in 17" :key="n" :href="'#' + uid + '-pine'"
            :transform="'translate(' + (408 - n * 9) + ' ' + (66 + n * 4) + ') scale(' + (2.15 - n * .08 + n % 3 * .2) + ')'" />
        </g>
        <path d="M199 164l54-6-21-6 45-8-31-2 18-4-5 3 43 2-47 10 47 9z" :fill="light" />
      </g>
      <g v-else-if="scene === 'waves'">
        <circle cx="278" cy="60" r="29" :fill="sun" />
        <path d="M95 83q36-5 81 6t92-1 132-26v102H95z" :fill="base" opacity=".6" />
        <path d="M0 94Q84 45 180 88T343 90L400 71v93H0z" :fill="paint('sea')" />
        <path d="M83 123C274 171 279 12 400 56v108H83z" :fill="paint('sea')" />
        <path v-for="n in 8" :key="n" d="M83 123C274 171 279 12 400 56" :transform="'translate(0 ' + n * 3 + ')'"
          :stroke="sun" :opacity=".8 / n" />
        <path d="M0 88C125 45 233 184 400 88v76H0z" :fill="base" />
        <path d="M0 88C125 45 233 184 400 88" :stroke="light" stroke-width="2" />
        <path d="M143 142C257 198 308 102 400 102v62H143z" :fill="paint('sea')" />
        <path d="M0 97c169 30 266 93 400 36v31H0z" :fill="deep" />
      </g>
      <g v-else-if="scene === 'sail'">
        <circle cx="310" cy="80" r="46" :fill="sun" />
        <path d="M76 100L181 74l30 13 32-3 55 16 61-20 41-7v35H76z" :fill="base" opacity=".7" />
        <path d="M0 70l97-3 30 20 84 11 23 7h87l29-9 50-7v17H0z" :fill="deep" />
        <path d="M0 105h400v59H0z" :fill="paint('sea')" />
        <g :stroke="sun" stroke-linecap="round">
          <path v-for="n in 19" :key="n" :d="'M' + (285 + (n * 43) % 33) + ' ' + (104 + n * 2.7) + 'h' + (46 - n * 2)" :opacity="1 - n * .04" />
        </g>
        <path d="M237 46q6-4 11 0 3-6 11-6m-10 16q5-2 8 0 2-4 7-4m-48-16q3-2 6 0 2-4 6-4" :stroke="deep" stroke-width="1.5" />
        <path d="M257 128h37l-5 6h-25zm21-1V82l-18 43zm3 0V93l10 33z" :fill="deep" />
        <path d="M262 137h26m-21 4h21m-18 5h10" :stroke="deep" opacity=".65" />
      </g>
      <g v-else>
        <g transform="translate(296 70) rotate(-24)">
          <ellipse rx="106" ry="16" :stroke="light" stroke-width="3" />
          <circle r="54" :fill="paint('moon')" />
          <path d="M-106 0a106 16 0 0 0 212 0" :stroke="sun" stroke-width="3" />
          <ellipse rx="114" ry="21" :stroke="sun" opacity=".6" />
          <circle cx="-80" cy="21" r="8" :fill="paint('moon')" />
        </g>
        <path d="M0 94l155-3 72 14 55 14 75-17 43-22v84H0z" :fill="base" />
        <path d="M0 96l134-12 45 22 113 31 108-26v53H0z" :fill="paint('sea')" />
        <path d="M400 94c-96 44-132 17-188 70h188z" :fill="deep" />
        <path d="M400 94c-96 44-132 17-188 70l55-27 65-15z" :fill="light" opacity=".5" />
      </g>
    </svg>
    <span class="imprint">
      <span class="edition"><i />{{ category }}</span>
      <strong v-if="caption">{{ caption }}</strong>
    </span>
  </span>
</template>

<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import type { StoreProduct } from '@/types/store'

const props = defineProps<{ product: StoreProduct; category: string; caption?: string }>()
const uid = useId()
const paint = (name: string) => 'url(#' + uid + '-' + name + ')'
const image = computed(() => props.product.cover_url || props.product.image_url || '')
const failed = ref('')
const themes = [
  ['alpine', '#152158', '#5265ce', '#c4b9ff', '#fff0e2'],
  ['waves', '#073b50', '#0c8899', '#6fe7ce', '#e7fff3'],
  ['sail', '#41204e', '#c05063', '#ff995b', '#fff0b2'],
  ['orbit', '#2d145a', '#8347bc', '#e898ec', '#fff5e8'],
  ['orbit', '#07274d', '#156ab0', '#75e7ed', '#e9faff'],
  ['sail', '#221e56', '#7253b8', '#ed8ac4', '#ffedda'],
  ['alpine', '#42254f', '#985473', '#f4b072', '#fff7cf'],
  ['waves', '#132741', '#3c658c', '#98b4f8', '#f2efff'],
]
const theme = computed(() => themes[Math.abs(props.product.id - Math.sign(props.product.id)) % themes.length])
const scene = computed(() => theme.value[0])
const deep = computed(() => theme.value[1])
const base = computed(() => theme.value[2])
const light = computed(() => theme.value[3])
const sun = computed(() => theme.value[4])
</script>

<style scoped>
.cover { position:relative; display:block; overflow:hidden; aspect-ratio:400/164; background:#212e4e; container-type:inline-size }
.cover > svg, .cover > img { width:100%; height:100%; object-fit:cover }
.imprint { display:flex; flex-direction:column; align-items:flex-start; justify-content:center; position:absolute; inset:0; padding:6.4%; color:white; text-shadow:0 2px 12px #0b13283b; background:linear-gradient(90deg, #070c23a6, #0b0e3047 45%,transparent 70%) }
.edition { display:flex; align-items:center; gap:9px; min-width:0; max-width:75%; font-size:clamp(12px,4cqw,17px); line-height:1.5; letter-spacing:.06em; font-weight:600; overflow-wrap:anywhere }
.edition i { width:12px; height:12px; flex:none; transform:skew(-21deg); background:repeating-linear-gradient(90deg,white 0 2px,transparent 2px 5px) }
.imprint strong { font-size:clamp(24px,9.5cqw,40px); line-height:1.3; font-weight:650; margin-top:6px; letter-spacing:-.03em }
</style>
