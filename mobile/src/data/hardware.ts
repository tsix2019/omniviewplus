// The agent's hardware and network documents (GET /api/v1/devices/{id}/inventory)
// are free-form JSON in the API (phase 1 spec 6.1); the agent writes them in
// agent/inventory. The hub stores them as sent, so read them defensively: any
// field may be missing or of the wrong type, and text may hold control or bidi
// characters.
//
// They hold MAC and public IP addresses, so the inventory query is never
// written to the disk cache (preflight C3, src/data/persist.ts PERSISTED_PARTS).

type Obj = Record<string, unknown>;

function obj(value: unknown): Obj | null {
  return typeof value === 'object' && value !== null && !Array.isArray(value) ? (value as Obj) : null;
}

// C0 and C1 controls, and the bidi marks, embeddings, overrides and isolates.
const HIDDEN = /[\u0000-\u001f\u007f-\u009f\u200e\u200f\u202a-\u202e\u2066-\u2069]/g;

/** Text to show: controls and bidi characters removed, trimmed; null when nothing is left. */
function str(value: unknown): string | null {
  if (typeof value !== 'string') return null;
  const text = value.replace(HIDDEN, '').trim();
  return text === '' ? null : text;
}

/** Byte sizes: whole and not negative (0 is a real value, for example no swap). */
function size(value: unknown): number | null {
  return Number.isSafeInteger(value) && (value as number) >= 0 ? (value as number) : null;
}

/** Counts and speeds the agent leaves at 0 when it cannot read them: whole and above 0. */
function known(value: unknown): number | null {
  return Number.isSafeInteger(value) && (value as number) > 0 ? (value as number) : null;
}

function strings(value: unknown): string[] {
  return Array.isArray(value) ? value.flatMap((v) => str(v) ?? []) : [];
}

function objects(value: unknown): Obj[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((v): Obj[] => {
    const o = obj(v);
    return o ? [o] : [];
  });
}

export interface HardwareDisk {
  name: string | null;
  model: string | null;
  size: number | null;
  rotational: boolean | null;
}

export interface HardwareNic {
  name: string | null;
  mac: string | null;
  speedMbps: number | null;
  addrs: string[];
}

export interface HardwareInfo {
  os: string | null;
  platform: string | null;
  platformVersion: string | null;
  kernel: string | null;
  virtualization: string | null;
  cpuModel: string | null;
  cores: number | null;
  threads: number | null;
  mhz: number | null;
  memoryTotal: number | null;
  swapTotal: number | null;
  disks: HardwareDisk[];
  nics: HardwareNic[];
  boardVendor: string | null;
  boardProduct: string | null;
  biosVersion: string | null;
}

export function parseHardware(raw: unknown): HardwareInfo | null {
  const root = obj(raw);
  if (!root) return null;
  const host = obj(root.host) ?? {};
  const cpu = obj(root.cpu) ?? {};
  const memory = obj(root.memory) ?? {};
  const board = obj(root.board) ?? {};
  return {
    os: str(host.os),
    platform: str(host.platform),
    platformVersion: str(host.platform_version),
    kernel: str(host.kernel),
    virtualization: str(host.virtualization),
    cpuModel: str(cpu.model),
    cores: known(cpu.cores),
    threads: known(cpu.threads),
    mhz: known(cpu.mhz),
    memoryTotal: size(memory.total),
    swapTotal: size(memory.swap_total),
    disks: objects(root.disks).map((d) => ({
      name: str(d.name),
      model: str(d.model),
      size: size(d.size),
      rotational: typeof d.rotational === 'boolean' ? d.rotational : null,
    })),
    nics: objects(root.nics).map((n) => ({
      name: str(n.name),
      mac: str(n.mac),
      speedMbps: known(n.speed_mbps),
      addrs: strings(n.addrs),
    })),
    boardVendor: str(board.vendor),
    boardProduct: str(board.product),
    biosVersion: str(board.bios_version),
  };
}

export interface NetInfo {
  privateIps: string[];
  publicIp: string | null;
}

export function parseNetInfo(raw: unknown): NetInfo | null {
  const root = obj(raw);
  if (!root) return null;
  return { privateIps: strings(root.private_ips), publicIp: str(root.public_ip) };
}
