// @vitest-environment node
import { readdirSync, readFileSync } from 'node:fs'
import { join, posix, relative, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import ts from 'typescript'
import { describe, expect, it } from 'vitest'
import { parse as parseSfc } from 'vue/compiler-sfc'

// The public page must not pull in the panel. Every module it references must
// be vue, a file inside this directory, or (type-only, erased by the compiler)
// the generated API types. The build-time gate is public-status-guard.ts; this
// test catches the same mistakes earlier and with a file name.
const DIR = fileURLToPath(new URL('.', import.meta.url))

function sources(dir = DIR): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = join(dir, e.name)
    if (e.isDirectory()) return sources(p)
    return /\.(ts|vue|css)$/.test(e.name) && !e.name.endsWith('.test.ts') ? [p] : []
  })
}

interface Ref {
  spec: string
  typeOnly: boolean
}

// checkSpec returns a problem for a module reference of the file at rel (a
// path relative to this directory, with forward slashes), or null.
function checkSpec(rel: string, { spec, typeOnly }: Ref): string | null {
  if (spec.startsWith('.')) {
    const target = posix.normalize(posix.join(posix.dirname(rel), spec))
    return target.startsWith('../') || target === '..' ? `${rel} imports ${spec}, outside public-status/` : null
  }
  if (spec === 'vue') return null
  if (typeOnly && spec.startsWith('@/api/')) return null
  return `${rel} imports ${spec}${typeOnly ? ' (type only)' : ''}`
}

function scriptRefs(rel: string, code: string): { refs: Ref[]; problems: string[] } {
  const refs: Ref[] = []
  const problems: string[] = []
  const sf = ts.createSourceFile(rel, code, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const visit = (node: ts.Node): void => {
    if (ts.isImportDeclaration(node) && ts.isStringLiteral(node.moduleSpecifier)) {
      refs.push({ spec: node.moduleSpecifier.text, typeOnly: node.importClause?.isTypeOnly === true })
    } else if (ts.isExportDeclaration(node) && node.moduleSpecifier && ts.isStringLiteral(node.moduleSpecifier)) {
      refs.push({ spec: node.moduleSpecifier.text, typeOnly: node.isTypeOnly })
    } else if (ts.isImportTypeNode(node) && ts.isLiteralTypeNode(node.argument) && ts.isStringLiteral(node.argument.literal)) {
      refs.push({ spec: node.argument.literal.text, typeOnly: true })
    } else if (ts.isImportEqualsDeclaration(node)) {
      problems.push(`${rel} uses import = require`)
    } else if (ts.isCallExpression(node) && node.expression.kind === ts.SyntaxKind.ImportKeyword) {
      problems.push(`${rel} uses a dynamic import`)
    } else if (ts.isCallExpression(node) && ts.isIdentifier(node.expression) && node.expression.text === 'require') {
      problems.push(`${rel} calls require`)
    } else if (ts.isPropertyAccessExpression(node) && ts.isMetaProperty(node.expression) && node.expression.keywordToken === ts.SyntaxKind.ImportKeyword && node.name.text.startsWith('glob')) {
      problems.push(`${rel} uses import.meta.${node.name.text}`)
    }
    ts.forEachChild(node, visit)
  }
  visit(sf)
  return { refs, problems }
}

function cssRefs(code: string): Ref[] {
  const plain = code.replace(/\/\*[\s\S]*?\*\//g, '')
  return [...plain.matchAll(/@import\s+(?:url\(\s*)?['"]?([^'")\s;]+)/gi)].map((m) => ({ spec: m[1]!, typeOnly: false }))
}

// problemsIn checks one file of this directory; rel uses forward slashes.
function problemsIn(rel: string, code: string): { refs: Ref[]; problems: string[] } {
  const problems: string[] = []
  const refs: Ref[] = []
  const addScript = (src: string) => {
    const r = scriptRefs(rel, src)
    refs.push(...r.refs)
    problems.push(...r.problems)
  }
  if (rel.endsWith('.css')) refs.push(...cssRefs(code))
  else if (rel.endsWith('.vue')) {
    const { descriptor, errors } = parseSfc(code, { filename: rel })
    if (errors.length > 0) problems.push(`${rel} does not parse`)
    for (const block of [descriptor.script, descriptor.scriptSetup]) if (block) addScript(block.content)
    for (const style of descriptor.styles) refs.push(...cssRefs(style.content))
    // A block can also load its content from another file (src="…").
    for (const block of [descriptor.template, descriptor.script, descriptor.scriptSetup, ...descriptor.styles]) {
      if (block?.src) refs.push({ spec: block.src, typeOnly: false })
    }
  } else addScript(code)
  if (/v-html|innerHTML|outerHTML|insertAdjacentHTML|document\.write/.test(code)) problems.push(`${rel} writes HTML`)
  for (const ref of refs) {
    const p = checkSpec(rel, ref)
    if (p) problems.push(p)
  }
  return { refs, problems }
}

describe('public-status isolation', () => {
  it('references nothing outside this directory but vue and the API types', () => {
    const files = sources()
    expect(files.length).toBeGreaterThanOrEqual(7)
    const all: Ref[] = []
    const problems: string[] = []
    for (const file of files) {
      const rel = relative(DIR, file).split(sep).join('/')
      const r = problemsIn(rel, readFileSync(file, 'utf8'))
      all.push(...r.refs)
      problems.push(...r.problems)
    }
    expect(problems).toEqual([])
    // The scan really parsed the sources (it would pass on empty input).
    for (const spec of ['vue', './PublicStatusApp.vue', './public.css', './messages.en.json', '@/api/types']) {
      expect(all.map((r) => r.spec), spec).toContain(spec)
    }
  })

  it('catches every way out of the directory', () => {
    const bad: Array<[string, string]> = [
      ['boot.ts', "import { i18n } from '../i18n'"],
      ['boot.ts', "import './../styles/glass.css'"],
      ['sub/x.ts', "import { a } from '../../stores/auth'"],
      ['boot.ts', "import { Schemas } from '@/api/types'"],
      ['boot.ts', "import type { User } from '@/stores/auth'"],
      ['boot.ts', "import { createRouter } from 'vue-router'"],
      ['boot.ts', "export { i18n } from '../i18n'"],
      ['boot.ts', "type T = import('../router').X"],
      ['boot.ts', "void import('./detect')"],
      ['boot.ts', "const m = import.meta.glob('../views/*.vue')"],
      ['boot.ts', "const r = require('./x')"],
      ['A.vue', "<script setup lang=\"ts\">\nimport App from '../App.vue'\n</script>"],
      ['A.vue', "<template><p v-html=\"x\" /></template>"],
      ['A.vue', "<style>\n@import '../styles/p2.css';\n</style>"],
      ['A.vue', '<script src="../stores/auth.ts"></script>'],
      ['A.vue', '<script lang="ts" src="@/router"></script>'],
      ['A.vue', '<style src="../styles/glass.css"></style>'],
      ['A.vue', '<template src="../App.vue"></template>'],
      ['public.css', "@import url('../styles/glass.css');"],
      ['public.css', '@import "https://example.com/x.css";'],
    ]
    for (const [rel, code] of bad) expect(problemsIn(rel, code).problems, `${rel}: ${code}`).not.toEqual([])

    const good: Array<[string, string]> = [
      ['boot.ts', "import { createApp } from 'vue'\nimport './public.css'"],
      ['sub/x.ts', "import { a } from '../api'"],
      ['boot.ts', "import type { Schemas } from '@/api/types'\n// a comment saying import('../router') and from '../i18n'"],
      ['public.css', "/* @import '../styles/glass.css'; */\n.x { color: red }"],
      ['A.vue', '<script src="./api.ts"></script>\n<style src="./public.css"></style>'],
    ]
    for (const [rel, code] of good) expect(problemsIn(rel, code).problems, `${rel}: ${code}`).toEqual([])
  })
})
