import type { Plugin, Rolldown } from 'vite'
import { moduleKey } from './public-status-guard.ts'

// Build gate for the panel's message packs (phase 6 spec, section 5, item
// 11): English is bundled with the panel; every other pack is a chunk of its
// own that only a dynamic import reaches (src/i18n/index.ts, LOADERS), so a
// user downloads English and their own language only. Virtual modules (a
// bundler runtime) may sit next to a pack.
export const LAZY_PACKS = ['src/i18n/zh-CN.json', 'src/i18n/zh-TW.json', 'src/i18n/ja.json']

export function localeChunkProblems(bundle: Rolldown.OutputBundle, root: string): string[] {
  const chunks = Object.values(bundle).filter((c): c is Rolldown.OutputChunk => c.type === 'chunk')
  const problems: string[] = []
  for (const pack of LAZY_PACKS) {
    const holders = chunks.filter((c) => c.moduleIds.some((id) => moduleKey(id, root) === pack))
    if (holders.length !== 1) {
      problems.push(`${pack} is in ${holders.length} chunks, want exactly one of its own`)
      continue
    }
    const chunk = holders[0]
    const others = chunk.moduleIds.map((id) => moduleKey(id, root)).filter((k) => k !== pack && !k.startsWith('\0'))
    if (others.length > 0) problems.push(`${chunk.fileName} holds ${pack} together with ${others.join(', ')}`)
    const statics = chunks.filter((c) => c.imports.includes(chunk.fileName)).map((c) => c.fileName)
    if (statics.length > 0) problems.push(`${chunk.fileName} (${pack}) is imported statically by ${statics.join(', ')}`)
    if (!chunks.some((c) => c.dynamicImports.includes(chunk.fileName))) {
      problems.push(`no chunk loads ${chunk.fileName} (${pack}) on demand`)
    }
  }
  return problems
}

export function localeChunksGuard(): Plugin {
  let root = ''
  return {
    name: 'ovp-locale-chunks-guard',
    apply: 'build',
    configResolved(config) {
      root = config.root
    },
    generateBundle(_options, bundle) {
      const problems = localeChunkProblems(bundle, root)
      if (problems.length > 0) this.error(`the message packs would not load on demand:\n  ${problems.join('\n  ')}`)
      this.info('the message packs other than English load on demand, one chunk each')
    },
  }
}
