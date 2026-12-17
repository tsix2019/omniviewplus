import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  PLATFORM_SECTIONS,
  codeBlocks,
  localePairing,
  overviewStatus,
  pageLink,
  pageStatus,
  pairProblems,
  platformPageProblems,
  sidebarGroupLinks,
  unlistedInstallPages,
  withoutLinkTargets,
} from './platform-pages.mjs'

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

test('a heading inside an HTML comment does not count', () => {
  const sections = PLATFORM_SECTIONS.en.filter((s) => s !== 'Upgrade')
  const text = page(sections, '**Not verified.**').replace(
    '## Configuration\n\nText.',
    '## Configuration\n\nText.\n\n<!--\n## Upgrade\n-->\n\n<!-- ## Upgrade -->',
  )
  assert.equal(platformPageProblems(text, 'en').length, 1)
})

test('a code block before the status line does not hide it', () => {
  const text = page(PLATFORM_SECTIONS.en, '```sh\necho\n```\n\n**Not verified.**')
  assert.equal(platformPageProblems(text, 'en').length, 1)
})

test('code blocks are collected with their fences and indentation', () => {
  const text = 'a\n\n```sh\nx\n```\n\n1. b\n\n   ````md\n   ```\n   y\n   ```\n   ````\n\n~~~\nz\n~~~\n'
  assert.deepEqual(codeBlocks(text), ['```sh\nx\n```', '   ````md\n   ```\n   y\n   ```\n   ````', '~~~\nz\n~~~'])
})

test('identical code blocks and matching status lines pass the pair check', () => {
  const block = '\n\n```sh\nhelm install ovp <chart>\n```'
  const en = page(PLATFORM_SECTIONS.en, '**Not verified.**', `Text.${block}`)
  const zh = page(PLATFORM_SECTIONS.zh, '**未验证。**', `正文。${block}`)
  assert.deepEqual(pairProblems(en, zh), [])
  const enV = page(PLATFORM_SECTIONS.en, '**Verified on Proxmox VE 9.1.**', `Text.${block}`)
  const zhV = page(PLATFORM_SECTIONS.zh, '**已在 Proxmox VE 9.1 实测。**', `正文。${block}`)
  assert.deepEqual(pairProblems(enV, zhV), [])
})

test('a code block that differs between the languages is reported', () => {
  const en = page(PLATFORM_SECTIONS.en, '**Not verified.**', 'Text.\n\n```sh\nhelm install ovp\n```')
  const same = page(PLATFORM_SECTIONS.zh, '**未验证。**', '正文。\n\n```sh\nhelm install ovp\n```')
  assert.deepEqual(pairProblems(en, same), [])
  // A trailing space in the first block only.
  const changed = same.replace('helm install ovp\n', 'helm install ovp  \n')
  assert.deepEqual(pairProblems(en, changed), [
    'code block 1 differs from the English page (spec 6: code blocks are identical in both languages)',
  ])
  const indented = page(PLATFORM_SECTIONS.zh, '**未验证。**', '正文。\n\n   ```sh\n   helm install ovp\n   ```')
  assert.equal(pairProblems(en, indented).length, 6)
  const fewer = page(PLATFORM_SECTIONS.zh, '**未验证。**', '正文。')
  assert.deepEqual(pairProblems(en, fewer), [
    'has 0 code blocks, the English page has 6 (spec 6: code blocks are identical in both languages)',
  ])
})

test('verification status lines that disagree between the languages are reported', () => {
  const en = page(PLATFORM_SECTIONS.en, '**Not verified.**')
  const zh = page(PLATFORM_SECTIONS.zh, '**已在 某设备 实测。**')
  assert.deepEqual(pairProblems(en, zh), [
    'the verification status ("已在 某设备 实测") does not match the English page ("Not verified")',
  ])
  const enV = page(PLATFORM_SECTIONS.en, '**Verified on X.**')
  assert.equal(pairProblems(enV, page(PLATFORM_SECTIONS.zh, '**未验证。**')).length, 1)
  // A malformed status line is reported by platformPageProblems, not here.
  assert.deepEqual(pairProblems(page(PLATFORM_SECTIONS.en, 'Works.'), zh), [])
})

test('pageLink gives the site path of a page in each language', () => {
  assert.equal(pageLink('guide/install-proxmox.md', 'en'), '/guide/install-proxmox')
  assert.equal(pageLink('guide/install-proxmox.md', 'zh'), '/zh/guide/install-proxmox')
})

// The shape of the sidebar in .vitepress/locales/<lang>.ts.
const locale = `export const en = {
  themeConfig: {
    nav: [{ text: 'Installation', link: '/guide/nav-only' }],
    sidebar: [
      {
        text: 'Getting started',
        items: [{ text: 'Install with Docker', link: '/guide/install-docker' }],
      },
      {
        text: 'Installation',
        collapsed: false,
        items: [
          { text: 'Overview', link: '/guide/install-overview' },
          { text: 'Proxmox VE', link: '/guide/install-proxmox' },
        ],
      },
      {
        text: 'Using OmniViewPlus',
        items: [{ text: 'FAQ', link: '/guide/faq' }],
      },
    ],
  },
}`

test('sidebarGroupLinks returns the links of one sidebar group only', () => {
  assert.deepEqual(sidebarGroupLinks(locale, 'Installation'), ['/guide/install-overview', '/guide/install-proxmox'])
  assert.deepEqual(sidebarGroupLinks(locale, 'Getting started'), ['/guide/install-docker'])
})

test('sidebarGroupLinks returns null without such a group', () => {
  assert.equal(sidebarGroupLinks(locale, 'Install'), null)
  assert.equal(sidebarGroupLinks(locale.replace('sidebar:', 'other:'), 'Installation'), null)
  // An item with the same text is not a group.
  assert.equal(sidebarGroupLinks("sidebar: [{ text: 'X', items: [{ text: '安装', link: '/a' }] }]", '安装'), null)
})

// The shape of the support matrix in guide/install-overview.md.
const overview = `# Installation overview

| Platform | Hub | Status | Page |
|---|---|---|---|
| Docker | Yes | Automated tests only | [Install with Docker](/guide/install-docker) |
| Proxmox VE | Yes | Not verified | [Proxmox VE](/guide/install-proxmox) |
| Kubernetes | Yes | Verified on k3s 1.33 | [Kubernetes](/guide/install-kubernetes) |

Text that links [Proxmox VE](/guide/install-proxmox) again.
`

test('overviewStatus returns the Status cell of the row that links a page', () => {
  assert.equal(overviewStatus(overview, '/guide/install-proxmox', 'en'), 'Not verified')
  assert.equal(overviewStatus(overview, '/guide/install-kubernetes', 'en'), 'Verified on k3s 1.33')
  assert.equal(overviewStatus(overview, '/guide/install-qnap', 'en'), null)
  const zh = overview.replace('| Status |', '| 状态 |').replace('Not verified', '未验证')
  assert.equal(overviewStatus(zh, '/guide/install-proxmox', 'zh'), '未验证')
  assert.equal(overviewStatus(overview, '/guide/install-proxmox', 'zh'), null)
})

test('a Status cell that differs from the page status line is detectable', () => {
  const verified = pageStatus(page(PLATFORM_SECTIONS.en, '**Verified on Proxmox VE 9.1.**'), 'en')
  assert.equal(verified, 'Verified on Proxmox VE 9.1')
  assert.notEqual(overviewStatus(overview, '/guide/install-proxmox', 'en'), verified)
  assert.equal(pageStatus(page(PLATFORM_SECTIONS.zh, '**未验证。**'), 'zh'), '未验证')
  assert.equal(pageStatus(page(PLATFORM_SECTIONS.en, 'Works.'), 'en'), null)
})

test('withoutLinkTargets keeps link texts and drops targets only', () => {
  const site = 'See [the alerts page](./guide/alerts) and [mail](mailto:a@example.com).\r\nEnd.'
  const root = 'See [the alerts page](https://tsix2019.github.io/omniviewplus/guide/alerts) and [mail](mailto:b@example.com).\nEnd.'
  assert.equal(withoutLinkTargets(site), 'See the alerts page and mail.\nEnd.')
  assert.equal(withoutLinkTargets(site), withoutLinkTargets(root))
  // A changed link text or any other changed word is still a difference.
  assert.notEqual(withoutLinkTargets('[alerts](./a)'), withoutLinkTargets('[Alerts](./a)'))
  assert.notEqual(withoutLinkTargets('No analytics.'), withoutLinkTargets('No analytics yet.'))
})

test('pageStatus finds the status under a Verification status heading that is not the last section', () => {
  const text = ['# App', '', '## Verification status', '', '**Not verified.**', '', '## More', '', 'Text.'].join('\n')
  assert.equal(pageStatus(text, 'en'), 'Not verified')
  assert.equal(pageStatus(text.replace('**Not verified.**', 'Not verified.'), 'en'), null)
  assert.equal(pageStatus(['# 应用', '', '## 验证状态', '', '**未验证。**'].join('\n'), 'zh'), '未验证')
})

test('locale pairing: ja pages are optional but need an English page; zh-TW is not a source', () => {
  const ok = localePairing(['a.md', 'zh/a.md', 'ja/b.md'])
  assert.deepEqual(ok.problems, ['ja/b.md: no English counterpart at b.md'])
  assert.deepEqual(ok.missingJa, ['a.md'])

  // zh-TW/ is generated before every dev and build run: it is never judged
  // here (check-dist checks the built pages) and never counts as English.
  const tw = localePairing(['a.md', 'zh/a.md', 'zh-TW/a.md', 'zh-TW/c.md'])
  assert.deepEqual(tw.problems, [])
  assert.deepEqual([...tw.en], ['a.md'])
  assert.equal('zhTW' in tw, false)
})

test('locale pairing: required Japanese pages must exist', () => {
  const got = localePairing(['a.md', 'b.md', 'zh/a.md', 'zh/b.md', 'zh-TW/a.md', 'zh-TW/b.md', 'ja/a.md'], ['a.md', 'b.md'])
  assert.deepEqual(got.problems, ['ja/b.md: missing; this Japanese page is required'])
  assert.deepEqual(got.missingJa, ['b.md'])
})
