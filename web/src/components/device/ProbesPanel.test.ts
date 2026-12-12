import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import type { Probe } from '@/api/types'
import { useDeviceStore } from '@/stores/device'
import { mountOptions } from '@/test/mount'
import ProbesPanel from './ProbesPanel.vue'

function probe(part: Record<string, unknown>): Probe {
  return {
    id: 4, device_id: 5, runner: 'agent', name: 'cert', kind: 'tls', target: 'example.com:443', interval_sec: 300, timeout_sec: 10,
    expect: '', expect_status: 0, severity: 'warning', enabled: true, params: { min_days: 21 }, last_ok: true, last_checked_at: 1,
    last_value: 40, agent_supported: true, created_at: 1, ...part,
  } as unknown as Probe
}

const list = [probe({}), probe({ id: 6, name: 'dns', kind: 'dns', target: 'example.com', params: { dns_type: 'MX' }, agent_supported: false })]

async function mountPanel(probes: Probe[] = list, caps: string[] | null = null) {
  const options = mountOptions()
  const store = useDeviceStore()
  store.id = 5
  store.probes = probes
  if (caps) store.detail = { device: { id: 5, capabilities: caps }, latest: [] } as never
  const w = mount(ProbesPanel, { props: { canEdit: true }, ...options })
  await flushPromises()
  return w
}

function button(w: Awaited<ReturnType<typeof mountPanel>>, row: number, label: string) {
  return w.findAll('tbody tr')[row].findAll('button').find((b) => b.text() === label)!
}

describe('ProbesPanel', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (_method, path, body) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [{ id: 5, name: 'nas', group: '' }] }
      if (path === '/api/v1/devices/5') return { device: { id: 5, capabilities: ['probe.dns', 'probe.tls'] }, latest: [] }
      if (path === '/api/v1/devices/5/probes') return { items: list, next_cursor: null }
      return { ...(body as object), id: 4 }
    })
  })

  it('names every kind and says when the agent cannot run a probe', async () => {
    const w = await mountPanel()
    const rows = w.findAll('tbody tr')
    expect(rows[0].text()).toContain('TLS certificate')
    expect(rows[1].text()).toContain('DNS')
    expect(rows[1].text()).toContain('Agent upgrade needed')
    expect(w.text()).not.toContain('probes.kind.')
  })

  it('reads why the agent cannot run a probe from the device capabilities', async () => {
    const ping = probe({ id: 7, name: 'ping', kind: 'icmp', target: '10.0.0.1', params: {}, agent_supported: false })
    // Without probe.dns the agent predates phase 2: an upgrade, not a permission.
    let w = await mountPanel([ping], [])
    expect(w.find('tbody tr').text()).toContain('Agent upgrade needed')
    w.unmount()
    w = await mountPanel([ping], ['probe.dns', 'probe.tls'])
    expect(w.find('tbody tr').text()).toContain('Not available on the device')
  })

  it('edits a tls probe with the wizard and keeps its params (D30)', async () => {
    const w = await mountPanel()
    await button(w, 0, 'Edit').trigger('click')
    await flushPromises()
    await w.find('[data-field="name"]').setValue('cert 2')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    const put = vi.mocked(apiFetch).mock.calls.find((c) => c[0] === 'PUT')
    expect(put?.[1]).toBe('/api/v1/probes/4')
    expect(put?.[2]).toMatchObject({ name: 'cert 2', kind: 'tls', params: { min_days: 21 } })
    // The device page reloads its own list after the save.
    expect(vi.mocked(apiFetch).mock.calls.filter((c) => c[0] === 'GET' && c[1] === '/api/v1/devices/5/probes')).toHaveLength(1)
  })

  it('adds a probe on this device without asking where it runs', async () => {
    const w = await mountPanel()
    await w.findAll('button').find((b) => b.text() === 'Add probe')!.trigger('click')
    await flushPromises()
    expect(w.find('input[name="probe-runner"]').exists()).toBe(false)
    expect(w.find('input[name="probe-kind"][value="process"]').exists()).toBe(true)
    expect(w.find('input[name="probe-kind"][value="push"]').exists()).toBe(false)
  })
})
