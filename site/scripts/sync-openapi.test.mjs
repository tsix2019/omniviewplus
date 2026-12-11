import assert from 'node:assert/strict'
import { test } from 'node:test'
import { DOCS_SERVER, FALLBACK_SPEC, toSpec, withDocsServer } from './sync-openapi.mjs'

test('toSpec converts a YAML OpenAPI document to an object', () => {
  const spec = toSpec(`
openapi: 3.0.3
info:
  title: OmniViewPlus API
  version: 0.1.0
paths:
  /api/v1/me:
    get:
      summary: Current user
      responses:
        "200":
          description: OK
`)
  assert.equal(spec.info.title, 'OmniViewPlus API')
  assert.equal(spec.paths['/api/v1/me'].get.summary, 'Current user')
})

test('toSpec rejects documents that are not OpenAPI 3', () => {
  assert.throws(() => toSpec('swagger: "2.0"\npaths: {}\n'), /missing top-level "openapi"/)
  assert.throws(() => toSpec('openapi: 2.0.0\npaths: {}\n'), /unsupported OpenAPI version/)
  assert.throws(() => toSpec('openapi: 3.0.3\ninfo: {}\n'), /missing "paths"/)
})

test('the fallback document is itself a valid input', () => {
  assert.equal(toSpec(JSON.stringify(FALLBACK_SPEC)).paths['/healthz'].get.operationId, 'healthz')
})

test('withDocsServer adds an example server only when no absolute URL is declared', () => {
  const base = { openapi: '3.0.3', paths: {} }
  assert.deepEqual(withDocsServer(base).servers, [DOCS_SERVER])
  assert.deepEqual(withDocsServer({ ...base, servers: [{ url: '/' }] }).servers, [DOCS_SERVER])
  const own = { ...base, servers: [{ url: 'https://api.example.org' }] }
  assert.equal(withDocsServer(own), own)
})
