// Checks that every translatable string of the app is in po/templates and
// translated in po/zh_Hans, and that neither file has stale entries.
// Translatable strings are _('...') literals in the JavaScript, menu titles
// in menu.d and ACL descriptions in acl.d (the same sources LuCI's
// i18n-scan.pl reads).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'

const app = new URL('../', import.meta.url)
const read = (path) => readFileSync(new URL(path, app), 'utf8')

function jsFiles(dir) {
  const out = []
  for (const entry of readdirSync(new URL(dir, app), { withFileTypes: true })) {
    const path = `${dir}${entry.name}`
    if (entry.isDirectory()) out.push(...jsFiles(`${path}/`))
    else if (entry.name.endsWith('.js')) out.push(path)
  }
  return out
}

function sourceStrings() {
  const found = new Set()
  for (const file of jsFiles('htdocs/')) {
    const text = read(file)
    // Only single-quoted literals are extracted: anything else passed to _()
    // would silently stay untranslated.
    assert.doesNotMatch(text, /\b_\(\s*[^'\s]/, `${file}: _() takes a single-quoted literal`)
    for (const m of text.matchAll(/\b_\(\s*'((?:[^'\\]|\\.)*)'\s*\)/g)) {
      found.add(m[1].replace(/\\(.)/g, '$1'))
    }
  }
  const menu = JSON.parse(read('root/usr/share/luci/menu.d/luci-app-omniviewplus.json'))
  for (const node of Object.values(menu)) if (node.title) found.add(node.title)
  const acl = JSON.parse(read('root/usr/share/rpcd/acl.d/luci-app-omniviewplus.json'))
  for (const grant of Object.values(acl)) if (grant.description) found.add(grant.description)
  return found
}

// Parses a .po/.pot file written with one-line msgid/msgstr entries.
function parsePo(text) {
  const entries = new Map()
  const unquote = (s) => JSON.parse(s)
  let id = null
  for (const line of text.split(/\r?\n/)) {
    let m
    if ((m = line.match(/^msgid (".*")$/))) {
      id = unquote(m[1])
      assert.ok(!entries.has(id) || id === '', `duplicate msgid: ${id}`)
    } else if ((m = line.match(/^msgstr (".*")$/)) && id !== null) {
      if (id !== '') entries.set(id, unquote(m[1]))
      id = null
    }
  }
  return entries
}

test('the template lists exactly the strings used by the app', () => {
  const want = [...sourceStrings()].sort()
  const got = [...parsePo(read('po/templates/omniviewplus.pot')).keys()].sort()
  assert.deepEqual(got, want)
})

test('the Simplified Chinese translation is complete', () => {
  const template = [...parsePo(read('po/templates/omniviewplus.pot')).keys()].sort()
  const zh = parsePo(read('po/zh_Hans/omniviewplus.po'))
  assert.deepEqual([...zh.keys()].sort(), template)
  for (const [id, str] of zh) assert.notEqual(str, '', `untranslated: ${id}`)
})

test('translations keep the fixed parts of their source', () => {
  const zh = parsePo(read('po/zh_Hans/omniviewplus.po'))
  // Option values, addresses and protocol names stay as they are.
  for (const [id, str] of zh) {
    for (const keep of id.match(/https?:\/\/\S*|\b(?:local|any|none|wan|GET|HEAD|POST|PUT|DELETE)\b/g) ?? []) {
      assert.ok(str.includes(keep.replace(/\.$/, '')), `${id}: ${keep} missing in ${str}`)
    }
  }
})
