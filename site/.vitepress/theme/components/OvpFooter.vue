<script setup lang="ts">
import { computed } from 'vue'
import { useData } from 'vitepress'
import meta from '../../../meta.json'
import { themeStrings } from '../i18n'

defineProps<{ compact?: boolean }>()

const { lang } = useData()
const t = computed(() => themeStrings(lang.value))
</script>

<template>
  <footer class="ovp-footer" :class="{ 'ovp-footer--compact': compact }">
    <span>
      {{ t.footerLicense }}:
      <a :href="`${meta.repoUrl}/blob/main/LICENSE`" target="_blank" rel="noreferrer">{{ meta.license }}</a>
    </span>
    <span class="ovp-footer__sep" aria-hidden="true">·</span>
    <a :href="meta.repoUrl" target="_blank" rel="noreferrer">{{ t.footerSource }}</a>
    <span class="ovp-footer__sep" aria-hidden="true">·</span>
    <span>
      {{ t.footerContact }}:
      <a :href="`mailto:${meta.contactEmail}`">{{ meta.contactEmail }}</a>
    </span>
  </footer>
</template>
