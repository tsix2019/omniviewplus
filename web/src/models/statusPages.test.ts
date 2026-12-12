import { describe, expect, it } from 'vitest'
import {
  emptyPageInput,
  incidentTone,
  moveItem,
  normalizeDomain,
  pageToInput,
  publicPath,
  slugify,
  validateIncident,
  validatePageInput,
  type StatusPage,
} from './statusPages'

describe('status page helpers', () => {
  it('derives a slug from a title', () => {
    expect(slugify('Example Status')).toBe('example-status')
    expect(slugify('  API -- v2!! ')).toBe('api-v2')
    expect(slugify('状态')).toBe('')
    expect(slugify('x'.repeat(50))).toHaveLength(40)
  })

  it('normalises a custom domain to a lower-case host name', () => {
    expect(normalizeDomain(' Status.Example.COM. ')).toBe('status.example.com')
    expect(normalizeDomain('')).toBe('')
  })

  it('builds the public path', () => {
    expect(publicPath('main')).toBe('/status/main')
    // The hub only stores [a-z0-9-], but the path must stay one segment whatever it gets.
    expect(publicPath('a/b?c#d')).toBe('/status/a%2Fb%3Fc%23d')  })

  it('copies a page into an input', () => {
    const page: StatusPage = {
      id: 1, slug: 'main', title: 'T', description: 'D', domain: '', published: true, theme: 'dark',
      items: [{ type: 'heading', id: 0, name: 'Core' }], created_at: 1, updated_at: 2,
    }
    expect(pageToInput(page)).toEqual({ slug: 'main', title: 'T', description: 'D', domain: '', published: true, theme: 'dark', items: [{ type: 'heading', id: 0, name: 'Core' }] })
    expect(pageToInput(page).items).not.toBe(page.items)
  })

  it('validates a page', () => {
    const ok = { ...emptyPageInput(), slug: 'main', title: 'Status' }
    expect(emptyPageInput().theme).toBe('auto')
    expect(validatePageInput(ok)).toEqual([])
    expect(validatePageInput({ ...ok, slug: 'Main' })).toEqual(['statusPages.errors.slug'])
    expect(validatePageInput({ ...ok, title: '' })).toEqual(['statusPages.errors.title'])
    expect(validatePageInput({ ...ok, domain: 'https://x.com/' })).toEqual(['statusPages.errors.domain'])
    expect(validatePageInput({ ...ok, domain: 'status.example.com' })).toEqual([])
    expect(validatePageInput({ ...ok, items: [{ type: 'device', id: 0, name: 'API' }] })).toEqual(['statusPages.errors.itemTarget'])
    expect(validatePageInput({ ...ok, items: [{ type: 'probe', id: 3, name: '' }, { type: 'heading', id: 0, name: '' }] })).toEqual(['statusPages.errors.itemName'])
  })

  it('refuses the domains the hub refuses', () => {
    const ok = { ...emptyPageInput(), slug: 'main', title: 'Status' }
    // A numeric last label makes browsers read the host as an IPv4 address.
    expect(validatePageInput({ ...ok, domain: '10.1.2.3' })).toEqual(['statusPages.errors.domain'])
    expect(validatePageInput({ ...ok, domain: 'status.123' })).toEqual(['statusPages.errors.domain'])
    expect(validatePageInput({ ...ok, domain: 'status.0x1f' })).toEqual(['statusPages.errors.domain'])
    expect(validatePageInput({ ...ok, domain: '::1' })).toEqual(['statusPages.errors.domain'])
    expect(validatePageInput({ ...ok, domain: 'status' })).toEqual(['statusPages.errors.domain'])
    expect(validatePageInput({ ...ok, domain: `${'a'.repeat(63)}.${'b'.repeat(63)}.${'c'.repeat(63)}.${'d'.repeat(63)}` })).toEqual(['statusPages.errors.domain'])
    // The panel's own host would turn the panel into a status-only site.
    expect(validatePageInput({ ...ok, domain: 'panel.example.com' }, 'Panel.Example.com')).toEqual(['statusPages.errors.domainPanel'])
    expect(validatePageInput({ ...ok, domain: 'status.example.com' }, 'panel.example.com')).toEqual([])
  })

  it('counts lengths in characters, as the hub does', () => {
    const ok = { ...emptyPageInput(), slug: 'main', title: 'Status' }
    // Each emoji is two UTF-16 units but one character.
    expect(validatePageInput({ ...ok, title: '😀'.repeat(100) })).toEqual([])
    expect(validatePageInput({ ...ok, title: '😀'.repeat(101) })).toEqual(['statusPages.errors.title'])
    expect(validatePageInput({ ...ok, description: '😀'.repeat(2000) })).toEqual([])
    expect(validatePageInput({ ...ok, description: 'x'.repeat(2001) })).toEqual(['statusPages.errors.description'])
    expect(validatePageInput({ ...ok, items: [{ type: 'heading', id: 0, name: '😀'.repeat(80) }] })).toEqual([])
    expect(validatePageInput({ ...ok, items: [{ type: 'heading', id: 0, name: 'x'.repeat(81) }] })).toEqual(['statusPages.errors.itemName'])
    const many = Array.from({ length: 101 }, () => ({ type: 'heading' as const, id: 0, name: 'h' }))
    expect(validatePageInput({ ...ok, items: many })).toEqual(['statusPages.errors.items'])
  })

  it('validates an incident', () => {
    expect(validateIncident({ title: 'Outage', status: 'investigating', body: '' })).toEqual([])
    expect(validateIncident({ title: ' ', status: 'resolved', body: '' })).toEqual(['statusPages.errors.incidentTitle'])
    expect(validateIncident({ title: 'x', status: 'resolved', body: 'x'.repeat(10001) })).toEqual(['statusPages.errors.incidentBody'])
    expect(validateIncident({ title: '😀'.repeat(200), status: 'resolved', body: '😀'.repeat(10000) })).toEqual([])
    expect(validateIncident({ title: 'x'.repeat(201), status: 'resolved', body: '' })).toEqual(['statusPages.errors.incidentTitle'])
  })

  it('moves items within bounds', () => {
    const items = [{ type: 'heading' as const, id: 0, name: 'a' }, { type: 'heading' as const, id: 0, name: 'b' }]
    expect(moveItem(items, 1, -1).map((i) => i.name)).toEqual(['b', 'a'])
    expect(moveItem(items, 0, -1).map((i) => i.name)).toEqual(['a', 'b'])
    expect(moveItem(items, 1, 1).map((i) => i.name)).toEqual(['a', 'b'])
  })

  it('colours incident states', () => {
    expect(incidentTone('investigating')).toBe('crit')
    expect(incidentTone('identified')).toBe('warn')
    expect(incidentTone('monitoring')).toBe('info')
    expect(incidentTone('resolved')).toBe('ok')
  })
})
