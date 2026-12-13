// Verifies that the site metadata (site/meta.json) and the open-source root
// files agree with the single source of truth, proto/meta/meta.go.
// Usage: node scripts/check-meta.mjs   (run from /site; exits 1 on mismatch)
import { existsSync, readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

// Go constant name -> key in site/meta.json
export const FIELDS = {
  Name: 'name',
  Repo: 'repo',
  RepoURL: 'repoUrl',
  IssuesURL: 'issuesUrl',
  SiteURL: 'siteUrl',
  ContactEmail: 'contactEmail',
  License: 'license',
}

// Root files (relative to the repository root) that must show the contact email.
export const EMAIL_FILES = ['README.md', 'README.zh-CN.md', 'SECURITY.md', 'CODE_OF_CONDUCT.md', 'PRIVACY.md']

// parseMetaGo extracts `Name = "value"` string constants from meta.go.
export function parseMetaGo(src) {
  const out = {}
  const re = /^\s*([A-Z][A-Za-z]*)\s*=\s*"([^"]*)"\s*(?:\/\/.*)?$/gm
  for (const m of src.matchAll(re)) out[m[1]] = m[2]
  return out
}

// compare returns a list of human-readable problems; empty means in sync.
export function compare(goMeta, siteMeta) {
  const problems = []
  for (const [goName, jsonKey] of Object.entries(FIELDS)) {
    if (!(goName in goMeta)) {
      problems.push(`proto/meta/meta.go: constant ${goName} not found`)
    } else if (!(jsonKey in siteMeta)) {
      problems.push(`site/meta.json: key "${jsonKey}" not found`)
    } else if (goMeta[goName] !== siteMeta[jsonKey]) {
      problems.push(
        `${goName} mismatch: meta.go has "${goMeta[goName]}", site/meta.json "${jsonKey}" has "${siteMeta[jsonKey]}"`,
      )
    }
  }
  return problems
}

// siteBase derives the VitePress `base` from the site URL.
export function siteBase(siteUrl) {
  const p = new URL(siteUrl).pathname
  return p.endsWith('/') ? p : `${p}/`
}

// missingEmail returns the names of the given files that do not contain the email.
export function missingEmail(files, email) {
  return Object.entries(files)
    .filter(([, text]) => !text.includes(email))
    .map(([name]) => name)
}

function main() {
  const siteDir = resolve(dirname(fileURLToPath(import.meta.url)), '..')
  const repoRoot = resolve(siteDir, '..')
  const metaGoPath = resolve(repoRoot, 'proto/meta/meta.go')
  if (!existsSync(metaGoPath)) {
    console.error('check-meta: proto/meta/meta.go not found (it is created by plan 1)')
    process.exit(1)
  }
  const goMeta = parseMetaGo(readFileSync(metaGoPath, 'utf8'))
  const siteMeta = JSON.parse(readFileSync(resolve(siteDir, 'meta.json'), 'utf8'))
  const problems = compare(goMeta, siteMeta)

  if (siteMeta.siteUrl && siteBase(siteMeta.siteUrl) !== '/omniviewplus/') {
    problems.push(`site base is "${siteBase(siteMeta.siteUrl)}", expected "/omniviewplus/"`)
  }

  const files = {}
  for (const name of EMAIL_FILES) {
    const p = resolve(repoRoot, name)
    if (!existsSync(p)) problems.push(`${name}: file not found`)
    else files[name] = readFileSync(p, 'utf8')
  }
  if (goMeta.ContactEmail) {
    for (const name of missingEmail(files, goMeta.ContactEmail)) {
      problems.push(`${name}: contact email ${goMeta.ContactEmail} not found`)
    }
  }

  if (problems.length > 0) {
    for (const p of problems) console.error(`check-meta: ${p}`)
    process.exit(1)
  }
  console.log(`check-meta: OK (${Object.keys(FIELDS).length} fields, ${EMAIL_FILES.length} root files)`)
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) main()
