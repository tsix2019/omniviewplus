// @vitest-environment jsdom
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  apiFetch: vi.fn(),
}))

import { ApiError, apiFetch } from '@/api/client'
import type { Role, User } from '@/api/types'
import type { Device } from '@/models/capabilities'
import { CLIENTS_REFRESH_MS } from '@/models/clients'
import { useAuthStore } from '@/stores/auth'
import { mountOptions } from '@/test/mount'
import ClientsTab from './ClientsTab.vue'

const list = {
  mask_mac: false,
  updated_at: 1_790_000_000_000,
  items: [
    { key: 'a4:83:e7:12:34:56', mac: 'a4:83:e7:12:34:56', ip: '192.168.1.23', hostname: 'alice-iphone', rx_bps: 1_048_576, tx_bps: 1024, rx_total: 7e8, tx_total: 5e7, last_seen: 1, active: true },
    { key: '3c:22:fb:aa:bb:01', mac: '3c:22:fb:aa:bb:01', ip: '192.168.1.40', hostname: '', rx_bps: null, tx_bps: null, rx_total: 1.2e8, tx_total: 0, last_seen: 1, active: false },
  ],
}

function device(caps: string[]): Device {
  return { id: 5, capabilities: caps, unsupported: [], agent_version: '0.5.0' } as unknown as Device
}

function user(role: Role): User {
  return { id: 1, username: 'u', role, locale: '', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 } as User
}

function mountTab(role: Role, caps = ['snapshot.clients']) {
  const opts = mountOptions()
  useAuthStore().replaceUser(user(role))
  return mount(ClientsTab, {
    props: { device: device(caps), latest: [] },
    global: { ...opts.global, stubs: { ...opts.global.stubs, MetricChart: true, RangeSelect: true } },
  })
}

function listCalls(): number {
  return (apiFetch as Mock).mock.calls.filter(([, p]) => p === '/api/v1/devices/5/clients').length
}

let visibility: DocumentVisibilityState = 'visible'

describe('ClientsTab', () => {
  beforeEach(() => {
    visibility = 'visible'
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => visibility })
    ;(apiFetch as Mock).mockReset().mockImplementation(async (method: string, path: string, body?: { mask_mac: boolean }) => {
      // The system path also ends in "/clients", so it is matched first.
      if (path === '/api/v1/system/clients') return { mask_mac: method === 'PUT' ? body!.mask_mac : false, retention_hours: 720 }
      if (path.endsWith('/clients')) return structuredClone(list)
      if (path.includes('/clients/history')) return { key: 'k', from: 0, to: 1, rx: [], tx: [] }
      throw new Error(`unexpected ${method} ${path}`)
    })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('never asks the hub for viewers', async () => {
    const w = mountTab('viewer')
    await flushPromises()
    expect(w.text()).toContain('Per-client traffic is not available')
    expect(w.text()).toContain('operators and administrators')
    expect(apiFetch).not.toHaveBeenCalled()
  })

  it('never asks the hub for devices without client data', async () => {
    const w = mountTab('operator', [])
    await flushPromises()
    expect(w.text()).toContain('Per-client traffic is not available')
    expect(apiFetch).not.toHaveBeenCalled()
  })

  it('explains how to turn the feature on when the device does not report it', async () => {
    const w = mountTab('admin', ['snapshot.services'])
    await flushPromises()
    const text = w.text()
    expect(text).toContain('omniviewplus-agent-clients')
    expect(text).toContain('Report per-client traffic')
    expect(text).toContain('OVP_CLIENTS=true')
    expect(text).toContain('nlbwmon')
    expect(apiFetch).not.toHaveBeenCalled()
  })

  it('ranks active clients and lists this month for operators', async () => {
    const w = mountTab('operator')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/devices/5/clients')
    const ranking = w.get('[data-test="clients-ranking"]').text()
    expect(ranking).toContain('alice-iphone')
    expect(ranking).not.toContain('192.168.1.40')
    const totals = w.get('[data-test="clients-totals"]').text()
    expect(totals).toContain('192.168.1.40')
    expect(totals).toContain('3c:22:fb:aa:bb:01')
    expect(w.find('[data-test="clients-mask"]').exists()).toBe(false)
    expect((apiFetch as Mock).mock.calls.some(([, p]) => p === '/api/v1/system/clients')).toBe(false)

    await w.get('[data-test="clients-ranking"] button').trigger('click')
    await flushPromises()
    expect((apiFetch as Mock).mock.calls.some(([, p]) => String(p).includes('/clients/history?key=a4%3A83%3Ae7%3A12%3A34%3A56'))).toBe(true)
  })

  it('shows host names as text, never as markup', async () => {
    const evil = '<img src=x onerror="alert(1)">'
    ;(apiFetch as Mock).mockResolvedValue({ ...structuredClone(list), items: [{ ...list.items[0]!, hostname: evil }] })
    const w = mountTab('operator')
    await flushPromises()
    expect(w.find('img').exists()).toBe(false)
    expect(w.get('[data-test="clients-ranking"]').text()).toContain(evil)
  })

  it('lets admins hide MAC addresses', async () => {
    const w = mountTab('admin')
    await flushPromises()
    await w.get('[data-test="clients-mask"] input').setValue(true)
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/system/clients', { mask_mac: true })
  })

  it('tells admins what masking hides and what it does not', async () => {
    const w = mountTab('admin')
    await flushPromises()
    const card = w.get('[data-test="clients-mask"]').text()
    expect(card).toContain('Host names and IP addresses stay visible')
    expect(card).toContain('30d')
  })

  it('closes the chart when masking changes the client keys', async () => {
    const w = mountTab('admin')
    await flushPromises()
    await w.get('[data-test="clients-ranking"] button').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="clients-history"]').exists()).toBe(true)
    await w.get('[data-test="clients-mask"] input').setValue(true)
    await flushPromises()
    expect(w.find('[data-test="clients-history"]').exists()).toBe(false)
  })

  it('refreshes once a minute, skips hidden pages and stops when unmounted', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    const w = mountTab('operator')
    await flushPromises()
    expect(listCalls()).toBe(1)

    vi.advanceTimersByTime(CLIENTS_REFRESH_MS)
    await flushPromises()
    expect(listCalls()).toBe(2)

    visibility = 'hidden'
    vi.advanceTimersByTime(3 * CLIENTS_REFRESH_MS)
    await flushPromises()
    expect(listCalls()).toBe(2)

    // Back on the page after more than a minute: one catch-up request.
    visibility = 'visible'
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(listCalls()).toBe(3)

    w.unmount()
    vi.advanceTimersByTime(3 * CLIENTS_REFRESH_MS)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(listCalls()).toBe(3)
  })

  it('stops polling and explains the role when the hub refuses', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    ;(apiFetch as Mock).mockRejectedValue(new ApiError(403, 'forbidden', 'forbidden'))
    const w = mountTab('operator')
    await flushPromises()
    expect(w.text()).toContain('operators and administrators')
    vi.advanceTimersByTime(3 * CLIENTS_REFRESH_MS)
    await flushPromises()
    expect(listCalls()).toBe(1)
  })

  it('says so when a client is no longer listed', async () => {
    const w = mountTab('operator')
    await flushPromises()
    ;(apiFetch as Mock).mockImplementation(async (_m: string, path: string) => {
      if (path.includes('/clients/history')) throw new ApiError(404, 'not_found', 'no such client on this device')
      return structuredClone(list)
    })
    await w.get('[data-test="clients-ranking"] button').trigger('click')
    await flushPromises()
    const chart = w.get('[data-test="clients-history"] metric-chart-stub')
    expect(chart.attributes('notice')).toContain('no longer')
  })
})
