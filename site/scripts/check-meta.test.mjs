import assert from 'node:assert/strict'
import { test } from 'node:test'
import { compare, missingEmail, parseMetaGo, siteBase } from './check-meta.mjs'

const META_GO = `package meta

const (
	Name         = "OmniViewPlus"
	Repo         = "tsix2019/omniviewplus"
	RepoURL      = "https://github.com/tsix2019/omniviewplus"
	IssuesURL    = "https://github.com/tsix2019/omniviewplus/issues"
	SiteURL      = "https://tsix2019.github.io/omniviewplus/"
	ContactEmail = "tsix2019@gmail.com" // single definition
	License      = "Apache-2.0"
)

var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)
`

const SITE_META = {
  name: 'OmniViewPlus',
  repo: 'tsix2019/omniviewplus',
  repoUrl: 'https://github.com/tsix2019/omniviewplus',
  issuesUrl: 'https://github.com/tsix2019/omniviewplus/issues',
  siteUrl: 'https://tsix2019.github.io/omniviewplus/',
  contactEmail: 'tsix2019@gmail.com',
  license: 'Apache-2.0',
}

test('parseMetaGo reads string constants, including ones with trailing comments', () => {
  const m = parseMetaGo(META_GO)
  assert.equal(m.Name, 'OmniViewPlus')
  assert.equal(m.RepoURL, 'https://github.com/tsix2019/omniviewplus')
  assert.equal(m.SiteURL, 'https://tsix2019.github.io/omniviewplus/')
  assert.equal(m.ContactEmail, 'tsix2019@gmail.com')
  assert.equal(m.License, 'Apache-2.0')
})

test('compare returns no problems when meta.go and meta.json agree', () => {
  assert.deepEqual(compare(parseMetaGo(META_GO), SITE_META), [])
})

test('compare reports a changed email', () => {
  const problems = compare(parseMetaGo(META_GO), { ...SITE_META, contactEmail: 'someone@example.com' })
  assert.equal(problems.length, 1)
  assert.match(problems[0], /ContactEmail mismatch/)
})

test('compare reports a missing Go constant and a missing JSON key', () => {
  const goMeta = parseMetaGo(META_GO.replace(/^\s*SiteURL.*$/m, ''))
  const { license, ...withoutLicense } = SITE_META
  const problems = compare(goMeta, withoutLicense)
  assert.deepEqual(problems, [
    'proto/meta/meta.go: constant SiteURL not found',
    'site/meta.json: key "license" not found',
  ])
})

test('siteBase derives the VitePress base path', () => {
  assert.equal(siteBase('https://tsix2019.github.io/omniviewplus/'), '/omniviewplus/')
  assert.equal(siteBase('https://tsix2019.github.io/omniviewplus'), '/omniviewplus/')
  assert.equal(siteBase('https://docs.example.com/'), '/')
})

test('missingEmail lists files that do not contain the email', () => {
  const files = { 'README.md': 'mail tsix2019@gmail.com', 'SECURITY.md': 'no address here' }
  assert.deepEqual(missingEmail(files, 'tsix2019@gmail.com'), ['SECURITY.md'])
})
