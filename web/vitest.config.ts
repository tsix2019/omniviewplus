import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vitest/config'
// The extension is required by Vite's native config loader.
import { alias, sharedDefine } from './vite.config.ts'

export default defineConfig({
  plugins: [vue()],
  resolve: { alias },
  define: sharedDefine,
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.ts'],
    restoreMocks: true,
    unstubGlobals: true,
  },
})
