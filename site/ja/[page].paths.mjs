// Dynamic routes for site/ja/[page].md: one stub per English page without a
// Japanese page (see scripts/ja-pages.mjs).
import { fileURLToPath } from 'node:url'
import { stubRoutes } from '../scripts/ja-pages.mjs'

const siteDir = fileURLToPath(new URL('..', import.meta.url))

export default {
  paths: () => stubRoutes(siteDir),
}
