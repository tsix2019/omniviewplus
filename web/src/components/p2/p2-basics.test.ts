import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { mountOptions } from '@/test/mount'
import HintBox from './HintBox.vue'
import KeyValueRows, { type KV } from './KeyValueRows.vue'

describe('HintBox', () => {
  it('shows the default text of its kind, or the given message', () => {
    expect(mount(HintBox, { ...mountOptions(), props: { kind: 'needs_upgrade' } }).text()).toContain('newer agent')
    const w = mount(HintBox, { ...mountOptions(), props: { kind: 'error', message: 'Boom' } })
    expect(w.text()).toBe('Boom')
    expect(w.attributes('data-kind')).toBe('error')
    expect(w.attributes('role')).toBe('status')
  })
})

describe('KeyValueRows', () => {
  it('adds, edits and removes rows through v-model', async () => {
    const w = mount(KeyValueRows, {
      ...mountOptions(),
      props: {
        modelValue: [{ k: 'a', v: '1' }],
        keyLabel: 'Key',
        valueLabel: 'Value',
        addLabel: 'Add header',
        'onUpdate:modelValue': (v: KV[]) => w.setProps({ modelValue: v }),
      },
    })
    // Each remove button names its row for screen readers.
    expect(w.findAll('button').find((b) => b.text() === 'Remove')!.attributes('aria-label')).toBe('Remove a')
    await w.findAll('input')[1]!.setValue('2')
    expect(w.props('modelValue')).toEqual([{ k: 'a', v: '2' }])
    await w.findAll('button').find((b) => b.text() === 'Add header')!.trigger('click')
    expect(w.props('modelValue')).toEqual([{ k: 'a', v: '2' }, { k: '', v: '' }])
    // A row without a key yet falls back to the plain label.
    expect(w.findAll('button').filter((b) => b.text() === 'Remove')[1]!.attributes('aria-label')).toBe('Remove')
    await w.findAll('button').find((b) => b.text() === 'Remove')!.trigger('click')
    expect(w.props('modelValue')).toEqual([{ k: '', v: '' }])
  })
})
