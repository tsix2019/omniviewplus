// @vitest-environment node
import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'

// Read the file directly: Vitest replaces CSS imports (even ?raw) with empty modules.
const css = readFileSync(new URL('./tokens.css', import.meta.url), 'utf8')

function block(marker: string): Map<string, string> {
  const start = css.indexOf(`/* ${marker} */`)
  expect(start, `marker ${marker}`).toBeGreaterThanOrEqual(0)
  const open = css.indexOf('{', start)
  const close = css.indexOf('}', open)
  const vars = new Map<string, string>()
  for (const m of css.slice(open + 1, close).matchAll(/(--ovp-[a-z0-9-]+)\s*:\s*([^;]+);/g)) vars.set(m[1]!, m[2]!.trim())
  return vars
}

describe('tokens.css', () => {
  it('defines the same colour variables for light and dark', () => {
    const light = block('theme: light')
    const dark = block('theme: dark')
    expect([...dark.keys()].sort()).toEqual([...light.keys()].sort())
    expect(light.size).toBeGreaterThan(30)
  })

  it('keeps the system-dark block identical to the explicit dark block', () => {
    expect(Object.fromEntries(block('theme: dark (system)'))).toEqual(Object.fromEntries(block('theme: dark')))
  })

  it('defines the scale tokens once', () => {
    const scale = block('scale')
    for (const name of ['--ovp-space-1', '--ovp-space-8', '--ovp-radius-lg', '--ovp-blur', '--ovp-shadow-2', '--ovp-text-md', '--ovp-dur']) {
      expect(scale.has(name), name).toBe(true)
    }
  })
})
