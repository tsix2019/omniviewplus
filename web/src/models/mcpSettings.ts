import { apiFetch } from '@/api/client'
import type { components } from '@/api/schema'

export type McpSettings = components['schemas']['McpSettings']

// Must equal SiteURL in proto/meta/meta.go (mcpSettings.test.ts checks it).
export const SITE_URL = 'https://tsix2019.github.io/omniviewplus/'

export function loadMcpSettings(): Promise<McpSettings> {
  return apiFetch<McpSettings>('GET', '/api/v1/system/mcp')
}

export function saveMcpSettings(enabled: boolean): Promise<McpSettings> {
  return apiFetch<McpSettings>('PUT', '/api/v1/system/mcp', { enabled })
}

// endpointFor prefers the URL the hub built from public_url; without it the
// address the panel is opened with is the best guess. The path is exactly
// /mcp: the endpoint does not answer /mcp/.
export function endpointFor(s: McpSettings, origin: string): string {
  return s.endpoint !== '' ? s.endpoint : `${origin.replace(/\/+$/, '')}/mcp`
}

export function claudeCodeCommand(endpoint: string): string {
  return `claude mcp add --transport http omniviewplus ${endpoint} --header "Authorization: Bearer YOUR_API_TOKEN"`
}

// zh-TW has its own pages on the site; ja has none yet and falls back to English.
function docsLocaleDir(locale: string): string {
  if (locale === 'zh-TW') return 'zh-TW/'
  return locale.startsWith('zh') ? 'zh/' : ''
}

export function docsUrl(locale: string): string {
  return `${SITE_URL}${docsLocaleDir(locale)}guide/mcp.html`
}
