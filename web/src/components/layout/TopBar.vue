<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { setTheme, themePref, type ThemePref } from '@/composables/useTheme'
import { notifyError } from '@/composables/useErrorText'
import { useAboutStore } from '@/stores/about'
import { useAuthStore } from '@/stores/auth'
import { hardNavigate } from '@/utils/navigation'

const { t } = useI18n()
const auth = useAuthStore()
const about = useAboutStore()
const showUpdate = computed(() => auth.atLeast('admin') && about.updateAvailable)
const NEXT: Record<ThemePref, ThemePref> = { system: 'light', light: 'dark', dark: 'system' }

function cycleTheme(): void {
  setTheme(NEXT[themePref.value])
}

// A full page load after signing out drops every store, stream and timer, so
// the next user of this tab starts from nothing.
async function logout(): Promise<void> {
  try {
    await auth.logout()
  } catch (e) {
    notifyError(e)
    return
  }
  hardNavigate('/login')
}
</script>

<template>
  <header class="top glass glass--strong">
    <RouterLink class="top__brand" :to="{ name: 'overview' }">
      <svg class="top__logo" viewBox="0 0 32 32" aria-hidden="true">
        <circle cx="16" cy="16" r="12" fill="none" stroke="currentColor" stroke-width="3" />
        <circle cx="16" cy="16" r="4.5" fill="currentColor" />
      </svg>
      <span>OmniViewPlus</span>
    </RouterLink>
    <div class="top__right">
      <RouterLink v-if="showUpdate" class="top__update" :to="{ name: 'about' }" :title="t('nav.updateAvailable')">
        <span class="top__dot" aria-hidden="true" />
        <span class="sr-only">{{ t('nav.updateAvailable') }}</span>
      </RouterLink>
      <button type="button" class="btn btn--ghost btn--icon" :aria-label="t('theme.toggle', { current: t(`theme.${themePref}`) })" @click="cycleTheme">
        <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8">
          <circle cx="12" cy="12" r="5" />
          <path v-if="themePref !== 'dark'" d="M12 1v3M12 20v3M1 12h3M20 12h3M4.2 4.2l2.1 2.1M17.7 17.7l2.1 2.1M4.2 19.8l2.1-2.1M17.7 6.3l2.1-2.1" />
        </svg>
      </button>
      <span class="top__user muted">{{ auth.user?.username }}</span>
      <button type="button" class="btn btn--sm" @click="logout">{{ t('nav.logout') }}</button>
    </div>
  </header>
</template>

<style scoped>
.top {
  position: sticky;
  z-index: 30;
  top: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: var(--ovp-topbar-h);
  padding: 0 var(--ovp-space-4);
  border-radius: 0;
  border-width: 0 0 1px;
}

.top__brand {
  display: flex;
  align-items: center;
  gap: var(--ovp-space-2);
  color: var(--ovp-text);
  font-weight: var(--ovp-weight-bold);
  text-decoration: none;
}

.top__logo {
  width: 24px;
  height: 24px;
  color: var(--ovp-accent);
}

.top__right {
  display: flex;
  align-items: center;
  gap: var(--ovp-space-2);
}

.top__update {
  display: inline-grid;
  place-items: center;
  width: 28px;
  height: 28px;
}

.top__dot {
  width: 10px;
  height: 10px;
  border-radius: 50%;
  background: var(--ovp-crit);
  box-shadow: 0 0 0 3px var(--ovp-crit-soft);
}

@media (max-width: 719.98px) {
  .top__user {
    display: none;
  }
}
</style>
