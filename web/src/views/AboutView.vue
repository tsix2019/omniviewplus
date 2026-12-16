<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import GlassCard from '@/components/GlassCard.vue'
import DraftLocaleNote from '@/components/layout/DraftLocaleNote.vue'
import { notifyError } from '@/composables/useErrorText'
import { useAboutStore } from '@/stores/about'
import { useAuthStore } from '@/stores/auth'
import { formatDateTime } from '@/utils/format'

const { t, locale } = useI18n()
const store = useAboutStore()
const auth = useAuthStore()
const a = computed(() => store.about)

onMounted(() => store.load().catch(notifyError))

// checkNow rethrows and the global hook does not toast, so surface it here.
async function check(): Promise<void> {
  await store.checkNow().catch(notifyError)
}
</script>

<template>
  <div class="page">
    <header class="page__head">
      <h1>{{ t('about.title') }}</h1>
    </header>
    <p v-if="!a" class="muted">{{ t('common.loading') }}</p>
    <template v-else>
      <GlassCard :title="a.name">
        <dl class="kv">
          <dt>{{ t('about.version') }}</dt>
          <dd class="mono">{{ a.version }}</dd>
          <dt>{{ t('about.commit') }}</dt>
          <dd class="mono">{{ a.commit }}</dd>
          <dt>{{ t('about.built') }}</dt>
          <dd>{{ a.built }}</dd>
          <dt>{{ t('about.installType') }}</dt>
          <dd>{{ t(`about.install.${a.install_type}`) }}</dd>
          <dt>{{ t('about.license') }}</dt>
          <dd>{{ a.license }}</dd>
        </dl>
      </GlassCard>

      <GlassCard :title="t('about.update')">
        <template v-if="auth.atLeast('admin')" #actions>
          <button type="button" class="btn btn--sm about__check" :disabled="store.checking || !a.update.enabled" @click="check">
            {{ store.checking ? t('about.checking') : t('about.checkNow') }}
          </button>
        </template>
        <p v-if="!a.update.enabled" class="muted">{{ t('about.updateDisabled') }}</p>
        <dl class="kv">
          <dt>{{ t('about.latest') }}</dt>
          <dd class="mono">{{ a.update.latest ?? '—' }}</dd>
          <dt>{{ t('about.checkedAt') }}</dt>
          <dd>{{ formatDateTime(a.update.checked_at, locale) }}</dd>
        </dl>
        <div v-if="a.update.available" class="notice notice--info stack">
          <p>{{ t('about.available', { version: a.update.latest ?? '' }) }}</p>
          <p v-if="a.update.notes_url">
            <a class="link" :href="a.update.notes_url" target="_blank" rel="noopener noreferrer">{{ t('about.notes') }}</a>
          </p>
          <p v-if="a.install_type === 'binary'">{{ t('about.howBinary') }} <code>ovp-hub update</code></p>
          <p v-else-if="a.install_type === 'docker'">{{ t('about.howDocker') }}</p>
          <p v-else>{{ t('about.howPackage') }}</p>
        </div>
        <p v-else-if="a.update.enabled && a.update.checked_at" class="muted">{{ t('about.upToDate') }}</p>
      </GlassCard>

      <GlassCard :title="t('about.contact')">
        <dl class="kv">
          <dt>{{ t('about.email') }}</dt>
          <dd><a class="link" :href="`mailto:${a.contact_email}`">{{ a.contact_email }}</a></dd>
          <dt>{{ t('about.repo') }}</dt>
          <dd><a class="link" :href="a.repo_url" target="_blank" rel="noopener noreferrer">{{ a.repo_url }}</a></dd>
          <dt>{{ t('about.issues') }}</dt>
          <dd><a class="link" :href="a.issues_url" target="_blank" rel="noopener noreferrer">{{ a.issues_url }}</a></dd>
          <dt>{{ t('about.site') }}</dt>
          <dd><a class="link" :href="a.site_url" target="_blank" rel="noopener noreferrer">{{ a.site_url }}</a></dd>
        </dl>
      </GlassCard>
    </template>
    <DraftLocaleNote />
  </div>
</template>
