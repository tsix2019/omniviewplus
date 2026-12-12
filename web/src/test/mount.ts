import { RouterLinkStub } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import type { Component, Plugin } from 'vue'
import { createAppI18n, type Locale } from '@/i18n'

// mountOptions gives component tests a fresh active Pinia, the messages of
// locale (English by default), a RouterLink stub and an inline Teleport.
export function mountOptions(locale: Locale = 'en'): { global: { plugins: Plugin[]; stubs: Record<string, Component | boolean> } } {
  const pinia = createPinia()
  setActivePinia(pinia)
  return {
    global: {
      plugins: [pinia, createAppI18n(locale)],
      stubs: { RouterLink: RouterLinkStub, teleport: true },
    },
  }
}
