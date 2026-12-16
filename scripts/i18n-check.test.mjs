import assert from 'node:assert/strict'
import { mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { checkDir, compare, flatten, main, placeholders } from './i18n-check.mjs'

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
  assert.ok(r.errors.some((e) => e.message.includes('zh-CN.json')))
  assert.ok(r.warnings.some((w) => w.message.includes('zh-TW.json')))
  assert.ok(r.warnings.some((w) => w.message.includes('ja.json')))
})

test('checkDir: a complete set passes', () => {
  const dir = dirWith({ 'en.json': en, 'zh-CN.json': en, 'zh-TW.json': en, 'ja.json': en })
  assert.deepEqual(checkDir(dir, 'vue'), { errors: [], warnings: [] })
})

test('whitespace-only counts as empty, prototype names are not keys', () => {
  const r = compare({ a: 'x', constructor: 'y' }, { a: '  ' }, { required: false, style: 'vue', file: 'ja.json' })
  assert.equal(r.warnings.length, 2)
  assert.equal(r.errors.length, 0)
})

test('non-string leaf and empty en value are errors', () => {
  const r = compare({ a: 'x' }, { a: 5 }, { required: true, style: 'vue', file: 'zh-CN.json' })
  assert.match(r.errors[0].message, /not a string/)
  const d = dirWith({ 'en.json': { a: '' }, 'zh-CN.json': { a: 'x' } })
  assert.ok(checkDir(d, 'vue').errors.some((e) => e.file === 'en.json'))
})

test('i18next style: placeholder mismatch fails, unused plural forms of ja do not warn', () => {
  const base = { n_one: '{{count}} item', n_other: '{{count}} items' }
  assert.equal(compare(base, { n_one: 'x', n_other: 'y' }, { required: true, style: 'i18next', file: 'zh-CN.json' }).errors.length, 2)
  const ja = compare(base, { n_other: '{{count}}個' }, { required: false, style: 'i18next', file: 'ja.json' })
  assert.deepEqual(ja, { errors: [], warnings: [] })
  const de = compare(base, { n_other: '{{count}}' }, { required: false, style: 'i18next', file: 'zh-TW.json' })
  assert.equal(de.warnings.length, 0) // zh uses only _other as well
  const fr = compare(base, { n_other: '{{count}}' }, { required: false, style: 'i18next', file: 'fr.json' })
  assert.equal(fr.warnings.length, 1)
})

test('invalid JSON is reported per locale, unknown files warn, overrides are ignored', () => {
  const dir = dirWith({ 'en.json': en, 'zh-CN.json': en, 'ko.json': en, 'zh-TW.overrides.json': {} })
  writeFileSync(join(dir, 'ja.json'), '{oops')
  const r = checkDir(dir, 'vue')
  assert.ok(r.errors.some((e) => e.file === 'ja.json' && /invalid JSON/.test(e.message)))
  assert.ok(r.warnings.some((w) => w.file === 'ko.json'))
  assert.ok(!r.warnings.some((w) => w.file.includes('overrides')))
  assert.ok(r.warnings.some((w) => w.file === 'zh-TW.json'))
})

test('main: exit codes and annotation format', () => {
  const lines = []
  const orig = console.log
  console.log = (l) => lines.push(l)
  try {
    const bad = dirWith({ 'en.json': en })
    assert.equal(main([bad, '--placeholders', 'vue']), 1)
    assert.ok(lines.some((l) => l === `::error file=${bad}/zh-CN.json::zh-CN.json: missing`))
    const ok = dirWith({ 'en.json': en, 'zh-CN.json': en })
    assert.equal(main([ok]), 0)
    assert.ok(lines.some((l) => l.startsWith(`::warning file=${ok}/ja.json::`)))
    assert.equal(main([]), 2)
  } finally {
    console.log = orig
  }
})
