import { mount, RouterLinkStub } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'
import { createAppI18n } from '@/i18n'
import ja from '@/i18n/ja.json'
import AuthFrame from './AuthFrame.vue'

// Before sign-in the language picker loads a pack the page does not have yet
// before switching to it (phase 6 item 11).
describe('AuthFrame language picker', () => {
  it('loads the chosen language before showing it', async () => {
    const w = mount(AuthFrame, {
      global: { plugins: [createPinia(), createAppI18n('en')], stubs: { RouterLink: RouterLinkStub, teleport: true } },
      props: { title: 'T' },
    })
    expect(w.find('[data-draft-note]').exists()).toBe(false)
    await w.findAll('[role="radio"]')[3].trigger('click')
    // The pack is a dynamic import; a loaded machine can take over a second.
    await vi.waitFor(() => expect(w.find('[data-draft-note]').exists()).toBe(true), { timeout: 5000 })
    // The note shows the Japanese text, not the English fallback of a
    // locale whose messages have not loaded.
    expect(w.get('[data-draft-note]').text()).toContain(ja.lang.draftNote)
    expect(document.documentElement.lang).toBe('ja')
  })
})
