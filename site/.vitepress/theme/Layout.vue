<script setup lang="ts">
import DefaultTheme, { useSidebar } from 'vitepress/theme'
import OvpFooter from './components/OvpFooter.vue'

// The default theme hides its footer on pages with a sidebar. The contact email
// must be visible on every page, so the footer is placed inside the content
// column on doc pages and at the bottom of the layout everywhere else.
const { hasSidebar } = useSidebar()
</script>

<template>
  <DefaultTheme.Layout>
    <template #doc-after>
      <OvpFooter v-if="hasSidebar" compact />
    </template>
    <template #layout-bottom>
      <OvpFooter v-if="!hasSidebar" />
    </template>
  </DefaultTheme.Layout>
</template>
