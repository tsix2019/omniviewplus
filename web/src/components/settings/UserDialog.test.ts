import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { mountOptions } from '@/test/mount'
import UserDialog from './UserDialog.vue'

describe('UserDialog', () => {
  it('drops the typed password when it closes', async () => {
    const w = mount(UserDialog, { ...mountOptions(), props: { open: true, user: null } })
    await flushPromises()
    await w.get('input[type="password"]').setValue('initial-password-123')
    const vm = w.vm as unknown as { form: { password: string } }
    expect(vm.form.password).toBe('initial-password-123')
    await w.setProps({ open: false })
    await flushPromises()
    expect(vm.form.password).toBe('')
  })
})
