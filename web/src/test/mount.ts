import { RouterLinkStub } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import type { Component, Plugin } from 'vue'
import type { Locale } from '@/i18n'
import { testI18n } from './i18n'

// mountOptions gives component tests a fresh active Pinia, the messages of
// locale (English by default), a RouterLink stub and an inline Teleport.
export function mountOptions(locale: Locale = 'en'): { global: { plugins: Plugin[]; stubs: Record<string, Component | boolean> } } {
  const pinia = createPinia()
  setActivePinia(pinia)
  return {
    global: {
      plugins: [pinia, testI18n(locale)],
      stubs: { RouterLink: RouterLinkStub, teleport: true },
    },
  }
}
