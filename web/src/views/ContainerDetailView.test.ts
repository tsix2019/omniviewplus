import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/api/sse', () => ({ openStream: vi.fn(() => vi.fn()) }))
const route = vi.hoisted(() => ({ value: null as null | { params: Record<string, string> } }))
vi.mock('vue-router', () => ({ useRoute: () => route.value }))

import { ApiError, apiFetch } from '@/api/client'
import { openStream } from '@/api/sse'
import type { Role } from '@/api/types'
import { mountOptions } from '@/test/mount'
import { signInAs } from '@/test/session'
import ContainerDetailView from './ContainerDetailView.vue'

const web = {
  id: '8dfafdbc3a40', name: 'web', image: 'nginx:1.27', state: 'running', health: 'healthy',
  created_at: 1789000000000, ports: [], restarts: 2,
}

function serve(capabilities: string[], containers = [web]): void {
  vi.mocked(apiFetch).mockImplementation(async (_method, path) => {
    if (path.includes('/snapshots/')) return { kind: 'containers', updated_at: 1, data: { total: containers.length, truncated: false, containers } }
    return {
      device: { id: 7, name: 'nas', capabilities, unsupported: [], agent_version: '0.2.0' },
      latest: [{ metric: 'container.cpu', label: 'web', ts: 1, value: 12 }],
    }
  })
}

function mountView(role: Role = 'operator') {
  const options = mountOptions()
  signInAs(role)
  return mount(ContainerDetailView, {
    global: { ...options.global, stubs: { ...options.global.stubs, LogViewer: true, MetricPanel: true } },
  })
}

describe('ContainerDetailView', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(openStream).mockClear()
    route.value = reactive({ params: { id: '7', name: 'web' } })
  })

  it('shows the container, live values and the log viewer for an operator', async () => {
    serve(['snapshot.containers', 'logs.container'])
    const w = mountView()
    await flushPromises()
    expect(w.find('h1').text()).toBe('Container web')
    expect(w.text()).toContain('nginx:1.27')
    expect(w.find('[data-live="cpu"]').text()).toContain('12.0%')
    const viewer = w.findComponent({ name: 'LogViewer' })
    expect(viewer.props()).toMatchObject({ deviceId: 7, name: 'web' })
    expect(w.findAllComponents({ name: 'MetricPanel' })).toHaveLength(4)
  })

  it('updates live values from the device stream', async () => {
    serve(['snapshot.containers', 'logs.container'])
    const w = mountView()
    await flushPromises()
    const onEvent = vi.mocked(openStream).mock.calls[0]![1]
    onEvent('metrics', { ts: 2, samples: [{ metric: 'container.cpu', label: 'web', value: 250 }, { metric: 'container.cpu', label: 'db', value: 1 }] })
    await w.vm.$nextTick()
    expect(w.find('[data-live="cpu"]').text()).toContain('250.0%')
  })

  it('reloads the device and the snapshot when the stream resyncs', async () => {
    serve(['snapshot.containers', 'logs.container'])
    mountView()
    await flushPromises()
    const opts = vi.mocked(openStream).mock.calls[0]![2]!
    expect(opts.events).toEqual(['snapshot'])
    vi.mocked(apiFetch).mockClear()
    opts.onPoll!('resync')
    await flushPromises()
    const paths = vi.mocked(apiFetch).mock.calls.map((c) => c[1])
    expect(paths).toEqual(expect.arrayContaining(['/api/v1/devices/7', '/api/v1/devices/7/snapshots/containers']))
    // A resync does not open a second stream.
    expect(openStream).toHaveBeenCalledTimes(1)
  })

  it('says so when the container is not in the latest snapshot', async () => {
    serve(['snapshot.containers', 'logs.container'], [])
    const w = mountView()
    await flushPromises()
    expect(w.text()).toContain('This container is not in the latest snapshot.')
  })

  it('hides the viewer from a viewer and when the agent lacks the capability', async () => {
    serve(['snapshot.containers', 'logs.container'])
    let w = mountView('viewer')
    await flushPromises()
    expect(w.findComponent({ name: 'LogViewer' }).exists()).toBe(false)
    expect(w.text()).toContain('Viewing logs requires the operator role.')

    serve(['snapshot.containers'])
    w = mountView('operator')
    await flushPromises()
    expect(w.findComponent({ name: 'LogViewer' }).exists()).toBe(false)
    expect(w.text()).toContain('The agent on this device does not offer container logs.')
  })

  it('refuses a container name that cannot exist, without asking the hub', async () => {
    route.value = reactive({ params: { id: '7', name: '../../x' } })
    serve(['snapshot.containers', 'logs.container'])
    const w = mountView()
    await flushPromises()
    expect(w.text()).toContain('This is not a valid container name.')
    expect(apiFetch).not.toHaveBeenCalled()
    expect(openStream).not.toHaveBeenCalled()
    expect(w.findComponent({ name: 'LogViewer' }).exists()).toBe(false)
  })

  it('shows an error when the device cannot be loaded', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(404, 'not_found', ''))
    const w = mountView()
    await flushPromises()
    expect(w.find('[data-kind="error"]').exists()).toBe(true)
    expect(openStream).not.toHaveBeenCalled()
  })

  it('stops the stream and loads the other container when the route changes', async () => {
    serve(['snapshot.containers', 'logs.container'])
    const stop = vi.fn()
    vi.mocked(openStream).mockReturnValue(stop)
    const w = mountView()
    await flushPromises()
    route.value!.params.name = 'db'
    await flushPromises()
    expect(stop).toHaveBeenCalledTimes(1)
    expect(w.find('h1').text()).toBe('Container db')
    w.unmount()
    expect(stop).toHaveBeenCalledTimes(2)
  })
})
