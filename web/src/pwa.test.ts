// @vitest-environment node
import { existsSync, readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { pwaOptions } from '../pwa.config'

const denied = (path: string) => (pwaOptions.workbox?.navigateFallbackDenylist ?? []).some((re) => re.test(path))

describe('PWA configuration', () => {
  it('registers from the panel code only (no injected registerSW.js; CSP forbids inline scripts)', () => {
    expect(pwaOptions.injectRegister).toBeNull()
  })

  it('catches a failed registration in the panel entry', () => {
    const panel = readFileSync(new URL('./boot-app.ts', import.meta.url), 'utf8')
    expect(panel).toMatch(/from 'virtual:pwa-register'/)
    expect(panel).toMatch(/onRegisterError/)
  })

  it('never registers from the entry point or the public status page', () => {
    const files = [new URL('./main.ts', import.meta.url), ...['boot.ts', 'PublicStatusApp.vue'].map((f) => new URL(`./public-status/${f}`, import.meta.url))]
    for (const f of files) expect(readFileSync(f, 'utf8'), f.pathname).not.toMatch(/pwa-register|serviceWorker/)
  })

  it('never caches API responses', () => {
    expect(pwaOptions.workbox?.runtimeCaching ?? []).toEqual([])
    expect(pwaOptions.workbox?.globPatterns).toEqual(['**/*.{js,css,html,svg,png,webmanifest}'])
  })

  it('activates a new service worker immediately', () => {
    expect(pwaOptions.workbox?.skipWaiting).toBe(true)
    expect(pwaOptions.workbox?.clientsClaim).toBe(true)
  })

  it('does not answer hub paths or status pages with the app shell', () => {
    // A status page's shell carries the meta tag the hub injects; the cached
    // index.html has none and would boot the panel.
    for (const p of ['/api/v1/overview', '/api/v1/stream', '/ws/agent', '/dl/SHA256SUMS', '/install.sh', '/install.ps1', '/healthz', '/metrics', '/status/main']) {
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
