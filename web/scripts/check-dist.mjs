// Post-build checks run by `pnpm run build`:
//  - the files of the PWA exist (registration is bundled into the panel chunk, so no registerSW.js);
//  - index.html has no inline script and loads nothing from other hosts (CSP);
//  - the service worker precaches only the static shell and has no runtime caching;
//  - index.html links a stylesheet, and the public status page loads no panel code.
import { existsSync, readdirSync, readFileSync } from 'node:fs'

const dist = new URL('../dist/', import.meta.url)
const problems = []
const read = (p) => readFileSync(new URL(p, dist), 'utf8')

for (const f of ['index.html', 'sw.js', 'manifest.webmanifest', 'favicon.svg', 'icons/icon-192.png', 'icons/icon-512.png', 'icons/icon-maskable-512.png']) {
  if (!existsSync(new URL(f, dist))) problems.push(`missing dist/${f}`)
}

if (problems.length === 0) {
  const html = read('index.html')
  for (const m of html.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/g)) {
    if (!/\bsrc=/.test(m[1]) || m[2].trim() !== '') problems.push('index.html contains an inline <script>, which the CSP blocks')
  }
  for (const m of html.matchAll(/\b(?:src|href)="(https?:)?\/\/[^"]*"/g)) problems.push(`index.html loads an external resource: ${m[0]}`)
  // The design tokens and base styles are imported by main.ts, so the first
  // paint is styled before the panel or the public status chunk loads.
  if (!/<link\b[^>]*\brel="stylesheet"[^>]*>/.test(html)) problems.push('index.html links no stylesheet: the first paint would be unstyled')

  // The public status page (src/public-status) must load none of the panel:
  // the chunk holding its request and every chunk it imports statically may
  // name no other API path, register no service worker and include neither
  // the entry nor the panel chunk.
  const js = Object.fromEntries(readdirSync(new URL('assets/', dist)).filter((f) => f.endsWith('.js')).map((f) => [f, read(`assets/${f}`)]))
  const publicChunks = Object.keys(js).filter((f) => js[f].includes('/api/v1/public/status/'))
  if (publicChunks.length !== 1) problems.push(`expected one chunk with the public status request, found ${publicChunks.length}: ${publicChunks.join(', ')}`)
  else {
    const closure = new Set()
    const queue = [publicChunks[0]]
    while (queue.length > 0) {
      const f = queue.pop()
      if (closure.has(f)) continue
      closure.add(f)
      if (js[f] === undefined) {
        problems.push(`the public status chunk imports a missing file: ${f}`)
        continue
      }
      for (const m of js[f].matchAll(/(?:\bfrom|\bimport)\s*["'`]\.\/([^"'`]+\.js)["'`]/g)) queue.push(m[1])
    }
    for (const f of closure) {
      const code = js[f] ?? ''
      if (/^(index|boot-app)-/.test(f)) problems.push(`the public status page imports ${f}`)
      if (/\/api\/v1\/(?!public\/status\/)/.test(code)) problems.push(`the public status page loads ${f}, which names another API path`)
      if (/serviceWorker|virtual:pwa-register/.test(code)) problems.push(`the public status page loads ${f}, which registers a service worker`)
      if (/\bimport\s*\(/.test(code)) problems.push(`the public status page loads ${f}, which imports more code at run time`)
    }
    if (problems.length === 0) console.log(`check-dist: public status page loads ${[...closure].sort().join(', ')}`)
  }

  if (existsSync(new URL('registerSW.js', dist))) problems.push('dist/registerSW.js exists: registration should be bundled into the panel chunk')
  const sw = read('sw.js')
  const urls = [...sw.matchAll(/url:"([^"]+)"/g)].map((m) => m[1])
  if (urls.length === 0) problems.push('sw.js has no precache manifest')
  for (const u of urls) if (/^\/?(api|ws|dl)\//.test(u)) problems.push(`sw.js precaches a hub path: ${u}`)
  for (const s of ['NetworkFirst', 'CacheFirst', 'StaleWhileRevalidate', 'NetworkOnly']) {
    if (sw.includes(s)) problems.push(`sw.js uses the runtime caching strategy ${s}`)
  }
  // A new worker must take over at once, not wait for every tab to close.
  if (!/[;,]\s*self\.skipWaiting\(\)\s*[,;]/.test(sw)) problems.push('sw.js never calls skipWaiting() outside a message handler')
  if (!/\.clientsClaim\(\)/.test(sw)) problems.push('sw.js never calls clientsClaim()')
  if (problems.length === 0) console.log(`check-dist: OK (${urls.length} precached files)`)
}

if (problems.length > 0) {
  for (const p of problems) console.error(`check-dist: ${p}`)
  process.exit(1)
}
