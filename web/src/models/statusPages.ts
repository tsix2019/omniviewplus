import type { Schemas } from '@/api/types'

export type StatusPage = Schemas['StatusPage']
export type StatusPageInput = Schemas['StatusPageInput']
export type StatusPageItem = Schemas['StatusPageItem']
export type StatusIncident = Schemas['StatusIncident']
export type StatusIncidentInput = Schemas['StatusIncidentInput']
export type IncidentStatus = StatusIncident['status']
export type StatusPageTheme = StatusPage['theme']
export type StatusItemType = StatusPageItem['type']

export const INCIDENT_STATUSES: IncidentStatus[] = ['investigating', 'identified', 'monitoring', 'resolved']
export const THEMES: StatusPageTheme[] = ['auto', 'light', 'dark']
export const ITEM_TYPES: StatusItemType[] = ['device', 'probe', 'heading']
export const MAX_ITEMS = 100
// MAX_PAGES is the hub's cap on status pages (409 limit_reached beyond it).
export const MAX_PAGES = 50
// INCIDENT_PAGE is how many incidents the panel lists (the newest ones).
export const INCIDENT_PAGE = 50

// Limits as in proto/openapi.yaml. The hub counts characters (runes) of the
// cleaned text, so the panel counts code points, not UTF-16 units.
const MAX_TITLE = 100
const MAX_DESCRIPTION = 2000
const MAX_DOMAIN = 253
const MAX_ITEM_NAME = 80
const MAX_INCIDENT_TITLE = 200
const MAX_INCIDENT_BODY = 10000

const SLUG_RE = /^[a-z0-9-]{1,40}$/
const LABEL = '[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?'
const DOMAIN_RE = new RegExp(`^${LABEL}(?:\\.${LABEL})+$`)
// A numeric (or 0x…) last label makes browsers parse the host as an IPv4
// address; the hub refuses such domains, IP literals included.
const NUMERIC_LABEL_RE = /^(?:[0-9]+|0x[0-9a-f]*)$/

function chars(s: string): number {
  return [...s].length
}

// emptyPageInput fills every field so the form can bind to all of them.
export function emptyPageInput(): Required<StatusPageInput> {
  return { slug: '', title: '', description: '', domain: '', published: false, items: [], theme: 'auto' }
}

export function pageToInput(p: StatusPage): Required<StatusPageInput> {
  return {
    slug: p.slug,
    title: p.title,
    description: p.description,
    domain: p.domain,
    published: p.published,
    items: p.items.map((i) => ({ ...i })),
    theme: p.theme,
  }
}

export function slugify(title: string): string {
  return title
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 40)
    .replace(/-+$/g, '')
}

export function normalizeDomain(d: string): string {
  return d.trim().toLowerCase().replace(/\.$/, '')
}

export function publicPath(slug: string): string {
  return `/status/${encodeURIComponent(slug)}`
}

function domainError(domain: string, panelHost: string): string | null {
  if (domain.length > MAX_DOMAIN || !DOMAIN_RE.test(domain)) return 'statusPages.errors.domain'
  if (NUMERIC_LABEL_RE.test(domain.slice(domain.lastIndexOf('.') + 1))) return 'statusPages.errors.domain'
  if (panelHost !== '' && domain === normalizeDomain(panelHost)) return 'statusPages.errors.domainPanel'
  return null
}

// validatePageInput returns the i18n keys of every problem, each once.
// panelHost is the host the panel is reached by: the hub refuses it (and its
// public URL's host) as a custom domain.
export function validatePageInput(input: StatusPageInput, panelHost = ''): string[] {
  const errors = new Set<string>()
  if (!SLUG_RE.test(input.slug)) errors.add('statusPages.errors.slug')
  const title = input.title.trim()
  if (title === '' || chars(title) > MAX_TITLE) errors.add('statusPages.errors.title')
  if (chars((input.description ?? '').trim()) > MAX_DESCRIPTION) errors.add('statusPages.errors.description')
  const domain = input.domain ?? ''
  if (domain !== '') {
    const err = domainError(domain, panelHost)
    if (err) errors.add(err)
  }
  const items = input.items ?? []
  if (items.length > MAX_ITEMS) errors.add('statusPages.errors.items')
  for (const item of items) {
    const name = item.name.trim()
    if (name === '' || chars(name) > MAX_ITEM_NAME) errors.add('statusPages.errors.itemName')
    if (item.type !== 'heading' && !(item.id >= 1)) errors.add('statusPages.errors.itemTarget')
  }
  return [...errors]
}

export function validateIncident(input: StatusIncidentInput): string[] {
  const errors: string[] = []
  const title = input.title.trim()
  if (title === '' || chars(title) > MAX_INCIDENT_TITLE) errors.push('statusPages.errors.incidentTitle')
  if (chars((input.body ?? '').trim()) > MAX_INCIDENT_BODY) errors.push('statusPages.errors.incidentBody')
  return errors
}

export function moveItem(items: StatusPageItem[], index: number, step: -1 | 1): StatusPageItem[] {
  const target = index + step
  if (target < 0 || target >= items.length) return items
  const out = [...items]
  ;[out[index], out[target]] = [out[target]!, out[index]!]
  return out
}

export function incidentTone(s: IncidentStatus): 'ok' | 'info' | 'warn' | 'crit' {
  switch (s) {
    case 'resolved':
      return 'ok'
    case 'monitoring':
      return 'info'
    case 'identified':
      return 'warn'
    default:
      return 'crit'
  }
}
