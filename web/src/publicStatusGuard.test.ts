// @vitest-environment node
import type { Rolldown } from 'vite'
import { describe, expect, it } from 'vitest'
import { publicStatusBundleProblems } from '../public-status-guard'

const ROOT = 'E:/repo/web'
const VUE = [
  `${ROOT}/node_modules/.pnpm/@vue+shared@3.5.47/node_modules/@vue/shared/dist/shared.esm-bundler.js`,
  `${ROOT}/node_modules/.pnpm/@vue+reactivity@3.5.47/node_modules/@vue/reactivity/dist/reactivity.esm-bundler.js`,
  `${ROOT}/node_modules/.pnpm/@vue+runtime-core@3.5.47/node_modules/@vue/runtime-core/dist/runtime-core.esm-bundler.js`,
  `${ROOT}/node_modules/.pnpm/@vue+runtime-dom@3.5.47/node_modules/@vue/runtime-dom/dist/runtime-dom.esm-bundler.js`,
  `${ROOT}/node_modules/.pnpm/vue@3.5.47/node_modules/vue/dist/vue.runtime.esm-bundler.js`,
]

interface Spec {
  isEntry?: boolean
  facade?: string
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
      facadeModuleId: c.facade ? `${ROOT}/${c.facade}` : null,
      moduleIds: c.modules.map((m) => (m.startsWith('\0') || m.includes(':/') ? m : `${ROOT}/${m}`)),
      imports: c.imports ?? [],
      dynamicImports: c.dynamicImports ?? [],
    }
  }
  out['assets/index.css'] = { type: 'asset', fileName: 'assets/index.css' }
  return out as unknown as Rolldown.OutputBundle
}

function clean(): Record<string, Spec> {
  return {
    'assets/index.js': {
      isEntry: true,
      facade: 'index.html',
      modules: ['\0vite/modulepreload-polyfill.js', 'src/public-status/detect.ts', 'src/styles/tokens.css', 'src/styles/base.css', '\0vite/preload-helper.js', 'src/main.ts', 'index.html'],
      dynamicImports: ['assets/boot-app.js', 'assets/boot.js'],
    },
    'assets/boot.js': {
      facade: 'src/public-status/boot.ts',
      modules: ['src/public-status/messages.en.json', 'src/public-status/PublicStatusApp.vue?vue&type=script&setup=true&lang.ts', 'src/public-status/PublicStatusApp.vue', 'src/public-status/public.css', 'src/public-status/boot.ts'],
      imports: ['assets/runtime-dom.js'],
    },
    'assets/runtime-dom.js': { modules: [...VUE] },
    'assets/boot-app.js': {
      facade: 'src/boot-app.ts',
      modules: ['src/i18n/index.ts', 'src/stores/auth.ts', 'src/boot-app.ts'],
      imports: ['assets/runtime-dom.js', 'assets/index.js'],
      dynamicImports: ['assets/OverviewView.js'],
    },
    'assets/OverviewView.js': { modules: ['src/views/OverviewView.vue'], imports: ['assets/index.js'] },
  }
}

const problems = (chunks: Record<string, Spec>) => publicStatusBundleProblems(bundle(chunks), ROOT)

describe('publicStatusBundleProblems', () => {
  it('accepts the entry and the public chunk built from their own modules and Vue', () => {
    expect(problems(clean())).toEqual([])
  })

  it('accepts Windows paths', () => {
    const b = bundle(clean())
    for (const c of Object.values(b)) if (c.type === 'chunk') c.moduleIds = c.moduleIds.map((m) => m.replaceAll('/', '\\'))
    for (const c of Object.values(b)) if (c.type === 'chunk' && c.facadeModuleId) c.facadeModuleId = c.facadeModuleId.replaceAll('/', '\\')
    expect(publicStatusBundleProblems(b, ROOT.replaceAll('/', '\\'))).toEqual([])
  })

  it('refuses panel code in the entry chunk', () => {
    const c = clean()
    c['assets/index.js']!.modules.push('src/i18n/index.ts', 'src/i18n/en.json')
    expect(problems(c)).toEqual([
      'assets/index.js (loaded by the public status page) contains src/i18n/index.ts',
      'assets/index.js (loaded by the public status page) contains src/i18n/en.json',
    ])
  })

  it('refuses panel code the public chunk imports, statically or at run time', () => {
    const c = clean()
    c['assets/boot.js']!.imports!.push('assets/auth.js')
    c['assets/boot.js']!.dynamicImports = ['assets/OverviewView.js']
    c['assets/auth.js'] = { modules: ['src/stores/auth.ts'] }
    expect(problems(c)).toEqual([
      'assets/auth.js (loaded by the public status page) contains src/stores/auth.ts',
      'assets/OverviewView.js (loaded by the public status page) contains src/views/OverviewView.vue',
    ])
  })

  it('refuses other libraries next to the Vue runtime', () => {
    const c = clean()
    c['assets/runtime-dom.js']!.modules.push(`${ROOT}/node_modules/.pnpm/vue-router@5.0.0/node_modules/vue-router/dist/vue-router.mjs`, `${ROOT}/node_modules/.pnpm/vue@3.5.47/node_modules/vue/dist/vue.esm-bundler.js`)
    expect(problems(c)).toEqual([
      'assets/runtime-dom.js (loaded by the public status page) contains node_modules/.pnpm/vue-router@5.0.0/node_modules/vue-router/dist/vue-router.mjs',
      'assets/runtime-dom.js (loaded by the public status page) contains node_modules/.pnpm/vue@3.5.47/node_modules/vue/dist/vue.esm-bundler.js',
    ])
  })

  it('normalizes dot segments and refuses node_modules outside the root one', () => {
    const c = clean()
    c['assets/boot.js']!.modules.push(
      'src/public-status/../stores/auth.ts',
      'src/public-status/node_modules/x/index.js',
      'src/node_modules/@vue/shared/dist/shared.esm-bundler.js',
      'node_modules/../src/router.ts',
      'E:/elsewhere/node_modules/vue/dist/vue.runtime.esm-bundler.js',
    )
    expect(problems(c)).toEqual([
      'assets/boot.js (loaded by the public status page) contains src/stores/auth.ts',
      'assets/boot.js (loaded by the public status page) contains src/public-status/node_modules/x/index.js',
      'assets/boot.js (loaded by the public status page) contains src/node_modules/@vue/shared/dist/shared.esm-bundler.js',
      'assets/boot.js (loaded by the public status page) contains src/router.ts',
      'assets/boot.js (loaded by the public status page) contains E:/elsewhere/node_modules/vue/dist/vue.runtime.esm-bundler.js',
    ])
  })

  it('skips only the panel branch of the entry', () => {
    const c = clean()
    c['assets/index.js']!.dynamicImports!.push('assets/extra.js')
    c['assets/extra.js'] = { modules: ['src/router.ts'] }
    expect(problems(c)).toEqual(['assets/extra.js (loaded by the public status page) contains src/router.ts'])
  })

  it('walks a static import of the panel chunk by the entry', () => {
    const c = clean()
    c['assets/index.js']!.imports = ['assets/boot-app.js']
    expect(problems(c)).toEqual([
      'assets/boot-app.js (loaded by the public status page) contains src/i18n/index.ts',
      'assets/boot-app.js (loaded by the public status page) contains src/stores/auth.ts',
      'assets/boot-app.js (loaded by the public status page) contains src/boot-app.ts',
      'assets/OverviewView.js (loaded by the public status page) contains src/views/OverviewView.vue',
    ])
  })

  it('fails closed when a chunk cannot be found', () => {
    const noPublic = clean()
    delete noPublic['assets/boot.js']
    noPublic['assets/index.js']!.dynamicImports = ['assets/boot-app.js']
    expect(problems(noPublic)).toEqual(['no chunk is built from src/public-status/boot.ts'])

    const noEntry = clean()
    noEntry['assets/index.js']!.isEntry = false
    expect(problems(noEntry)).toEqual(['no entry chunk contains src/main.ts'])

    const missing = clean()
    missing['assets/boot.js']!.imports!.push('assets/gone.js')
    expect(problems(missing)).toEqual(['assets/boot.js imports assets/gone.js, which is not in the bundle'])

  })
})
