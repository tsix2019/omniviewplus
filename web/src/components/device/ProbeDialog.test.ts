import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { apiFetch } from '@/api/client'
import { useDeviceStore } from '@/stores/device'
import { mountOptions } from '@/test/mount'
import ProbeDialog from './ProbeDialog.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)

describe('ProbeDialog', () => {
  it('validates and creates a probe on the open device', async () => {
    const opts = mountOptions()
    const store = useDeviceStore()
    store.id = 4
    const w = mount(ProbeDialog, { ...opts, props: { open: false, probe: null } })
    await w.setProps({ open: true })
    await w.find('form').trigger('submit')
    expect(w.text()).toContain('Required.')
    expect(api).not.toHaveBeenCalled()

    await w.find('input[name="name"]').setValue('ssh')
    await w.find('select[name="kind"]').setValue('tcp')
    await w.find('input[name="target"]').setValue('10.0.0.2:22')
    api.mockResolvedValueOnce({ id: 1, device_id: 4, name: 'ssh', kind: 'tcp', target: '10.0.0.2:22', interval_sec: 60, timeout_sec: 10, expect: '', expect_status: 0, severity: 'warning', enabled: true, last_ok: null, last_checked_at: 0, runner: 'agent', params: {}, last_value: null, agent_supported: true, created_at: 0 })
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(api).toHaveBeenCalledWith('POST', '/api/v1/devices/4/probes', {
      name: 'ssh', kind: 'tcp', target: '10.0.0.2:22', interval_sec: 60, timeout_sec: 10, expect: '', expect_status: 0, severity: 'warning', enabled: true,
    })
    expect(store.probes).toHaveLength(1)
    expect(w.emitted('update:open')).toEqual([[false]])
  })
})
