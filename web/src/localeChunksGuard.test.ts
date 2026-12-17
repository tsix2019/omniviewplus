// @vitest-environment node
import type { Rolldown } from 'vite'
import { describe, expect, it } from 'vitest'
import { localeChunkProblems } from '../locale-chunks-guard'

const ROOT = 'E:/repo/web'

interface Spec {
  isEntry?: boolean
  modules: string[]
  imports?: string[]
  dynamicImports?: string[]
}

function bundle(chunks: Record<string, Spec>): Rolldown.OutputBundle {
  const out: Record<string, unknown> = {}
  for (const [fileName, c] of Object.entries(chunks)) {
    out[fileName] = {
      type: 'chunk',
      fileName,
      isEntry: c.isEntry ?? false,
      isDynamicEntry: !c.isEntry,
      facadeModuleId: null,
      moduleIds: c.modules.map((m) => (m.startsWith('\0') ? m : `${ROOT}/${m}`)),
      imports: c.imports ?? [],
      dynamicImports: c.dynamicImports ?? [],
    }
  }
  return out as unknown as Rolldown.OutputBundle
}

function clean(): Record<string, Spec> {
  return {
    'assets/index.js': { isEntry: true, modules: ['src/main.ts'], dynamicImports: ['assets/boot-app.js'] },
    'assets/boot-app.js': {
      modules: ['src/i18n/en.json', 'src/i18n/index.ts', 'src/boot-app.ts'],
      dynamicImports: ['assets/zh-CN.js', 'assets/zh-TW.js', 'assets/ja.js'],
    },
    'assets/zh-CN.js': { modules: ['src/i18n/zh-CN.json'] },
    'assets/zh-TW.js': { modules: ['src/i18n/zh-TW.json'] },
    'assets/ja.js': { modules: ['\0rolldown/runtime.js', 'src/i18n/ja.json'] },
  }
}

describe('localeChunkProblems', () => {
  it('accepts one dynamically imported chunk per pack', () => {
    expect(localeChunkProblems(bundle(clean()), ROOT)).toEqual([])
  })

  it('refuses a pack bundled with the panel', () => {
    const c = clean()
    c['assets/boot-app.js'].modules.push('src/i18n/ja.json')
    expect(localeChunkProblems(bundle(c), ROOT)).toContain('src/i18n/ja.json is in 2 chunks, want exactly one of its own')
  })

  it('refuses a pack chunk with other modules', () => {
    const c = clean()
    c['assets/zh-CN.js'].modules.push('src/stores/auth.ts')
    expect(localeChunkProblems(bundle(c), ROOT)).toContain('assets/zh-CN.js holds src/i18n/zh-CN.json together with src/stores/auth.ts')
  })

  it('refuses a static import of a pack chunk', () => {
    const c = clean()
    c['assets/boot-app.js'].imports = ['assets/zh-TW.js']
    expect(localeChunkProblems(bundle(c), ROOT)).toContain('assets/zh-TW.js (src/i18n/zh-TW.json) is imported statically by assets/boot-app.js')
  })

  it('refuses a missing pack and one nothing loads', () => {
    const c = clean()
    delete c['assets/ja.js']
    c['assets/boot-app.js'].dynamicImports = ['assets/zh-CN.js', 'assets/zh-TW.js']
    expect(localeChunkProblems(bundle(c), ROOT)).toEqual(['src/i18n/ja.json is in 0 chunks, want exactly one of its own'])
    c['assets/boot-app.js'].dynamicImports = ['assets/zh-CN.js']
    expect(localeChunkProblems(bundle(c), ROOT)).toContain('no chunk loads assets/zh-TW.js (src/i18n/zh-TW.json) on demand')
  })
})
