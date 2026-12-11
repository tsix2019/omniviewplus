import { computed, ref } from 'vue'

export type ThemePref = 'system' | 'light' | 'dark'

const KEY = 'ovp.theme'

export function readThemePref(): ThemePref {
  try {
    const v = localStorage.getItem(KEY)
    return v === 'light' || v === 'dark' ? v : 'system'
  } catch {
    return 'system'
  }
}

const media = typeof window !== 'undefined' && typeof window.matchMedia === 'function' ? window.matchMedia('(prefers-color-scheme: dark)') : null
const systemDark = ref(media?.matches ?? false)
media?.addEventListener('change', (e) => {
  systemDark.value = e.matches
})

export const themePref = ref<ThemePref>(readThemePref())

export const resolvedTheme = computed<'light' | 'dark'>(() =>
  themePref.value === 'system' ? (systemDark.value ? 'dark' : 'light') : themePref.value,
)

function apply(pref: ThemePref): void {
  const root = document.documentElement
  if (pref === 'system') delete root.dataset.theme
  else root.dataset.theme = pref
}

export function setTheme(pref: ThemePref): void {
  themePref.value = pref
  try {
    localStorage.setItem(KEY, pref)
  } catch {
    // storage may be disabled; the choice then lasts for this page only
  }
  apply(pref)
}

export function initTheme(): void {
  themePref.value = readThemePref()
  apply(themePref.value)
}
