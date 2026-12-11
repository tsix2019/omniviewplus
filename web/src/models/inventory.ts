// The hardware and netinfo documents are free-form JSON from the agent
// (spec 6.1); read them defensively.

export interface HardwareView {
  host: { os: string; platform: string; platform_version: string; kernel: string; virtualization: string }
  cpu: { model: string; cores: number | null; threads: number | null; mhz: number | null }
  memory: { total: number | null; swap_total: number | null }
  disks: Array<{
    name: string
    model: string
    size: number | null
    rotational: boolean | null
    partitions: Array<{ name: string; mount: string; fstype: string; size: number | null }>
  }>
  nics: Array<{ name: string; mac: string; mtu: number | null; speed_mbps: number | null; addrs: string[] }>
  board: { vendor: string; product: string; bios_version: string }
}

export interface NetInfoView {
  private_ips: string[]
  public_ip: string
  public_ip_source: string
}

type Obj = Record<string, unknown>

const obj = (v: unknown): Obj => (v !== null && typeof v === 'object' && !Array.isArray(v) ? (v as Obj) : {})
const arr = (v: unknown): unknown[] => (Array.isArray(v) ? v : [])
const str = (v: unknown): string => (typeof v === 'string' ? v : '')
const num = (v: unknown): number | null => (typeof v === 'number' && Number.isFinite(v) ? v : null)
const bool = (v: unknown): boolean | null => (typeof v === 'boolean' ? v : null)
const strs = (v: unknown): string[] => arr(v).filter((x): x is string => typeof x === 'string')
const objs = (v: unknown): Obj[] => arr(v).filter((x) => x !== null && typeof x === 'object' && !Array.isArray(x)).map(obj)

export function parseHardware(raw: Record<string, unknown> | null): HardwareView | null {
  if (!raw) return null
  const host = obj(raw.host)
  const cpu = obj(raw.cpu)
  const memory = obj(raw.memory)
  const board = obj(raw.board)
  return {
    host: { os: str(host.os), platform: str(host.platform), platform_version: str(host.platform_version), kernel: str(host.kernel), virtualization: str(host.virtualization) },
    cpu: { model: str(cpu.model), cores: num(cpu.cores), threads: num(cpu.threads), mhz: num(cpu.mhz) },
    memory: { total: num(memory.total), swap_total: num(memory.swap_total) },
    disks: objs(raw.disks).map((d) => ({
      name: str(d.name),
      model: str(d.model),
      size: num(d.size),
      rotational: bool(d.rotational),
      partitions: objs(d.partitions).map((p) => ({ name: str(p.name), mount: str(p.mount), fstype: str(p.fstype), size: num(p.size) })),
    })),
    nics: objs(raw.nics).map((n) => ({ name: str(n.name), mac: str(n.mac), mtu: num(n.mtu), speed_mbps: num(n.speed_mbps), addrs: strs(n.addrs) })),
    board: { vendor: str(board.vendor), product: str(board.product), bios_version: str(board.bios_version) },
  }
}

export function parseNetInfo(raw: Record<string, unknown> | null): NetInfoView | null {
  if (!raw) return null
  return { private_ips: strs(raw.private_ips), public_ip: str(raw.public_ip), public_ip_source: str(raw.public_ip_source) }
}
