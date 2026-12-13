import assert from 'node:assert/strict'
import { test } from 'node:test'
import { PLATFORM_SECTIONS, platformPageProblems, unlistedInstallPages } from './platform-pages.mjs'

// A page with the given level-2 sections, each followed by `body`, and
// `status` as the first line under the last one.
function page(sections, status, body = 'Text.') {
  const parts = ['# Title', '', 'Intro.']
  sections.forEach((s, i) => {
    parts.push('', `## ${s}`, '')
    if (i === sections.length - 1) parts.push(status, '', 'More text.', '')
    else parts.push(body)
  })
  return parts.join('\n')
}

test('a complete English page has no problems', () => {
  assert.deepEqual(platformPageProblems(page(PLATFORM_SECTIONS.en, '**Not verified.**'), 'en'), [])
  assert.deepEqual(
    platformPageProblems(page(PLATFORM_SECTIONS.en, '**Verified on Proxmox VE 9.1 (amd64).**'), 'en'),
    [],
  )
})

test('a complete Chinese page has no problems', () => {
  assert.deepEqual(platformPageProblems(page(PLATFORM_SECTIONS.zh, '**未验证。**'), 'zh'), [])
  assert.deepEqual(platformPageProblems(page(PLATFORM_SECTIONS.zh, '**已在 GL-MT3000（OpenWrt 24.10.4） 实测。**'), 'zh'), [])
})

test('extra sections between the required ones are allowed', () => {
  const text = page(
    ['Supported versions', 'Install', 'Monitor the host', 'Configuration', 'Upgrade', 'Uninstall', 'Known limitations', 'Verification status'],
    '**Not verified.**',
    'Text.\n\n### A subsection\n\nText.',
  )
  assert.deepEqual(platformPageProblems(text, 'en'), [])
})

test('a heading with a custom anchor still counts', () => {
  const sections = PLATFORM_SECTIONS.en.map((s) => (s === 'Uninstall' ? 'Uninstall {#uninstall}' : s))
  assert.deepEqual(platformPageProblems(page(sections, '**Not verified.**'), 'en'), [])
})

test('missing, reordered and repeated sections are reported with what was found', () => {
  const missing = platformPageProblems(page(['Install', 'Verification status'], '**Not verified.**'), 'en')
  assert.equal(missing.length, 1)
  assert.match(missing[0], /needs the sections "## Supported versions", "## Install",.* in this order \(found: Install, Verification status\)/)

  const swapped = [...PLATFORM_SECTIONS.en]
  ;[swapped[3], swapped[4]] = [swapped[4], swapped[3]]
  assert.equal(platformPageProblems(page(swapped, '**Not verified.**'), 'en').length, 1)

  const twice = [...PLATFORM_SECTIONS.en.slice(0, 2), 'Install', ...PLATFORM_SECTIONS.en.slice(2)]
  assert.equal(platformPageProblems(page(twice, '**Not verified.**'), 'en').length, 1)

  assert.match(platformPageProblems('# Title\n\nNo sections.\n', 'zh')[0], /\(found: none\)/)
})

test('headings of the other language do not count', () => {
  const problems = platformPageProblems(page(PLATFORM_SECTIONS.en, '**Not verified.**'), 'zh')
  assert.equal(problems.length, 2)
})

test('a heading inside a code block does not count', () => {
  const sections = PLATFORM_SECTIONS.en.filter((s) => s !== 'Upgrade')
  const fenced = page(sections, '**Not verified.**').replace(
    '## Configuration\n\nText.',
    '## Configuration\n\n```sh\n## Upgrade\n```\n\n````markdown\n```\n## Upgrade\n```\n````',
  )
  assert.equal(platformPageProblems(fenced, 'en').length, 1)
})

test('the status line must be the first line of the last section, in the fixed form', () => {
  const bad = [
    'Works for me.',
    '**Not verified**',
    '**Partly verified.**',
    'Not verified.',
    '**Verified on .**',
    '**Not verified.** CI checks it.',
  ]
  for (const status of bad) {
    const problems = platformPageProblems(page(PLATFORM_SECTIONS.en, status), 'en')
    assert.deepEqual(
      problems,
      ['the first line under "## Verification status" must be **Not verified.** or **Verified on <device/version>.**'],
      status,
    )
  }
  for (const status of ['**未验证**', '**已在实测。**', '未验证。', '**Not verified.**']) {
    assert.equal(platformPageProblems(page(PLATFORM_SECTIONS.zh, status), 'zh').length, 1, status)
  }
})

test('a status line further down does not count', () => {
  const text = page(PLATFORM_SECTIONS.en, 'CI checks it.\n\n**Not verified.**')
  assert.equal(platformPageProblems(text, 'en').length, 1)
})

test('Windows line endings are accepted', () => {
  const text = page(PLATFORM_SECTIONS.en, '**Not verified.**').replaceAll('\n', '\r\n')
  assert.deepEqual(platformPageProblems(text, 'en'), [])
})

test('installation pages that are neither listed nor generic are reported', () => {
  const pages = [
    'guide/install-docker.md',
    'guide/install-script.md',
    'guide/install-overview.md',
    'guide/install-openwrt.md',
    'guide/install-synology.md',
    'guide/quick-start.md',
    'guide/sub/install-x.md',
  ]
  assert.deepEqual(unlistedInstallPages(pages, ['guide/install-openwrt.md']), ['guide/install-synology.md'])
  assert.deepEqual(unlistedInstallPages(pages, ['guide/install-openwrt.md', 'guide/install-synology.md']), [])
})
