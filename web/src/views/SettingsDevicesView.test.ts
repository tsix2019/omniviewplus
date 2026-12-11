import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import SettingsDevicesView from './SettingsDevicesView.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)

describe('SettingsDevicesView', () => {
  it('drops the one-time token and install commands when their dialog closes', async () => {
    api.mockResolvedValue({ items: [], next_cursor: null })
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: { render: () => null } }] })
    await router.push('/')
    const opts = mountOptions()
    const w = mount(SettingsDevicesView, { global: { ...opts.global, plugins: [...opts.global.plugins, router] } })
    await flushPromises()
    const vm = w.vm as unknown as { secret: { open: boolean; value: string; install: unknown }; showSecret: (...a: unknown[]) => void }
    vm.showSecret('T', 'L', 'ovp_secret_token', { sh: 'curl x', ps1: 'iwr x' }, 'note')
    await flushPromises()
    expect(vm.secret.value).toBe('ovp_secret_token')
    vm.secret.open = false
    await flushPromises()
    expect(vm.secret.value).toBe('')
    expect(vm.secret.install).toBeNull()
  })
})
