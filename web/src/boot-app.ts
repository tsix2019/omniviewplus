// Boots the authenticated web panel. Loaded by main.ts for every path except
// the public status page. tokens.css and base.css are also imported by main.ts
// (first paint for both entries); importing them here again changes nothing.
import { createPinia } from 'pinia'
import { createApp } from 'vue'
import { registerSW } from 'virtual:pwa-register'
import { setApiErrorHook } from './api/client'
import App from './App.vue'
import { handleApiError } from './apiErrorRouting'
import { initTheme } from './composables/useTheme'
import { browserLanguages, i18n, pickLocale, setLocale } from './i18n'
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

// Errors any request can return are turned into navigations here (see
// apiErrorRouting.ts); the hook itself does not toast.
setApiErrorHook((err) => handleApiError(err, router, useAuthStore(pinia)))

// The browser's language until sign-in, when App.vue applies the account's.
// Mounting waits for its messages, so the first paint is in that language;
// setLocale never rejects (a pack that fails to load leaves English). The
// router is installed after them too: installing it starts the first
// navigation, whose afterEach sets the page title with translate().
void setLocale(pickLocale(null, browserLanguages())).then(() => {
  app.use(router)
  app.mount('#app')
})

// The service worker is registered by the panel only: on a status page (and on
// its custom domain) a cached index.html would lose the meta tag the hub injects.
// registerType is autoUpdate: the new worker activates itself (skipWaiting and
// clientsClaim). A failed registration (private mode, blocked worker) must not
// surface as an unhandled rejection; the app works without the worker.
registerSW({
  immediate: true,
  onRegisterError: (err) => console.warn('service worker registration failed', err),
})
