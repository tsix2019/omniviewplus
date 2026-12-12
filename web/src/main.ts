import { createPinia } from 'pinia'
import { createApp } from 'vue'
import { registerSW } from 'virtual:pwa-register'
import { setApiErrorHook } from './api/client'
import App from './App.vue'
import { handleApiError } from './apiErrorRouting'
import { initTheme } from './composables/useTheme'
import { i18n } from './i18n'
import { createAppRouter } from './router'
import { useAuthStore } from './stores/auth'
import './styles/tokens.css'
import './styles/glass.css'
import './styles/base.css'
import './styles/p2.css'

initTheme()

const app = createApp(App)
const pinia = createPinia()
app.use(pinia)
app.use(i18n)
const router = createAppRouter()
app.use(router)

// Errors any request can return are turned into navigations here (see
// apiErrorRouting.ts); the hook itself does not toast.
setApiErrorHook((err) => handleApiError(err, router, useAuthStore(pinia)))

app.mount('#app')

// registerType is autoUpdate: the new worker activates itself (skipWaiting and
// clientsClaim). A failed registration (private mode, blocked worker) must not
// surface as an unhandled rejection; the app works without the worker.
registerSW({
  immediate: true,
  onRegisterError: (err) => console.warn('service worker registration failed', err),
})
