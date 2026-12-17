<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { isLocale, localeOptionLabel, LOCALES, switchLocale, type Locale } from '@/i18n'
import SegmentedControl from '../SegmentedControl.vue'
import DraftLocaleNote from './DraftLocaleNote.vue'

withDefaults(defineProps<{ title: string; subtitle?: string }>(), { subtitle: '' })
const composer = useI18n()
const { t, locale } = composer
const options = computed(() => LOCALES.map((l) => ({ value: l, label: localeOptionLabel(t, l) })))
// Changes the language of this page only; after sign-in the user's own setting applies.
const lang = computed<Locale>({
  get: () => (isLocale(locale.value) ? locale.value : 'en'),
  set: (l) => {
    void switchLocale(composer, l)
  },
})
</script>

<template>
  <main class="auth">
    <div class="auth__card glass glass--strong">
      <div class="auth__brand">
        <svg class="auth__logo" viewBox="0 0 32 32" aria-hidden="true">
          <circle cx="16" cy="16" r="12" fill="none" stroke="currentColor" stroke-width="3" />
          <circle cx="16" cy="16" r="4.5" fill="currentColor" />
        </svg>
        <span>OmniViewPlus</span>
      </div>
      <header class="auth__head">
        <h1>{{ title }}</h1>
        <p v-if="subtitle" class="muted">{{ subtitle }}</p>
      </header>
      <slot />
      <footer class="auth__foot">
        <SegmentedControl v-model="lang" :options="options" :label="t('lang.label')" />
        <DraftLocaleNote />
      </footer>
    </div>
  </main>
</template>

<style scoped>
.auth {
  display: grid;
  place-items: center;
  min-height: 100vh;
  padding: var(--ovp-space-4);
}

.auth__card {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-5);
  width: min(440px, 100%);
  padding: var(--ovp-space-6);
}

.auth__brand {
  display: flex;
  align-items: center;
  gap: var(--ovp-space-2);
  color: var(--ovp-accent);
  font-weight: var(--ovp-weight-bold);
}

.auth__logo {
  width: 28px;
  height: 28px;
}

.auth__head {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-1);
}

.auth__head h1 {
  font-size: var(--ovp-text-xl);
}

.auth__foot {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--ovp-space-2);
  text-align: center;
}

@media (max-width: 719.98px) {
  .auth__card {
    padding: var(--ovp-space-5);
  }
}
</style>
