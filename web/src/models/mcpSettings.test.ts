// @vitest-environment node
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { claudeCodeCommand, docsUrl, endpointFor, loadMcpSettings, saveMcpSettings, SITE_URL } from './mcpSettings'

describe('mcpSettings', () => {
  it('calls the settings endpoint', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ enabled: true, endpoint: 'https://mon.example.com/mcp' })
    await loadMcpSettings()
    expect(apiFetch).toHaveBeenLastCalledWith('GET', '/api/v1/system/mcp')
    await saveMcpSettings(false)
    expect(apiFetch).toHaveBeenLastCalledWith('PUT', '/api/v1/system/mcp', { enabled: false })
  })
  it('falls back to the page origin when public_url is not set', () => {
    expect(endpointFor({ enabled: true, endpoint: 'https://mon.example.com/mcp' }, 'http://x')).toBe('https://mon.example.com/mcp')
    expect(endpointFor({ enabled: true, endpoint: '' }, 'http://192.168.1.5:4399/')).toBe('http://192.168.1.5:4399/mcp')
  })
  it('builds the Claude Code command and the docs link', () => {
    expect(claudeCodeCommand('https://mon.example.com/mcp')).toBe(
      'claude mcp add --transport http omniviewplus https://mon.example.com/mcp --header "Authorization: Bearer YOUR_API_TOKEN"',
    )
    expect(docsUrl('zh-CN')).toBe('https://tsix2019.github.io/omniviewplus/zh/guide/mcp.html')
    expect(docsUrl('zh-TW')).toBe('https://tsix2019.github.io/omniviewplus/zh-TW/guide/mcp.html')
    expect(docsUrl('ja')).toBe('https://tsix2019.github.io/omniviewplus/guide/mcp.html')
    expect(docsUrl('en')).toBe('https://tsix2019.github.io/omniviewplus/guide/mcp.html')
  })
  it('keeps the site address equal to proto/meta SiteURL', () => {
    const go = readFileSync(resolve(process.cwd(), '../proto/meta/meta.go'), 'utf8')
    expect(/SiteURL\s*=\s*"([^"]+)"/.exec(go)?.[1]).toBe(SITE_URL)
  })
})
