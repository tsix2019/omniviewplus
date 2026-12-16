import assert from 'node:assert/strict'
import { test } from 'node:test'
import { applyOverrides, convertPage, convertTree, toTW } from './zh-tw.mjs'

test('converts characters and Taiwan phrases', () => {
  assert.equal(toTW('简体中文'), '簡體中文')
  assert.equal(toTW('服务器'), '伺服器')
  assert.equal(toTW('OVP_PUBLIC_URL {name}'), 'OVP_PUBLIC_URL {name}')
})

test('converts every string of a tree and keeps keys', () => {
  assert.deepEqual(convertTree({ a: { b: '状态' }, n: 3 }), { a: { b: '狀態' }, n: 3 })
})

test('overrides win', () => {
  assert.deepEqual(applyOverrides({ a: { b: 'x', c: 'y' } }, { a: { c: 'z' } }), { a: { b: 'x', c: 'z' } })
})

test('pages get a notice and /zh/ links move to /zh-TW/', () => {
  const page = '---\ntitle: 快速开始\n---\n\n# 快速开始\n\n见[配置](/zh/reference/hub-config)。\n'
  const out = convertPage(page)
  assert.ok(out.startsWith('---\ntitle: 快速開始\n---\n'))
  assert.ok(out.includes('](/zh-TW/reference/hub-config)'))
  assert.ok(out.includes('::: info'))
  const home = convertPage('---\nlayout: home\n---\n')
  assert.ok(!home.includes('::: info'))
})

test('front-matter links of the home page move to /zh-TW/', () => {
  const home = convertPage('---\nlayout: home\nhero:\n  actions:\n    - text: 开始\n      link: /zh/guide/quick-start\n---\n')
  assert.ok(home.includes('      link: /zh-TW/guide/quick-start\n'))
  assert.ok(!home.includes('/zh/'))
})
