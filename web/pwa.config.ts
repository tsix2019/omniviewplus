import type { VitePWAOptions } from 'vite-plugin-pwa'

// The service worker caches the static shell only. API responses, the event
// stream and agent downloads always go to the hub.
export const pwaOptions: Partial<VitePWAOptions> = {
  registerType: 'autoUpdate',
  // No injected registration: src/boot-app.ts (the panel branch) calls
  // registerSW from virtual:pwa-register, which is bundled into the panel chunk
  // (the hub's Content-Security-Policy blocks inline scripts) and can catch a
  // failure. The public status page must not register it.
  injectRegister: null,
  includeAssets: ['favicon.svg', 'icons/apple-touch-icon.png'],
  manifest: {
    name: 'OmniViewPlus',
    short_name: 'OmniViewPlus',
    description: 'Self-hosted server monitoring',
    start_url: '/',
    scope: '/',
    display: 'standalone',
    background_color: '#0b1020',
    theme_color: '#2563eb',
    icons: [
      { src: '/icons/icon-192.png', sizes: '192x192', type: 'image/png' },
      { src: '/icons/icon-512.png', sizes: '512x512', type: 'image/png' },
      { src: '/icons/icon-maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
    ],
  },
  workbox: {
    globPatterns: ['**/*.{js,css,html,svg,png,webmanifest}'],
    navigateFallback: 'index.html',
    // Hub routes must always reach the network (/metrics added beyond the brief),
    // and so must status pages: the hub injects their meta tag into the shell,
    // which a cached index.html lacks.
    navigateFallbackDenylist: [/^\/api\//, /^\/ws\//, /^\/dl\//, /^\/install\.(sh|ps1)$/, /^\/healthz$/, /^\/metrics$/, /^\/status\//],
    runtimeCaching: [],
    cleanupOutdatedCaches: true,
    // A new service worker must not wait until every tab closes. Activate it immediately.
    skipWaiting: true,
    clientsClaim: true,
  },
  devOptions: { enabled: false },
}
