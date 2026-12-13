import { flushPromises, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/components/toast', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/components/toast')>()), pushToast: vi.fn() }))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => true) }))

import { ApiError, apiFetch } from '@/api/client'
import { pushToast } from '@/components/toast'
import { confirmAction } from '@/composables/useConfirm'
import { PAIR_TTL_MS, type MobileDevice, type PairStart } from '@/models/mobilePairing'
import { mountOptions } from '@/test/mount'
import MobileDevicesCard from './MobileDevicesCard.vue'

const T0 = 1_790_000_000_000
const KEY = 'Zm9vYmFyYmF6cXV4cXV1eA'

function phone(id: number, name: string, extra: Partial<MobileDevice> = {}): MobileDevice {
  return {
    id, name, platform: 'android', app_version: '0.6.0', last_seen: 0, created_at: T0 - 86_400_000,
    push_enabled: false, push_provider: '', push_min_severity: 'warning', push_privacy: 'full', current: false, ...extra,
  }
}

// The hub's clock may differ from the browser's: hubIssued is the hub time at
// which the code was issued.
function pairStart(hubIssued = T0): PairStart {
  return { code: '12345678', expires_at: hubIssued + PAIR_TTL_MS, qr: `ovp://pair?u=http%3A%2F%2Fhub.test&c=12345678&k=${KEY}`, hub_url: 'http://hub.test' }
}

function serve(list: { items: MobileDevice[] }, start: () => PairStart = () => pairStart()) {
  vi.mocked(apiFetch).mockImplementation(async (method: string, path: string) => {
    if (method === 'GET' && path === '/api/v1/me/mobile-devices') return { items: list.items, next_cursor: null }
    if (method === 'POST' && path === '/api/v1/mobile/pair/start') return start()
    if (method === 'DELETE') return undefined
    throw new Error(`unexpected ${method} ${path}`)
  })
}

function buttonByText(w: ReturnType<typeof mount>, text: string) {
  const b = w.findAll('button').find((x) => x.text() === text)
  if (!b) throw new Error(`no button "${text}"`)
  return b
}

const gets = () => vi.mocked(apiFetch).mock.calls.filter((c) => c[0] === 'GET').length
const posts = () => vi.mocked(apiFetch).mock.calls.filter((c) => c[0] === 'POST').length
type State = { pairing: PairStart | null }

const consoleSpies: ReturnType<typeof vi.spyOn>[] = []

beforeEach(() => {
  // Real setTimeout keeps flushPromises working; intervals and Date are faked.
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] })
  vi.setSystemTime(new Date(T0))
  for (const m of ['log', 'info', 'warn', 'error', 'debug'] as const) consoleSpies.push(vi.spyOn(console, m))
})

afterEach(() => {
  // The QR key is a secret (P4-e): nothing may ever print it.
  for (const s of consoleSpies) expect(JSON.stringify(s.mock.calls)).not.toContain(KEY)
  for (const s of consoleSpies.splice(0)) s.mockRestore()
  vi.useRealTimers()
  vi.mocked(apiFetch).mockReset()
  vi.mocked(pushToast).mockReset()
  vi.mocked(confirmAction).mockReset()
  vi.mocked(confirmAction).mockImplementation(async () => true)
})

describe('MobileDevicesCard', () => {
  it('lists the phones', async () => {
    serve({ items: [phone(1, 'Pixel 9', { push_enabled: true }), phone(2, 'iPhone 17', { platform: 'ios', last_seen: T0, app_version: '' })] })
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/me/mobile-devices')
    const text = w.text()
    for (const s of ['Phones', 'Name', 'Platform', 'App version', 'Last seen', 'Push', 'Pixel 9', 'iPhone 17', 'Android', 'iOS', '0.6.0', 'On', 'Off', 'Never']) expect(text).toContain(s)
    const iphone = w.findAll('tbody tr').find((r) => r.text().includes('iPhone 17'))!
    expect(iphone.findAll('td')[2]!.text()).toBe('—') // no app version
  })

  it('lists the phones in Chinese', async () => {
    serve({ items: [phone(1, 'Pixel 9', { push_enabled: true })] })
    const w = mount(MobileDevicesCard, mountOptions('zh-CN'))
    await flushPromises()
    for (const s of ['手机设备', '安卓', '已开启', '从未', '添加手机', '吊销']) expect(w.text()).toContain(s)
  })

  it('says when there are no phones', async () => {
    serve({ items: [] })
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    expect(w.text()).toContain('No phones yet.')
  })

  it('reports a list that cannot be loaded', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(503, 'unavailable', 'the hub is busy'))
    mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    expect(pushToast).toHaveBeenCalledWith({ kind: 'error', message: 'Could not load your phones: the hub is busy' })
  })

  it('shows the QR code and closes when the phone appears', async () => {
    const list = { items: [phone(1, 'Old phone')] }
    serve(list)
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    await buttonByText(w, 'Add phone').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/mobile/pair/start', {})
    expect(w.find('[role="dialog"]').exists()).toBe(true)
    const qr = w.get('svg[role="img"]')
    expect(qr.attributes('aria-label')).toBe('Pairing QR code')
    expect(qr.get('path').attributes('d')).not.toBe('')
    expect(w.text()).toContain('1234 5678')
    expect(w.text()).toContain('http://hub.test')
    expect(w.text()).toContain('Expires in 5:00.')
    // The key is in the QR code's modules only, never in the page's text or markup.
    expect(w.html()).not.toContain(KEY)

    vi.advanceTimersByTime(1000)
    await flushPromises()
    expect(w.text()).toContain('Expires in 4:59.')

    list.items = [...list.items, phone(3, 'Pixel 9', { created_at: T0 + 2000 })]
    vi.advanceTimersByTime(3000)
    await flushPromises()
    expect(w.find('[role="dialog"]').exists()).toBe(false)
    expect(pushToast).toHaveBeenCalledWith({ kind: 'success', message: 'Pixel 9 is paired.' })
    expect(w.text()).toContain('Pixel 9')
    expect((w.vm as unknown as State).pairing).toBeNull()

    const after = gets()
    vi.advanceTimersByTime(9000)
    await flushPromises()
    expect(gets()).toBe(after) // polling stopped
  })

  it('counts down and matches the new phone on the hub clock', async () => {
    // The browser runs an hour ahead of the hub.
    const hubIssued = T0 - 3_600_000
    const list = { items: [phone(1, 'Old phone', { created_at: hubIssued - 10 })] }
    serve(list, () => pairStart(hubIssued))
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    await buttonByText(w, 'Add phone').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Expires in 5:00.')

    // A phone created before this code was issued is not the one being paired.
    list.items = [...list.items, phone(2, 'Earlier phone', { created_at: hubIssued - 5 })]
    vi.advanceTimersByTime(3000)
    await flushPromises()
    expect(w.find('[role="dialog"]').exists()).toBe(true)

    list.items = [...list.items, phone(3, 'Pixel 9', { created_at: hubIssued + 4000 })]
    vi.advanceTimersByTime(3000)
    await flushPromises()
    expect(w.find('[role="dialog"]').exists()).toBe(false)
    expect(pushToast).toHaveBeenCalledWith({ kind: 'success', message: 'Pixel 9 is paired.' })
  })

  it('offers a new code when the old one expires', async () => {
    serve({ items: [] })
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    await buttonByText(w, 'Add phone').trigger('click')
    await flushPromises()
    vi.advanceTimersByTime(300_000)
    await flushPromises()
    expect(w.text()).toContain('This code has expired.')
    // Announced through a live region that stays mounted while the dialog is open.
    expect(w.get('[aria-live="polite"]').text()).toBe('This code has expired.')
    expect(w.text()).not.toContain('1234 5678')
    expect(w.find('svg[role="img"]').exists()).toBe(false)
    expect((w.vm as unknown as State).pairing).toBeNull()
    const before = gets()
    vi.advanceTimersByTime(9000)
    await flushPromises()
    expect(gets()).toBe(before) // polling stopped
    await buttonByText(w, 'New code').trigger('click')
    await flushPromises()
    expect(posts()).toBe(2)
    expect(w.text()).toContain('Expires in 5:00.')
    expect(w.text()).toContain('1234 5678')
  })

  it('forgets the code and stops polling when the dialog is closed', async () => {
    serve({ items: [] })
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    await buttonByText(w, 'Add phone').trigger('click')
    await flushPromises()
    await buttonByText(w, 'Close').trigger('click')
    await flushPromises()
    expect(w.find('[role="dialog"]').exists()).toBe(false)
    expect((w.vm as unknown as State).pairing).toBeNull()
    const before = gets()
    vi.advanceTimersByTime(9000)
    await flushPromises()
    expect(gets()).toBe(before)
  })

  it('stops polling when the page is left', async () => {
    serve({ items: [] })
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    await buttonByText(w, 'Add phone').trigger('click')
    await flushPromises()
    w.unmount()
    const before = gets()
    vi.advanceTimersByTime(9000)
    await flushPromises()
    expect(gets()).toBe(before)
  })

  it('ignores a poll that answers after the dialog was closed', async () => {
    const list = { items: [] as MobileDevice[] }
    serve(list)
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    await buttonByText(w, 'Add phone').trigger('click')
    await flushPromises()
    let answer: (v: unknown) => void = () => {}
    vi.mocked(apiFetch).mockImplementationOnce(() => new Promise((resolve) => (answer = resolve)))
    vi.advanceTimersByTime(3000) // a poll is now in flight
    await buttonByText(w, 'Close').trigger('click')
    answer({ items: [phone(3, 'Pixel 9', { created_at: T0 + 1000 })], next_cursor: null })
    await flushPromises()
    expect(pushToast).not.toHaveBeenCalled()
  })

  it('revokes a phone after confirmation', async () => {
    serve({ items: [phone(1, 'Pixel 9'), phone(2, 'Old phone')] })
    vi.mocked(confirmAction).mockResolvedValueOnce(false)
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    const revokeOld = w.findAll('button').find((b) => b.attributes('aria-label') === 'Revoke Old phone')!
    await revokeOld.trigger('click')
    await flushPromises()
    expect(confirmAction).toHaveBeenCalledWith({
      title: 'Revoke phone',
      message: 'Revoke "Old phone"? The app on that phone is signed out at once.',
      confirmLabel: 'Revoke',
      danger: true,
    })
    expect(apiFetch).not.toHaveBeenCalledWith('DELETE', expect.anything())

    await revokeOld.trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/me/mobile-devices/2')
    expect(w.text()).not.toContain('Old phone')
    expect(w.text()).toContain('Pixel 9')
    expect(pushToast).toHaveBeenCalledWith({ kind: 'success', message: 'Phone revoked.' })
  })

  it('reports a revocation that fails', async () => {
    serve({ items: [phone(2, 'Old phone')] })
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(403, 'session_required', 'this action needs a signed-in session'))
    await w.findAll('button').find((b) => b.attributes('aria-label') === 'Revoke Old phone')!.trigger('click')
    await flushPromises()
    expect(pushToast).toHaveBeenCalledWith({ kind: 'error', message: 'Could not revoke the phone: This action needs a signed-in browser session.' })
    expect(w.text()).toContain('Old phone')
  })

  it('reports a pairing that cannot start', async () => {
    serve({ items: [] })
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(403, 'session_required', 'this action needs a signed-in session'))
    await buttonByText(w, 'Add phone').trigger('click')
    await flushPromises()
    expect(pushToast).toHaveBeenCalledWith({ kind: 'error', message: 'Could not start pairing: This action needs a signed-in browser session.' })
    expect(w.find('[role="dialog"]').exists()).toBe(false)
  })

  it('drops a new code that arrives after the dialog was closed', async () => {
    const KEY2 = 'c2Vjb25kc2VjcmV0a2V5MDA'
    serve({ items: [] })
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    await buttonByText(w, 'Add phone').trigger('click')
    await flushPromises()
    vi.advanceTimersByTime(300_000)
    await flushPromises()
    let answer: (v: PairStart) => void = () => {}
    vi.mocked(apiFetch).mockImplementationOnce(() => new Promise((resolve) => (answer = resolve as (v: PairStart) => void)))
    await buttonByText(w, 'New code').trigger('click') // the start request is pending
    await buttonByText(w, 'Close').trigger('click')
    answer({ ...pairStart(), qr: `ovp://pair?u=http%3A%2F%2Fhub.test&c=87654321&k=${KEY2}`, code: '87654321' })
    await flushPromises()
    expect(w.find('[role="dialog"]').exists()).toBe(false)
    expect((w.vm as unknown as State).pairing).toBeNull()
    expect(w.html()).not.toContain(KEY2)
    expect(w.text()).not.toContain('8765 4321')
    const before = gets()
    vi.advanceTimersByTime(9000)
    await flushPromises()
    expect(gets()).toBe(before) // no timers were started
    expect(w.find('[role="dialog"]').exists()).toBe(false)
  })

  it('refreshes the list once when the code expires', async () => {
    const list = { items: [] as MobileDevice[] }
    serve(list)
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    await buttonByText(w, 'Add phone').trigger('click')
    await flushPromises()
    vi.advanceTimersByTime(299_000)
    await flushPromises()
    list.items = [phone(3, 'Late phone', { created_at: T0 + 299_500 })]
    vi.advanceTimersByTime(1000)
    await flushPromises()
    // A poll due at the same moment is dropped (its pairing ended), so the
    // phone can only come from the refresh on expiry.
    expect(w.text()).toContain('This code has expired.')
    expect(w.text()).toContain('Late phone')
  })

  it('moves focus to Close after a new code replaces the expired one', async () => {
    serve({ items: [] })
    const w = mount(MobileDevicesCard, { ...mountOptions(), attachTo: document.body })
    await flushPromises()
    await buttonByText(w, 'Add phone').trigger('click')
    await flushPromises()
    vi.advanceTimersByTime(300_000)
    await flushPromises()
    const renew = buttonByText(w, 'New code')
    ;(renew.element as HTMLButtonElement).focus()
    await renew.trigger('click')
    await flushPromises()
    await nextTick()
    expect((document.activeElement as HTMLElement | null)?.textContent?.trim()).toBe('Close')
    w.unmount()
  })
})
