import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { h } from 'vue'
import { mountOptions } from '@/test/mount'
import CopyField from './CopyField.vue'
import FormField from './FormField.vue'
import GlassCard from './GlassCard.vue'
import MeterBar from './MeterBar.vue'
import SegmentedControl from './SegmentedControl.vue'
import StatTile from './StatTile.vue'
import StatusPill from './StatusPill.vue'
import { dismissToast, pushToast, toasts } from './toast'
import { severityTone, statusTone, usageTone } from './tone'

afterEach(() => {
  for (const t of [...toasts]) dismissToast(t.id)
  vi.useRealTimers()
})

describe('tones', () => {
  it('maps statuses, severities and usage', () => {
    expect(statusTone('online')).toBe('ok')
    expect(statusTone('offline')).toBe('crit')
    expect(statusTone('never')).toBe('muted')
    expect(severityTone('warning')).toBe('warn')
    expect(usageTone(95)).toBe('crit')
    expect(usageTone(85)).toBe('warn')
    expect(usageTone(null)).toBe('muted')
  })
})

describe('GlassCard', () => {
  it('labels the region with its title', () => {
    const w = mount(GlassCard, { ...mountOptions(), props: { title: 'Disks' }, slots: { default: 'body' } })
    const id = w.find('h2').attributes('id')
    expect(w.find('section').attributes('aria-labelledby')).toBe(id)
    expect(w.text()).toContain('body')
  })
})

describe('StatTile', () => {
  it('renders a toggle button with aria-pressed', async () => {
    const w = mount(StatTile, { ...mountOptions(), props: { label: 'Online', value: '3', toggle: true, pressed: true } })
    expect(w.find('button').attributes('aria-pressed')).toBe('true')
    await w.find('button').trigger('click')
    expect(w.emitted('click')).toHaveLength(1)
  })

  it('is a plain block without toggle', () => {
    const w = mount(StatTile, { ...mountOptions(), props: { label: 'CPU', value: '12%' } })
    expect(w.find('button').exists()).toBe(false)
    expect(w.text()).toContain('12%')
  })
})

describe('StatusPill and MeterBar', () => {
  it('shows text next to the colour', () => {
    const w = mount(StatusPill, { ...mountOptions(), props: { tone: 'ok' }, slots: { default: 'Online' } })
    expect(w.text()).toBe('Online')
    expect(w.classes()).toContain('pill--ok')
  })

  it('exposes a meter with the value', () => {
    const w = mount(MeterBar, { ...mountOptions(), props: { label: 'CPU', value: 91.2 } })
    const meter = w.find('[role="meter"]')
    expect(meter.attributes('aria-valuenow')).toBe('91.2')
    expect(meter.attributes('aria-valuetext')).toBe('91.2%')
    expect(w.find('.meter__fill--crit').exists()).toBe(true)
  })
})

describe('SegmentedControl', () => {
  it('emits on click and moves with arrow keys', async () => {
    const options = [
      { value: 'a', label: 'A' },
      { value: 'b', label: 'B' },
      { value: 'c', label: 'C' },
    ] as const
    const w = mount(SegmentedControl, { ...mountOptions(), props: { modelValue: 'a', options, label: 'Pick' }, attachTo: document.body })
    const radios = w.findAll('[role="radio"]')
    expect(radios[0]!.attributes('aria-checked')).toBe('true')
    await radios[2]!.trigger('click')
    await radios[0]!.trigger('keydown', { key: 'ArrowLeft' })
    expect(w.emitted('update:modelValue')).toEqual([['c'], ['c']])
    await radios[0]!.trigger('keydown', { key: 'ArrowRight' })
    expect(w.emitted('update:modelValue')!.at(-1)).toEqual(['b'])
    w.unmount()
  })
})

describe('FormField', () => {
  it('wires label, hint and error to the control', () => {
    const w = mount(FormField, {
      ...mountOptions(),
      props: { label: 'Name', hint: 'Shown in lists', error: 'Required' },
      slots: {
        default: (p: { id: string; describedby?: string; invalid: boolean }) =>
          h('input', { id: p.id, 'aria-describedby': p.describedby, 'aria-invalid': p.invalid }),
      },
    })
    const input = w.find('input')
    expect(w.find('label').attributes('for')).toBe(input.attributes('id'))
    expect(input.attributes('aria-describedby')!.split(' ')).toHaveLength(2)
    expect(input.attributes('aria-invalid')).toBe('true')
    expect(w.find('[role="alert"]').text()).toBe('Required')
  })
})

describe('CopyField', () => {
  it('copies with the clipboard API', async () => {
    const writeText = vi.fn(async () => {})
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText } })
    const w = mount(CopyField, { ...mountOptions(), props: { value: 'ovp_dev_x', label: 'Token' } })
    await w.find('button').trigger('click')
    await Promise.resolve()
    expect(writeText).toHaveBeenCalledWith('ovp_dev_x')
    expect(w.find('button').text()).toBe('Copied')
  })
})

describe('CopyField fallbacks', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('uses execCommand without the clipboard API, clears the selection and the timer', async () => {
    vi.useFakeTimers()
    vi.stubGlobal('navigator', { ...navigator, clipboard: undefined })
    const exec = vi.fn(() => true)
    ;(document as unknown as { execCommand: unknown }).execCommand = exec
    const clear = vi.spyOn(window.getSelection()!, 'removeAllRanges')
    const w = mount(CopyField, { ...mountOptions(), props: { value: 'x', label: 'Token' }, attachTo: document.body })
    await w.find('button').trigger('click')
    expect(exec).toHaveBeenCalledWith('copy')
    expect(clear).toHaveBeenCalled()
    expect(w.find('button').text()).toBe('Copied')
    vi.advanceTimersByTime(2000)
    await w.vm.$nextTick()
    expect(w.find('button').text()).toBe('Copy')
    w.unmount()
  })

  it('restarts the timer on repeated clicks and clears it on unmount', async () => {
    vi.useFakeTimers()
    const writeText = vi.fn(async () => {})
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText } })
    const w = mount(CopyField, { ...mountOptions(), props: { value: 'x', label: 'Token' } })
    await w.find('button').trigger('click')
    vi.advanceTimersByTime(1500)
    await w.find('button').trigger('click')
    vi.advanceTimersByTime(1500)
    await w.vm.$nextTick()
    expect(w.find('button').text()).toBe('Copied')
    vi.advanceTimersByTime(500)
    await w.vm.$nextTick()
    expect(w.find('button').text()).toBe('Copy')
    await w.find('button').trigger('click')
    w.unmount()
    expect(vi.getTimerCount()).toBe(0)
  })

  it('shows the failure toast when writeText rejects and the fallback fails', async () => {
    vi.useFakeTimers()
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: vi.fn(() => Promise.reject(new Error('denied'))) } })
    ;(document as unknown as { execCommand: unknown }).execCommand = vi.fn(() => false)
    const w = mount(CopyField, { ...mountOptions(), props: { value: 'x', label: 'Token' } })
    await w.find('button').trigger('click')
    await Promise.resolve()
    expect(toasts.map((t) => t.kind)).toEqual(['error'])
    expect(w.find('button').text()).toBe('Copy')
    w.unmount()
  })
})

describe('toast limits', () => {
  it('keeps at most five and drops the oldest', () => {
    vi.useFakeTimers()
    for (let i = 1; i <= 7; i++) pushToast({ kind: 'info', message: `m${i}` })
    expect(toasts.map((t) => t.message)).toEqual(['m3', 'm4', 'm5', 'm6', 'm7'])
  })

  it('clears the timer of a manually dismissed toast', () => {
    vi.useFakeTimers()
    const id = pushToast({ kind: 'info', message: 'x' })
    expect(vi.getTimerCount()).toBe(1)
    dismissToast(id)
    expect(vi.getTimerCount()).toBe(0)
  })
})

describe('toast', () => {
  it('queues and expires messages', () => {
    vi.useFakeTimers()
    pushToast({ kind: 'success', message: 'Saved' })
    pushToast({ kind: 'error', message: 'Failed' })
    expect(toasts.map((t) => t.message)).toEqual(['Saved', 'Failed'])
    vi.advanceTimersByTime(4000)
    expect(toasts.map((t) => t.message)).toEqual(['Failed'])
    vi.advanceTimersByTime(4000)
    expect(toasts).toHaveLength(0)
  })
})
