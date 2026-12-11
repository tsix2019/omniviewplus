import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import type { Device } from '@/api/types'
import { mountOptions } from '@/test/mount'
import LiveCards from './LiveCards.vue'

const device: Device = {
  id: 1, name: 'win', group: '', note: '', hostname: 'win', os: 'windows', arch: 'amd64', platform: 'windows', kernel: '10', agent_version: '0.1.0',
  install_type: 'binary', unsupported: ['load.1', 'load.5', 'load.15'], last_seen: 1, last_ip: '', created_at: 1, online: true, status: 'online', capabilities: [],
}

describe('LiveCards', () => {
  it('shows latest values and "Not supported" for unsupported metrics', () => {
    const w = mount(LiveCards, {
      ...mountOptions(),
      props: {
        device,
        latest: [
          { metric: 'cpu.usage', label: '', ts: 1, value: 12.34 },
          { metric: 'mem.usage', label: '', ts: 1, value: 50 },
          { metric: 'mem.used', label: '', ts: 1, value: 1024 ** 3 },
          { metric: 'mem.total', label: '', ts: 1, value: 2 * 1024 ** 3 },
          { metric: 'disk.usage', label: 'C:', ts: 1, value: 70 },
          { metric: 'disk.usage', label: 'D:', ts: 1, value: 91 },
        ],
      },
    })
    const tiles = Object.fromEntries(w.findAll('.tile').map((t) => [t.find('.tile__label').text(), t]))
    expect(tiles['CPU']!.find('.tile__value').text()).toBe('12.3%')
    expect(tiles['Memory']!.find('.tile__hint').text()).toBe('1.0 GiB / 2.0 GiB')
    expect(tiles['Load']!.find('.tile__value').text()).toBe('Not supported')
    expect(tiles['Disk']!.find('.tile__value').text()).toBe('91.0%')
    expect(tiles['Disk']!.find('.tile__hint').text()).toBe('D:')
  })
})
