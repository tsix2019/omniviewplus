import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { mountOptions } from '@/test/mount'
import EscalationFields from './EscalationFields.vue'

const channels = [{ id: 1, name: 'ops-feishu' }, { id: 2, name: 'oncall-gotify' }]

function mountFields(afterSec: number, channelIds: number[]) {
  return mount(EscalationFields, {
    props: { afterSec, channelIds, channels, 'onUpdate:afterSec': () => {}, 'onUpdate:channelIds': () => {} },
    ...mountOptions(),
  })
}

describe('EscalationFields', () => {
  it('turns escalation on with a default delay and off again', async () => {
    const w = mountFields(0, [])
    expect(w.find('[data-field="escalate-delay"]').exists()).toBe(false)
    await w.find('[data-field="escalate"]').setValue(true)
    expect(w.emitted('update:afterSec')?.at(-1)).toEqual([1800])
    await w.setProps({ afterSec: 1800 })
    await w.find('[data-field="escalate"]').setValue(false)
    expect(w.emitted('update:afterSec')?.at(-1)).toEqual([0])
    expect(w.emitted('update:channelIds')?.at(-1)).toEqual([[]])
  })

  it('edits the delay in minutes and the channel list', async () => {
    const w = mountFields(1800, [])
    expect((w.find('[data-field="escalate-delay"]').element as HTMLInputElement).value).toBe('30')
    await w.find('[data-field="escalate-delay"]').setValue('45')
    expect(w.emitted('update:afterSec')?.at(-1)).toEqual([2700])
    await w.find('[data-channel="2"]').setValue(true)
    expect(w.emitted('update:channelIds')?.at(-1)).toEqual([[2]])
    expect(w.text()).toContain('oncall-gotify')
  })

  it('stays open while the delay is retyped and flags values outside 1-10080 minutes', async () => {
    const w = mountFields(1800, [])
    const delay = w.find('[data-field="escalate-delay"]')
    await delay.setValue('')
    // Never 0, which would turn escalation off under the user's hands.
    expect(w.emitted('update:afterSec')?.at(-1)).toEqual([60])
    expect(w.emitted('update:invalid')?.at(-1)).toEqual([true])
    expect(w.find('[data-field="escalate-delay"]').exists()).toBe(true)
    expect((w.find('[data-field="escalate-delay"]').element as HTMLInputElement).value).toBe('')
    expect(w.find('[role="alert"]').text()).toContain('between 1 and 10080')
    await delay.setValue('20000')
    expect(w.emitted('update:afterSec')?.at(-1)).toEqual([604800])
    expect(w.emitted('update:invalid')?.at(-1)).toEqual([true])
    await delay.setValue('10080')
    expect(w.emitted('update:afterSec')?.at(-1)).toEqual([604800])
    expect(w.emitted('update:invalid')?.at(-1)).toEqual([false])
    expect(w.find('[role="alert"]').exists()).toBe(false)
  })

  it('clears the error when escalation is turned off', async () => {
    const w = mountFields(1800, [1])
    await w.find('[data-field="escalate-delay"]').setValue('0')
    expect(w.emitted('update:invalid')?.at(-1)).toEqual([true])
    await w.find('[data-field="escalate"]').setValue(false)
    expect(w.emitted('update:invalid')?.at(-1)).toEqual([false])
  })

  it('explains where an escalation goes without a channel', () => {
    const w = mountFields(1800, [])
    expect(w.text()).toContain('every enabled channel')
  })
})
