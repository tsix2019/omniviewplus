import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import type { Device } from '@/models/capabilities'
import DiskHealthTab from './DiskHealthTab.vue'

const smart = {
  disks: [
    {
      name: 'sda', model: 'WDC WD40EFRX', capacity: 4000787030016, interface: 'sata', rpm: 5400, supported: true, passed: false,
      attributes: [{ id: 5, name: 'Reallocated_Sector_Ct', value: 200, worst: 200, thresh: 140, raw: '8' }],
    },
    { name: 'vda', model: '', capacity: 0, interface: '', rpm: 0, supported: false, passed: false, attributes: [] },
  ],
}
const pools = {
  pools: [{ type: 'zfs', name: 'tank', health: 'degraded', state: 'DEGRADED', used: 1024, total: 4096, members: [{ name: 'sda', state: 'FAULTED' }] }],
}

function device(capabilities: string[], install_type = 'binary'): Device {
  return { id: 7, capabilities, unsupported: [], agent_version: '0.2.0', install_type } as unknown as Device
}

describe('DiskHealthTab', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (_method, path) => {
      if (path.endsWith('/snapshots/smart')) return { kind: 'smart', updated_at: 1, data: smart }
      return { kind: 'pools', updated_at: 1, data: pools }
    })
  })

  it('lists disks with health, live values and attributes, and pools with members', async () => {
    const w = mount(DiskHealthTab, {
      props: {
        device: device(['snapshot.smart', 'snapshot.pools']),
        latest: [{ metric: 'smart.reallocated', label: 'sda', ts: 1, value: 8 }],
      },
      ...mountOptions(),
    })
    await flushPromises()
    const text = w.text()
    expect(text).toContain('WDC WD40EFRX')
    expect(text).toContain('Failed')
    expect(text).toContain('No SMART data')
    expect(text).toContain('Reallocated_Sector_Ct')
    expect(text).toContain('zfs:tank')
    expect(text).toContain('Degraded')
    expect(text).toContain('FAULTED')
    expect(w.find('[data-disk="sda"] [data-col="reallocated"]').text()).toBe('8')
  })

  it('shows "not supported" for the part the agent lacks', async () => {
    const w = mount(DiskHealthTab, { props: { device: device(['snapshot.pools']), latest: [] }, ...mountOptions() })
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledTimes(1)
    expect(w.find('[data-kind="unsupported"]').exists()).toBe(true)
    // Under D1 SMART is opt-in: the hint names the install option.
    expect(w.find('[data-kind="unsupported"]').text()).toContain('--enable-smart')
    expect(w.text()).toContain('zfs:tank')
  })

  it('does not name the install option for a package or a container', async () => {
    for (const [installType, text] of [['package', 'package'], ['docker', 'smartctl']]) {
      const w = mount(DiskHealthTab, { props: { device: device(['snapshot.pools'], installType), latest: [] }, ...mountOptions() })
      await flushPromises()
      const hint = w.find('[data-kind="unsupported"]').text()
      expect(hint).toContain(text)
      expect(hint).not.toContain('--enable')
      w.unmount()
    }
  })

  it('shows a pool health value it does not know as plain text with a neutral tone', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ kind: 'pools', updated_at: 1, data: { pools: [{ ...pools.pools[0], health: 'resilvering' }] } })
    const w = mount(DiskHealthTab, { props: { device: device(['snapshot.pools']), latest: [] }, ...mountOptions() })
    await flushPromises()
    const pill = w.find('.pill')
    expect(pill.text()).toBe('resilvering')
    expect(pill.classes()).toContain('pill--muted')
  })
})
