<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { fetchPublicStatus, PublicStatusError, type PublicStatus } from './api'
import { formatMessage, MESSAGES, type PublicLocale } from './messages'
import UptimeBar from './UptimeBar.vue'

// The hub caches the view for 30 s and allows 60 requests a minute per
// client address, shared by everyone behind the same NAT.
const REFRESH_MS = 60_000

const props = defineProps<{ slug: string; locale: PublicLocale; fetchFn?: typeof fetch }>()
const emit = defineEmits<{ theme: [theme: PublicStatus['theme']] }>()

const data = ref<PublicStatus | null>(null)
const state = ref<'loading' | 'ready' | 'not_found' | 'rate_limited' | 'error'>('loading')
const busy = ref(false)

function m(key: string, params?: Record<string, string | number>): string {
  return formatMessage(MESSAGES[props.locale][key] ?? key, params)
}

const timeFmt = computed(() => new Intl.DateTimeFormat(props.locale, { dateStyle: 'medium', timeStyle: 'short' }))

function pct(v: number | null): string {
  return v === null ? m('noData') : `${v.toFixed(2)}%`
}

const failureText = computed(() => {
  if (state.value === 'not_found') return m('notFound')
  return state.value === 'rate_limited' ? m('rateLimited') : m('error')
})

// A 429 names how long to wait (Retry-After): the retry button is held and
// the remaining seconds are shown until then.
const retryAt = ref<number | null>(null)
const now = ref(Date.now())
const waitLeft = computed(() => (retryAt.value === null ? 0 : Math.max(0, Math.ceil((retryAt.value - now.value) / 1000))))
let countdown: ReturnType<typeof setInterval> | undefined

function holdRetry(seconds: number | null): void {
  clearInterval(countdown)
  countdown = undefined
  retryAt.value = null
  if (seconds === null || seconds <= 0) return
  now.value = Date.now()
  retryAt.value = now.value + seconds * 1000
  countdown = setInterval(() => {
    now.value = Date.now()
    if (waitLeft.value > 0) return
    clearInterval(countdown)
    countdown = undefined
    retryAt.value = null
  }, 1000)
}

// load fetches the page once and returns the delay until the next refresh.
async function load(): Promise<number> {
  try {
    const next = await fetchPublicStatus(props.slug, props.fetchFn)
    data.value = next
    state.value = 'ready'
    holdRetry(null)
    document.title = next.title
    emit('theme', next.theme)
    return REFRESH_MS
  } catch (err) {
    const status = err instanceof PublicStatusError ? err.status : 0
    const retryAfter = err instanceof PublicStatusError ? err.retryAfter : null
    if (status === 404) {
      // Unpublished or deleted: the hub hides it at once, so does the page.
      data.value = null
      state.value = 'not_found'
      return REFRESH_MS
    }
    if (status === 429) holdRetry(retryAfter)
    // Any other failure keeps the last good view.
    if (!data.value) state.value = status === 429 ? 'rate_limited' : 'error'
    return Math.max(REFRESH_MS, (retryAfter ?? 0) * 1000)
  }
}

// Refreshes run on a timer that pauses while the tab is hidden: a refresh
// that falls due then runs as soon as the tab is shown again.
let timer: ReturnType<typeof setTimeout> | undefined
let dueWhileHidden = false
let stopped = false

function schedule(delay: number): void {
  clearTimeout(timer)
  if (!stopped) timer = setTimeout(tick, delay)
}

function tick(): void {
  timer = undefined
  if (document.hidden) {
    dueWhileHidden = true
    return
  }
  void refresh()
}

async function refresh(): Promise<void> {
  if (busy.value) return
  busy.value = true
  try {
    schedule(await load())
  } finally {
    busy.value = false
  }
}

function onVisibility(): void {
  if (document.hidden || !dueWhileHidden) return
  dueWhileHidden = false
  void refresh()
}

onMounted(() => {
  document.addEventListener('visibilitychange', onVisibility)
  void refresh()
})
onBeforeUnmount(() => {
  stopped = true
  document.removeEventListener('visibilitychange', onVisibility)
  clearTimeout(timer)
  clearInterval(countdown)
})
</script>

<template>
  <main class="ps-page" :lang="locale">
    <p v-if="state === 'loading'" class="ps-muted" role="status">{{ m('loading') }}</p>
    <section v-else-if="state !== 'ready' || !data" class="ps-card">
      <h1 class="ps-title" role="alert">{{ failureText }}</h1>
      <template v-if="state !== 'not_found'">
        <p v-if="waitLeft > 0" class="ps-muted">{{ m('retryIn', { seconds: waitLeft }) }}</p>
        <button type="button" class="ps-btn" :disabled="waitLeft > 0 || busy" @click="refresh">{{ m('retry') }}</button>
      </template>
    </section>
    <template v-else>
      <header class="ps-head">
        <h1 class="ps-title">{{ data.title }}</h1>
        <p v-if="data.description" class="ps-desc">{{ data.description }}</p>
      </header>

      <section class="ps-card ps-overall" :data-status="data.overall">
        <span class="ps-dot" :data-status="data.overall" aria-hidden="true" />
        <strong>{{ m(`overall.${data.overall}`) }}</strong>
      </section>

      <section v-if="data.items.length > 0" class="ps-card">
        <template v-for="(item, i) in data.items" :key="i">
          <h2 v-if="item.type === 'heading'" class="ps-heading">{{ item.name }}</h2>
          <div v-else class="ps-item">
            <div class="ps-item__head">
              <span class="ps-name">{{ item.name }}</span>
              <span class="ps-status" :data-status="item.status">
                <span class="ps-dot" :data-status="item.status" aria-hidden="true" />{{ m(`status.${item.status}`) }}
              </span>
            </div>
            <UptimeBar :history="item.history" :label="m('history')" :no-data="m('noData')" :generated-at="data.generated_at" />
            <dl class="ps-uptime">
              <div><dt>{{ m('uptime24h') }}</dt><dd>{{ pct(item.uptime_24h) }}</dd></div>
              <div><dt>{{ m('uptime7d') }}</dt><dd>{{ pct(item.uptime_7d) }}</dd></div>
              <div><dt>{{ m('uptime30d') }}</dt><dd>{{ pct(item.uptime_30d) }}</dd></div>
            </dl>
          </div>
        </template>
      </section>

      <section class="ps-card">
        <h2 class="ps-heading">{{ m('incidents') }}</h2>
        <p v-if="data.incidents.length === 0" class="ps-muted">{{ m('noIncidents') }}</p>
        <template v-else>
          <article v-for="(inc, i) in data.incidents" :key="i" class="ps-incident">
            <h3>{{ inc.title }}</h3>
            <p class="ps-muted">{{ m(`incident.${inc.status}`) }} · {{ timeFmt.format(new Date(inc.updated_at)) }}</p>
            <p class="ps-body">{{ inc.body }}</p>
          </article>
        </template>
      </section>

      <footer class="ps-foot ps-muted">{{ m('updated', { time: timeFmt.format(new Date(data.generated_at)) }) }} · {{ m('poweredBy') }}</footer>
    </template>
  </main>
</template>
