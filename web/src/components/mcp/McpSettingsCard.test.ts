import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/components/toast', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/components/toast')>()), pushToast: vi.fn() }))

import { apiFetch } from '@/api/client'
import type { Role } from '@/api/types'
import { pushToast } from '@/components/toast'
import { mountOptions } from '@/test/mount'
import { signInAs } from '@/test/session'
import McpSettingsCard from './McpSettingsCard.vue'

function mountCard(role: Role = 'admin', locale: 'en' | 'zh-CN' = 'en') {
  const options = mountOptions(locale)
  signInAs(role)
  return mount(McpSettingsCard, options)
}

const endpointValue = (w: ReturnType<typeof mountCard>) => (w.find('input[readonly]').element as HTMLInputElement).value

describe('McpSettingsCard', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(pushToast).mockClear()
  })

  it('is hidden for non-admins and does not call the API', () => {
    const w = mountCard('operator')
    expect(w.html()).toBe('<!--v-if-->')
    expect(apiFetch).not.toHaveBeenCalled()
  })

  it('shows the setting, the command and the English docs link, and turns it on', async () => {
    vi.mocked(apiFetch).mockResolvedValueOnce({ enabled: false, endpoint: 'https://mon.example.com/mcp' })
    const w = mountCard()
    await flushPromises()
    const box = w.find('[data-test="mcp-enabled"]')
    expect((box.element as HTMLInputElement).checked).toBe(false)
    expect(endpointValue(w)).toBe('https://mon.example.com/mcp')
    expect((w.find('textarea').element as HTMLTextAreaElement).value).toContain('claude mcp add --transport http omniviewplus https://mon.example.com/mcp')
    expect(w.find('a[href$="/guide/mcp.html"]').attributes('href')).toBe('https://tsix2019.github.io/omniviewplus/guide/mcp.html')

    vi.mocked(apiFetch).mockResolvedValueOnce({ enabled: true, endpoint: 'https://mon.example.com/mcp' })
    await box.setValue(true)
    await flushPromises()
    expect(apiFetch).toHaveBeenLastCalledWith('PUT', '/api/v1/system/mcp', { enabled: true })
    expect(pushToast).toHaveBeenCalledWith({ kind: 'success', message: 'The MCP server is on.' })
    expect((box.element as HTMLInputElement).checked).toBe(true)
  })

  it('links the Chinese docs page in the Chinese interface', async () => {
    vi.mocked(apiFetch).mockResolvedValueOnce({ enabled: true, endpoint: '' })
    const w = mountCard('admin', 'zh-CN')
    await flushPromises()
    expect(w.find('a[target="_blank"]').attributes('href')).toBe('https://tsix2019.github.io/omniviewplus/zh/guide/mcp.html')
  })

  it('reverts the switch when saving fails and falls back to the page origin', async () => {
    vi.mocked(apiFetch).mockResolvedValueOnce({ enabled: false, endpoint: '' })
    const w = mountCard()
    await flushPromises()
    vi.mocked(apiFetch).mockRejectedValueOnce(new Error('boom'))
    const box = w.find('[data-test="mcp-enabled"]')
    await box.setValue(true)
    await flushPromises()
    expect(pushToast).toHaveBeenCalledWith({ kind: 'error', message: 'Something went wrong. Please try again.' })
    expect((box.element as HTMLInputElement).checked).toBe(false)
    expect(endpointValue(w)).toBe(`${window.location.origin}/mcp`)
  })

  it('keeps the switch disabled and says so when the setting cannot be loaded', async () => {
    vi.mocked(apiFetch).mockRejectedValueOnce(new Error('down'))
    const w = mountCard()
    await flushPromises()
    expect(w.text()).toContain('Could not load the MCP setting.')
    expect((w.find('[data-test="mcp-enabled"]').element as HTMLInputElement).disabled).toBe(true)
  })
})
