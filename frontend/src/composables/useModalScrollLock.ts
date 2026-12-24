import { watch } from 'vue'

let visibleModals = 0

// Each visible overlay owns its lock until it closes or its component unmounts.
export function useModalScrollLock(isOpen: () => boolean) {
  watch(isOpen, (open, _, onCleanup) => {
    if (!open) return
    if (++visibleModals === 1) document.body.classList.add('modal-open')
    onCleanup(() => {
      if (--visibleModals === 0) document.body.classList.remove('modal-open')
    })
  }, { immediate: true })
}
