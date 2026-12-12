import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/api/sse', () => ({ openStream: vi.fn(() => vi.fn()) }))

import { apiFetch } from '@/api/client'
import type { Alert } from '@/api/types'
import { createAppI18n } from '@/i18n'
import { mountOptions } from '@/test/mount'
import { signInAs } from '@/test/session'
import AlertsView from './AlertsView.vue'

function alert(id: number, over: Partial<Alert> = {}): Alert {
  return {
    id, rule_id: 1, device_id: 2, device_name: 'nas', key: `k${id}`, kind: 'metric', severity: 'warning', title: `A${id}`, detail: '',
    value: 91, fired_at: id, resolved_at: null, last_notified_at: 0, acked_by: '', acked_at: null, facts: null, ...over,
  }
}

describe('AlertsView', () => {
  it('marks escalated firing alerts', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ items: [alert(1, { escalated_at: 5 }), alert(2)], next_cursor: null })
    const options = mountOptions()
    signInAs('viewer')
    const w = mount(AlertsView, options)
    await flushPromises()
    const rows = w.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    const escalated = rows.find((r) => r.text().includes('A1'))!
    const plain = rows.find((r) => r.text().includes('A2'))!
    expect(escalated.text()).toContain('Escalated')
    expect(plain.text()).not.toContain('Escalated')
    w.unmount()
  })

  it('phrases the detail from facts in the reader\'s language and falls back to the hub text', async () => {
    vi.mocked(apiFetch).mockResolvedValue({
      items: [
        alert(1, { kind: 'offline', value: null, detail: 'No report for 320s (threshold 90s)', facts: { threshold: 90, gap_sec: 320 } }),
        alert(2, { detail: 'cpu.usage = 95 (threshold > 90)', facts: null }),
      ],
      next_cursor: null,
    })
    // mountOptions installs English; this test needs its own zh-CN i18n (review A12-1).
    const options = mountOptions()
    options.global.plugins = [options.global.plugins[0]!, createAppI18n('zh-CN')]
    signInAs('viewer')
    const w = mount(AlertsView, options)
    await flushPromises()
    const details = w.findAll('.alert__detail').map((d) => d.text())
    expect(details).toContain('320 秒没有上报（阈值 90 秒）')
    expect(details).toContain('cpu.usage = 95 (threshold > 90)')
    expect(details).not.toContain('No report for 320s (threshold 90s)')
    w.unmount()
  })
})
