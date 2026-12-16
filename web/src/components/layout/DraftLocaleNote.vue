<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { isDraftLocale, TRANSLATION_GUIDE_URL } from '@/i18n'

// Shown while the panel speaks a machine-drafted language (decision 3):
// says so and links to the translation guide. Renders nothing otherwise.
const { t, locale } = useI18n()
const shown = computed(() => isDraftLocale(locale.value))
</script>

<template>
  <p v-if="shown" class="draft-note muted" data-draft-note>
    {{ t('lang.draftNote') }}
    <a class="link" :href="TRANSLATION_GUIDE_URL" target="_blank" rel="noopener noreferrer">{{ t('lang.draftLink') }}</a>
  </p>
</template>

<style scoped>
.draft-note {
  font-size: var(--ovp-text-sm);
}
</style>
