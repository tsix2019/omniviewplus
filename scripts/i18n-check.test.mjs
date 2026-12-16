import assert from 'node:assert/strict'
import { mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { checkDir, compare, flatten, placeholders } from './i18n-check.mjs'

const en = { a: { title: 'Hello {name}', count: 'Count' }, b: 'Bye' }

function dirWith(files) {
  const dir = mkdtempSync(join(tmpdir(), 'i18n-'))
  for (const [name, body] of Object.entries(files)) writeFileSync(join(dir, name), JSON.stringify(body))
  return dir
}

test('flatten', () => {
  assert.deepEqual(flatten(en), { 'a.title': 'Hello {name}', 'a.count': 'Count', b: 'Bye' })
})

test('placeholders', () => {
  assert.deepEqual(placeholders('{b} and {a} and {a}', 'vue'), ['a', 'b'])
  assert.deepEqual(placeholders('{{ name }} {x}', 'i18next'), ['name'])
})

test('a required locale must match exactly', () => {
  const r = compare(flatten(en), flatten({ a: { title: '你好 {name}' }, b: '再见', c: 'extra' }), { required: true, style: 'vue', file: 'zh-CN.json' })
  assert.equal(r.errors.length, 2) // a.count missing, c extra
  assert.equal(r.warnings.length, 0)
})

test('an optional locale only warns about missing keys', () => {
  const r = compare(flatten(en), flatten({ a: { title: 'こんにちは {name}' } }), { required: false, style: 'vue', file: 'ja.json' })
  assert.equal(r.errors.length, 0)
  assert.equal(r.warnings.length, 2)
})

test('extra keys, empty strings and different placeholders always fail', () => {
  const r = compare(flatten(en), flatten({ a: { title: 'こんにちは {nom}', count: '' }, z: 'x' }), { required: false, style: 'vue', file: 'ja.json' })
  assert.equal(r.errors.length, 2) // placeholder mismatch, extra key z
  assert.equal(r.warnings.length, 2) // empty a.count counts as missing, b missing
})

test('checkDir: missing required file fails, missing optional file warns', () => {
  const dir = dirWith({ 'en.json': en })
  const r = checkDir(dir, 'vue')
  assert.ok(r.errors.some((e) => e.includes('zh-CN.json')))
  assert.ok(r.warnings.some((w) => w.includes('zh-TW.json')))
  assert.ok(r.warnings.some((w) => w.includes('ja.json')))
})

test('checkDir: a complete set passes', () => {
  const dir = dirWith({ 'en.json': en, 'zh-CN.json': en, 'zh-TW.json': en, 'ja.json': en })
  assert.deepEqual(checkDir(dir, 'vue'), { errors: [], warnings: [] })
})
