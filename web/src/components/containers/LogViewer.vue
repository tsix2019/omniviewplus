<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { HIDDEN_GRACE_MS } from '@/api/sse'
import { redirectQuery } from '@/models/guard'
import { filterLines, LineAssembler, LineBuffer, stripAnsi } from '@/models/lineAssembler'
import { CONNECTION_LOST, END_REASONS, FAIL_CODES, logStreamUrl, openLogStream } from '@/models/logStream'
import { useAuthStore } from '@/stores/auth'
import { downloadText } from '@/utils/download'
import { hardNavigate } from '@/utils/navigation'

const props = defineProps<{ deviceId: number; name: string }>()
const { t } = useI18n()
const auth = useAuthStore()

const TAILS = [100, 500, 1000] as const
const MAX_LINES = 5000
// Lines are at most MAX_LINE_CHARS long; this also bounds a buffer of long lines.
const MAX_CHARS = 4_000_000
// New lines are drawn at most this often: a busy container sends many small
// chunks, and each drawing filters and joins up to MAX_LINES lines.
const RENDER_MS = 150

// hidden: closed while the tab was hidden, reopens when it is shown again.
// stopped: closed while hidden and paused; it waits for Reconnect, so the
// frozen lines the user was reading stay.
type Status = 'connecting' | 'live' | 'ended' | 'failed' | 'hidden' | 'stopped'

const tail = ref<number>(100)
const status = ref<Status>('connecting')
const reason = ref('')
const keyword = ref('')
const paused = ref(false)
const autoScroll = ref(true)
const version = ref(0)
const frozen = ref<string[] | null>(null)
const box = ref<HTMLElement | null>(null)

const buffer = new LineBuffer(MAX_LINES, MAX_CHARS)
let assembler = new LineAssembler()
let stop: () => void = () => {}
let hiddenTimer: ReturnType<typeof setTimeout> | null = null
let renderTimer: ReturnType<typeof setTimeout> | null = null

// render draws the buffer now; scheduleRender within RENDER_MS.
function render(): void {
  if (renderTimer !== null) clearTimeout(renderTimer)
  renderTimer = null
  version.value++
}

function scheduleRender(): void {
  if (renderTimer !== null) return
  renderTimer = setTimeout(render, RENDER_MS)
}

function append(lines: string[]): void {
  if (lines.length === 0) return
  buffer.add(lines)
  scheduleRender()
}

function close(): void {
  stop()
  stop = () => {}
}

function loginPath(): string {
  const query = new URLSearchParams(redirectQuery(window.location.pathname + window.location.search)).toString()
  return query === '' ? '/login' : `/login?${query}`
}

// connect opens a new stream into a cleared buffer. Every (re)open sends the
// tail lines again, so the lines of an earlier stream are not kept: that is
// what keeps a reconnect from showing them twice.
function connect(): void {
  close()
  assembler = new LineAssembler()
  buffer.clear()
  render()
  paused.value = false
  frozen.value = null
  reason.value = ''
  if (document.hidden) {
    // A page opened in a background tab waits until it is shown.
    status.value = 'hidden'
    return
  }
  status.value = 'connecting'
  stop = openLogStream(logStreamUrl(props.deviceId, props.name, tail.value, true), {
    onOpen: () => {
      status.value = 'live'
    },
    onText: (text) => append(assembler.push(text)),
    onEnd: (why) => {
      append(assembler.flush())
      render()
      status.value = 'ended'
      reason.value = why
    },
    onFail: (code, httpStatus) => {
      status.value = 'failed'
      reason.value = code
      // The stream does not go through apiFetch, so its global 401 routing
      // is done here, the same way: forget the user, reload the login page.
      if (httpStatus === 401) {
        auth.clear()
        hardNavigate(loginPath())
      }
    },
  })
}

// A hidden tab gives its stream up after HIDDEN_GRACE_MS, like the shared
// event stream: an open log stream holds one of the agent's 4 log slots and
// one of the browser's 6 connections to the hub, for up to 30 minutes.
function onVisibility(): void {
  if (document.hidden) {
    if (hiddenTimer === null && (status.value === 'connecting' || status.value === 'live')) {
      hiddenTimer = setTimeout(() => {
        hiddenTimer = null
        // The stream may have ended or failed during the grace time: its
        // reason stays, and nothing is reopened.
        if (status.value !== 'connecting' && status.value !== 'live') return
        close()
        append(assembler.flush())
        render()
        status.value = paused.value ? 'stopped' : 'hidden'
      }, HIDDEN_GRACE_MS)
    }
    return
  }
  if (hiddenTimer !== null) clearTimeout(hiddenTimer)
  hiddenTimer = null
  if (status.value === 'hidden') connect()
}

const total = computed(() => {
  void version.value
  return buffer.lines.length
})
const dropped = computed(() => {
  void version.value
  return buffer.dropped
})
// While paused the view shows the frozen copy and does not depend on new lines.
const visible = computed(() => {
  if (frozen.value !== null) return filterLines(frozen.value, keyword.value)
  void version.value
  return filterLines(buffer.lines, keyword.value)
})
const text = computed(() => visible.value.join('\n'))

function endText(why: string): string {
  if (why === '') return t('containerLogs.ended')
  if (why === CONNECTION_LOST) return t('containerLogs.lost')
  if (Object.hasOwn(END_REASONS, why)) return t('containerLogs.endedReason', { reason: t(`containerLogs.reason.${END_REASONS[why]}`) })
  return t('containerLogs.endedReason', { reason: stripAnsi(why) })
}

const statusText = computed(() => {
  switch (status.value) {
    case 'failed':
      return (FAIL_CODES as readonly string[]).includes(reason.value)
        ? t(`containerLogs.fail.${reason.value}`)
        : t('containerLogs.fail.other', { code: reason.value })
    case 'ended':
      return endText(reason.value)
    case 'hidden':
      return t('containerLogs.hiddenPaused')
    case 'stopped':
      return t('containerLogs.hiddenStopped')
    default:
      if (paused.value) return t('containerLogs.paused')
      return status.value === 'live' ? t('containerLogs.live') : t('containerLogs.connecting')
  }
})

function togglePause(): void {
  paused.value = !paused.value
  frozen.value = paused.value ? [...buffer.lines] : null
}

function download(): void {
  // The whole buffer, whatever the filter or the pause shows.
  const stamp = new Date().toISOString().replace(/[:.]/g, '-')
  downloadText(`${props.name.replace(/[^a-zA-Z0-9_.-]/g, '_')}-${stamp}.log`, `${buffer.lines.join('\n')}\n`)
}

watch(text, async () => {
  if (!autoScroll.value || paused.value) return
  await nextTick()
  if (box.value) box.value.scrollTop = box.value.scrollHeight
})
watch(() => [props.deviceId, props.name, tail.value], connect, { immediate: true })
onMounted(() => document.addEventListener('visibilitychange', onVisibility))
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', onVisibility)
  if (hiddenTimer !== null) clearTimeout(hiddenTimer)
  hiddenTimer = null
  if (renderTimer !== null) clearTimeout(renderTimer)
  renderTimer = null
  close()
})
</script>

<template>
  <div class="p2-log">
    <div class="row p2-log__tools">
      <label class="row">
        <span class="muted">{{ t('containerLogs.tail') }}</span>
        <select v-model.number="tail" class="select">
          <option v-for="n in TAILS" :key="n" :value="n">{{ t('containerLogs.tailLines', { n }) }}</option>
        </select>
      </label>
      <input v-model="keyword" type="search" class="input" :placeholder="t('containerLogs.filter')" :aria-label="t('containerLogs.filter')" />
      <button type="button" class="btn" data-action="pause" :aria-pressed="paused" @click="togglePause">
        {{ paused ? t('containerLogs.resume') : t('containerLogs.pause') }}
      </button>
      <label class="check"><input v-model="autoScroll" type="checkbox" /> {{ t('containerLogs.autoScroll') }}</label>
      <button type="button" class="btn" data-action="download" :disabled="total === 0" @click="download">{{ t('containerLogs.download') }}</button>
      <button v-if="status === 'ended' || status === 'failed' || status === 'stopped'" type="button" class="btn btn--primary" data-action="reconnect" @click="connect">
        {{ t('containerLogs.reconnect') }}
      </button>
    </div>
    <div class="row muted p2-log__status">
      <!-- Only stream state changes are announced; the counts change with every chunk. -->
      <span role="status">{{ statusText }}</span>
      <span>{{ t('containerLogs.lines', { shown: visible.length, total }) }}</span>
      <span v-if="dropped > 0">{{ t('containerLogs.dropped', { count: dropped }) }}</span>
    </div>
    <!--
      Log text is attacker-influenced: it is only ever interpolated as text.
      The body is rewritten on every chunk, so it is a named region that is
      not live (role="log" would make screen readers read every chunk).
    -->
    <pre
      ref="box"
      class="p2-log__body"
      data-log
      role="region"
      aria-live="off"
      tabindex="0"
      :aria-label="t('containerLogs.region', { name })"
    >{{ text }}</pre>
  </div>
</template>

<style scoped>
.p2-log {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-3);
}
.p2-log__tools {
  flex-wrap: wrap;
}
.p2-log__status {
  flex-wrap: wrap;
  margin: 0;
}
.p2-log__body {
  height: 60vh;
  min-height: 320px;
  margin: 0;
  padding: var(--ovp-space-3);
  overflow: auto;
  border: 1px solid var(--ovp-border);
  border-radius: var(--ovp-radius-md);
  background: var(--ovp-surface-solid);
  color: var(--ovp-text);
  font-family: var(--ovp-font-mono);
  font-size: var(--ovp-text-sm);
  line-height: 1.45;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
