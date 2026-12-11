// @vitest-environment node
import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { generate, OUTPUT } from '../../scripts/gen-api.mjs'

describe('src/api/schema.d.ts', () => {
  it('is generated from the current proto/openapi.yaml (run `pnpm --dir web run gen:api`)', async () => {
    const committed = readFileSync(OUTPUT, 'utf8').replace(/\r\n/g, '\n')
    expect(committed).toBe(await generate())
  }, 60_000)
})
