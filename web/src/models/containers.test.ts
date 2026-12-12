import { describe, expect, it } from 'vitest'
import { healthTone, portText, stateTone } from './containers'

describe('container display helpers', () => {
  it('gives each container state a tone, and unknown states a neutral one', () => {
    expect(['running', 'restarting', 'paused', 'dead', 'exited', 'something-new'].map(stateTone)).toEqual(['ok', 'warn', 'warn', 'crit', 'muted', 'muted'])
  })
  it('gives each health value a tone', () => {
    expect(['healthy', 'unhealthy', 'starting'].map(healthTone)).toEqual(['ok', 'crit', 'warn'])
  })
  it('writes published and unpublished ports', () => {
    expect(portText({ ip: '0.0.0.0', private: 80, public: 8080, proto: 'tcp' })).toBe('0.0.0.0:8080→80/tcp')
    expect(portText({ ip: '', private: 443, public: 0, proto: 'tcp' })).toBe('443/tcp')
  })
})
