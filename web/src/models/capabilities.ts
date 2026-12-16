import type { Schemas } from '@/api/types'
import { hasRouterMetrics } from '@/models/router'

export type Device = Schemas['Device']
export type LatestValue = Schemas['LatestValue']

// Capability strings announced by agents (phase 2 spec, section 3.1; phase 5 spec, section 2).
export const CAP = {
  probeIcmp: 'probe.icmp',
  probeDns: 'probe.dns',
  probeTls: 'probe.tls',
  probeContainer: 'probe.container',
  probeMultistep: 'probe.multistep',
  probeHttpJson: 'probe.http_json',
  snapshotContainers: 'snapshot.containers',
  snapshotSmart: 'snapshot.smart',
  snapshotPools: 'snapshot.pools',
  snapshotServices: 'snapshot.services',
  logsContainer: 'logs.container',
  logsJournal: 'logs.journal',
  snapshotClients: 'snapshot.clients',
} as const

export const DEEP_TABS = ['sensors', 'gpu', 'disks', 'containers', 'services', 'traffic', 'router', 'journal', 'clients'] as const
export type DeepTab = (typeof DEEP_TABS)[number]
export type TabState = 'ok' | 'needs_upgrade' | 'unsupported' | 'no_data'
export type DeviceCaps = Pick<Device, 'capabilities' | 'unsupported' | 'agent_version'>

const DEEP_PREFIXES = ['temp.', 'fan.', 'gpu.', 'smart.', 'pool.', 'container.', 'svc.', 'pkg.']

function isDeepMetric(name: string): boolean {
  return DEEP_PREFIXES.some((prefix) => name.startsWith(prefix))
}

export function hasCap(device: Pick<Device, 'capabilities'>, cap: string): boolean {
  return device.capabilities.includes(cap)
}

// isPhase1Agent: connected, announces no capability and knows no phase 2
// metric at all. A phase 2 agent on a platform without any deep collector
// still lists the deep metrics as unsupported, so it is not caught here.
export function isPhase1Agent(device: DeviceCaps, latest: LatestValue[]): boolean {
  return (
    device.agent_version !== '' &&
    device.capabilities.length === 0 &&
    !device.unsupported.some(isDeepMetric) &&
    !latest.some((v) => isDeepMetric(v.metric))
  )
}

function metricState(device: DeviceCaps, latest: LatestValue[], prefixes: string[], names: string[]): TabState {
  if (device.agent_version === '') return 'no_data'
  if (latest.some((v) => prefixes.some((prefix) => v.metric.startsWith(prefix)))) return 'ok'
  if (isPhase1Agent(device, latest)) return 'needs_upgrade'
  if (names.every((name) => device.unsupported.includes(name))) return 'unsupported'
  return 'no_data'
}

function snapshotState(device: DeviceCaps, latest: LatestValue[], caps: string[]): TabState {
  if (device.agent_version === '') return 'no_data'
  if (caps.some((cap) => device.capabilities.includes(cap))) return 'ok'
  if (isPhase1Agent(device, latest)) return 'needs_upgrade'
  return 'unsupported'
}

// grantHintKey is the hint for SMART or containers the agent does not
// report. For a script or binary install they are opt-in options of the
// install script (D1). A package (spk, qpkg, the OpenWrt package) or a
// container decides the agent's rights itself, so its hint never names those
// options (pre-flight B3). installType is the device's Hello.install_type.
export function grantHintKey(kind: 'smart' | 'containers', installType: string): string {
  return byInstallType(`deep.hint.${kind}Unavailable`, installType)
}

// byInstallType is the variant of a hint key that names the install script's
// options (key itself), or that leaves them to the package (key + "Package")
// or the container (key + "Docker").
export function byInstallType(key: string, installType: string): string {
  return key + (installType === 'package' ? 'Package' : installType === 'docker' ? 'Docker' : '')
}

export function deepTabState(tab: DeepTab, device: DeviceCaps, latest: LatestValue[]): TabState {
  switch (tab) {
    case 'router':
      // The tab is only listed when router metrics exist (see components/deep/tabs.ts).
      return hasRouterMetrics(latest) ? 'ok' : 'no_data'
    case 'sensors':
      return metricState(device, latest, ['temp.', 'fan.'], ['temp.celsius', 'fan.rpm'])
    case 'gpu':
      return metricState(device, latest, ['gpu.'], ['gpu.usage'])
    case 'disks':
      return snapshotState(device, latest, [CAP.snapshotSmart, CAP.snapshotPools])
    case 'containers':
      return snapshotState(device, latest, [CAP.snapshotContainers])
    case 'services':
      return snapshotState(device, latest, [CAP.snapshotServices])
    case 'traffic':
      return 'ok'
    case 'journal':
      // Without logs.journal the tab itself explains how to turn it on
      // (OVP_SYSTEM_LOGS), so it is not "unsupported" here.
      if (device.agent_version === '') return 'no_data'
      if (isPhase1Agent(device, latest)) return 'needs_upgrade'
      return 'ok'
    case 'clients':
      // The tab is only listed for operators on devices with snapshot.clients
      // (tabs.ts). If it is rendered anyway, the tab itself says why there is
      // no data and how to turn the feature on.
      if (device.agent_version === '') return 'no_data'
      return 'ok'
  }
}
