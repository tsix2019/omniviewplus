// @vitest-environment node
import { existsSync, readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { pwaOptions } from '../pwa.config'

const denied = (path: string) => (pwaOptions.workbox?.navigateFallbackDenylist ?? []).some((re) => re.test(path))

describe('PWA configuration', () => {
  it('injects no registration of its own (main.ts registers; CSP forbids inline scripts)', () => {
    expect(pwaOptions.injectRegister).toBeNull()
  })

  it('catches a failed registration in main.ts', () => {
    const main = readFileSync(new URL('./main.ts', import.meta.url), 'utf8')
    expect(main).toMatch(/from 'virtual:pwa-register'/)
    expect(main).toMatch(/onRegisterError/)
  })

  it('never caches API responses', () => {
    expect(pwaOptions.workbox?.runtimeCaching ?? []).toEqual([])
    expect(pwaOptions.workbox?.globPatterns).toEqual(['**/*.{js,css,html,svg,png,webmanifest}'])
  })

  it('activates a new service worker immediately', () => {
    expect(pwaOptions.workbox?.skipWaiting).toBe(true)
    expect(pwaOptions.workbox?.clientsClaim).toBe(true)
  })

  it('does not answer hub paths with the app shell', () => {
    for (const p of ['/api/v1/overview', '/api/v1/stream', '/ws/agent', '/dl/SHA256SUMS', '/install.sh', '/install.ps1', '/healthz', '/metrics']) {
      expect(denied(p), p).toBe(true)
    }
    for (const p of ['/', '/devices/3', '/settings/rules', '/about']) expect(denied(p), p).toBe(false)
  })

  it('ships the icons named in the manifest', () => {
    const manifest = pwaOptions.manifest
    if (!manifest) throw new Error('manifest missing')
    const icons = manifest.icons ?? []
    expect(icons.map((i) => [i.sizes, i.purpose ?? 'any'])).toEqual([['192x192', 'any'], ['512x512', 'any'], ['512x512', 'maskable']])
    for (const i of icons) {
      const file = new URL(`../public${i.src}`, import.meta.url)
      expect(existsSync(file), i.src).toBe(true)
      expect(readFileSync(file).subarray(1, 4).toString('latin1')).toBe('PNG')
    }
  })
})
