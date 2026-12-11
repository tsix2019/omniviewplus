import type { Theme } from 'vitepress'
import DefaultTheme from 'vitepress/theme'
import { theme as openapiTheme } from 'vitepress-openapi/client'
import 'vitepress-openapi/dist/style.css'
import './style.css'
import Layout from './Layout.vue'
import ApiReference from './components/ApiReference.vue'
import OvpHome from './components/OvpHome.vue'

export default {
  extends: DefaultTheme,
  Layout,
  enhanceApp({ app }) {
    openapiTheme.enhanceApp({ app })
    app.component('OvpHome', OvpHome)
    app.component('ApiReference', ApiReference)
  },
} satisfies Theme
