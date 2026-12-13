// @vitest-environment node
import { execFileSync, spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import { OUTPUT, parseArgs } from '../../scripts/gen-api.mjs'

const script = fileURLToPath(new URL('../../scripts/gen-api.mjs', import.meta.url))

describe('gen-api --out', () => {
  it('defaults to the web schema and no check', () => {
    expect(parseArgs([])).toEqual({ check: false, out: OUTPUT })
  })

  it('accepts --out <file> (relative paths resolve against the cwd) and --check', () => {
    expect(parseArgs(['--out', 'x/schema.d.ts', '--check'])).toEqual({
      check: true,
      out: resolve('x/schema.d.ts'),
    })
  })

  it('rejects unknown flags', () => {
    expect(() => parseArgs(['--ot', 'x'])).toThrow(/--ot/)
    expect(() => parseArgs(['--chek'])).toThrow(/--chek/)
  })

  it('exits non-zero on an unknown flag without touching any file', () => {
    const before = readFileSync(OUTPUT, 'utf8')
    const r = spawnSync(process.execPath, [script, '--ot', 'x'], { encoding: 'utf8' })
    expect(r.status).not.toBe(0)
    expect(readFileSync(OUTPUT, 'utf8')).toBe(before)
  })

  it('rejects a missing --out value', () => {
    expect(() => parseArgs(['--out'])).toThrow(/--out/)
  })

  it('writes and checks an alternative output file', () => {
    const dir = mkdtempSync(join(tmpdir(), 'ovp-gen-api-out-'))
    try {
      const out = join(dir, 'schema.d.ts')
      execFileSync(process.execPath, [script, '--out', out], { stdio: 'pipe' })
      expect(readFileSync(out, 'utf8')).toBe(readFileSync(OUTPUT, 'utf8').replace(/\r\n/g, '\n'))
      const ok = spawnSync(process.execPath, [script, '--out', out, '--check'], { encoding: 'utf8' })
      expect(ok.status).toBe(0)
      writeFileSync(out, '// stale\n')
      const stale = spawnSync(process.execPath, [script, '--out', out, '--check'], { encoding: 'utf8' })
      expect(stale.status).toBe(1)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 120_000)
})
