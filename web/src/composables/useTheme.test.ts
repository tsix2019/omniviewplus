import { beforeEach, describe, expect, it } from 'vitest'
import { initTheme, readThemePref, resolvedTheme, setTheme, themePref } from './useTheme'

beforeEach(() => {
  localStorage.clear()
  delete document.documentElement.dataset.theme
})

describe('useTheme', () => {
  it('writes explicit themes to <html data-theme> and remembers them', () => {
    setTheme('dark')
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(localStorage.getItem('ovp.theme')).toBe('dark')
    expect(themePref.value).toBe('dark')
    expect(resolvedTheme.value).toBe('dark')
  })

  it('removes the attribute for system and resolves from the media query', () => {
    setTheme('light')
    setTheme('system')
    expect(document.documentElement.dataset.theme).toBeUndefined()
    expect(resolvedTheme.value).toBe('light') // jsdom has no dark preference
  })

  it('ignores unknown stored values', () => {
    localStorage.setItem('ovp.theme', 'neon')
    expect(readThemePref()).toBe('system')
    localStorage.setItem('ovp.theme', 'light')
    initTheme()
    expect(document.documentElement.dataset.theme).toBe('light')
  })
})
