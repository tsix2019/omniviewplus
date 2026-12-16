<script setup lang="ts">
import { useData } from 'vitepress'
import { locales, useTheme } from 'vitepress-openapi/client'
// Written by scripts/sync-openapi.mjs from proto/openapi.yaml before every dev/build run.
import spec from '../../generated/openapi.json'
// Written by scripts/gen-zh-tw.mjs pages (OpenCC from vitepress-openapi's zh labels).
import zhTW from '../../generated/openapi-zh-tw.json'

const { lang } = useData()

// The page language ("en-US", "zh-CN", "zh-TW", "ja-JP") to a vitepress-openapi locale.
function openapiLocale(l: string): string {
  const v = l.toLowerCase()
  if (v.startsWith('zh-tw') || v.startsWith('zh-hk') || v.startsWith('zh-hant')) return 'zh-TW'
  if (v.startsWith('zh')) return 'zh'
  if (v.startsWith('ja')) return 'ja'
  return 'en'
}

useTheme({
  i18n: { locale: openapiLocale(lang.value), messages: { ...locales, 'zh-TW': zhTW } },
  operation: {
    // The docs site is static and has no hub to send requests to.
    hiddenSlots: ['playground'],
    defaultBaseUrl: 'https://mon.example.com',
  },
})
</script>

<template>
  <!--
    vitepress-openapi keeps its settings (including the UI language) in one
    module-level object. During the static build the English and Chinese pages
    are rendered in the same process, so server-rendering this component can
    bake the other language's labels into the HTML. Rendering it only in the
    browser avoids that.
  -->
  <ClientOnly>
    <OASpec :spec="spec" />
  </ClientOnly>
</template>
