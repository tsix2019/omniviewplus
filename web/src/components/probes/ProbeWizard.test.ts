import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { ApiError, apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import { PROBE_MASK, type Probe } from '@/models/probeWizard'
import ProbeWizard from './ProbeWizard.vue'

function serve(caps: string[] = [], caps6: string[] = [], installType = 'binary'): void {
  vi.mocked(apiFetch).mockImplementation(async (method, path, body) => {
    if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [{ id: 5, name: 'nas', group: '' }, { id: 6, name: 'pi', group: '' }] }
    if (path === '/api/v1/devices/5') return { device: { id: 5, capabilities: caps, install_type: installType }, latest: [] }
    if (path === '/api/v1/devices/6') return { device: { id: 6, capabilities: caps6 }, latest: [] }
    const sent = body as { kind?: string }
    if (method === 'POST' && sent.kind === 'push') {
      return { id: 9, ...sent, push_token: 'ovp_hb_abc', push_url: 'https://hub.example/api/v1/push/ovp_hb_abc' }
    }
    return { id: 9, ...sent }
  })
}

function sent(method: string): unknown[] | undefined {
  return vi.mocked(apiFetch).mock.calls.find((c) => c[0] === method)
}

async function open(probe: Probe | null = null, device: number | null = null) {
  const w = mount(ProbeWizard, { props: { open: true, probe, device }, ...mountOptions() })
  await flushPromises()
  return w
}

function stored(part: Record<string, unknown>): Probe {
  return {
    id: 3, device_id: null, runner: 'hub', name: 'old', kind: 'http', target: 'https://x', interval_sec: 60, timeout_sec: 10,
    expect: '', expect_status: 0, severity: 'warning', enabled: true, params: {}, last_ok: null, last_checked_at: 0,
    last_value: null, agent_supported: true, created_at: 1, ...part,
  } as unknown as Probe
}

describe('ProbeWizard', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    serve()
  })

  it('creates a hub TLS probe with its params', async () => {
    const w = await open()
    await w.find('input[name="probe-kind"][value="tls"]').setValue(true)
    await w.find('[data-action="next"]').trigger('click')
    await w.find('[data-field="name"]').setValue('cert')
    await w.find('[data-field="target"]').setValue('example.com:443')
    await w.find('[data-field="minDays"]').setValue('30')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    const post = sent('POST')
    expect(post?.[1]).toBe('/api/v1/probes')
    expect(post?.[2]).toMatchObject({ name: 'cert', kind: 'tls', target: 'example.com:443', params: { min_days: 30 } })
    expect(w.emitted('saved')).toHaveLength(1)
    expect(w.emitted('update:open')?.at(-1)).toEqual([false])
  })

  it('shows the one-time heartbeat URL after creating a push probe', async () => {
    const w = await open()
    await w.find('input[name="probe-kind"][value="push"]').setValue(true)
    await w.find('[data-action="next"]').trigger('click')
    expect(w.find('[data-field="target"]').exists()).toBe(false)
    await w.find('[data-field="name"]').setValue('nightly backup')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect((w.find('[data-field="pushUrl"] input').element as HTMLInputElement).value).toBe('https://hub.example/api/v1/push/ovp_hb_abc')
    expect((w.find('[data-field="pushToken"] input').element as HTMLInputElement).value).toBe('ovp_hb_abc')
    expect(w.text()).toContain('shown only once')
    expect(w.text()).toContain('curl -fsS "https://hub.example/api/v1/push/ovp_hb_abc"')
    expect(w.text()).toContain('HEAD gets 405')
    expect(w.text()).toContain('public_url')
    expect(w.emitted('update:open')).toBeUndefined()
  })

  it('keeps the token step open until Done and forgets the token on close', async () => {
    const w = await open()
    await w.find('input[name="probe-kind"][value="push"]').setValue(true)
    await w.find('[data-action="next"]').trigger('click')
    await w.find('[data-field="name"]').setValue('beat')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    // Not dismissible: no close button, and Escape does nothing.
    expect(w.find('.dialog__head button').exists()).toBe(false)
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(w.emitted('update:open')).toBeUndefined()
    await w.find('[data-action="done"]').trigger('click')
    expect(w.emitted('update:open')?.at(-1)).toEqual([false])
    await w.setProps({ open: false })
    await w.setProps({ open: true })
    await flushPromises()
    expect(w.html()).not.toContain('ovp_hb_abc')
  })

  it('disables kinds the chosen device cannot run', async () => {
    serve(['probe.tls'])
    const w = await open()
    await w.find('input[name="probe-runner"][value="agent"]').setValue(true)
    await w.find('[data-field="device"]').setValue('5')
    await flushPromises()
    expect(w.find('input[name="probe-kind"][value="icmp"]').attributes('disabled')).toBeDefined()
    expect(w.find('input[name="probe-kind"][value="tls"]').attributes('disabled')).toBeUndefined()
    expect(w.find('input[name="probe-kind"][value="domain"]').exists()).toBe(false)
    expect(w.text()).toContain('needs an agent upgrade')
  })

  it('says ICMP and containers are not available on a phase 2 agent without the permission', async () => {
    serve(['probe.dns', 'probe.tls', 'probe.multistep', 'probe.http_json'])
    const w = await open()
    await w.find('input[name="probe-runner"][value="agent"]').setValue(true)
    await w.find('[data-field="device"]').setValue('5')
    await flushPromises()
    expect(w.find('input[name="probe-kind"][value="icmp"]').attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('ping_group_range')
    expect(w.text()).not.toContain('needs an agent upgrade')
  })

  it('names the install option for containers only on a script install (pre-flight B3)', async () => {
    for (const [installType, text] of [['binary', '--enable-docker'], ['package', 'package'], ['docker', 'Docker socket']]) {
      serve(['probe.dns', 'probe.tls'], [], installType)
      const w = await open()
      await w.find('input[name="probe-runner"][value="agent"]').setValue(true)
      await w.find('[data-field="device"]').setValue('5')
      await flushPromises()
      expect(w.find('input[name="probe-kind"][value="container"]').attributes('disabled')).toBeDefined()
      expect(w.text()).toContain(text)
      if (installType !== 'binary') expect(w.text()).not.toContain('--enable')
      w.unmount()
    }
  })

  it('says support is unknown while the capabilities cannot be read, until a retry works', async () => {
    let fail = true
    vi.mocked(apiFetch).mockImplementation(async (_m, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [{ id: 5, name: 'nas', group: '' }] }
      if (fail) throw new ApiError(500, 'internal', 'boom')
      return { device: { id: 5, capabilities: ['probe.dns', 'probe.icmp'] }, latest: [] }
    })
    const w = await open()
    await w.find('input[name="probe-runner"][value="agent"]').setValue(true)
    await w.find('[data-field="device"]').setValue('5')
    await flushPromises()
    expect(w.text()).toContain('Select Retry')
    expect(w.text()).toContain('support unknown')
    expect(w.text()).not.toContain('needs an agent upgrade')
    expect(w.find('input[name="probe-kind"][value="icmp"]').attributes('disabled')).toBeDefined()
    expect(w.find('input[name="probe-kind"][value="tcp"]').attributes('disabled')).toBeUndefined()
    fail = false
    await w.find('[data-action="retry-caps"]').trigger('click')
    await flushPromises()
    expect(w.text()).not.toContain('support unknown')
    expect(w.find('input[name="probe-kind"][value="icmp"]').attributes('disabled')).toBeUndefined()
  })

  it('does not blame the agent for a JSON condition while the capabilities cannot be read', async () => {
    vi.mocked(apiFetch).mockImplementation(async (_m, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [{ id: 5, name: 'nas', group: '' }] }
      throw new ApiError(500, 'internal', 'boom')
    })
    const w = await open()
    await w.find('input[name="probe-runner"][value="agent"]').setValue(true)
    await w.find('[data-field="device"]').setValue('5')
    await flushPromises()
    await w.find('[data-action="next"]').trigger('click')
    await w.find('[data-field="name"]').setValue('api')
    await w.find('[data-field="target"]').setValue('https://x/health')
    await w.find('[data-field="jsonPath"]').setValue('status')
    await w.find('[data-field="jsonExpect"]').setValue('ok')
    await w.find('[data-action="save"]').trigger('click')
    expect(w.text()).not.toContain('must be upgraded')
    expect(w.text()).toContain('Select Retry')
    expect(sent('POST')).toBeUndefined()
  })

  it('uses the capabilities of the device chosen last', async () => {
    let release: () => void = () => {}
    const slow = new Promise<void>((resolve) => (release = resolve))
    vi.mocked(apiFetch).mockImplementation(async (_m, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [{ id: 5, name: 'nas', group: '' }, { id: 6, name: 'pi', group: '' }] }
      if (path === '/api/v1/devices/5') {
        await slow
        return { device: { id: 5, capabilities: [] }, latest: [] }
      }
      return { device: { id: 6, capabilities: ['probe.icmp', 'probe.dns'] }, latest: [] }
    })
    const w = await open()
    await w.find('input[name="probe-runner"][value="agent"]').setValue(true)
    await w.find('[data-field="device"]').setValue('5')
    expect(w.find('[data-action="next"]').attributes('disabled')).toBeDefined()
    await w.find('[data-field="device"]').setValue('6')
    await flushPromises()
    release()
    await flushPromises()
    expect(w.find('input[name="probe-kind"][value="icmp"]').attributes('disabled')).toBeUndefined()
    expect(w.find('[data-action="next"]').attributes('disabled')).toBeUndefined()
  })

  it('requires a device before the settings step', async () => {
    const w = await open()
    await w.find('input[name="probe-runner"][value="agent"]').setValue(true)
    await w.find('[data-action="next"]').trigger('click')
    expect(w.text()).toContain('Choose a device.')
    expect(w.find('[data-field="name"]').exists()).toBe(false)
  })

  it('creates on a preset device without asking where to run', async () => {
    serve(['probe.tls', 'probe.dns'])
    const w = await open(null, 5)
    expect(w.find('input[name="probe-runner"]').exists()).toBe(false)
    expect(w.find('[data-field="device"]').exists()).toBe(false)
    expect(w.find('input[name="probe-kind"][value="process"]').exists()).toBe(true)
    await w.find('input[name="probe-kind"][value="tls"]').setValue(true)
    await w.find('[data-action="next"]').trigger('click')
    await w.find('[data-field="name"]').setValue('cert')
    await w.find('[data-field="target"]').setValue('a:443')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(sent('POST')?.[1]).toBe('/api/v1/devices/5/probes')
  })

  it('shows validation errors and does not send the request', async () => {
    const w = await open()
    await w.find('[data-action="next"]').trigger('click')
    await w.find('[data-action="save"]').trigger('click')
    expect(w.text()).toContain('Enter a name.')
    expect(sent('POST')).toBeUndefined()
  })

  it('shows a refusal of the hub in the user language with its detail', async () => {
    const w = await open()
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(400, 'bad_request', 'target: host not allowed'))
    await w.find('[data-action="next"]').trigger('click')
    await w.find('[data-field="name"]').setValue('x')
    await w.find('[data-field="target"]').setValue('https://x')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('target: host not allowed')
    expect(w.emitted('saved')).toBeUndefined()
  })

  it('edits an existing probe starting at the settings step', async () => {
    const w = await open(stored({}))
    expect((w.find('[data-field="name"]').element as HTMLInputElement).value).toBe('old')
    await w.find('[data-field="name"]').setValue('new')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(sent('PUT')?.[1]).toBe('/api/v1/probes/3')
    expect(sent('PUT')?.[2]).toMatchObject({ name: 'new', kind: 'http' })
  })

  it('keeps the params of an edited tls probe', async () => {
    const w = await open(stored({ device_id: 5, runner: 'agent', kind: 'tls', target: 'a:443', params: { min_days: 21 } }))
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(sent('PUT')?.[2]).toMatchObject({ kind: 'tls', params: { min_days: 21 } })
  })
})

describe('ProbeWizard multistep', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    serve()
  })

  const flow = () =>
    stored({
      kind: 'multistep', target: '',
      params: { steps: [{ method: 'POST', url: 'https://api.example.com/login', headers: { Authorization: PROBE_MASK }, body: PROBE_MASK }] },
    })

  it('explains variables with literal double braces and where they may go', async () => {
    const w = await open(flow())
    expect(w.text()).toContain('{{name}}')
    expect(w.text()).toContain('Never in the scheme or host')
  })

  it('warns that writing steps need probe_write', async () => {
    const w = await open(flow())
    expect(w.text()).toContain('OVP_HUB_PROBE_WRITE')
    await w.find('[data-step="0"] select').setValue('GET')
    expect(w.text()).not.toContain('OVP_HUB_PROBE_WRITE')
  })

  it('sends a mask back unchanged while the method and URL stay the same', async () => {
    const w = await open(flow())
    expect(w.text()).toContain('keep the stored secret')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(sent('PUT')?.[2]).toMatchObject({
      params: { steps: [{ method: 'POST', url: 'https://api.example.com/login', headers: { Authorization: PROBE_MASK }, body: PROBE_MASK }] },
    })
  })

  it('refuses to keep a mask for a changed URL', async () => {
    const w = await open(flow())
    await w.find('[data-step="0"] [data-step-field="url"]').setValue('https://other.example.net/login')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Enter the real value.')
    expect(sent('PUT')).toBeUndefined()
  })
})
