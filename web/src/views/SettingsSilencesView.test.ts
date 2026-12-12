import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import { signInAs } from '@/test/session'
import SettingsSilencesView from './SettingsSilencesView.vue'

const HOUR = 3_600_000
const base = { reason: '', created_by: 'admin', created_at: 1, tz: 'UTC', weekdays: 0, start_minute: 0, duration_min: 0, recur: '', active: false }
const probeOneShot = { ...base, id: 1, scope_type: 'probe', scope_value: '51', starts_at: Date.now() - HOUR, ends_at: Date.now() + HOUR, active: true }
const unknownProbe = { ...base, id: 2, scope_type: 'probe', scope_value: '77', starts_at: Date.now() + HOUR, ends_at: Date.now() + 2 * HOUR }
const recurring = { ...base, id: 3, scope_type: 'global', scope_value: '', starts_at: 1, ends_at: 0, recur: 'daily', start_minute: 60, duration_min: 30 }

function silenceGets(): number {
  return vi.mocked(apiFetch).mock.calls.filter(([method, path]) => method === 'GET' && path === '/api/v1/silences').length
}

function oneShotRows(w: ReturnType<typeof mount>) {
  return w.findAll('table')[0].findAll('tbody tr')
}

describe('SettingsSilencesView', () => {
  let mounted: Array<ReturnType<typeof mount>> = []
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    vi.mocked(apiFetch).mockImplementation(async (_method, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [] }
      if (path.startsWith('/api/v1/probes')) return { items: [{ id: 51, name: 'website', kind: 'http', runner: 'hub', device_id: null }] }
      return { items: [probeOneShot, unknownProbe, recurring], next_cursor: null }
    })
  })
  afterEach(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => false })
    for (const w of mounted) w.unmount()
    mounted = []
    vi.useRealTimers()
  })

  async function mountView() {
    const options = mountOptions()
    signInAs('operator')
    const w = mount(SettingsSilencesView, options)
    mounted.push(w)
    await flushPromises()
    return w
  }

  it('loads the silences once for both tables', async () => {
    const w = await mountView()
    expect(silenceGets()).toBe(1)
    expect(w.findAll('table')).toHaveLength(2)
  })

  it('lists only one-shot silences in the first table, with probe scopes named', async () => {
    const w = await mountView()
    const rows = oneShotRows(w)
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('Probe website')
    expect(rows[0].text()).toContain('Active')
    expect(rows[1].text()).toContain('Probe #77')
    expect(rows[1].text()).toContain('Scheduled')
    expect(w.text()).not.toContain('1970')
  })

  it('reloads every minute and when the tab becomes visible again', async () => {
    const w = await mountView()
    expect(silenceGets()).toBe(1)
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(silenceGets()).toBe(2)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(silenceGets()).toBe(3)
    w.unmount()
    mounted = []
    vi.advanceTimersByTime(120_000)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(silenceGets()).toBe(3)
  })

  it('skips the reload while the tab is hidden', async () => {
    await mountView()
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => true })
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(silenceGets()).toBe(1)
  })

  it('skips the reload while a load is still running', async () => {
    let release: (v: unknown) => void = () => {}
    vi.mocked(apiFetch).mockImplementation(async (_method, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [] }
      if (path.startsWith('/api/v1/probes')) return { items: [] }
      return new Promise((resolve) => {
        release = resolve
      })
    })
    await mountView()
    expect(silenceGets()).toBe(1)
    vi.advanceTimersByTime(60_000)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(silenceGets()).toBe(1)
    release({ items: [], next_cursor: null })
    await flushPromises()
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(silenceGets()).toBe(2)
  })

  it('keeps the rows and says they are stale when a reload fails, until one succeeds', async () => {
    const w = await mountView()
    expect(w.find('[data-notice="stale"]').exists()).toBe(false)
    let fail = true
    vi.mocked(apiFetch).mockImplementation(async (_method, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [] }
      if (path.startsWith('/api/v1/probes')) return { items: [] }
      if (fail) throw new Error('down')
      return { items: [probeOneShot], next_cursor: null }
    })
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    const notice = w.find('[data-notice="stale"]')
    expect(notice.attributes('role')).toBe('status')
    expect(notice.text()).toContain('Could not refresh; showing the last loaded list.')
    expect(notice.text()).toContain('Last updated')
    expect(oneShotRows(w)).toHaveLength(2)
    fail = false
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(w.find('[data-notice="stale"]').exists()).toBe(false)
    expect(oneShotRows(w)).toHaveLength(1)
  })
})
