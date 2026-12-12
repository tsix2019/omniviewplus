// Entry point. The public status page (the hub's <meta name="ovp-status-slug">
// on a custom domain, or /status/<slug>) is a separate, minimal app: it must
// not load the panel shell, the router, the stores or any internal API.
import { detectStatusSlug } from './public-status/detect'
// Both entries need the design tokens and the base styles. Importing them here
// keeps them in the entry's stylesheet, which index.html links, so the first
// paint is styled before either chunk has loaded.
import './styles/tokens.css'
import './styles/base.css'

const slug = detectStatusSlug(document, window.location.pathname)

export const ready: Promise<unknown> =
  slug !== null ? import('./public-status/boot').then((m) => m.bootPublicStatus(slug)) : import('./boot-app')
