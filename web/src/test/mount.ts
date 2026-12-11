import { RouterLinkStub } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import type { Component, Plugin } from 'vue'
import { createAppI18n } from '@/i18n'

// mountOptions gives component tests a fresh active Pinia, English messages,
// a RouterLink stub and an inline Teleport.
export function mountOptions(): { global: { plugins: Plugin[]; stubs: Record<string, Component | boolean> } } {
  const pinia = createPinia()
  setActivePinia(pinia)
  return {
    global: {
      plugins: [pinia, createAppI18n('en')],
      stubs: { RouterLink: RouterLinkStub, teleport: true },
    },
  }
}
