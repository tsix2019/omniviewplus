import { createApp } from 'vue'
import { pickLocale } from './messages'
import PublicStatusApp from './PublicStatusApp.vue'
import './public.css'

// applyTheme mirrors the panel's theme switch (composables/useTheme.ts): no
// attribute means "follow the system". Only the two known values are set.
export function applyTheme(theme: 'auto' | 'light' | 'dark'): void {
  const root = document.documentElement
  if (theme === 'light' || theme === 'dark') root.dataset.theme = theme
  else delete root.dataset.theme
}

// bootPublicStatus mounts the public status page. It registers no service
// worker and makes no request other than the page's public JSON.
export function bootPublicStatus(slug: string): void {
  let el = document.getElementById('app')
  if (!el) {
    el = document.createElement('div')
    el.id = 'app'
    document.body.appendChild(el)
  }
  const languages = navigator.languages && navigator.languages.length > 0 ? navigator.languages : [navigator.language]
  const locale = pickLocale(languages)
  document.documentElement.lang = locale
  createApp(PublicStatusApp, { slug, locale, onTheme: applyTheme }).mount(el)
}
