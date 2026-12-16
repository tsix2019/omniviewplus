// The fixed structure of the platform installation pages (phase 3 spec,
// section 6), used by check-docs.mjs. Every platform page has the same
// sections in the same order, and states its verification status in a fixed
// form, so that nobody can blur "not verified" into something that sounds
// better.

// Installation pages that are not about one platform. Every other
// guide/install-<name>.md is a platform page and must be listed in
// PLATFORM_PAGES in check-docs.mjs.
export const GENERIC_INSTALL_PAGES = ['guide/install-docker.md', 'guide/install-script.md', 'guide/install-overview.md']

// The level-2 sections every platform page has, in this order. A page may
// have more sections, level 2 or 3, between them.
export const PLATFORM_SECTIONS = {
  en: ['Supported versions', 'Install', 'Configuration', 'Upgrade', 'Uninstall', 'Known limitations', 'Verification status'],
  zh: ['适用版本', '安装步骤', '配置', '升级', '卸载', '已知限制', '验证状态'],
}

// The first line under the last section.
export const STATUS_LINE = {
  en: { re: /^\*\*(Not verified|Verified on \S.*)\.\*\*$/, text: '**Not verified.** or **Verified on <device/version>.**' },
  zh: { re: /^\*\*(未验证|已在 \S.* 实测)。\*\*$/, text: '**未验证。** or **已在 <型号/版本> 实测。**' },
}

// scan splits a Markdown text into the lines outside fenced code blocks and
// HTML comments, as [line number, text] pairs, and the fenced code blocks,
// each with its fence lines and indentation. A fence closes with at least as
// many of the same character it opened with, so a ```` block may contain
// ``` lines.
function scan(text) {
  const raw = text.split(/\r?\n/)
  const body = []
  const blocks = []
  let fence = ''
  let block = []
  let comment = false
  raw.forEach((line, i) => {
    const m = /^\s*(`{3,}|~{3,})/.exec(line)
    if (fence) {
      block.push(line)
      if (m && m[1][0] === fence[0] && m[1].length >= fence.length && line.trim() === m[1]) {
        blocks.push(block.join('\n'))
        fence = ''
      }
      return
    }
    if (comment || line.includes('<!--')) {
      // Keep what lies outside the comment markers on this line.
      let rest = ''
      let t = line
      while (t !== '') {
        if (comment) {
          const end = t.indexOf('-->')
          if (end < 0) break
          comment = false
          t = t.slice(end + 3)
        } else {
          const start = t.indexOf('<!--')
          if (start < 0) {
            rest += t
            break
          }
          rest += t.slice(0, start)
          comment = true
          t = t.slice(start + 4)
        }
      }
      body.push([i, rest])
      return
    }
    if (m) {
      fence = m[1]
      block = [line]
      return
    }
    body.push([i, line])
  })
  return { raw, body, blocks }
}

// codeBlocks returns the fenced code blocks of a Markdown text.
export function codeBlocks(text) {
  return scan(text).blocks
}

// status returns the verification status line under the last section, without
// its asterisks and final full stop, or null when it is missing or malformed.
function status(text, lang) {
  const { raw, body } = scan(text)
  const last = PLATFORM_SECTIONS[lang][PLATFORM_SECTIONS[lang].length - 1]
  const heading = body.find(([, line]) => headingTitle(line) === last)
  // The first non-empty line of the page after the heading, code included,
  // so that a code block in front of the status line does not hide it.
  const first = heading && raw.slice(heading[0] + 1).find((line) => line.trim() !== '')
  const m = first && STATUS_LINE[lang].re.exec(first.trim())
  return m ? m[1] : null
}

// headingTitle returns the title of a level-2 heading without a custom
// anchor such as {#uninstall}, or null for any other line.
function headingTitle(line) {
  const m = /^## (.+?)\s*(\{#[^}]*\})?\s*$/.exec(line)
  return m ? m[1] : null
}

// platformPageProblems returns what is wrong with the structure of a platform
// page in language lang ('en' or 'zh'); an empty list when nothing is.
export function platformPageProblems(text, lang) {
  const want = PLATFORM_SECTIONS[lang]
  const problems = []
  const got = scan(text)
    .body.map(([, line]) => headingTitle(line))
    .filter((t) => t !== null && want.includes(t))
  if (got.join('|') !== want.join('|')) {
    problems.push(
      `a platform page needs the sections ${want.map((s) => `"## ${s}"`).join(', ')} in this order ` +
        `(found: ${got.length > 0 ? got.join(', ') : 'none'})`,
    )
  }
  if (status(text, lang) === null) {
    problems.push(`the first line under "## ${want[want.length - 1]}" must be ${STATUS_LINE[lang].text}`)
  }
  return problems
}

// pairProblems compares the English and the Chinese version of a platform
// page (spec 6): their code blocks must be identical, byte for byte, and
// both must state the same verification status. The device in a
// "Verified on" line is written in each language, so only verified versus
// not verified is compared. A missing or malformed status line is left to
// platformPageProblems.
export function pairProblems(enText, zhText) {
  const problems = []
  const en = codeBlocks(enText)
  const zh = codeBlocks(zhText)
  const rule = '(spec 6: code blocks are identical in both languages)'
  if (en.length !== zh.length) {
    problems.push(`has ${zh.length} code blocks, the English page has ${en.length} ${rule}`)
  } else {
    en.forEach((b, i) => {
      if (zh[i] !== b) problems.push(`code block ${i + 1} differs from the English page ${rule}`)
    })
  }
  const enStatus = status(enText, 'en')
  const zhStatus = status(zhText, 'zh')
  if (enStatus !== null && zhStatus !== null && (enStatus === 'Not verified') !== (zhStatus === '未验证')) {
    problems.push(`the verification status ("${zhStatus}") does not match the English page ("${enStatus}")`)
  }
  return problems
}

// unlistedInstallPages returns the guide/install-<name>.md pages among pages
// (English paths) that are neither generic nor listed as platform pages.
export function unlistedInstallPages(pages, listed) {
  return pages
    .filter((p) => /^guide\/install-[a-z0-9-]+\.md$/.test(p))
    .filter((p) => !GENERIC_INSTALL_PAGES.includes(p) && !listed.includes(p))
    .sort()
}

// pageLink returns the site path of a page given by its English path, such
// as guide/install-proxmox.md: /guide/install-proxmox in English and
// /zh/guide/install-proxmox in Chinese.
export function pageLink(page, lang) {
  return `${lang === 'zh' ? '/zh/' : '/'}${page.replace(/\.md$/, '')}`
}

// sidebarGroupLinks returns the links of the sidebar group titled title, in
// order, from the source of a locale file (.vitepress/locales/<lang>.ts), or
// null when its sidebar has no such group. A group is an object whose first
// key is its text and which has an items array; its items are flat objects.
export function sidebarGroupLinks(source, title) {
  const start = source.indexOf('sidebar:')
  if (start < 0) return null
  const escaped = title.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const m = new RegExp(`\\{\\s*text:\\s*'${escaped}',[^{}\\]]*?items:\\s*\\[([^\\]]*)\\]`).exec(source.slice(start))
  return m ? [...m[1].matchAll(/link:\s*'([^']*)'/g)].map((l) => l[1]) : null
}

// pageStatus returns the verification status of a platform page, without its
// asterisks and final full stop ("Not verified", "已在 X 实测"), or null when
// the status line is missing or malformed (reported by platformPageProblems).
export function pageStatus(text, lang) {
  return status(text, lang)
}

// The header of the column of the overview's support matrix that repeats
// each platform page's verification status.
const STATUS_COLUMN = { en: 'Status', zh: '状态' }

// overviewStatus returns the Status cell of the table row of an overview page
// whose last cell links link, or null when no table row with a Status column
// links it there.
export function overviewStatus(text, link, lang) {
  let col = -1
  for (const [, line] of scan(text).body) {
    if (!line.trim().startsWith('|')) {
      col = -1
      continue
    }
    const cells = line.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((c) => c.trim())
    if (col === -1) {
      col = cells.indexOf(STATUS_COLUMN[lang])
      if (col < 0) col = -2 // a table without a Status column
      continue
    }
    if (col >= 0 && cells[cells.length - 1].includes(`](${link})`)) return cells[col] ?? null
  }
  return null
}

// withoutLinkTargets replaces every Markdown link [text](target) by its text,
// with line endings normalised. check-docs.mjs uses it to require that the root
// PRIVACY.md and the site's privacy page differ in link targets only.
export function withoutLinkTargets(text) {
  return text.replace(/\r\n/g, '\n').replace(/\[([^\]]*)\]\([^)\s]*\)/g, '$1')
}

// Language pairing of the site's Markdown pages. paths are relative to the
// site directory with forward slashes. English pages live at the root, the
// other languages in zh/, zh-TW/ and ja/. Chinese pairs with English both
// ways; zh-TW mirrors zh exactly (it is generated from it); a Japanese page
// must translate an English one, but English pages without a Japanese page
// are only reported as `missingJa` (a warning, not a problem), except the
// pages listed in requiredJa, which must exist in Japanese.
export const LOCALE_DIRS = ['zh/', 'zh-TW/', 'ja/']

export function localePairing(paths, requiredJa = []) {
  const inLocale = (dir) => new Set(paths.filter((p) => p.startsWith(dir)).map((p) => p.slice(dir.length)))
  const en = new Set(paths.filter((p) => !LOCALE_DIRS.some((d) => p.startsWith(d))))
  const zh = inLocale('zh/')
  const zhTW = inLocale('zh-TW/')
  const ja = inLocale('ja/')
  const problems = []
  for (const p of en) if (!zh.has(p)) problems.push(`${p}: no Chinese counterpart at zh/${p}`)
  for (const p of zh) if (!en.has(p)) problems.push(`zh/${p}: no English counterpart at ${p}`)
  for (const p of zh) if (!zhTW.has(p)) problems.push(`zh-TW/${p}: missing; run pnpm run zh-tw:pages`)
  for (const p of zhTW) if (!zh.has(p)) problems.push(`zh-TW/${p}: stale; run pnpm run zh-tw:pages`)
  for (const p of ja) if (!en.has(p)) problems.push(`ja/${p}: no English counterpart at ${p}`)
  for (const p of requiredJa) if (!ja.has(p)) problems.push(`ja/${p}: missing; this Japanese page is required`)
  const missingJa = [...en].filter((p) => !ja.has(p)).sort()
  return { en, zh, zhTW, ja, problems, missingJa }
}
