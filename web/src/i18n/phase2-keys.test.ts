import { describe, expect, it } from 'vitest'
import en from './en.json'
import zh from './zh-CN.json'

// Top-level keys added by the phase 2 web plan. The plan's channelTypes block
// was never added: phase 2 keeps the channel types under channels.* (A15-1).
const PREFIXES = ['p2common', 'deep', 'containerLogs', 'probeHub', 'traffic', 'maintenance', 'escalation', 'attention', 'dashboards', 'statusPages', 'sso', 's3']
const KEY = `(?:${PREFIXES.join('|')})\\.[A-Za-z0-9_.]+`
// A key a model hands to a view: any depth, ending in an errors, detail or
// status segment and one more (sso.settings.errors.x included).
const MODEL_KEY = `(?:${PREFIXES.join('|')})\\.(?:[A-Za-z0-9_]+\\.)*(?:errors|detail|status)\\.[A-Za-z0-9_]+`

// Every component and view, phase 1 ones included: phase 2 added its keys to
// several of them (the device page, the login and account pages, settings).
// Keys built at run time (`attention.kinds.${k}` and the like) are checked
// against their source lists in dynamic-keys.test.ts.
const components = import.meta.glob(['../components/**/*.{vue,ts}', '../views/*.vue', '!../**/*.test.ts'], {
  query: '?raw',
  import: 'default',
  eager: true,
}) as Record<string, string>

const models = import.meta.glob(['../models/*.ts', '!../models/*.test.ts'], { query: '?raw', import: 'default', eager: true }) as Record<string, string>

function has(path: string): boolean {
  let node: unknown = en
  for (const part of path.split('.')) {
    if (typeof node !== 'object' || node === null || !(part in node)) return false
    node = (node as Record<string, unknown>)[part]
  }
  return typeof node === 'string'
}

describe('phase 2 i18n keys', () => {
  // board.* is a phase 1 block, so PREFIXES leaves it out; p2-07 added one key to it.
  it('has the board truncation notice in both languages', () => {
    expect(en.board.truncated).toBe('Showing the first {n} series; narrow the devices to see the rest.')
    expect(zh.board.truncated).toBe('只显示前 {n} 条曲线；请缩小设备范围')
  })

  it('finds the phase 2 sources', () => {
    expect(Object.keys(components).length).toBeGreaterThan(28)
    expect(Object.keys(components).some((f) => f.endsWith('.test.ts'))).toBe(false)
    expect(Object.keys(models).length).toBeGreaterThan(10)
    expect(Object.keys(models).some((f) => f.endsWith('.test.ts'))).toBe(false)
  })

  it('every literal key in a component exists', () => {
    const missing: string[] = []
    let found = 0
    for (const [file, code] of Object.entries(components)) {
      for (const m of code.matchAll(new RegExp(`'(${KEY})'`, 'g'))) {
        found++
        if (!has(m[1]!)) missing.push(`${file}: ${m[1]}`)
      }
    }
    expect(missing).toEqual([])
    expect(found).toBeGreaterThan(500)
  })

  it('every error and detail key returned by a model exists', () => {
    const missing: string[] = []
    let found = 0
    for (const [file, code] of Object.entries(models)) {
      for (const m of code.matchAll(new RegExp(`'(${MODEL_KEY})'`, 'g'))) {
        found++
        if (!has(m[1]!)) missing.push(`${file}: ${m[1]}`)
      }
    }
    expect(missing).toEqual([])
    expect(found).toBeGreaterThan(50)
  })
})
