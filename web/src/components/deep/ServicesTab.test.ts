import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import type { Device } from '@/models/capabilities'
import ServicesTab from './ServicesTab.vue'

function device(unsupported: string[]): Device {
  return { id: 7, capabilities: ['snapshot.services'], unsupported, agent_version: '0.2.0' } as unknown as Device
}

function answer(data: { failed_units: Array<{ unit: string; description: string }>; pkg_manager: string; pkg_updates: number }): void {
  vi.mocked(apiFetch).mockResolvedValue({ kind: 'services', updated_at: 1, data })
}

describe('ServicesTab', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
  })

  it('lists failed units and counts package updates', async () => {
    answer({ failed_units: [{ unit: 'nginx.service', description: 'A web server' }], pkg_manager: 'apt', pkg_updates: 3 })
    const w = mount(ServicesTab, { props: { device: device([]), latest: [] }, ...mountOptions() })
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/devices/7/snapshots/services')
    expect(w.text()).toContain('nginx.service')
    expect(w.text()).toContain('A web server')
    expect(w.text()).toContain('3 packages can be upgraded (apt).')
  })

  it('says when the count is unknown', async () => {
    answer({ failed_units: [], pkg_manager: 'apt', pkg_updates: -1 })
    const w = mount(ServicesTab, { props: { device: device([]), latest: [] }, ...mountOptions() })
    await flushPromises()
    expect(w.text()).toContain('No failed units.')
    expect(w.text()).toContain('The number of upgradable packages is unknown.')
  })

  it('does not claim "no failed units" or "up to date" for what the device does not report', async () => {
    // A host without systemd and without a supported package manager.
    answer({ failed_units: [], pkg_manager: '', pkg_updates: -1 })
    const w = mount(ServicesTab, { props: { device: device(['svc.failed', 'pkg.updates']), latest: [] }, ...mountOptions() })
    await flushPromises()
    expect(w.text()).not.toContain('No failed units.')
    expect(w.text()).toContain('This device does not report failed units.')
    expect(w.text()).toContain('This device does not report package updates.')
    expect(w.text()).not.toContain('()')
  })
})
