import { describe, expect, it } from 'vitest'
import { CAP, DEEP_TABS, deepTabState, type DeviceCaps } from './capabilities'

function device(part: Partial<DeviceCaps> = {}): DeviceCaps {
  return { capabilities: [], unsupported: [], agent_version: '0.7.0', ...part }
}

describe('journal tab', () => {
  it('is the last deep tab and has a capability string', () => {
    expect(DEEP_TABS[DEEP_TABS.length - 1]).toBe('journal')
    expect(CAP.logsJournal).toBe('logs.journal')
  })
  it('is shown for connected agents even without the capability (the tab explains how to enable it)', () => {
    expect(deepTabState('journal', device({ capabilities: [CAP.logsJournal] }), [])).toBe('ok')
    expect(deepTabState('journal', device({ capabilities: [CAP.snapshotServices] }), [])).toBe('ok')
  })
  it('asks phase 1 agents to upgrade and has no data for devices that never connected', () => {
    expect(deepTabState('journal', device({ agent_version: '0.1.0' }), [])).toBe('needs_upgrade')
    expect(deepTabState('journal', device({ agent_version: '' }), [])).toBe('no_data')
  })
})
