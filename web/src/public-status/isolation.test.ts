import { describe, expect, it } from 'vitest'

// The public page must not pull in the panel: only vue, files of this
// directory and type-only imports of the generated API types are allowed.
const sources = import.meta.glob(['./*.ts', './*.vue', '!./*.test.ts'], { query: '?raw', import: 'default', eager: true }) as Record<string, string>

describe('public-status isolation', () => {
  it('imports nothing from the panel', () => {
    expect(Object.keys(sources).length).toBeGreaterThanOrEqual(6)
    for (const [file, code] of Object.entries(sources)) {
      for (const m of code.matchAll(/^\s*import\s+(type\s+)?[^'"]*?['"]([^'"]+)['"]/gm)) {
        const typeOnly = m[1] !== undefined
        const target = m[2]
        const allowed = target === 'vue' || target.startsWith('./') || (typeOnly && target.startsWith('@/api/'))
        expect(allowed, `${file} imports ${target}`).toBe(true)
      }
      // Dynamic imports and re-exports would bypass the check above.
      expect(/\bimport\s*\(/.test(code), `${file} uses a dynamic import`).toBe(false)
      expect(/^\s*export\s[^'"]*\sfrom\s/m.test(code), `${file} re-exports a module`).toBe(false)
    }
  })

  it('renders text only and runs no inline code', () => {
    for (const [file, code] of Object.entries(sources)) {
      expect(/v-html|innerHTML|outerHTML|insertAdjacentHTML|document\.write/.test(code), `${file} writes HTML`).toBe(false)
    }
  })
})
