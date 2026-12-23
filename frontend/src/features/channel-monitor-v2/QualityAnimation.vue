<template>
  <div class="animation">
    <div class="bar">
      <span>{{ label }}</span>
      <div class="tools">
        <button v-if="!sourceOpen && hasScript" type="button" @click="toggleScript">
          {{ runScript ? '停止脚本' : '在沙箱中播放脚本' }}
        </button>
        <button v-if="!sourceOpen" type="button" @click="revision++">重播</button>
        <button type="button" @click="toggleSource">{{ sourceOpen ? '返回作品' : '查看 HTML' }}</button>
      </div>
    </div>
    <pre v-if="sourceOpen" tabindex="0" aria-label="模型返回的 HTML">{{ source }}</pre>
    <iframe v-else :key="revision" title="鹈鹕骑车动画预览" referrerpolicy="no-referrer"
            :sandbox="runScript ? 'allow-scripts' : ''" :srcdoc="preview" tabindex="-1"
            allow="camera 'none'; microphone 'none'; geolocation 'none'; clipboard-write 'none'; fullscreen 'none'" />
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import type { QualitySample } from '@/api/monitorQuality'

const props = defineProps<{ source:string; motion?:QualitySample['motion'] }>()
const revision = ref(0)
const runScript = ref(false)
const sourceOpen = ref(false)
const hasScript = computed(() => /<script[\s>]/i.test(props.source))
const label = computed(() => {
  if (sourceOpen.value) return 'HTML 源码'
  if (runScript.value) return '脚本播放中'
  if (props.motion === 'script') return '脚本未运行'
  if (props.motion === 'static') return '未识别到动画'
  return props.motion === 'css' ? 'CSS 动画' : 'SVG 动画'
})
function toggleScript() {
  runScript.value = !runScript.value
  revision.value++
}
function toggleSource() {
  runScript.value = false
  sourceOpen.value = !sourceOpen.value
  revision.value++
}

// A template's inert document never instantiates the supplied elements in the
// application. Keep SVG timing, paths, gradients, transforms and inline CSS.
const preview = computed(() => {
  const template = document.createElement('template')
  template.innerHTML = props.source
  const tree = template.content
  tree.querySelectorAll('meta,base,link,form,iframe,frame,object,embed,portal,foreignObject,audio,video,source,template,script[src],script[href]').forEach(el => el.remove())
  for (const el of Array.from(tree.querySelectorAll('*'))) {
    for (const attr of Array.from(el.attributes)) {
      const name = attr.localName.toLowerCase()
      if (name.startsWith('on') || ['src','srcset','nonce','autofocus','ping'].includes(name) ||
          (name === 'href' && (!attr.value.startsWith('#') || el.localName === 'a'))) {
        el.removeAttributeNode(attr)
      }
    }
  }
  // Each opt-in gets an isolated browsing context. Never grant same-origin,
  // forms, popups, downloads or top navigation to the generated page.
  const scripts = runScript.value ? "'unsafe-inline'" : "'none'"
  const policy = "default-src 'none'; base-uri 'none'; form-action 'none'; style-src 'unsafe-inline'; img-src data:; script-src " +
    scripts + "; script-src-attr 'none'; connect-src 'none'; frame-src 'none'; worker-src 'none'; object-src 'none'"
  const prefix = '<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="' + policy + '">' +
    '<style>html,body{margin:0;width:100%;height:100%;overflow:hidden}body{display:grid;place-items:center;background:white}svg{max-width:100%;max-height:100vh}body>svg:only-of-type{width:100%;height:100%}</style>'
  if (!runScript.value) tree.querySelectorAll('script').forEach(s => s.remove())
  return prefix + template.innerHTML
})
</script>

<style scoped>
.animation { width:100%; height:100%; min-height:0; display:grid; grid-template: auto minmax(0,1fr)/minmax(0,1fr) }
.bar,.tools { display:flex; align-items:center; flex-wrap:wrap; gap:5px 12px }
.bar { justify-content:space-between; padding:7px 12px; background:var(--tile); font-size:12px; color:var(--muted) }
.tools { margin-left:auto }
button { color:var(--blue); font-weight:550 }
button:hover { text-decoration:underline }
iframe,pre { display:block; width:100%; height:100%; margin:0; border:0; min-height:0 }
iframe { background:#fff; pointer-events:none }
pre { overflow:auto; user-select:text; white-space:pre-wrap; overflow-wrap:anywhere; padding:14px; font-size:12px; color:var(--text) }
</style>
