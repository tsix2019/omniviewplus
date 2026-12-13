import { describe, expect, it } from 'vitest'
import { byInstallType, CAP, deepTabState, grantHintKey, hasCap, isPhase1Agent, type DeviceCaps, type LatestValue } from './capabilities'

function device(part: Partial<DeviceCaps> = {}): DeviceCaps {
  return { capabilities: [], unsupported: [], agent_version: '0.2.0', ...part }
}
function latest(...metrics: string[]): LatestValue[] {
  return metrics.map((metric) => ({ metric, label: 'x', ts: 1, value: 1 }))
}

describe('isPhase1Agent', () => {
  it('is true for a connected agent without capabilities or deep metrics', () => {
    expect(isPhase1Agent(device({ agent_version: '0.1.0' }), latest('cpu.usage'))).toBe(true)
  })
  it('is false when the agent declares deep metrics unsupported', () => {
    expect(isPhase1Agent(device({ unsupported: ['gpu.usage'] }), [])).toBe(false)
  })
  it('is false for a device that never connected', () => {
    expect(isPhase1Agent(device({ agent_version: '' }), [])).toBe(false)
  })
})

describe('deepTabState', () => {
  it('asks for an upgrade on every deep tab of a phase 1 agent', () => {
    const d = device({ agent_version: '0.1.0' })
    for (const tab of ['sensors', 'gpu', 'disks', 'containers', 'services'] as const) {
      expect(deepTabState(tab, d, latest('cpu.usage'))).toBe('needs_upgrade')
    }
  })
  it('keeps traffic available for every agent', () => {
    expect(deepTabState('traffic', device({ agent_version: '0.1.0' }), [])).toBe('ok')
  })
  it('shows sensors when there are samples and unsupported when the agent says so', () => {
    expect(deepTabState('sensors', device({ capabilities: [CAP.snapshotServices] }), latest('temp.celsius'))).toBe('ok')
    const none = device({ capabilities: [CAP.snapshotServices], unsupported: ['temp.celsius', 'fan.rpm'] })
    expect(deepTabState('sensors', none, [])).toBe('unsupported')
    expect(deepTabState('sensors', device({ capabilities: [CAP.snapshotServices] }), [])).toBe('no_data')
  })
  it('decides gpu by gpu.usage', () => {
    expect(deepTabState('gpu', device({ unsupported: ['gpu.usage'] }), [])).toBe('unsupported')
    expect(deepTabState('gpu', device({ unsupported: ['temp.celsius'] }), latest('gpu.temp'))).toBe('ok')
  })
  it('decides snapshot tabs by capability', () => {
    const d = device({ capabilities: [CAP.snapshotPools, CAP.snapshotContainers] })
    expect(deepTabState('disks', d, [])).toBe('ok')
    expect(deepTabState('containers', d, [])).toBe('ok')
    expect(deepTabState('services', d, [])).toBe('unsupported')
  })
  it('reports no data for a device that never connected', () => {
    const d = device({ agent_version: '' })
    expect(deepTabState('sensors', d, [])).toBe('no_data')
    expect(deepTabState('containers', d, [])).toBe('no_data')
  })
})

describe('hasCap', () => {
  it('looks the capability up', () => {
    expect(hasCap({ capabilities: [CAP.logsContainer] }, CAP.logsContainer)).toBe(true)
    expect(hasCap({ capabilities: [] }, CAP.logsContainer)).toBe(false)
  })
})

describe('grantHintKey', () => {
  it('names the install script options only for a script or binary install', () => {
    expect(grantHintKey('smart', 'binary')).toBe('deep.hint.smartUnavailable')
    expect(grantHintKey('containers', '')).toBe('deep.hint.containersUnavailable')
  })
  it('leaves the rights to the package or the container (pre-flight B3)', () => {
    expect(grantHintKey('smart', 'package')).toBe('deep.hint.smartUnavailablePackage')
    expect(grantHintKey('containers', 'package')).toBe('deep.hint.containersUnavailablePackage')
    expect(grantHintKey('smart', 'docker')).toBe('deep.hint.smartUnavailableDocker')
    expect(grantHintKey('containers', 'docker')).toBe('deep.hint.containersUnavailableDocker')
  })
})

describe('byInstallType', () => {
  it('adds the install type to a hint key, except for a script or binary install', () => {
    expect(byInstallType('probeHub.errors.notAvailable', 'binary')).toBe('probeHub.errors.notAvailable')
    expect(byInstallType('probeHub.errors.notAvailable', 'package')).toBe('probeHub.errors.notAvailablePackage')
    expect(byInstallType('probeHub.wizard.kindNotAvailable', 'docker')).toBe('probeHub.wizard.kindNotAvailableDocker')
  })
})
