import { flushPromises, mount, TeleportStub } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import type { Channel, Rule } from '@/api/types'
import { useSettingsStore } from '@/stores/settings'
import { mountOptions } from '@/test/mount'
import RuleDialog from './RuleDialog.vue'

const rule: Rule = {
  id: 9, name: 'cpu', scope_type: 'global', scope_value: '', kind: 'metric', metric: 'cpu.usage', label: '', op: '>', threshold: 90,
  recover_threshold: null, duration_sec: 300, direction_both: false, severity: 'warning', repeat_sec: 1800, channel_ids: [1], enabled: true, created_at: 1,
  escalate_after_sec: 900, escalate_channel_ids: [2],
}

const channels = [
  { id: 1, name: 'ops-feishu', type: 'feishu', enabled: true, min_severity: 'info', config: {}, created_at: 1 },
  { id: 2, name: 'oncall-gotify', type: 'gotify', enabled: true, min_severity: 'info', config: {}, created_at: 1 },
] as unknown as Channel[]

// The default teleport stub remounts the dialog's children on every render,
// which would drop EscalationFields' own state; TeleportStub keeps them.
function dialogOptions() {
  const { global } = mountOptions()
  const { teleport: _, ...stubs } = global.stubs
  return { global: { ...global, stubs: { ...stubs, Teleport: TeleportStub } } }
}

function mountDialog(r: Rule | null = rule) {
  const options = dialogOptions()
  useSettingsStore().channels = channels
  return mount(RuleDialog, { ...options, props: { open: true, rule: r } })
}

function sentBody(): Record<string, unknown> {
  const call = vi.mocked(apiFetch).mock.calls.find(([method]) => method === 'PUT' || method === 'POST')
  expect(call).toBeDefined()
  return call![2] as Record<string, unknown>
}

describe('RuleDialog escalation', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockImplementation(async (_method, _path, body) => ({ ...rule, ...(body as object) }))
  })

  it('shows the stored escalation', async () => {
    const w = mountDialog()
    await flushPromises()
    expect((w.find('[data-field="escalate"]').element as HTMLInputElement).checked).toBe(true)
    expect((w.find('[data-field="escalate-delay"]').element as HTMLInputElement).value).toBe('15')
    expect((w.find('[data-channel="2"]').element as HTMLInputElement).checked).toBe(true)
  })

  it('omits the escalation when the user did not touch it, so the hub keeps it', async () => {
    const w = mountDialog()
    await flushPromises()
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/rules/9', expect.anything())
    expect(sentBody()).not.toHaveProperty('escalate_after_sec')
    expect(sentBody()).not.toHaveProperty('escalate_channel_ids')
  })

  it('saves a rule whose delay was set in seconds through the API, keeping it', async () => {
    const w = mountDialog({ ...rule, escalate_after_sec: 90 })
    await flushPromises()
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/rules/9', expect.anything())
    expect(sentBody()).not.toHaveProperty('escalate_after_sec')
  })

  it('sends the escalation once the user edits it', async () => {
    const w = mountDialog()
    await flushPromises()
    await w.find('[data-field="escalate-delay"]').setValue('60')
    await w.find('[data-channel="1"]').setValue(true)
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(sentBody()).toMatchObject({ escalate_after_sec: 3600, escalate_channel_ids: [2, 1] })
  })

  it('sends 0 and no channels when the user turns escalation off', async () => {
    const w = mountDialog()
    await flushPromises()
    await w.find('[data-field="escalate"]').setValue(false)
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(sentBody()).toMatchObject({ escalate_after_sec: 0, escalate_channel_ids: [] })
  })

  it('does not save while the delay is out of range', async () => {
    const w = mountDialog()
    await flushPromises()
    await w.find('[data-field="escalate-delay"]').setValue('0')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).not.toHaveBeenCalled()
    expect(w.text()).toContain('between 1 and 10080')
  })

  it('does not save with more than 20 escalation channels', async () => {
    const many = Array.from({ length: 21 }, (_, i) => ({ ...channels[0], id: i + 1, name: `c${i + 1}` })) as Channel[]
    const options = dialogOptions()
    useSettingsStore().channels = many
    const w = mount(RuleDialog, { ...options, props: { open: true, rule: { ...rule, escalate_channel_ids: many.slice(0, 20).map((c) => c.id) } } })
    await flushPromises()
    await w.find('[data-channel="21"]').setValue(true)
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).not.toHaveBeenCalled()
    expect(w.text()).toContain('Choose at most 20 channels.')
  })

  it('creates a rule without escalation fields unless they were set', async () => {
    const w = mountDialog(null)
    await flushPromises()
    await w.find('input.input').setValue('new rule')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/rules', expect.anything())
    expect(sentBody()).not.toHaveProperty('escalate_after_sec')
  })
})

describe('RuleDialog anomaly rules', () => {
  // A rule made through the API, on a metric the form does not list.
  const anomaly: Rule = {
    ...rule, kind: 'anomaly', metric: 'gpu.temp', label: '0', op: '<', threshold: 2.5, duration_sec: 600, direction_both: true, escalate_after_sec: 0, escalate_channel_ids: [],
  }

  beforeEach(() => {
    vi.mocked(apiFetch).mockImplementation(async (_method, _path, body) => ({ ...rule, ...(body as object) }))
  })

  it('shows the stored fields and the explanation, and saves them unchanged', async () => {
    const w = mountDialog(anomaly)
    await flushPromises()
    expect(w.find('[data-test="anomaly-about"]').text()).toContain('past 4 weeks')
    expect(w.find('[data-test="anomaly-about"]').text()).toContain('at least 2 weeks of history')
    expect((w.find('[data-field="anomaly-sensitivity"]').element as HTMLInputElement).value).toBe('2.5')
    expect((w.find('[data-field="anomaly-duration"]').element as HTMLInputElement).value).toBe('10')
    expect((w.find('[data-field="anomaly-direction"]').element as HTMLSelectElement).value).toBe('both')
    // The API's metric is kept and shown under its own name, not blank.
    const metric = w.find('[data-field="metric"]').element as HTMLSelectElement
    expect(metric.value).toBe('gpu.temp')
    // The threshold-rule fields are not shown.
    expect(w.text()).not.toContain('Recovery threshold')
    expect(w.text()).not.toContain('For (seconds)')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/rules/9', expect.anything())
    expect(sentBody()).toMatchObject({
      kind: 'anomaly', metric: 'gpu.temp', label: '0', op: '<', threshold: 2.5, duration_sec: 600, direction_both: true, recover_threshold: null,
    })
  })

  it('creates an anomaly rule with the defaults', async () => {
    const w = mountDialog(null)
    await flushPromises()
    await w.find('input.input').setValue('cpu anomaly')
    const kind = w.findAll('select').find((s) => s.findAll('option').some((o) => o.attributes('value') === 'anomaly'))!
    await kind.setValue('anomaly')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/rules', expect.anything())
    expect(sentBody()).toMatchObject({
      kind: 'anomaly', metric: 'cpu.usage', label: '', op: '>', threshold: 3, duration_sec: 900, direction_both: false, recover_threshold: null,
    })
  })

  it('sends the direction and duration the user picked', async () => {
    const w = mountDialog({ ...anomaly, metric: 'net.rx_bps', direction_both: false, op: '>' })
    await flushPromises()
    await w.find('[data-field="anomaly-direction"]').setValue('low')
    await w.find('[data-field="anomaly-duration"]').setValue('30')
    await w.find('[data-field="anomaly-sensitivity"]').setValue('4')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(sentBody()).toMatchObject({ metric: 'net.rx_bps', op: '<', direction_both: false, duration_sec: 1800, threshold: 4 })
  })

  it('does not save while the sensitivity is out of range', async () => {
    const w = mountDialog(anomaly)
    await flushPromises()
    await w.find('[data-field="anomaly-sensitivity"]').setValue('0.5')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).not.toHaveBeenCalled()
    expect(w.text()).toContain('Sensitivity must be between 1 and 10.')
    await w.find('[data-field="anomaly-sensitivity"]').setValue('')
    expect((w.find('[data-field="anomaly-sensitivity"]').element as HTMLInputElement).value).toBe('')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).not.toHaveBeenCalled()
  })

  it('refuses a state metric for an anomaly rule', async () => {
    const w = mountDialog({ ...rule, metric: 'wan.up', threshold: 1 })
    await flushPromises()
    const kind = w.findAll('select').find((s) => s.findAll('option').some((o) => o.attributes('value') === 'anomaly'))!
    await kind.setValue('anomaly')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).not.toHaveBeenCalled()
    expect(w.text()).toContain('Anomaly detection cannot judge this metric')
  })
})

describe('RuleDialog container metrics', () => {
  it('prefills * in the empty label when a container metric is picked, and leaves a typed label alone', async () => {
    const w = mountDialog(null)
    await flushPromises()
    const metric = w.find('[data-field="metric"]')
    const label = () => w.find('input.mono').element as HTMLInputElement
    await metric.setValue('cpu.usage')
    expect(label().value).toBe('')
    await metric.setValue('container.crashed')
    expect(label().value).toBe('*')
    await w.find('input.mono').setValue('web')
    await metric.setValue('container.health')
    expect(label().value).toBe('web')
  })
})
