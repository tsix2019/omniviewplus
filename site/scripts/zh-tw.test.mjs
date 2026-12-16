import assert from 'node:assert/strict'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, relative } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { json, pages, walk } from './gen-zh-tw.mjs'
import { applyOverrides, convertPage, convertTree, resolveOverrides, toTW } from './zh-tw.mjs'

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

test('placeholders and message syntax survive', () => {
  const s = '{{count}} 台设备 $t(common.minutes, {"count": {{minutes}}}) @:common.ok {name} <b>内存</b> | {n} 个'
  const out = toTW(s)
  for (const token of ['{{count}}', '$t(common.minutes, {"count": {{minutes}}})', '@:common.ok', '{name}', '<b>', '</b>', '{n}']) {
    assert.ok(out.includes(token), `${token} in ${out}`)
  }
  assert.equal(out, '{{count}} 臺裝置 $t(common.minutes, {"count": {{minutes}}}) @:common.ok {name} <b>記憶體</b> | {n} 個')
})

test('phrase corrections apply to strings and pages', () => {
  assert.equal(toTW('网卡：{name}'), '網路卡：{name}')
  assert.equal(toTW('分区'), '分割區')
  assert.equal(toTW('维护窗口'), '維護時段')
  assert.equal(toTW('窗口中'), '時段中')
  assert.equal(toTW('在窗口时间内'), '在時段內')
  assert.equal(toTW('进程名'), '處理程序名')
  assert.equal(toTW('守护进程'), '守護程式')
  assert.equal(toTW('下载镜像'), '下載鏡像')
  assert.equal(toTW('记录类型'), '記錄類型')
  // GUI windows stay windows.
  assert.equal(toTW('在 PowerShell 窗口中运行'), '在 PowerShell 視窗中執行')
  assert.equal(toTW('管理员窗口'), '管理員視窗')
  assert.ok(convertPage('# 维护窗口\n\n网卡与镜像\n').includes('# 維護時段\n\n網路卡與鏡像\n'))
})

test('product literals in inline code stay Simplified', () => {
  const out = convertPage('`High CPU usage` 叫作 `CPU 使用率过高`，表格：CPU 使用率过高\n')
  assert.ok(out.includes('叫作 `CPU 使用率过高`，'))
  assert.ok(out.includes('表格：CPU 使用率過高'))
})

test('whole-string overrides are checked against the zh-CN source', () => {
  const zh = { a: { b: '窗口中', c: 'x' } }
  const ok = resolveOverrides(zh, { a: { b: { $src: '窗口中', $tw: '時段中' } } })
  assert.deepEqual(ok, { plain: { a: { b: '時段中' } }, errors: [] })
  const changed = resolveOverrides(zh, { a: { b: { $src: '旧文本', $tw: 'y' } } })
  assert.match(changed.errors.join(), /a\.b: the zh-CN text changed/)
  const gone = resolveOverrides(zh, { a: { d: { $src: 'x', $tw: 'y' } }, e: { f: { $src: 'x', $tw: 'y' } } })
  assert.equal(gone.errors.length, 2)
  assert.match(gone.errors[0], /a\.d: the key no longer exists/)
  assert.match(gone.errors[1], /e: the key no longer exists/)
  const plain = resolveOverrides(zh, { a: { b: '時段中' } })
  assert.match(plain.errors[0], /a\.b: an override is/)
})

function tempDir() {
  return mkdtempSync(join(tmpdir(), 'zh-tw-'))
}

test('json and check: generate, detect stale files, missing zh-CN.json and stale overrides', () => {
  const dir = tempDir()
  try {
    const lines = []
    const log = (l) => lines.push(l)
    writeFileSync(join(dir, 'zh-CN.json'), JSON.stringify({ m: { t: '窗口中', u: '设备' } }))
    assert.equal(json([dir], true, log), 1)
    assert.match(lines.join('\n'), /zh-TW\.json::out of date/)
    assert.equal(json([dir], false, log), 0)
    assert.deepEqual(JSON.parse(readFileSync(join(dir, 'zh-TW.json'), 'utf8')), { m: { t: '時段中', u: '裝置' } })
    assert.equal(json([dir], true, log), 0)

    writeFileSync(join(dir, 'zh-TW.overrides.json'), JSON.stringify({ m: { u: { $src: '设备', $tw: '設備' } } }))
    assert.equal(json([dir], false, log), 0)
    assert.equal(JSON.parse(readFileSync(join(dir, 'zh-TW.json'), 'utf8')).m.u, '設備')
    writeFileSync(join(dir, 'zh-CN.json'), JSON.stringify({ m: { t: '窗口中', u: '新设备' } }))
    lines.length = 0
    assert.equal(json([dir], false, log), 1)
    assert.equal(json([dir], true, log), 1)
    assert.match(lines.join('\n'), /zh-TW\.overrides\.json::m\.u: the zh-CN text changed/)

    const empty = tempDir()
    lines.length = 0
    assert.equal(json([empty], true, log), 1)
    assert.match(lines.join('\n'), /zh-CN\.json::missing/)
    assert.equal(json([empty], false, log), 1)
    rmSync(empty, { recursive: true, force: true })
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})

// VitePress heading slugs (@mdit-vue/shared slugify).
function slugify(s) {
  return s
    .normalize('NFKD')
    .replace(/[\u0300-\u036F]/g, '')
    .replace(/[\u0000-\u001f]/g, '')
    .replace(/[\s~`!@#$%^&*()\-_+=[\]{}|\;:"'“”‘’<>,.?/]+/g, '-')
    .replace(/-{2,}/g, '-')
    .replace(/^-+|-+$/g, '')
    .replace(/^(\d)/, '_$1')
    .toLowerCase()
}

function anchors(text) {
  const out = new Set()
  const seen = new Map()
  let fence = false
  for (const line of text.split('\n')) {
    if (/^\s*(```|~~~)/.test(line)) fence = !fence
    const m = !fence && line.match(/^#{1,6}\s+(.*?)\s*$/)
    if (!m) continue
    const explicit = m[1].match(/\{#([^}]+)\}$/)
    let id = explicit
      ? explicit[1]
      : slugify(m[1].replace(/\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/[`*]/g, ''))
    const n = seen.get(id) ?? 0
    seen.set(id, n + 1)
    if (n > 0 && !explicit) id = `${id}-${n}`
    out.add(id)
  }
  return out
}

// brokenAnchors lists every link "page#anchor" in a locale tree whose anchor
// is not a heading of the target page, and counts the links it checked.
function brokenAnchors(root, prefix) {
  const files = walk(root)
  const ids = new Map(files.map((f) => [relative(root, f).split('\\').join('/').replace(/\.md$/, ''), anchors(readFileSync(f, 'utf8'))]))
  const broken = []
  let checked = 0
  for (const f of files) {
    const page = relative(root, f).split('\\').join('/').replace(/\.md$/, '')
    for (const m of readFileSync(f, 'utf8').matchAll(/\]\(([^)\s]*)#([^)\s]+)\)/g)) {
      let target = m[1]
      if (target === '') target = page
      else if (target.startsWith(prefix)) target = target.slice(prefix.length).replace(/\.(md|html)$/, '').replace(/\/$/, '/index')
      else continue
      const set = ids.get(target)
      if (set) checked++
      if (set && !set.has(decodeURIComponent(m[2]))) broken.push(`${page} -> ${target}#${decodeURIComponent(m[2])}`)
    }
  }
  return { broken, checked }
}

test('generated pages: one per zh page, and links keep resolving to headings', () => {
  const src = fileURLToPath(new URL('../zh', import.meta.url))
  const dst = tempDir()
  try {
    pages(src, dst, () => {})
    assert.equal(walk(dst).length, walk(src).length)
    const zh = brokenAnchors(src, '/zh/')
    const tw = brokenAnchors(dst, '/zh-TW/')
    assert.ok(tw.checked > 100, `only ${tw.checked} anchor links found`)
    assert.equal(tw.checked, zh.checked)
    assert.deepEqual(zh.broken, [], 'every anchor link of the zh pages resolves')
    assert.deepEqual(tw.broken, [], 'every anchor link of the zh-TW pages resolves')
  } finally {
    rmSync(dst, { recursive: true, force: true })
  }
})
