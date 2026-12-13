import { parseHardware, parseNetInfo } from '../hardware';

describe('parseHardware', () => {
  it('reads the agent hardware document', () => {
    const info = parseHardware({
      host: { os: 'linux', platform: 'ubuntu', platform_version: '24.04', kernel: '6.8.0', virtualization: 'kvm' },
      cpu: { model: 'Intel N100', cores: 4, threads: 4, mhz: 3400 },
      memory: { total: 16777216000, swap_total: 2147483648 },
      disks: [{ name: 'nvme0n1', model: 'WD SN770', size: 512110190592, rotational: false, partitions: [] }],
      nics: [{ name: 'eth0', mac: 'aa:bb:cc:dd:ee:ff', mtu: 1500, speed_mbps: 2500, addrs: ['192.168.1.10/24'] }],
      board: { vendor: 'ASRock', product: 'N100DC-ITX', bios_version: '1.2' },
    });
    expect(info).toEqual({
      os: 'linux',
      platform: 'ubuntu',
      platformVersion: '24.04',
      kernel: '6.8.0',
      virtualization: 'kvm',
      cpuModel: 'Intel N100',
      cores: 4,
      threads: 4,
      mhz: 3400,
      memoryTotal: 16777216000,
      swapTotal: 2147483648,
      disks: [{ name: 'nvme0n1', model: 'WD SN770', size: 512110190592, rotational: false }],
      nics: [{ name: 'eth0', mac: 'aa:bb:cc:dd:ee:ff', speedMbps: 2500, addrs: ['192.168.1.10/24'] }],
      boardVendor: 'ASRock',
      boardProduct: 'N100DC-ITX',
      biosVersion: '1.2',
    });
  });

  it('tolerates missing and malformed parts', () => {
    expect(parseHardware(null)).toBeNull();
    expect(parseHardware('x')).toBeNull();
    expect(parseHardware([1, 2])).toBeNull();
    const partial = parseHardware({ cpu: { model: 3 }, disks: 'none', nics: [{ name: 'eth0' }, 5] });
    expect(partial).toMatchObject({
      cpuModel: null,
      cores: null,
      disks: [],
      nics: [{ name: 'eth0', mac: null, speedMbps: null, addrs: [] }],
    });
  });

  it('reads the zero values the agent sends for unknown counts as unknown', () => {
    // The agent writes Go zero values when it cannot read a value: 0 cores,
    // 0 MHz, link speed 0 (set only when sysfs reports more), addrs null.
    const info = parseHardware({
      cpu: { model: '', cores: 0, threads: 0, mhz: 0 },
      memory: { total: 8, swap_total: 0 },
      nics: [{ name: 'wg0', mac: '', speed_mbps: 0, addrs: null }],
    });
    expect(info).toMatchObject({
      cpuModel: null,
      cores: null,
      threads: null,
      mhz: null,
      memoryTotal: 8,
      // No swap is a real value.
      swapTotal: 0,
      nics: [{ name: 'wg0', mac: null, speedMbps: null, addrs: [] }],
    });
  });

  it('drops negative, fractional and non-finite counts', () => {
    const info = parseHardware({ cpu: { cores: -2, threads: 2.5, mhz: Infinity }, memory: { total: -1 } });
    expect(info).toMatchObject({ cores: null, threads: null, mhz: null, memoryTotal: null });
  });

  it('removes every control and format character, as the rest of the app does (\\p{Cc}, \\p{Cf})', () => {
    // Arabic letter mark, zero-width space and joiners, word joiner, invisible
    // operators, byte order mark and a soft hyphen are all format characters.
    const info = parseHardware({
      cpu: { model: 'N\u061c1\u200b0\u200c0\u200d \u2060Intel\u2064\ufeff\u00ad' },
      board: { vendor: '\u200b\ufeff' },
    });
    expect(info).toMatchObject({ cpuModel: 'N100 Intel', boardVendor: null });
  });

  it('removes control and bidi characters from the text it shows', () => {
    const info = parseHardware({
      cpu: { model: ' Intel\u0007 N100\u202e ' },
      board: { vendor: '\u2066\u2069' },
      nics: [{ name: 'eth0\n', addrs: ['10.0.0.2/24\u200f', '\u202a'] }],
    });
    expect(info).toMatchObject({
      cpuModel: 'Intel N100',
      boardVendor: null,
      nics: [{ name: 'eth0', addrs: ['10.0.0.2/24'] }],
    });
  });
});

describe('parseNetInfo', () => {
  it('reads the addresses', () => {
    expect(parseNetInfo({ private_ips: ['10.0.0.2', 7], public_ip: '203.0.113.5', public_ip_source: 'x' })).toEqual({
      privateIps: ['10.0.0.2'],
      publicIp: '203.0.113.5',
    });
    expect(parseNetInfo({ private_ips: [], public_ip: '' })).toEqual({ privateIps: [], publicIp: null });
    // The agent omits public_ip when it has none, and Go writes a nil list as null.
    expect(parseNetInfo({ private_ips: null })).toEqual({ privateIps: [], publicIp: null });
    expect(parseNetInfo(undefined)).toBeNull();
    expect(parseNetInfo(null)).toBeNull();
  });
});
