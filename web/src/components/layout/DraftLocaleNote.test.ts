import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { TRANSLATION_GUIDE_URL, type Locale } from '@/i18n'
import ja from '@/i18n/ja.json'
import { mountOptions } from '@/test/mount'
import AuthFrame from './AuthFrame.vue'
import DraftLocaleNote from './DraftLocaleNote.vue'

function frame(locale: Locale) {
  return mount(AuthFrame, { ...mountOptions(locale), props: { title: 'T' } })
}

describe('DraftLocaleNote', () => {
  it('labels Japanese as a machine draft and links to the translation guide', () => {
    const w = mount(DraftLocaleNote, mountOptions('ja'))
    const note = w.find('[data-draft-note]')
    expect(note.exists()).toBe(true)
    expect(note.text()).toContain(ja.lang.draftNote)
    const link = note.find('a')
    expect(link.attributes('href')).toBe(TRANSLATION_GUIDE_URL)
    expect(link.attributes('target')).toBe('_blank')
    expect(link.attributes('rel')).toBe('noopener noreferrer')
  })

  it('renders nothing for reviewed languages', () => {
    for (const l of ['en', 'zh-CN', 'zh-TW'] as const) {
      expect(mount(DraftLocaleNote, mountOptions(l)).find('[data-draft-note]').exists(), l).toBe(false)
    }
  })
})

describe('AuthFrame language picker', () => {
  it('marks the Japanese option as a draft in every language', () => {
    const labels = frame('en').findAll('[role="radio"]').map((b) => b.text())
    expect(labels).toEqual(['English', '简体中文', '繁體中文', '日本語 (draft)'])
    expect(frame('ja').findAll('[role="radio"]').map((b) => b.text())[3]).toBe('日本語（草稿）')
  })

  it('shows the draft note only while the page is in Japanese', () => {
    expect(frame('ja').find('[data-draft-note]').exists()).toBe(true)
    expect(frame('en').find('[data-draft-note]').exists()).toBe(false)
  })
})
