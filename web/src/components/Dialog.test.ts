import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'
import { confirmAction, confirmState, settleConfirm } from '@/composables/useConfirm'
import { mountOptions } from '@/test/mount'
import Dialog from './Dialog.vue'
import OneTimeSecretDialog from './OneTimeSecretDialog.vue'

afterEach(() => {
  document.body.innerHTML = ''
})

const Host = defineComponent({
  setup() {
    const open = ref(false)
    return () =>
      h('div', [
        h('button', { id: 'trigger', onClick: () => (open.value = true) }, 'open'),
        h(
          Dialog,
          { open: open.value, title: 'Edit', 'onUpdate:open': (v: boolean) => (open.value = v) },
          {
            default: () => [h('input', { id: 'first' }), h('input', { id: 'second' })],
            footer: () => h('button', { id: 'last' }, 'Save'),
          },
        ),
      ])
  },
})

describe('Dialog', () => {
  it('traps focus, closes on Escape and restores focus', async () => {
    const w = mount(Host, { ...mountOptions(), attachTo: document.body })
    const trigger = w.find('#trigger')
    ;(trigger.element as HTMLElement).focus()
    await trigger.trigger('click')
    await nextTick()
    await nextTick()
    const dialog = w.find('[role="dialog"]')
    expect(dialog.attributes('aria-modal')).toBe('true')
    expect(document.getElementById(dialog.attributes('aria-labelledby')!)!.textContent).toBe('Edit')
    expect(document.activeElement?.id).toBe('first')

    ;(document.getElementById('last') as HTMLElement).focus()
    await dialog.trigger('keydown', { key: 'Tab' })
    expect(document.activeElement?.id).toBe(dialog.find('button').attributes('id') ?? '')
    await dialog.trigger('keydown', { key: 'Tab', shiftKey: true })
    expect(document.activeElement?.id).toBe('last')

    await dialog.trigger('keydown', { key: 'Escape' })
    await nextTick()
    expect(w.find('[role="dialog"]').exists()).toBe(false)
    expect(document.activeElement?.id).toBe('trigger')
    w.unmount()
  })
})

describe('confirmAction', () => {
  it('resolves with the user choice and cancels a pending request', async () => {
    const first = confirmAction({ title: 'Delete', message: 'Sure?' })
    const second = confirmAction({ title: 'Delete', message: 'Really?', danger: true })
    await expect(first).resolves.toBe(false)
    expect(confirmState.current?.message).toBe('Really?')
    settleConfirm(true)
    await expect(second).resolves.toBe(true)
    expect(confirmState.current).toBeNull()
  })
})

describe('OneTimeSecretDialog', () => {
  it('shows the secret and both install commands once', async () => {
    const w = mount(OneTimeSecretDialog, {
      ...mountOptions(),
      props: { open: true, title: 'Device added', secret: 'ovp_dev_abc', secretLabel: 'Device token', install: { sh: 'curl sh', ps1: 'iwr ps1' } },
      attachTo: document.body,
    })
    await flushPromises()
    const values = w.findAll('input, textarea').map((e) => (e.element as HTMLInputElement).value)
    expect(values).toEqual(['ovp_dev_abc', 'curl sh', 'iwr ps1'])
    expect(w.text()).toContain('shown only once')
    w.unmount()
  })
})
