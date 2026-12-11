<script setup lang="ts">
import { useData } from 'vitepress'
import { useTheme } from 'vitepress-openapi/client'
// Written by scripts/sync-openapi.mjs from proto/openapi.yaml before every dev/build run.
import spec from '../../generated/openapi.json'

const { lang } = useData()

useTheme({
  i18n: { locale: lang.value.toLowerCase().startsWith('zh') ? 'zh' : 'en' },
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
