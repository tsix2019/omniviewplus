// Converts proto/openapi.yaml (the single source of the REST API) into
// site/.vitepress/generated/openapi.json, which the API reference page imports.
// Usage: node scripts/sync-openapi.mjs   (run from /site)
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { parse } from 'yaml'

// Used only while proto/openapi.yaml does not exist yet (it is created by plan 4).
// It documents the one endpoint whose contract is fixed regardless of the API
// description: the liveness check.
export const FALLBACK_SPEC = {
  openapi: '3.0.3',
  info: {
    title: 'OmniViewPlus API',
    version: '0.0.0',
    description:
      'The OpenAPI description (proto/openapi.yaml) is not part of this build yet. ' +
      'This page fills in automatically once it is added to the repository.',
  },
  paths: {
    '/healthz': {
      get: {
        operationId: 'healthz',
        summary: 'Liveness check',
        description: 'Public endpoint outside /api/v1. Returns 200 while the hub is running.',
        responses: { 200: { description: 'The hub is running.' } },
      },
    },
  },
}

// Shown in request examples when the description has no absolute server URL.
export const DOCS_SERVER = { url: 'https://mon.example.com', description: 'Replace with the address of your hub' }

// withDocsServer makes sure code samples have a base URL to show. A self-hosted
// hub has no fixed address, so the API description usually declares none.
export function withDocsServer(spec) {
  const servers = Array.isArray(spec.servers) ? spec.servers : []
  if (servers.some((s) => s && typeof s.url === 'string' && URL.canParse(s.url))) return spec
  return { ...spec, servers: [DOCS_SERVER] }
}

// toSpec parses YAML text and makes sure it looks like an OpenAPI 3 document.
export function toSpec(yamlText) {
  const spec = parse(yamlText)
  if (!spec || typeof spec !== 'object' || typeof spec.openapi !== 'string') {
    throw new Error('proto/openapi.yaml: missing top-level "openapi" version string')
  }
  if (!spec.openapi.startsWith('3.')) {
    throw new Error(`proto/openapi.yaml: unsupported OpenAPI version ${spec.openapi}`)
  }
  if (!spec.paths || typeof spec.paths !== 'object') {
    throw new Error('proto/openapi.yaml: missing "paths"')
  }
  return spec
}

function main() {
  const siteDir = resolve(dirname(fileURLToPath(import.meta.url)), '..')
  const src = resolve(siteDir, '../proto/openapi.yaml')
  const dst = resolve(siteDir, '.vitepress/generated/openapi.json')
  let spec
  if (existsSync(src)) {
    spec = toSpec(readFileSync(src, 'utf8'))
    console.log(`sync-openapi: ${Object.keys(spec.paths).length} paths from proto/openapi.yaml`)
  } else {
    spec = FALLBACK_SPEC
    const msg = 'proto/openapi.yaml not found; the API reference page will only show /healthz'
    console.warn(process.env.GITHUB_ACTIONS ? `::warning title=sync-openapi::${msg}` : `sync-openapi: WARNING ${msg}`)
  }
  mkdirSync(dirname(dst), { recursive: true })
  writeFileSync(dst, `${JSON.stringify(withDocsServer(spec), null, 2)}\n`)
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) main()
