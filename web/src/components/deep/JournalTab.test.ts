import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter, type Router } from 'vue-router'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/models/journalStream', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/models/journalStream')>()),
  openJournalStream: vi.fn(),
}))
vi.mock('@/utils/download', () => ({ downloadText: vi.fn() }))
vi.mock('@/utils/navigation', () => ({ hardNavigate: vi.fn() }))

import { apiFetch } from '@/api/client'
import type { Role } from '@/api/types'
import { HIDDEN_GRACE_MS } from '@/api/sse'
import type { Device } from '@/models/capabilities'
import { CONNECTION_LOST, openJournalStream, type JournalStreamHandlers } from '@/models/journalStream'
import { mountOptions } from '@/test/mount'
import { signInAs } from '@/test/session'
import { downloadText } from '@/utils/download'
import { hardNavigate } from '@/utils/navigation'
import JournalTab from './JournalTab.vue'
import { DEEP_TAB_COMPONENTS } from './tabs'

const blank = { render: () => null }
function routerAt(): Router {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'overview', component: blank },
      { path: '/login', name: 'login', component: blank, meta: { public: true } },
    ],
  })
}

function device(part: Partial<Device> = {}): Device {
  return {
    id: 7,
    name: 'nas 1',
    os: 'linux',
    install_type: 'binary',
    capabilities: ['logs.journal'],
    unsupported: [],
    agent_version: '0.7.0',
    ...part,
  } as Device
}

function mountTab(d: Device = device(), role: Role = 'operator') {
  const options = mountOptions()
  options.global.plugins.push(routerAt())
  signInAs(role)
  return mount(JournalTab, { props: { device: d, latest: [] }, ...options })
}

// Mounted tabs listen on document: unmount each one after its test.
enableAutoUnmount(afterEach)

const stop = vi.fn()

function lastCall(): [string, JournalStreamHandlers] {
  const calls = vi.mocked(openJournalStream).mock.calls
  return calls[calls.length - 1] as unknown as [string, JournalStreamHandlers]
}

// New entries are drawn at most every 150 ms; FRAME is a little more.
const FRAME = 200
async function settle(w: { vm: { $nextTick(): Promise<void> } }): Promise<void> {
  vi.advanceTimersByTime(FRAME)
  await w.vm.$nextTick()
}

let hidden = false
function setHidden(value: boolean): void {
  hidden = value
  document.dispatchEvent(new Event('visibilitychange'))
}

describe('JournalTab', () => {
  beforeEach(() => {
    stop.mockClear()
    vi.mocked(openJournalStream).mockReset()
    vi.mocked(openJournalStream).mockReturnValue(stop)
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockRejectedValue(new Error('not mocked'))
    vi.mocked(downloadText).mockReset()
    hidden = false
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden })
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('is a tab of the deep section and always listed', () => {
    expect(DEEP_TAB_COMPONENTS.find((entry) => entry.key === 'journal')).toEqual({ key: 'journal', component: JournalTab })
  })

  it('explains how to enable system logs when the agent does not offer them', () => {
    const w = mountTab(device({ capabilities: ['snapshot.services'] }))
    const hint = w.find('[data-kind="unsupported"]')
    expect(hint.text()).toContain('OVP_SYSTEM_LOGS=true')
    expect(hint.text()).toContain('re-run the install script with --enable-journal')
    expect(hint.text()).toContain('systemd-journal')
    expect(hint.text()).toContain('0.7 or later')
    expect(openJournalStream).not.toHaveBeenCalled()
  })

  it('does not name the install script for a package or a container install', () => {
    const pkg = mountTab(device({ capabilities: [], install_type: 'package' }))
    expect(pkg.text()).toContain('OVP_SYSTEM_LOGS=true')
    expect(pkg.text()).not.toContain('re-run the install script')
    const docker = mountTab(device({ capabilities: [], install_type: 'docker' }))
    expect(docker.text()).toContain('runs in a container')
    expect(openJournalStream).not.toHaveBeenCalled()
  })

  it('tells a viewer that the operator role is needed', () => {
    const w = mountTab(device(), 'viewer')
    expect(w.find('[data-kind="forbidden"]').text()).toContain('operator role')
    expect(openJournalStream).not.toHaveBeenCalled()
  })

  it('says that only Linux has a journal', () => {
    const w = mountTab(device({ os: 'windows' }))
    expect(w.text()).toContain('Linux devices that use systemd')
    expect(openJournalStream).not.toHaveBeenCalled()
  })

  it('streams entries with time, level, unit and text, and colours errors and warnings', async () => {
    const w = mountTab()
    expect(openJournalStream).toHaveBeenCalledTimes(1)
    const [url, h] = lastCall()
    expect(url).toBe('/api/v1/devices/7/logs/journal?tail=100&follow=true')
    expect(w.text()).toContain('Connecting…')
    h.onOpen()
    const ts = new Date(2026, 11, 16, 9, 5, 7).getTime()
    h.onEntry({ ts, unit: 'nginx.service', priority: 'err', text: 'boom\n  at x' })
    h.onEntry({ ts, unit: 'cron.service', priority: 'warning', text: 'hmm' })
    h.onEntry({ ts, unit: '', priority: 'info', text: '<b>fine</b>' })
    await settle(w)
    const lines = w.findAll('[data-journal-line]')
    expect(lines).toHaveLength(3)
    expect(lines[0]!.classes()).toContain('journal__line--crit')
    expect(lines[1]!.classes()).toContain('journal__line--warn')
    expect(lines[2]!.classes()).not.toContain('journal__line--crit')
    expect(lines[0]!.text()).toContain('12-16 09:05:07')
    expect(lines[0]!.text()).toContain('nginx.service')
    expect(lines[0]!.find('.journal__text').text()).toBe('boom\n  at x')
    // Entry text is only ever interpolated as text.
    expect(lines[2]!.find('b').exists()).toBe(false)
    expect(w.text()).toContain('Live')
    expect(w.text()).toContain('Showing 3 of 3 entries')
  })

  it('announces only stream state changes, not the entries', async () => {
    const w = mountTab()
    const h = lastCall()[1]
    h.onOpen()
    h.onEntry({ ts: 1, unit: 'a', priority: 'info', text: 'x' })
    await settle(w)
    const body = w.find('[data-journal-body]')
    expect(body.attributes('role')).toBe('region')
    expect(body.attributes('aria-live')).toBe('off')
    expect(body.attributes('tabindex')).toBe('0')
    expect(body.attributes('aria-label')).toBe('System log entries')
    const live = w.findAll('[role="status"], [role="log"], [role="alert"], [aria-live="polite"], [aria-live="assertive"]')
    expect(live.map((e) => e.text())).toEqual(['Live'])
  })

  it('filters and pauses only the view, and downloads the whole buffer', async () => {
    const w = mountTab()
    const h = lastCall()[1]
    h.onEntry({ ts: 0, unit: 'nginx.service', priority: 'err', text: 'boom' })
    h.onEntry({ ts: 1, unit: 'cron.service', priority: 'info', text: 'fine' })
    await settle(w)

    await w.find('[data-journal-filter]').setValue('NGINX')
    expect(w.findAll('[data-journal-line]')).toHaveLength(1)
    expect(w.text()).toContain('Showing 1 of 2 entries')
    await w.find('[data-journal-filter]').setValue('')

    await w.find('[data-action="pause"]').trigger('click')
    expect(w.find('[data-action="pause"]').attributes('aria-pressed')).toBe('true')
    h.onEntry({ ts: 2, unit: 'cron.service', priority: 'info', text: 'later' })
    await settle(w)
    expect(w.findAll('[data-journal-line]')).toHaveLength(2)
    expect(w.text()).toContain('Paused')
    expect(w.text()).toContain('Showing 2 of 3 entries')

    await w.find('[data-journal-filter]').setValue('boom')
    await w.find('[data-action="download"]').trigger('click')
    expect(downloadText).toHaveBeenCalledTimes(1)
    const [name, text] = vi.mocked(downloadText).mock.calls[0]!
    expect(name).toMatch(/^nas_1-journal-.+\.log$/)
    expect(text).toBe(
      '1970-01-01T00:00:00.000Z\terr\tnginx.service\tboom\n' +
        '1970-01-01T00:00:00.001Z\tinfo\tcron.service\tfine\n' +
        '1970-01-01T00:00:00.002Z\tinfo\tcron.service\tlater\n',
    )

    await w.find('[data-journal-filter]').setValue('')
    await w.find('[data-action="pause"]').trigger('click')
    expect(w.findAll('[data-journal-line]')).toHaveLength(3)
  })

  it('reopens the stream when the level or the number of entries changes, and stops it on unmount', async () => {
    const w = mountTab()
    lastCall()[1].onEntry({ ts: 1, unit: 'a', priority: 'info', text: 'x' })
    await settle(w)
    await w.find('[data-journal-priority]').setValue('warning')
    expect(stop).toHaveBeenCalledTimes(1)
    expect(lastCall()[0]).toBe('/api/v1/devices/7/logs/journal?priority=warning&tail=100&follow=true')
    // The new stream sends its own tail: the old entries are not kept.
    expect(w.findAll('[data-journal-line]')).toHaveLength(0)
    await w.find('[data-journal-tail]').setValue('500')
    expect(lastCall()[0]).toBe('/api/v1/devices/7/logs/journal?priority=warning&tail=500&follow=true')
    expect(openJournalStream).toHaveBeenCalledTimes(3)
    w.unmount()
    expect(stop).toHaveBeenCalledTimes(3)
  })

  it('keeps the stream when the device is refreshed, and reopens it for another device', async () => {
    const w = mountTab()
    await w.setProps({ device: device({ name: 'renamed', last_seen: 5 } as Partial<Device>) })
    expect(openJournalStream).toHaveBeenCalledTimes(1)
    await w.setProps({ device: device({ id: 8 }) })
    expect(openJournalStream).toHaveBeenCalledTimes(2)
    expect(lastCall()[0]).toBe('/api/v1/devices/8/logs/journal?tail=100&follow=true')
    await w.setProps({ device: device({ id: 8, capabilities: [] }) })
    expect(stop).toHaveBeenCalledTimes(2)
    expect(w.find('[data-kind="unsupported"]').exists()).toBe(true)
  })

  it('applies a unit on change, and refuses an invalid one without touching the stream', async () => {
    const w = mountTab()
    const input = w.find('[data-journal-unit]')
    await input.setValue('-f')
    await input.trigger('change')
    expect(openJournalStream).toHaveBeenCalledTimes(1)
    expect(stop).not.toHaveBeenCalled()
    expect(input.attributes('aria-invalid')).toBe('true')
    const error = w.find(`#${input.attributes('aria-describedby')}`)
    expect(error.text()).toBe('Not a valid systemd unit name. The stream keeps the previous unit.')

    await input.setValue('user@1000.service')
    await input.trigger('change')
    expect(openJournalStream).toHaveBeenCalledTimes(2)
    expect(lastCall()[0]).toBe('/api/v1/devices/7/logs/journal?unit=user%401000.service&tail=100&follow=true')
    expect(input.attributes('aria-invalid')).toBe('false')

    // Clearing the field goes back to all units.
    await input.setValue('  ')
    await input.trigger('change')
    expect(lastCall()[0]).toBe('/api/v1/devices/7/logs/journal?tail=100&follow=true')
  })

  it('suggests the failed units of the device before the common ones', async () => {
    vi.mocked(apiFetch).mockResolvedValue({
      kind: 'services',
      updated_at: 1,
      data: { failed_units: [{ unit: 'backup.service', description: 'Backup' }], pkg_manager: 'apt', pkg_updates: 0 },
    })
    const w = mountTab(device({ capabilities: ['logs.journal', 'snapshot.services'] }))
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/devices/7/snapshots/services')
    const options = w.findAll('datalist option').map((o) => o.attributes('value'))
    expect(options[0]).toBe('backup.service')
    expect(options).toContain('ssh.service')
    expect(w.find('[data-journal-unit]').attributes('list')).toBe(w.find('datalist').attributes('id'))
  })

  it('translates the documented end reasons and shows others as sent', async () => {
    const w = mountTab()
    const status = () => w.find('[role="status"]').text()
    lastCall()[1].onEnd('system logs are disabled')
    await settle(w)
    expect(status()).toBe(
      'The stream ended: system logs are turned off on the agent. Set OVP_SYSTEM_LOGS=true in the agent configuration and restart the agent.',
    )

    await w.find('[data-action="reconnect"]').trigger('click')
    lastCall()[1].onEnd('system logs are not available in this build (needs the full Linux agent)')
    await settle(w)
    expect(status()).toContain('need the full Linux agent')

    await w.find('[data-action="reconnect"]').trigger('click')
    // The agent's explanation is shown as sent: it names the remedy for its install type.
    lastCall()[1].onEnd(
      'system logs are unavailable: the agent user may not read the system journal (it needs the systemd-journal group): for the service, re-run the install script with --enable-journal',
    )
    await settle(w)
    expect(status()).toBe(
      'The stream ended: the agent cannot read the journal: the agent user may not read the system journal (it needs the systemd-journal group): for the service, re-run the install script with --enable-journal',
    )

    await w.find('[data-action="reconnect"]').trigger('click')
    lastCall()[1].onEnd('journalctl: exit status 1')
    await settle(w)
    expect(status()).toBe("The stream ended: journalctl failed on the agent (exit status 1). The agent's own log on that host may say why.")

    await w.find('[data-action="reconnect"]').trigger('click')
    lastCall()[1].onEnd('time limit reached')
    await settle(w)
    expect(status()).toBe('The stream ended: the 30-minute limit was reached.')

    await w.find('[data-action="reconnect"]').trigger('click')
    lastCall()[1].onEnd('journalctl: signal: \u202ekilled')
    await settle(w)
    expect(status()).toBe('The stream ended: journalctl: signal: killed')

    await w.find('[data-action="reconnect"]').trigger('click')
    lastCall()[1].onEnd('')
    await settle(w)
    expect(status()).toBe('The stream ended.')

    await w.find('[data-action="reconnect"]').trigger('click')
    lastCall()[1].onEnd(CONNECTION_LOST)
    await settle(w)
    expect(status()).toBe('The connection was lost.')
    expect(openJournalStream).toHaveBeenCalledTimes(8)
  })

  it('explains a refused stream and offers to reconnect', async () => {
    const w = mountTab()
    const status = () => w.find('[role="status"]').text()
    lastCall()[1].onFail('capability_missing', 409)
    await settle(w)
    expect(status()).toContain('OVP_SYSTEM_LOGS=true')
    expect(status()).toContain('--enable-journal')

    await w.find('[data-action="reconnect"]').trigger('click')
    expect(openJournalStream).toHaveBeenCalledTimes(2)
    lastCall()[1].onFail('read_only_token', 403)
    await settle(w)
    expect(status()).toBe('Read-only API tokens cannot view system logs.')

    await w.find('[data-action="reconnect"]').trigger('click')
    lastCall()[1].onFail('agent_offline', 409)
    await settle(w)
    expect(status()).toBe('The agent is offline.')

    await w.find('[data-action="reconnect"]').trigger('click')
    lastCall()[1].onFail('teapot', 418)
    await settle(w)
    expect(status()).toBe('Could not open the log stream (teapot).')
  })

  it('reloads the login page when the session has ended', async () => {
    mountTab()
    lastCall()[1].onFail('unauthorized', 401)
    await flushPromises()
    expect(hardNavigate).toHaveBeenCalled()
  })

  it('closes the stream while the page is hidden and reopens it when shown', async () => {
    const w = mountTab()
    lastCall()[1].onOpen()
    setHidden(true)
    vi.advanceTimersByTime(HIDDEN_GRACE_MS)
    await w.vm.$nextTick()
    expect(stop).toHaveBeenCalledTimes(1)
    expect(w.find('[role="status"]').text()).toContain('closed while the tab was hidden')
    setHidden(false)
    expect(openJournalStream).toHaveBeenCalledTimes(2)
  })

  it('waits for Reconnect when it was paused while hidden', async () => {
    const w = mountTab()
    lastCall()[1].onOpen()
    await w.find('[data-action="pause"]').trigger('click')
    setHidden(true)
    vi.advanceTimersByTime(HIDDEN_GRACE_MS)
    setHidden(false)
    await w.vm.$nextTick()
    expect(openJournalStream).toHaveBeenCalledTimes(1)
    expect(w.find('[role="status"]').text()).toContain('Reconnect to continue')
    await w.find('[data-action="reconnect"]').trigger('click')
    expect(openJournalStream).toHaveBeenCalledTimes(2)
  })
})
