import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { mountOptions } from '@/test/mount'
import ChannelDialog from './ChannelDialog.vue'

describe('ChannelDialog', () => {
  it('drops typed secrets and error state when it closes', async () => {
    const w = mount(ChannelDialog, { ...mountOptions(), props: { open: true, channel: null } })
    await flushPromises()
    await w.get('input[type="password"]').setValue('super-secret-bot-token')
    const vm = w.vm as unknown as { config: Record<string, string>; error: string; busy: boolean }
    expect(JSON.stringify(vm.config)).toContain('super-secret-bot-token')
    await w.setProps({ open: false })
    await flushPromises()
    expect(JSON.stringify(vm.config)).not.toContain('super-secret-bot-token')
    expect(vm.error).toBe('')
    expect(vm.busy).toBe(false)
    expect(w.html()).not.toContain('super-secret-bot-token')
  })
})
