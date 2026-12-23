<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { useAppStore } from '@/stores/app'
import { apiGuide } from './apiGuide'

const props = defineProps<{ model: PlazaModel; group: ModelPlazaGroup }>()
const app = useAppStore()
const { copyToClipboard } = useClipboard()
const guide = computed(() => apiGuide(props.model, props.group, app.apiBaseUrl || '', window.location.origin))
const createKey = computed(() => ({ path: '/keys', query: { create: '1', group: String(props.group.id) } }))
</script>

<template>
  <section class="api-guide" aria-label="API 接入">
    <div>
      <div class="guide-row">
        <strong>{{ guide.label }}</strong>
        <button type="button" @click="copyToClipboard(guide.endpoint, '已复制请求地址')">
          <Icon name="copy" size="xs" />复制地址
        </button>
      </div>
      <div class="guide-endpoint">
        <span>{{ guide.method }}</span>
        <code>{{ guide.endpoint }}</code>
      </div>
    </div>

    <div class="guide-auth">
      <div class="guide-row">
        <strong>API 密钥</strong>
        <RouterLink :to="createKey">为此分组创建密钥<Icon name="arrowRight" size="xs" /></RouterLink>
      </div>
      <p>将该分组的密钥存入环境变量 <code>API_KEY</code>，再在终端运行示例。</p>
    </div>

    <div class="guide-sample">
      <div class="guide-row">
        <strong><Icon name="terminal" size="sm" />cURL <small>· Bash</small></strong>
        <button type="button" @click="copyToClipboard(guide.code, '已复制接入示例')">
          <Icon name="copy" size="xs" />复制示例
        </button>
      </div>
      <pre><code>{{ guide.code }}</code></pre>
    </div>
    <p v-if="guide.note" class="guide-note">
      {{ guide.note }}
      <RouterLink v-if="guide.videoDocs" to="/docs/video-api">视频 API 文档<Icon name="arrowRight" size="xs" /></RouterLink>
    </p>
  </section>
</template>

<style scoped>
.api-guide {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
  color: var(--soft);
  font-size: 13px;
  line-height: 1.65;
  overflow-wrap: anywhere;
}
.guide-row,
.api-guide :is(button, a, strong) {
  display: flex;
  align-items: center;
  gap: 6px;
}
.guide-row { justify-content: space-between; flex-wrap: wrap; min-height: 29px; }
.api-guide strong { color: var(--fg); font-weight: 600; }
.api-guide small { color: var(--dim); font-size: 12px; font-weight: 400; }
.api-guide :is(button, a) {
  min-height: 28px;
  font-size: 12px;
  color: var(--accent);
  cursor: pointer;
  border-radius: 5px;
}
.api-guide :is(button, a):hover { color: var(--cyan); }
.api-guide :is(button, a):focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.guide-endpoint,
.guide-sample {
  border: 1px solid var(--edge);
  border-radius: 10px;
  background: var(--base);
}
.guide-endpoint {
  display: flex;
  align-items: baseline;
  gap: 10px;
  padding: 11px 12px;
  margin-top: 6px;
}
.guide-endpoint span {
  color: var(--cyan);
  font-size: 12px;
  font-weight: 650;
}
.api-guide p, .api-guide pre { margin: 0; }
.api-guide code {
  font: 12px/1.7 ui-monospace, SFMono-Regular, Consolas, monospace;
  color: var(--fg);
  overflow-wrap: anywhere;
}
.guide-auth p code { color: var(--cyan); }
.guide-sample { overflow: hidden; }
.guide-sample .guide-row {
  padding: 5px 13px;
  background: var(--tile);
  border-bottom: 1px solid var(--edge);
}
.guide-sample pre {
  padding: 13px;
  white-space: pre-wrap;
  line-height: 1.55;
  tab-size: 2;
}
.api-guide .guide-note { margin-top: -6px; font-size: 12px; }
.guide-note a { display: inline-flex; }
</style>
