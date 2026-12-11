import { describe, expect, it } from 'vitest'
import { parseHardware, parseNetInfo } from './inventory'

describe('inventory', () => {
  it('parses the hardware document of spec section 6.1', () => {
    const hw = parseHardware({
      host: { os: 'linux', platform: 'ubuntu', platform_version: '24.04', kernel: '6.8.0', virtualization: 'kvm' },
      cpu: { model: 'Intel N100', cores: 4, threads: 4, mhz: 3400 },
      memory: { total: 16777216000, swap_total: 2147483648 },
      disks: [{ name: 'nvme0n1', model: 'X', size: 512110190592, rotational: false, partitions: [{ name: 'nvme0n1p2', mount: '/', fstype: 'ext4', size: 511000000000 }] }],
      nics: [{ name: 'eth0', mac: 'aa:bb:cc:dd:ee:ff', mtu: 1500, speed_mbps: 2500, addrs: ['192.168.1.10/24'] }],
      board: { vendor: 'V', product: 'P', bios_version: 'B' },
    })!
    expect(hw.cpu).toEqual({ model: 'Intel N100', cores: 4, threads: 4, mhz: 3400 })
    expect(hw.disks[0]!.partitions[0]!.mount).toBe('/')
    expect(hw.nics[0]!.addrs).toEqual(['192.168.1.10/24'])
    expect(hw.host.virtualization).toBe('kvm')
  })

  it('tolerates missing and malformed parts', () => {
    expect(parseHardware(null)).toBeNull()
    const hw = parseHardware({ cpu: 'nope', disks: [1, { name: 'sda' }], nics: null })!
    expect(hw.cpu).toEqual({ model: '', cores: null, threads: null, mhz: null })
    expect(hw.disks).toEqual([{ name: 'sda', model: '', size: null, rotational: null, partitions: [] }])
    expect(hw.nics).toEqual([])
    expect(parseNetInfo({ private_ips: ['10.0.0.2', 3], public_ip: '203.0.113.5' })).toEqual({ private_ips: ['10.0.0.2'], public_ip: '203.0.113.5', public_ip_source: '' })
  })
})
