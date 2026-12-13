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

// lines returns the lines of a Markdown text outside fenced code blocks, as
// [line number, text] pairs. A fence closes with at least as many of the
// same character it opened with, so a ```` block may contain ``` lines.
function lines(text) {
  const out = []
  let fence = ''
  text.split(/\r?\n/).forEach((line, i) => {
    const m = /^\s*(`{3,}|~{3,})/.exec(line)
    if (fence) {
      if (m && m[1][0] === fence[0] && m[1].length >= fence.length && line.trim() === m[1]) fence = ''
      return
    }
    if (m) {
      fence = m[1]
      return
    }
    out.push([i, line])
  })
  return out
}

// platformPageProblems returns what is wrong with the structure of a platform
// page in language lang ('en' or 'zh'); an empty list when nothing is.
export function platformPageProblems(text, lang) {
  const want = PLATFORM_SECTIONS[lang]
  const body = lines(text)
  // Level-2 headings, without a custom anchor such as {#uninstall}.
  const h2 = []
  body.forEach(([, line], k) => {
    const m = /^## (.+?)\s*(\{#[^}]*\})?\s*$/.exec(line)
    if (m) h2.push({ title: m[1], k })
  })
  const problems = []
  const got = h2.map((h) => h.title).filter((t) => want.includes(t))
  if (got.join('|') !== want.join('|')) {
    problems.push(
      `a platform page needs the sections ${want.map((s) => `"## ${s}"`).join(', ')} in this order ` +
        `(found: ${got.length > 0 ? got.join(', ') : 'none'})`,
    )
  }
  const last = want[want.length - 1]
  const heading = h2.find((h) => h.title === last)
  const first = heading && body.slice(heading.k + 1).find(([, line]) => line.trim() !== '')
  if (!first || !STATUS_LINE[lang].re.test(first[1].trim())) {
    problems.push(`the first line under "## ${last}" must be ${STATUS_LINE[lang].text}`)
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
