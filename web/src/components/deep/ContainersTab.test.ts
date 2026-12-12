import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import type { Device } from '@/models/capabilities'
import ContainersTab from './ContainersTab.vue'

describe('ContainersTab', () => {
  it('lists containers with live metrics, a link and the truncation note', async () => {
    vi.mocked(apiFetch).mockResolvedValue({
      kind: 'containers',
      updated_at: 1,
      data: {
        total: 250,
        truncated: true,
        containers: [
          {
            id: '8dfafdbc3a40', name: 'web', image: 'nginx:1.27', state: 'running', health: 'healthy', created_at: 1789000000000,
            ports: [{ ip: '0.0.0.0', private: 80, public: 8080, proto: 'tcp' }, { ip: '', private: 443, public: 0, proto: 'tcp' }],
            restarts: 2,
          },
        ],
      },
    })
    const w = mount(ContainersTab, {
      props: {
        device: { id: 7, capabilities: ['snapshot.containers'], unsupported: [], agent_version: '0.2.0' } as unknown as Device,
        latest: [{ metric: 'container.cpu', label: 'web', ts: 1, value: 150 }],
      },
      ...mountOptions(),
    })
    await flushPromises()
    expect(w.text()).toContain('Showing the first 1 of 250 containers')
    expect(w.text()).toContain('nginx:1.27')
    expect(w.text()).toContain('150.0%')
    expect(w.text()).toContain('0.0.0.0:8080→80/tcp')
    expect(w.text()).toContain('443/tcp')
    expect(w.findComponent(RouterLinkStub).props('to')).toEqual({ name: 'container-detail', params: { id: 7, name: 'web' } })
  })
})
