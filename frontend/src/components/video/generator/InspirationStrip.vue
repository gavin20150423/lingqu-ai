<template>
  <section class="inspirations" aria-label="镜头灵感">
    <div class="strip-title">
      <h2><Icon name="sparkles" size="sm" />镜头灵感</h2>
      <span>{{ films.length }} 部作品</span>
    </div>

    <div ref="rail" class="screenings" aria-live="polite">
      <article v-for="film in visibleFilms" :key="film.id" class="screening">
        <button
          type="button" class="remix-cue" :disabled="disabled" :title="film.remix.original || film.remix.prompt"
          :aria-label="'借用描述，添加「' + film.title + '」的描述'" @click="addCue(film)"
        >
          借用描述
        </button>
        <RouterLink v-if="!disabled" class="make" :to="remixURL(film)" :aria-label="'做同款「' + film.title + '」'">
          做同款<Icon name="arrowRight" size="xs" />
        </RouterLink>
        <button v-else type="button" class="make" disabled>做同款<Icon name="arrowRight" size="xs" /></button>
        <button
          type="button" class="poster" :disabled="disabled" :aria-label="'播放原片「' + film.title + '」'"
          @click="hover = undefined; viewing = film"
          @pointerenter="hover = $event.pointerType === 'mouse' ? film.id : undefined"
          @pointerleave="hover = undefined" @blur="hover = undefined"
        >
          <PublishedFilm :item="film" :active="!viewing && !disabled" :hover="hover === film.id" />
          <span class="play-mark"><Icon name="play" size="xs" /></span>
          <span class="length">{{ duration(film.outputInfo.seconds) }}</span>
          <span class="film-name">{{ film.title }}</span>
        </button>
        <a
          class="credit" :href="film.videoPage" target="_blank" rel="noopener noreferrer"
          :aria-label="film.title + '，查看 ' + film.author + ' 的原片出处'" :title="film.repoName + ' · ' + film.author"
        >
          <span>{{ film.author }}</span><Icon name="externalLink" size="xs" />
        </a>
      </article>
    </div>

    <button type="button" class="next-set" aria-label="换一组镜头灵感" @click="changeSet">
      <Icon name="refresh" size="xs" />换一组
    </button>
    <PublishedDialog
      v-if="viewing" :item="viewing" @close="viewing = undefined"
      @open="openWorkflow(viewing)" @remix="startRemix(viewing, $router)"
    />
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import type { Router } from 'vue-router'
import { previewSuffix, useVideoPreview } from '../videoPreview'
import Icon from '@/components/icons/Icon.vue'
import PublishedDialog from '../workflows/PublishedDialog.vue'
import PublishedFilm from '../workflows/PublishedFilm.vue'
import { published, type PublishedExample } from '../workflows/published'

const props = defineProps<{ disabled?: boolean }>()
const suffix = previewSuffix(useVideoPreview())
const emit = defineEmits<{ add: [prompt: string] }>()
const viewing = ref<PublishedExample>()
const hover = ref<string>()
const rail = ref<HTMLDivElement>()
const offset = ref(0)
const batch = ref(5)
let observer: ResizeObserver | undefined
onMounted(() => {
  if (!rail.value || typeof ResizeObserver === 'undefined') return
  observer = new ResizeObserver(([entry]) => {
    const width = entry.contentRect.width
    batch.value = width >= 2151 ? 8 : width >= 1801 ? 7 : width >= 1451 ? 6 : width > 715 && width <= 910 ? 4 : 5
  })
  observer.observe(rail.value)
})
onBeforeUnmount(() => observer?.disconnect())

// Lead with published posters so the first row does not fetch five full MP4s.
const featured = [
  'templates_product_scene_transformation', 'video_minimax_h3_t2v', 'video_ltx2_5_flf2v',
  'api_seedance2_5_i2v_1080p', 'video_ltx2_3_flf2v'
]
const films = [
  ...featured.flatMap(id => published.filter(item => item.id === id)),
  ...published.filter(item => !featured.includes(item.id))
]
const visibleFilms = computed(() =>
  Array.from({ length: Math.min(batch.value, films.length) }, (_, i) => films[(offset.value + i) % films.length])
)

function duration(seconds: number) {
  const time = Math.round(seconds)
  return Math.floor(time / 60) + ':' + String(time % 60).padStart(2, '0')
}

async function changeSet() {
  hover.value = undefined
  offset.value = (offset.value + batch.value) % films.length
  await nextTick()
  if (rail.value) rail.value.scrollLeft = 0
}

function addCue(film: PublishedExample) {
  if (props.disabled) return
  viewing.value = undefined
  emit('add', film.remix.original || film.remix.prompt)
}

function remixURL(film: PublishedExample) {
  return '/videos?remix=' + encodeURIComponent(film.id) + suffix
}

function startRemix(film: PublishedExample, router: Router) {
  if (props.disabled) return
  viewing.value = undefined
  void router.push(remixURL(film))
}

function openWorkflow(film: PublishedExample) {
  // Preserve the current composition, including any local reference files.
  window.open('/videos?tab=comfy&example=' + encodeURIComponent(film.id) + suffix, '_blank', 'noopener,noreferrer')
}
</script>

<style scoped>
.inspirations {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: center;
  gap: 13px;
  min-width: 0;
  container-type: inline-size;
  color: var(--cr-ink, #f3f5fc);
}
.strip-title, .strip-title h2, .next-set, .remix-cue, .make, .credit, .play-mark {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.strip-title { gap: 12px }
.strip-title h2 { font-size: 16px; font-weight: 640; margin: 0 }
.strip-title svg { color: var(--cr-violet, #aaa7ff) }
.strip-title > span { font-size: 12px; color: var(--cr-blue, #8c96ab) }
.inspirations button {
  border: 0;
  padding: 0;
  background: none;
  cursor: pointer;
  line-height: 1.4;
  transition: color .18s ease, background-color .18s ease;
}
.inspirations :is(button, a):focus-visible { outline: 2px solid var(--cr-focus, #b2beff); outline-offset: -2px }
.inspirations button:disabled { opacity: .65; cursor: not-allowed }
.inspirations .next-set {
  grid-column: 2;
  grid-row: 1;
  padding: 5px 6px;
  border-radius: 7px;
  justify-content: center;
  font-size: 12px;
  color: var(--cr-ink, #b3bbcf);
}
.next-set svg { transition: transform .4s ease }
.next-set:hover svg { transform: rotate(175deg) }
.inspirations .next-set:hover { color: var(--cr-blue, white); background: var(--cr-hover, #ffffff0b) }
.screenings {
  grid-column: 1 / -1;
  display: grid;
  grid-auto-flow: column;
  grid-auto-columns: calc((100% - 48px) / 5);
  gap: 12px;
  overflow-x: auto;
  scrollbar-width: none;
  scroll-snap-type: x mandatory;
  overscroll-behavior-inline: contain;
}
.screenings::-webkit-scrollbar { display: none }
.screening {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  overflow: hidden;
  scroll-snap-align: start;
  background: var(--cr-panel, #171c29);
  border-radius: 13px;
  border: 1px solid var(--cr-line, #ffffff14);
  transition: border-color .2s ease;
}
.screening:is(:hover, :focus-within) { border-color: var(--cr-focus, #a9b5ee75) }
.inspirations .poster {
  grid-column: 1 / -1;
  grid-row: 1;
  position: relative;
  isolation: isolate;
  overflow: hidden;
  width: 100%;
  aspect-ratio: 1.38;
  background: #111623;
  color: white;
  text-align: left;
}
.poster :deep(.published-film) { z-index: -2; transition: transform .55s cubic-bezier(.2, .75, .2, 1) }
.poster :deep(.waiting) {
  position: absolute;
  top: 14px;
  left: 47px;
  font-size: 0;
  filter: drop-shadow(0 1px 4px #000);
}
.poster :deep(.waiting i) { border-color: #ffffff66; border-top-color: white }
.poster:hover :deep(.published-film) { transform: scale(1.06) }
.poster::before {
  content: '';
  position: absolute;
  inset: 0;
  z-index: -1;
  background: linear-gradient(180deg, #0a0f1945, transparent 36%, #0b0e1745 55%, #090c15e8 100%);
}
.play-mark, .length {
  position: absolute;
  top: 10px;
  background: #080d19a1;
  backdrop-filter: blur(9px);
}
.play-mark {
  left: 10px;
  border-radius: 50%;
  border: 1px solid #ffffff52;
  justify-content: center;
  width: 27px;
  height: 27px;
  transition: background-color .25s, color .25s;
}
.play-mark svg { margin-left: 1px; fill: currentColor }
.poster:is(:hover,:focus-visible) .play-mark { background: white; color: #171c29 }
.length {
  right: 10px;
  padding: 3px 6px;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  border-radius: 6px;
}
.film-name, .credit span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap }
.film-name {
  position: absolute;
  inset: auto 11px 27px;
  font-size: 14px;
  font-weight: 600;
  text-shadow: 0 1px 8px #02041099;
}
.inspirations .remix-cue, .inspirations .make {
  grid-row: 2;
  min-height: 39px;
  gap: 4px;
  padding: 0 6px;
  font-size: 12px;
  text-decoration: none;
  justify-content: center;
}
.credit {
  z-index: 1;
  grid-column: 1 / -1;
  grid-row: 1;
  align-self: end;
  justify-self: start;
  max-width: 100%;
  padding: 3px 11px 7px;
  font-size: 11px;
  color: #d1d8e6;
  text-decoration: none;
}
.credit svg { width: 11px; flex-shrink: 0 }
.credit:hover { color: white }
.inspirations .remix-cue { grid-column: 1; color: var(--cr-ink, #bec6d5) }
.inspirations .make { grid-column: 2; color: var(--cr-blue-deep, #bcc9ff); font-weight: 550; background: var(--cr-active, #adb9fd0d) }
.inspirations :is(.remix-cue, .make):hover { color: var(--cr-blue, #e2e8ff); background: var(--cr-hover, #b4c1ff20) }
@container (min-width: 1451px) {
  .screenings { grid-auto-columns: calc((100% - 60px) / 6) }
}
@container (min-width: 1801px) {
  .screenings { grid-auto-columns: calc((100% - 72px) / 7) }
}
@container (min-width: 2151px) {
  .screenings { grid-auto-columns: calc((100% - 84px) / 8) }
}
@container (max-width: 910px) {
  .screenings { grid-auto-columns: calc((100% - 36px) / 4) }
}
@container (max-width: 715px) {
  .screenings { grid-auto-columns: max(176px, 30%); gap: 10px }
}
@container (max-width: 470px) {
  .screenings { grid-auto-columns: max(173px, 58%) }
  .inspirations .remix-cue, .inspirations .make { min-height: 44px }
}
@container (max-width: 300px) {
  .strip-title > span { display: none }
}
@media (prefers-reduced-motion: reduce) {
  .inspirations *, .poster :deep(.published-film) { transition: none }
  .poster:hover :deep(.published-film), .next-set:hover svg { transform: none }
}
</style>
