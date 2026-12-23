<template>
  <Teleport to="body">
    <dialog ref="dialog" class="media-space ml-dialog" :style="{ '--ml-size': size || '440px' }"
      :aria-label="title" @click.self.stop="dismiss" @cancel.prevent.stop="dismiss"
      @keydown.stop @paste.stop @drop.stop.prevent @dragover.stop.prevent>
      <div class="ml-dialog-body" @click.stop>
        <header class="ml-row">
          <h2 class="ml-truncate">{{ title }}</h2>
          <button type="button" class="ml-btn ml-icon ml-flat ml-push" :disabled="locked" aria-label="关闭" @click="dismiss">
            <Icon name="x" size="sm" />
          </button>
        </header>
        <slot />
      </div>
    </dialog>
  </Teleport>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import './media.css'

const props = defineProps<{ title: string; size?: string; locked?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement>()
function dismiss() {
  if (!props.locked) emit('close')
}
onMounted(() => dialog.value?.showModal())
onBeforeUnmount(() => dialog.value?.close())
</script>

<style scoped>
.ml-dialog {
  position: fixed; inset: 0; margin: auto; padding: 0;
  width: min(var(--ml-size), calc(100% - 24px)); max-width: none;
  max-height: calc(100dvh - 40px); border: 1px solid var(--ml-line);
  border-radius: 16px; background: var(--ml-panel); box-shadow: 0 24px 80px #0004;
  overscroll-behavior: contain;
}
.ml-dialog::backdrop { background: #050b17a8; backdrop-filter: blur(4px) }
.ml-dialog-body { display: grid; grid-template-columns: minmax(0,1fr); gap: 16px; padding: 0 20px 20px }
.ml-dialog-body > header { position: sticky; top: 0; z-index: 3; background: var(--ml-panel); border-bottom: 1px solid var(--ml-line); padding: 10px 0 }
h2 { font-size: 15px; color: var(--ml-ink); font-weight: 650 }
@media (max-width: 560px) { .ml-dialog-body { padding: 0 14px 14px } }
</style>
