import { fileURLToPath, URL } from 'node:url'
import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vite'
import { VitePWA } from 'vite-plugin-pwa'
import { localeChunksGuard } from './locale-chunks-guard.ts'
import { publicStatusGuard } from './public-status-guard.ts'
import { pwaOptions } from './pwa.config.ts'

// Local hub for `pnpm dev`; see scripts/dev-web.sh.
const hub = process.env.OVP_DEV_HUB ?? 'http://127.0.0.1:4399'

export const sharedDefine = {
  __VUE_I18N_FULL_INSTALL__: 'true',
  __VUE_I18N_LEGACY_API__: 'false',
  __INTLIFY_PROD_DEVTOOLS__: 'false',
}

export const alias = { '@': fileURLToPath(new URL('./src', import.meta.url)) }

export default defineConfig({
  plugins: [vue(), VitePWA(pwaOptions), publicStatusGuard(), localeChunksGuard()],
  resolve: { alias },
  define: sharedDefine,
  build: { target: 'es2022', sourcemap: false, chunkSizeWarningLimit: 900 },
  server: {
    port: 5173,
    strictPort: true,
    // changeOrigin stays false: the hub's CSRF check compares Origin with Host,
    // and both must remain the Vite origin (localhost:5173).
    proxy: {
      '/api': { target: hub, changeOrigin: false },
      '/ws': { target: hub, changeOrigin: false, ws: true },
    },
  },
})
