import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => true) }))

import { ApiError, apiFetch } from '@/api/client'
import type { Role } from '@/api/types'
import { dismissToast, toasts } from '@/components/toast'
import { confirmAction } from '@/composables/useConfirm'
import { mountOptions } from '@/test/mount'
import { signInAs } from '@/test/session'
import { formatDateTime } from '@/utils/format'
import ProbesView from './ProbesView.vue'

function probe(part: Record<string, unknown>): Record<string, unknown> {
  return {
    id: 1, device_id: null, runner: 'hub', name: 'a', kind: 'http', target: 'https://a', interval_sec: 60, timeout_sec: 10,
    expect: '', expect_status: 0, severity: 'warning', enabled: true, params: {}, last_ok: true, last_checked_at: 1790000000000,
    last_value: null, agent_supported: true, created_at: 1, ...part,
  }
}

const items = [
  probe({ id: 1, name: 'site cert', kind: 'tls', target: 'example.com:443', last_value: 61.4 }),
  probe({ id: 2, name: 'gateway', kind: 'icmp', runner: 'agent', device_id: 5, target: '10.0.0.1', last_ok: false, last_value: 100 }),
  probe({ id: 3, name: 'old agent', kind: 'dns', runner: 'agent', device_id: 5, agent_supported: false, last_ok: null }),
]

async function mountView(role: Role = 'operator', stubs: Record<string, boolean> = { ProbeWizard: true, ProbeDetailsDialog: true }) {
  const options = mountOptions()
  signInAs(role)
  const w = mount(ProbesView, { global: { ...options.global, stubs: { ...options.global.stubs, ...stubs } } })
  await flushPromises()
  return w
}

describe('ProbesView', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (method, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [{ id: 5, name: 'nas', group: '' }] }
      if (method === 'DELETE') return undefined
      return { items, next_cursor: null }
    })
  })
  afterEach(() => {
    vi.restoreAllMocks()
    vi.useRealTimers()
    for (const t of [...toasts]) dismissToast(t.id)
  })

  it('lists hub and device probes with status, runner and value', async () => {
    const w = await mountView()
    const rows = w.findAll('tbody tr')
    expect(rows.map((r) => r.find('[data-col="name"]').text())).toEqual(['gateway', 'old agent', 'site cert'])
    expect(rows[0].text()).toContain('Down')
    expect(rows[0].text()).toContain('nas')
    expect(rows[0].text()).toContain('100% loss')
    expect(rows[1].text()).toContain('Agent upgrade needed')
    expect(rows[2].text()).toContain('Up')
    expect(rows[2].text()).toContain('Hub')
    expect(rows[2].text()).toContain('61 days left')
  })

  it('links a device probe to its device by route name', async () => {
    const w = await mountView()
    expect(w.findAllComponents(RouterLinkStub)[0].props('to')).toEqual({ name: 'device', params: { id: 5 } })
  })

  it('filters by runner, kind and text', async () => {
    const w = await mountView()
    await w.find('[data-filter="runner"]').setValue('hub')
    expect(w.findAll('tbody tr')).toHaveLength(1)
    await w.find('[data-filter="runner"]').setValue('all')
    await w.find('[data-filter="kind"]').setValue('icmp')
    expect(w.findAll('tbody tr')).toHaveLength(1)
    await w.find('[data-filter="kind"]').setValue('')
    await w.find('[data-filter="search"]').setValue('EXAMPLE')
    expect(w.findAll('tbody tr').map((r) => r.find('[data-col="name"]').text())).toEqual(['site cert'])
  })

  it('opens the wizard for a new and for an existing probe', async () => {
    const w = await mountView()
    const wizard = w.findComponent({ name: 'ProbeWizard' })
    expect(wizard.props('open')).toBe(false)
    await w.find('[data-action="new"]').trigger('click')
    expect(wizard.props()).toMatchObject({ open: true, probe: null })
    await w.findAll('[data-action="edit"]')[0].trigger('click')
    expect((wizard.props('probe') as { id: number }).id).toBe(2)
  })

  it('deletes after confirmation', async () => {
    vi.mocked(confirmAction).mockResolvedValue(true)
    const w = await mountView()
    await w.findAll('[data-action="delete"]')[0].trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/probes/2')
    expect(w.findAll('tbody tr')).toHaveLength(2)
  })

  it('reports a failed delete in the user language', async () => {
    vi.mocked(confirmAction).mockResolvedValue(true)
    const w = await mountView()
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(403, 'forbidden', 'nope'))
    await w.findAll('[data-action="delete"]')[0].trigger('click')
    await flushPromises()
    expect(toasts.at(-1)).toMatchObject({ kind: 'error', message: 'Your role does not allow this.' })
    expect(w.findAll('tbody tr')).toHaveLength(3)
  })

  it('is read-only for a viewer, who can still open the details', async () => {
    const w = await mountView('viewer')
    expect(w.find('[data-action="new"]').exists()).toBe(false)
    expect(w.find('[data-action="edit"]').exists()).toBe(false)
    expect(w.findAll('tbody tr')).toHaveLength(3)
    await w.findAll('[data-action="details"]')[0].trigger('click')
    const details = w.findComponent({ name: 'ProbeDetailsDialog' })
    expect(details.props()).toMatchObject({ open: true })
    expect((details.props('probe') as { id: number }).id).toBe(2)
  })

  it('polls the list every 30 seconds, hub probes having no live events', async () => {
    vi.useFakeTimers()
    const w = await mountView()
    const lists = () => vi.mocked(apiFetch).mock.calls.filter((c) => c[1] === '/api/v1/probes?runner=all').length
    expect(lists()).toBe(1)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(lists()).toBe(2)
    w.unmount()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(lists()).toBe(2)
  })
})

describe('ProbesView polling', () => {
  const lists = () => vi.mocked(apiFetch).mock.calls.filter((c) => c[1] === '/api/v1/probes?runner=all').length

  beforeEach(() => {
    vi.useFakeTimers()
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (_method, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [{ id: 5, name: 'nas', group: '' }] }
      if (path.startsWith('/api/v1/devices/')) return { device: { id: 5, capabilities: ['probe.dns'] }, latest: [] }
      return { items: items.map((p) => ({ ...p })), next_cursor: null }
    })
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('skips a tick while the tab is hidden', async () => {
    await mountView()
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(lists()).toBe(1)
    hidden.mockReturnValue(false)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(lists()).toBe(2)
  })

  it('skips a tick while a load is still running', async () => {
    const w = await mountView()
    vi.mocked(apiFetch).mockImplementationOnce(() => new Promise(() => {}))
    await w.find('[data-action="refresh"]').trigger('click')
    expect(lists()).toBe(2)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(lists()).toBe(2)
  })

  it('keeps the rows and says they are stale, and since when, when a poll fails', async () => {
    vi.setSystemTime(new Date(2026, 11, 12, 9, 30))
    const w = await mountView()
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(502, 'bad_gateway', 'down'))
    await vi.advanceTimersByTimeAsync(30_000)
    expect(w.findAll('tbody tr')).toHaveLength(3)
    expect(w.find('[data-notice="stale"]').exists()).toBe(true)
    expect(w.find('[data-notice="stale"]').text()).toContain(`Last updated ${formatDateTime(new Date(2026, 11, 12, 9, 30).getTime(), 'en')}`)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(w.find('[data-notice="stale"]').exists()).toBe(false)
  })

  it('shows the error alone when nothing was loaded yet', async () => {
    vi.mocked(apiFetch).mockImplementation(async (_method, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [] }
      throw new ApiError(502, 'bad_gateway', 'down')
    })
    const w = await mountView()
    expect(w.find('table').exists()).toBe(false)
    expect(w.find('.p2-hint[data-kind="error"]').exists()).toBe(true)
  })
})

describe('ProbesView details', () => {
  const NOW = 1_790_000_000_000
  const HOUR = 3_600_000

  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(NOW)
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (_method, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [] }
      if (path.startsWith('/api/v1/probes/1/history')) {
        return {
          probe_id: 1, from: NOW - 6 * HOUR, to: NOW, resolution: 'raw',
          points: [
            { ts: NOW - 3 * HOUR, ok_count: 0, total: 1, latency_ms: 0, detail: 'blocked by hub: method POST not allowed (probe_write is off)' },
            { ts: NOW - 2 * HOUR, ok_count: 0, total: 1, latency_ms: 0, detail: '<img src=x onerror=alert(1)> refused' },
            { ts: NOW - HOUR, ok_count: 1, total: 1, latency_ms: 12, detail: '' },
          ],
        }
      }
      return { items: [probe({ id: 1, name: 'flow', kind: 'multistep', target: '', last_ok: true })], next_cursor: null }
    })
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('loads the last 6 hours and shows the latest failure as plain text (D28)', async () => {
    const w = await mountView('viewer', { ProbeWizard: true, MetricChart: true })
    await w.find('[data-action="details"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', `/api/v1/probes/1/history?from=${NOW - 6 * HOUR}&to=${NOW}`)
    const failure = w.find('[data-detail="last-failure"]')
    expect(failure.text()).toBe('<img src=x onerror=alert(1)> refused')
    expect(failure.find('img').exists()).toBe(false)
    expect(w.text()).toContain('3 checks, 2 failed')
  })
})

describe('ProbesView capabilities', () => {
  const list = [
    probe({ id: 1, name: 'ping a', kind: 'icmp', runner: 'agent', device_id: 5, agent_supported: false }),
    probe({ id: 2, name: 'ping b', kind: 'icmp', runner: 'agent', device_id: 5, agent_supported: false }),
    probe({ id: 3, name: 'web', kind: 'container', runner: 'agent', device_id: 6, agent_supported: false }),
    probe({ id: 4, name: 'dns', kind: 'dns', runner: 'agent', device_id: 7, agent_supported: false }),
    probe({ id: 5, name: 'zz ok', kind: 'icmp', runner: 'agent', device_id: 8, agent_supported: true }),
  ]

  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (_method, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [] }
      // Device 5 runs an agent older than phase 2; device 6 cannot be read.
      if (path === '/api/v1/devices/5') return { device: { id: 5, capabilities: [] }, latest: [] }
      if (path === '/api/v1/devices/6') throw new ApiError(500, 'internal', 'boom')
      if (path.startsWith('/api/v1/devices/')) throw new Error(`unexpected ${path}`)
      return { items: list.map((p) => ({ ...p })), next_cursor: null }
    })
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('asks each affected device once and falls back to the guess', async () => {
    vi.useFakeTimers()
    const w = await mountView('viewer')
    const text = (name: string) => w.findAll('tbody tr').find((r) => r.find('[data-col="name"]').text() === name)!.text()
    expect(text('ping a')).toContain('Agent upgrade needed')
    expect(text('ping b')).toContain('Agent upgrade needed')
    expect(text('web')).toContain('Not available on the device')
    expect(text('dns')).toContain('Agent upgrade needed')
    const asked = () => vi.mocked(apiFetch).mock.calls.map((c) => c[1]).filter((p) => /^\/api\/v1\/devices\/\d+$/.test(p))
    expect(asked().sort()).toEqual(['/api/v1/devices/5', '/api/v1/devices/6'])
    await vi.advanceTimersByTimeAsync(30_000)
    // Known capabilities are kept; the failed device is tried again.
    expect(asked().sort()).toEqual(['/api/v1/devices/5', '/api/v1/devices/6', '/api/v1/devices/6'])
  })

  it('forgets the cached capabilities on a manual refresh', async () => {
    const w = await mountView('viewer')
    const asked = () => vi.mocked(apiFetch).mock.calls.map((c) => c[1]).filter((p) => p === '/api/v1/devices/5')
    expect(asked()).toHaveLength(1)
    await w.find('[data-action="refresh"]').trigger('click')
    await flushPromises()
    expect(asked()).toHaveLength(2)
  })
})
