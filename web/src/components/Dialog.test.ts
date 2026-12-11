import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'
import { confirmAction, confirmState, settleConfirm } from '@/composables/useConfirm'
import { mountOptions } from '@/test/mount'
import ConfirmHost from './ConfirmHost.vue'
import Dialog from './Dialog.vue'
import OneTimeSecretDialog from './OneTimeSecretDialog.vue'

afterEach(() => {
  document.querySelectorAll('.toasts').forEach((el) => el.remove())
  document.body.innerHTML = ''
  document.body.style.overflow = ''
  settleConfirm(false)
})

function key(k: string, shiftKey = false): void {
  document.dispatchEvent(new KeyboardEvent('keydown', { key: k, shiftKey, bubbles: true, cancelable: true }))
}

async function settle(): Promise<void> {
  await flushPromises()
  await nextTick()
}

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

describe('Dialog scroll lock', () => {
  it('locks while open and restores the previous value', async () => {
    document.body.style.overflow = 'scroll'
    const open = ref(false)
    const w = mount(
      defineComponent({ setup: () => () => h(Dialog, { open: open.value, title: 'A' }, { default: () => h('input') }) }),
      { ...mountOptions(), attachTo: document.body },
    )
    expect(document.body.style.overflow).toBe('scroll')
    open.value = true
    await settle()
    expect(document.body.style.overflow).toBe('hidden')
    open.value = false
    await settle()
    expect(document.body.style.overflow).toBe('scroll')
    w.unmount()
  })

  it('keeps the lock until the last of two stacked dialogs closes', async () => {
    const a = ref(true)
    const b = ref(true)
    const w = mount(
      defineComponent({
        setup: () => () =>
          h('div', [
            h(Dialog, { open: a.value, title: 'A' }, { default: () => h('input', { id: 'a1' }) }),
            h(Dialog, { open: b.value, title: 'B' }, { default: () => h('input', { id: 'b1' }) }),
          ]),
      }),
      { ...mountOptions(), attachTo: document.body },
    )
    await settle()
    expect(document.body.style.overflow).toBe('hidden')
    a.value = false
    await settle()
    expect(document.body.style.overflow).toBe('hidden')
    b.value = false
    await settle()
    expect(document.body.style.overflow).toBe('')
    w.unmount()
  })

  it('unlocks when unmounted while open', async () => {
    const w = mount(Dialog, { ...mountOptions(), props: { open: true, title: 'A' }, attachTo: document.body })
    await settle()
    expect(document.body.style.overflow).toBe('hidden')
    w.unmount()
    expect(document.body.style.overflow).toBe('')
  })
})

describe('Dialog focus trap', () => {
  it('wraps Shift+Tab from the focused panel to the last element', async () => {
    const w = mount(Host, { ...mountOptions(), attachTo: document.body })
    await w.find('#trigger').trigger('click')
    await settle()
    ;(w.find('[role="dialog"]').element as HTMLElement).focus()
    key('Tab', true)
    expect(document.activeElement?.id).toBe('last')
    ;(w.find('[role="dialog"]').element as HTMLElement).focus()
    key('Tab')
    expect(document.activeElement?.id).not.toBe('last')
    expect(w.find('[role="dialog"]').element.contains(document.activeElement)).toBe(true)
    w.unmount()
  })

  it('pulls focus back when it lands on body or outside', async () => {
    const outside = document.createElement('button')
    outside.id = 'outside'
    document.body.appendChild(outside)
    const w = mount(Host, { ...mountOptions(), attachTo: document.body })
    await w.find('#trigger').trigger('click')
    await settle()
    const dialog = w.find('[role="dialog"]').element
    ;(document.activeElement as HTMLElement).blur()
    expect(document.activeElement).toBe(document.body)
    key('Tab')
    expect(dialog.contains(document.activeElement)).toBe(true)
    outside.focus()
    expect(dialog.contains(document.activeElement)).toBe(true)
    w.unmount()
  })

  it('lets only the top-most dialog handle Escape', async () => {
    const a = ref(true)
    const b = ref(true)
    const w = mount(
      defineComponent({
        setup: () => () =>
          h('div', [
            h(Dialog, { open: a.value, title: 'A', 'onUpdate:open': (v: boolean) => (a.value = v) }, { default: () => h('input') }),
            h(Dialog, { open: b.value, title: 'B', 'onUpdate:open': (v: boolean) => (b.value = v) }, { default: () => h('input') }),
          ]),
      }),
      { ...mountOptions(), attachTo: document.body },
    )
    await settle()
    key('Escape')
    await settle()
    expect(b.value).toBe(false)
    expect(a.value).toBe(true)
    key('Escape')
    await settle()
    expect(a.value).toBe(false)
    w.unmount()
  })

  it('ignores Escape when not dismissible', async () => {
    const w = mount(Dialog, { ...mountOptions(), props: { open: true, title: 'A', dismissible: false }, attachTo: document.body })
    await settle()
    key('Escape')
    expect(w.emitted('update:open')).toBeUndefined()
    w.unmount()
  })
})

describe('ConfirmHost', () => {
  function buttons(): HTMLButtonElement[] {
    return Array.from(document.querySelectorAll<HTMLButtonElement>('.dialog__foot button'))
  }

  it('resolves true on confirm and false on cancel', async () => {
    const w = mount(ConfirmHost, { ...mountOptions(), attachTo: document.body })
    const p1 = confirmAction({ title: 'Delete', message: 'Sure?', confirmLabel: 'Yes' })
    await settle()
    expect(w.text()).toContain('Sure?')
    expect(buttons()[1]!.textContent).toBe('Yes')
    buttons()[1]!.click()
    await expect(p1).resolves.toBe(true)
    await settle()
    const p2 = confirmAction({ title: 'Delete', message: 'Sure?' })
    await settle()
    buttons()[0]!.click()
    await expect(p2).resolves.toBe(false)
    w.unmount()
  })

  it('resolves false on Escape', async () => {
    const w = mount(ConfirmHost, { ...mountOptions(), attachTo: document.body })
    const p = confirmAction({ title: 'Delete', message: 'Sure?' })
    await settle()
    key('Escape')
    await expect(p).resolves.toBe(false)
    w.unmount()
  })

  it('resolves the first request false when a second arrives', async () => {
    const w = mount(ConfirmHost, { ...mountOptions(), attachTo: document.body })
    const p1 = confirmAction({ title: 'A', message: 'one' })
    const p2 = confirmAction({ title: 'B', message: 'two' })
    await expect(p1).resolves.toBe(false)
    await settle()
    expect(w.text()).toContain('two')
    settleConfirm(true)
    await expect(p2).resolves.toBe(true)
    w.unmount()
  })

  it('settles a pending request false on unmount', async () => {
    const w = mount(ConfirmHost, { ...mountOptions(), attachTo: document.body })
    const p = confirmAction({ title: 'A', message: 'one' })
    await settle()
    w.unmount()
    await expect(p).resolves.toBe(false)
    expect(confirmState.current).toBeNull()
  })
})

describe('OneTimeSecretDialog dismissal', () => {
  it('ignores Escape and backdrop, closes only through Done', async () => {
    const w = mount(OneTimeSecretDialog, {
      ...mountOptions(),
      props: { open: true, title: 'Token', secret: 's', secretLabel: 'Secret' },
      attachTo: document.body,
    })
    await settle()
    key('Escape')
    await w.find('.dialog-backdrop').trigger('mousedown')
    expect(w.emitted('update:open')).toBeUndefined()
    expect(document.querySelector('.dialog__head button')).toBeNull()
    await w.find('.dialog__foot button').trigger('click')
    expect(w.emitted('update:open')).toEqual([[false]])
    w.unmount()
  })
})

describe('Dialog modal behaviour', () => {
  it('counts open dialogs for the inert shell, stacked and on unmount', async () => {
    const { openDialogCount } = await import('./modal')
    const a = ref(true)
    const b = ref(true)
    const w = mount(
      defineComponent({
        setup: () => () =>
          h('div', [
            h(Dialog, { open: a.value, title: 'A' }, { default: () => h('input') }),
            h(Dialog, { open: b.value, title: 'B' }, { default: () => h('input') }),
          ]),
      }),
      { ...mountOptions(), attachTo: document.body },
    )
    await settle()
    expect(openDialogCount.value).toBe(2)
    a.value = false
    await settle()
    expect(openDialogCount.value).toBe(1)
    w.unmount()
    expect(openDialogCount.value).toBe(0)
  })

  it('ignores a key another handler already used', async () => {
    const closed = vi.fn()
    const w = mount(Dialog, { ...mountOptions(), props: { open: true, title: 'A', 'onUpdate:open': closed }, attachTo: document.body })
    await settle()
    const ev = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    ev.preventDefault()
    document.dispatchEvent(ev)
    expect(closed).not.toHaveBeenCalled()
    key('Escape')
    expect(closed).toHaveBeenCalledWith(false)
    w.unmount()
  })

  it('does not pull focus back from a toast', async () => {
    const w = mount(Dialog, { ...mountOptions(), props: { open: true, title: 'A' }, slots: { default: () => h('input', { id: 'in' }) }, attachTo: document.body })
    await settle()
    document.body.insertAdjacentHTML('beforeend', '<div class="toasts"><button id="toast-x">x</button></div>')
    const btn = document.getElementById('toast-x') as HTMLElement
    btn.focus()
    expect(document.activeElement).toBe(btn)
    w.unmount()
  })

  it('restores focus after the inert shell is released when the dialog unmounts open', async () => {
    const { openDialogCount } = await import('./modal')
    const shown = ref(false)
    const w = mount(
      defineComponent({
        setup: () => () =>
          h('div', [
            h('div', { id: 'shell', inert: openDialogCount.value > 0 ? true : undefined }, [h('button', { id: 'opener' }, 'o')]),
            shown.value ? h(Dialog, { open: true, title: 'A' }, { default: () => h('input') }) : null,
          ]),
      }),
      { ...mountOptions(), attachTo: document.body },
    )
    const opener = document.getElementById('opener') as HTMLElement
    opener.focus()
    shown.value = true
    await settle()
    expect(document.getElementById('shell')!.hasAttribute('inert')).toBe(true)
    let inertAtFocus: boolean | null = null
    const real = opener.focus.bind(opener)
    opener.focus = () => {
      inertAtFocus = document.getElementById('shell')!.hasAttribute('inert')
      real()
    }
    shown.value = false
    await settle()
    expect(inertAtFocus).toBe(false)
    expect(document.activeElement).toBe(opener)
    w.unmount()
  })

  it('focuses Cancel first in the confirm dialog', async () => {
    const w = mount(ConfirmHost, { ...mountOptions(), attachTo: document.body })
    void confirmAction({ title: 'Delete', message: 'Sure?' })
    await settle()
    expect(document.activeElement?.textContent).toBe('Cancel')
    w.unmount()
  })
})
