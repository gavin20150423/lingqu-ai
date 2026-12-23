import { readonly, ref } from 'vue'

type Appearance = 'light' | 'dark'
const key = 'lingqu:appearance'
const legacy = ['lingqu:admin-theme', 'theme']

function readPreference(): Appearance {
  try {
    for (const name of [key, ...legacy]) {
      const value = localStorage.getItem(name)
      if (value === 'light' || value === 'dark') return value
    }
  } catch { /* Private windows can disable persistent storage. */ }
  return 'dark'
}

const dark = ref(readPreference() === 'dark')
export const isDark = readonly(dark)

function apply(value: Appearance) {
  dark.value = value === 'dark'
  document.documentElement.classList.toggle('dark', dark.value)
}

export function toggleTheme() {
  const next = dark.value ? 'light' : 'dark'
  apply(next)
  try {
    // Older clients and embedded pages still read the original keys.
    for (const name of [key, ...legacy]) localStorage.setItem(name, next)
  } catch { /* Keep the current choice for the rest of this tab. */ }
}

function onStorage(event: StorageEvent) {
  if (event.key === key && (event.newValue === 'light' || event.newValue === 'dark')) {
    apply(event.newValue)
  }
}

export function initAppearance() {
  apply(readPreference())
  window.addEventListener('storage', onStorage)
  return () => window.removeEventListener('storage', onStorage)
}
