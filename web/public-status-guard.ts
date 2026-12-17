import { posix } from 'node:path'
import type { Plugin, Rolldown } from 'vite'

// Build gate for the public status page (src/public-status). It must load no
// panel code: on a custom domain the hub serves nothing else, and a visitor
// must not download the panel. Starting from the entry chunk (src/main.ts) and
// the chunk of src/public-status/boot.ts, every chunk they import, statically or
// at run time, may contain only the modules allowed below. The single edge
// left out is the entry's dynamic import of the panel chunk (src/boot-app.ts).

const ENTRY = 'src/main.ts'
const PUBLIC = 'src/public-status/boot.ts'
const PANEL = 'src/boot-app.ts'

const ALLOWED: RegExp[] = [
  // The page shell: Vite builds the entry chunk from index.html, which loads
  // src/main.ts.
  /^index\.html$/,
  /^src\/public-status\//,
  /^src\/main\.ts$/,
  /^src\/styles\/(tokens|base)\.css$/,
  // Vue's runtime from the root node_modules (pnpm keeps it under .pnpm): the
  // `vue` package resolves to its runtime-only build.
  /^node_modules\/(\.pnpm\/[^/]+\/node_modules\/)?@vue\/(runtime-dom|runtime-core|reactivity|shared)\/dist\/\2\.esm-bundler\.js$/,
  /^node_modules\/(\.pnpm\/[^/]+\/node_modules\/)?vue\/dist\/vue\.runtime\.esm-bundler\.js$/,
  // Vite's dynamic-import preload helper and module-preload polyfill.
  /^\0vite\/(preload-helper|modulepreload-polyfill)\.js$/,
]

// moduleKey turns a module id into a normalized path relative to root with
// forward slashes and no query; virtual ids keep their \0 prefix.
export function moduleKey(id: string, root: string): string {
  const slashed = id.replaceAll('\\', '/').replace(/\?.*$/, '')
  const path = slashed.startsWith('\0') ? slashed : posix.normalize(slashed)
  const base = posix.normalize(root.replaceAll('\\', '/')).replace(/\/$/, '') + '/'
  return path.toLowerCase().startsWith(base.toLowerCase()) ? path.slice(base.length) : path
}

// allowed: a node_modules directory anywhere but at the root is refused, so
// a package placed under src/public-status/ cannot pass as public code.
function allowed(key: string): boolean {
  if (!key.startsWith('node_modules/') && /(^|\/)node_modules\//.test(key)) return false
  return ALLOWED.some((re) => re.test(key))
}

// publicStatusBundleProblems walks the chunks the public status page can load
// and returns what is wrong with them; loaded receives their file names.
export function publicStatusBundleProblems(bundle: Rolldown.OutputBundle, root: string, loaded: Set<string> = new Set()): string[] {
  const chunks = Object.values(bundle).filter((c): c is Rolldown.OutputChunk => c.type === 'chunk')
  const facade = (c: Rolldown.OutputChunk) => (c.facadeModuleId ? moduleKey(c.facadeModuleId, root) : '')
  const entry = chunks.find((c) => c.isEntry && c.moduleIds.some((id) => moduleKey(id, root) === ENTRY))
  const pub = chunks.find((c) => facade(c) === PUBLIC)
  const panel = chunks.find((c) => facade(c) === PANEL)
  const problems: string[] = []
  if (!entry) problems.push(`no entry chunk contains ${ENTRY}`)
  if (!pub) problems.push(`no chunk is built from ${PUBLIC}`)
  if (!entry || !pub) return problems

  const seen = loaded
  const queue: Rolldown.OutputChunk[] = [entry, pub]
  while (queue.length > 0) {
    const chunk = queue.shift()!
    if (seen.has(chunk.fileName)) continue
    seen.add(chunk.fileName)
    for (const id of chunk.moduleIds) {
      const key = moduleKey(id, root)
      if (!allowed(key)) problems.push(`${chunk.fileName} (loaded by the public status page) contains ${key}`)
    }
    // Only the entry's run-time import of the panel chunk is left out: a
    // static import would load the panel on every page.
    const skip = chunk === entry && panel ? panel.fileName : null
    for (const file of [...chunk.imports, ...chunk.dynamicImports.filter((f) => f !== skip)]) {
      const next = bundle[file]
      if (!next || next.type !== 'chunk') problems.push(`${chunk.fileName} imports ${file}, which is not in the bundle`)
      else queue.push(next)
    }
  }
  return problems
}

export function publicStatusGuard(): Plugin {
  let root = ''
  return {
    name: 'ovp-public-status-guard',
    apply: 'build',
    configResolved(config) {
      root = config.root
    },
    generateBundle(_options, bundle) {
      const loaded = new Set<string>()
      const problems = publicStatusBundleProblems(bundle, root, loaded)
      if (problems.length > 0) this.error(`the public status page would load panel code:\n  ${problems.join('\n  ')}`)
      this.info(`the public status page loads ${[...loaded].sort().join(', ')}`)
    },
  }
}
