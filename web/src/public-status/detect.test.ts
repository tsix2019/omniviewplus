import { describe, expect, it } from 'vitest'
import { detectStatusSlug } from './detect'

function doc(html: string): Document {
  const d = document.implementation.createHTMLDocument('t')
  d.head.innerHTML = html
  return d
}

describe('detectStatusSlug', () => {
  it('prefers the meta tag injected by the hub (custom domain root)', () => {
    expect(detectStatusSlug(doc('<meta name="ovp-status-slug" content="main">'), '/')).toBe('main')
  })
  it('falls back to the /status/<slug> path', () => {
    expect(detectStatusSlug(doc(''), '/status/ops-2')).toBe('ops-2')
    expect(detectStatusSlug(doc(''), '/status/ops-2/')).toBe('ops-2')
  })
  it('ignores malformed values and other paths', () => {
    expect(detectStatusSlug(doc('<meta name="ovp-status-slug" content="Bad Slug">'), '/')).toBeNull()
    expect(detectStatusSlug(doc(''), '/status/')).toBeNull()
    expect(detectStatusSlug(doc(''), '/status/a/b')).toBeNull()
    expect(detectStatusSlug(doc(''), '/settings/status-pages')).toBeNull()
  })
})
