<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import ConfirmHost from '@/components/ConfirmHost.vue'
import LiveBanner from '@/components/layout/LiveBanner.vue'
import SideNav from '@/components/layout/SideNav.vue'
import TabBar from '@/components/layout/TabBar.vue'
import TopBar from '@/components/layout/TopBar.vue'
import { openDialogCount } from '@/components/modal'
import ToastHost from '@/components/ToastHost.vue'
import { notifyError } from '@/composables/useErrorText'
import { browserLanguages, currentLocale, pickLocale, setLocale } from '@/i18n'
import { applyTitle } from '@/router'
import { useAboutStore } from '@/stores/about'
import { useAlertsStore } from '@/stores/alerts'
import { useAuthStore } from '@/stores/auth'

const { t } = useI18n()
const route = useRoute()
const auth = useAuthStore()
const about = useAboutStore()
const alerts = useAlertsStore()
const bare = computed(() => route.meta.bare === true || auth.user === null)

watch(
  () => auth.user?.id ?? null,
  (id, old) => {
    if (id !== null && id !== old) {
      // The About page loads and reports this itself; here it only feeds the
      // update dot, so a failure stays quiet.
      about.load().catch(() => {})
      // The firing count drives the nav badge: a silent failure would read as
      // "no alerts", so say so.
      alerts.loadFiring().catch(notifyError)
      alerts.startLive()
    } else if (id === null && old !== null && old !== undefined) {
      alerts.stopLive()
    }
  },
  { immediate: true },
)

// The skip link focuses the main region itself: following "#main" would be a
// router navigation that scrolls to the top and puts "#main" into fullPath
// (and from there into ?redirect=) and the history.
function skipToMain(): void {
  document.getElementById('main')?.focus()
}

// The account's language applies once signed in. Its pack may still have to
// load (phase 6 item 11), so the shell waits for the first switch to settle
// rather than render in the browser's language and flip; setLocale never
// rejects, and a pack that fails to load leaves the language as it was.
const accountLocaleSettled = ref(false)
watch(
  () => auth.user?.locale,
  (locale) => {
    if (!auth.user) return
    void setLocale(pickLocale(locale, browserLanguages())).then(() => {
      accountLocaleSettled.value = true
    })
  },
  { immediate: true },
)

// The router names the page after each navigation; name it again when the
// language changes, which can happen after the navigation that named it.
watch(currentLocale, () => applyTitle(route))
</script>

<template>
  <!-- Inert while a modal dialog is open: the dialogs teleport to body, and the
       toast and confirm hosts below stay outside this region. -->
  <div class="app-root" :inert="openDialogCount > 0 ? true : undefined">
    <a class="skip" href="#main" @click.prevent="skipToMain">{{ t('a11y.skip') }}</a>
    <RouterView v-if="bare" />
    <div v-else-if="accountLocaleSettled" class="shell">
      <TopBar class="shell__top" />
      <SideNav class="shell__side" />
      <main id="main" class="shell__main" tabindex="-1">
        <LiveBanner />
        <RouterView />
      </main>
      <TabBar />
    </div>
  </div>
  <ToastHost />
  <ConfirmHost />
</template>

<style scoped>
.app-root {
  display: contents;
}

.skip {
  position: absolute;
  z-index: 100;
  top: var(--ovp-space-2);
  left: var(--ovp-space-2);
  padding: var(--ovp-space-2) var(--ovp-space-3);
  border-radius: var(--ovp-radius-sm);
  background: var(--ovp-accent);
  color: var(--ovp-accent-contrast);
  transform: translateY(-200%);
}

.skip:focus {
  transform: none;
}

.shell {
  display: grid;
  grid-template-areas:
    'top top'
    'side main';
  grid-template-columns: var(--ovp-sidebar-w) minmax(0, 1fr);
  grid-template-rows: var(--ovp-topbar-h) 1fr;
  min-height: 100vh;
}

.shell__top {
  grid-area: top;
}

.shell__side {
  grid-area: side;
}

.shell__main {
  grid-area: main;
  min-width: 0;
  outline: none;
}

@media (max-width: 719.98px) {
  .shell {
    grid-template-areas:
      'top'
      'main';
    grid-template-columns: minmax(0, 1fr);
  }

  .shell__side {
    display: none;
  }

  .shell__main {
    padding-bottom: calc(var(--ovp-tabbar-h) + env(safe-area-inset-bottom));
  }
}
</style>
