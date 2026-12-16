<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { handleApiError } from '@/apiErrorRouting'
import { HIDDEN_GRACE_MS } from '@/api/sse'
import GlassCard from '@/components/GlassCard.vue'
import HintBox from '@/components/p2/HintBox.vue'
import { byInstallType, CAP, hasCap, type Device, type LatestValue } from '@/models/capabilities'
import { filterEntries, formatEntries, JournalBuffer, unitOptions } from '@/models/journalBuffer'
import {
  CONNECTION_LOST,
  isUnitName,
  JOURNAL_PRIORITIES,
  journalStreamUrl,
  openJournalStream,
  type JournalEntry,
  type JournalPriority,
} from '@/models/journalStream'
import { clean } from '@/models/lineAssembler'
import { END_REASONS, FAIL_CODES, JOURNAL_END_REASONS, JOURNAL_EXIT, JOURNAL_FAIL_CODES, JOURNAL_UNAVAILABLE } from '@/models/logStream'
import { useAuthStore } from '@/stores/auth'
import { useSnapshotStore } from '@/stores/snapshots'
import { downloadText } from '@/utils/download'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t } = useI18n()
const auth = useAuthStore()
const router = useRouter()
const snapshots = useSnapshotStore()

const TAILS = [100, 500, 1000] as const
const MAX_ENTRIES = 5000
// An entry holds at most 8 KiB of text; this bounds a buffer of long entries.
const MAX_CHARS = 4_000_000
// New entries are drawn at most this often: a busy journal sends many events,
// and each drawing filters up to MAX_ENTRIES entries.
const RENDER_MS = 150

const isLinux = computed(() => props.device.os === 'linux')
const allowed = computed(() => auth.atLeast('operator'))
const enabled = computed(() => hasCap(props.device, CAP.logsJournal))
const ready = computed(() => isLinux.value && allowed.value && enabled.value)
// How to turn system logs on; a package or a container decides the agent's
// rights itself, so only the binary install names the install script.
const disabledKey = computed(() => byInstallType('journal.disabled', props.device.install_type))

// hidden: closed while the page was hidden, reopens when it is shown again.
// stopped: closed while hidden and paused; it waits for Reconnect, so the
// frozen entries the user was reading stay.
type Status = 'idle' | 'connecting' | 'live' | 'ended' | 'failed' | 'hidden' | 'stopped'

// unitDraft is what the field shows; unit is what the stream uses. A draft
// is applied on Enter, on leaving the field or on picking a suggestion.
const unitDraft = ref('')
const unit = ref('')
const unitError = ref(false)
const priority = ref<JournalPriority | ''>('')
const tail = ref<number>(100)
const keyword = ref('')
const paused = ref(false)
const autoScroll = ref(true)
const status = ref<Status>('idle')
const reason = ref('')
const version = ref(0)
const frozen = shallowRef<readonly JournalEntry[] | null>(null)
const box = ref<HTMLElement | null>(null)

const buffer = new JournalBuffer(MAX_ENTRIES, MAX_CHARS)
// Stable row keys: entries leave the buffer from the front.
const ids = new WeakMap<JournalEntry, number>()
let seq = 0
let stop: () => void = () => {}
let hiddenTimer: ReturnType<typeof setTimeout> | null = null
let renderTimer: ReturnType<typeof setTimeout> | null = null

const uid = `journal-${useId()}`
const unitListId = `${uid}-units`
const unitErrorId = `${uid}-unit-error`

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

function close(): void {
  stop()
  stop = () => {}
}

// connect opens a new stream into a cleared buffer: every stream sends its
// own tail, so the entries of an earlier one are not kept.
function connect(): void {
  close()
  buffer.clear()
  render()
  paused.value = false
  frozen.value = null
  reason.value = ''
  if (!ready.value) {
    status.value = 'idle'
    return
  }
  if (document.hidden) {
    // A page opened in a background tab waits until it is shown.
    status.value = 'hidden'
    return
  }
  status.value = 'connecting'
  const url = journalStreamUrl(props.device.id, { unit: unit.value, priority: priority.value, tail: tail.value, follow: true })
  stop = openJournalStream(url, {
    onOpen: () => {
      status.value = 'live'
    },
    onEntry: (e) => {
      ids.set(e, ++seq)
      buffer.add(e)
      scheduleRender()
    },
    onEnd: (why) => {
      render()
      status.value = 'ended'
      reason.value = why
    },
    onFail: (code, httpStatus) => {
      status.value = 'failed'
      reason.value = code
      // The stream does not go through apiFetch, so the refusal is handed
      // to the same global routing (a 401 reloads the login page).
      handleApiError({ status: httpStatus, code }, router, auth)
    },
  })
}

// A hidden page gives its stream up after HIDDEN_GRACE_MS, like container
// logs: an open stream holds one of the agent's 4 log slots.
function onVisibility(): void {
  if (document.hidden) {
    if (hiddenTimer === null && (status.value === 'connecting' || status.value === 'live')) {
      hiddenTimer = setTimeout(() => {
        hiddenTimer = null
        if (status.value !== 'connecting' && status.value !== 'live') return
        close()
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

function applyUnit(): void {
  const value = unitDraft.value.trim()
  if (value !== '' && !isUnitName(value)) {
    unitError.value = true
    return
  }
  unitError.value = false
  unitDraft.value = value
  unit.value = value
}

// Picking a suggestion of the list applies it at once (no Enter needed).
function onUnitInput(ev: Event): void {
  if ((ev as InputEvent).inputType === 'insertReplacementText') applyUnit()
}

const units = computed(() => unitOptions(snapshots.get(props.device.id, 'services')?.data?.failed_units.map((u) => u.unit) ?? []))

const total = computed(() => {
  void version.value
  return buffer.entries.length
})
const dropped = computed(() => {
  void version.value
  return buffer.dropped
})
// While paused the view shows the frozen copy and does not depend on new entries.
const visible = computed(() => {
  if (frozen.value !== null) return filterEntries(frozen.value, keyword.value)
  void version.value
  return filterEntries(buffer.entries, keyword.value)
})

function reasonText(why: string): string {
  if (Object.hasOwn(JOURNAL_END_REASONS, why)) return t(`journal.reason.${JOURNAL_END_REASONS[why]}`)
  // The agent's explanation already names the remedy for its install type.
  if (why.startsWith(JOURNAL_UNAVAILABLE)) return t('journal.reason.unavailable', { detail: clean(why.slice(JOURNAL_UNAVAILABLE.length)) })
  const exit = JOURNAL_EXIT.exec(why)
  if (exit) return t('journal.reason.exitStatus', { status: exit[1] })
  if (Object.hasOwn(END_REASONS, why)) return t(`containerLogs.reason.${END_REASONS[why]}`)
  // Anything else is shown as sent, cleaned like a log line.
  return clean(why)
}

function failText(code: string): string {
  if (code === 'capability_missing') return t(disabledKey.value)
  if ((JOURNAL_FAIL_CODES as readonly string[]).includes(code)) return t(`journal.fail.${code}`)
  if ((FAIL_CODES as readonly string[]).includes(code)) return t(`containerLogs.fail.${code}`)
  return t('journal.status.failed', { code })
}

const statusText = computed(() => {
  switch (status.value) {
    case 'idle':
      return ''
    case 'failed':
      return failText(reason.value)
    case 'ended':
      if (reason.value === '') return t('journal.status.endedNormally')
      if (reason.value === CONNECTION_LOST) return t('journal.status.lost')
      return t('journal.status.ended', { reason: reasonText(reason.value) })
    case 'hidden':
      return t('journal.status.hidden')
    case 'stopped':
      return t('journal.status.stopped')
    default:
      if (paused.value) return t('journal.status.paused')
      return status.value === 'live' ? t('journal.status.live') : t('journal.status.connecting')
  }
})

function pad(n: number): string {
  return String(n).padStart(2, '0')
}

// Local time; the date is part of it because a tail can reach back days.
function stamp(ts: number): string {
  const d = new Date(ts)
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

function tone(p: JournalPriority): string {
  if (p === 'emerg' || p === 'alert' || p === 'crit' || p === 'err') return 'journal__line--crit'
  if (p === 'warning') return 'journal__line--warn'
  return ''
}

function togglePause(): void {
  paused.value = !paused.value
  frozen.value = paused.value ? [...buffer.entries] : null
}

function download(): void {
  // The whole buffer, whatever the filter or the pause shows.
  const at = new Date().toISOString().replace(/[:.]/g, '-')
  downloadText(`${props.device.name.replace(/[^a-zA-Z0-9_.-]/g, '_')}-journal-${at}.log`, formatEntries(buffer.entries))
}

watch(visible, async () => {
  if (!autoScroll.value || paused.value) return
  await nextTick()
  if (box.value) box.value.scrollTop = box.value.scrollHeight
})
// Separate sources: a refreshed device object with the same id and rights
// must not reopen the stream.
watch([() => props.device.id, unit, priority, tail, ready], connect, { immediate: true })
// The failed units of the device are suggested first.
watch(
  [() => props.device.id, ready],
  ([id, isReady]) => {
    if (isReady && hasCap(props.device, CAP.snapshotServices) && !snapshots.get(id, 'services')) void snapshots.load(id, 'services')
  },
  { immediate: true },
)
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
  <HintBox v-if="!isLinux" kind="unsupported" :message="t('journal.notLinux')" />
  <HintBox v-else-if="!allowed" kind="forbidden" :message="t('journal.needsOperator')" />
  <HintBox v-else-if="!enabled" kind="unsupported" :message="t(disabledKey)" />
  <GlassCard v-else>
    <div class="journal">
      <h3 class="p2-panel__title">{{ t('journal.title') }}</h3>
      <div class="row journal__tools">
        <label class="row">
          <span class="muted">{{ t('journal.unit') }}</span>
          <input
            v-model="unitDraft"
            data-journal-unit
            type="text"
            class="input"
            autocomplete="off"
            spellcheck="false"
            :list="unitListId"
            :placeholder="t('journal.unitPlaceholder')"
            :aria-invalid="unitError"
            :aria-describedby="unitError ? unitErrorId : undefined"
            @change="applyUnit"
            @keydown.enter="applyUnit"
            @input="onUnitInput"
          />
          <datalist :id="unitListId">
            <option v-for="u in units" :key="u" :value="u" />
          </datalist>
        </label>
        <label class="row">
          <span class="muted">{{ t('journal.priority') }}</span>
          <select v-model="priority" data-journal-priority class="select">
            <option value="">{{ t('journal.allPriorities') }}</option>
            <option v-for="p in JOURNAL_PRIORITIES" :key="p" :value="p">{{ p }}</option>
          </select>
        </label>
        <label class="row">
          <span class="muted">{{ t('journal.tail') }}</span>
          <select v-model.number="tail" data-journal-tail class="select">
            <option v-for="n in TAILS" :key="n" :value="n">{{ t('journal.tailEntries', { n }) }}</option>
          </select>
        </label>
        <input
          v-model="keyword"
          data-journal-filter
          type="search"
          class="input"
          :placeholder="t('journal.filter')"
          :aria-label="t('journal.filter')"
        />
        <button type="button" class="btn" data-action="pause" :aria-pressed="paused" @click="togglePause">
          {{ paused ? t('journal.resume') : t('journal.pause') }}
        </button>
        <label class="check"><input v-model="autoScroll" type="checkbox" /> {{ t('journal.autoScroll') }}</label>
        <button type="button" class="btn" data-action="download" :disabled="total === 0" @click="download">{{ t('journal.download') }}</button>
        <button
          v-if="status === 'ended' || status === 'failed' || status === 'stopped'"
          type="button"
          class="btn btn--primary"
          data-action="reconnect"
          @click="connect"
        >
          {{ t('journal.reconnect') }}
        </button>
      </div>
      <p v-if="unitError" :id="unitErrorId" class="p2-error journal__error">{{ t('journal.unitInvalid') }}</p>
      <div class="row muted journal__status">
        <!-- Only stream state changes are announced; the counts change with every entry. -->
        <span role="status">{{ statusText }}</span>
        <span>{{ t('journal.count', { shown: visible.length, total }) }}</span>
        <span v-if="dropped > 0">{{ t('journal.dropped', { n: dropped }) }}</span>
      </div>
      <!--
        Entry text is attacker-influenced: it is only ever interpolated as text.
        The body changes with every entry, so it is a named region that is not
        live (role="log" would make screen readers read every entry).
      -->
      <div ref="box" class="journal__body" data-journal-body role="region" aria-live="off" tabindex="0" :aria-label="t('journal.region')">
        <div v-for="e in visible" :key="ids.get(e)" class="journal__line" :class="tone(e.priority)" data-journal-line>
          <span class="journal__time">{{ stamp(e.ts) }}</span>
          <span class="journal__prio">{{ e.priority }}</span>
          <span class="journal__unit" :title="e.unit">{{ e.unit }}</span>
          <span class="journal__text">{{ e.text }}</span>
        </div>
      </div>
    </div>
  </GlassCard>
</template>

<style scoped>
.journal {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-3);
}
.journal__tools,
.journal__status {
  flex-wrap: wrap;
}
.journal__status,
.journal__error {
  margin: 0;
}
.journal__body {
  height: 60vh;
  min-height: 320px;
  padding: var(--ovp-space-3);
  overflow-y: auto;
  border: 1px solid var(--ovp-border);
  border-radius: var(--ovp-radius-md);
  background: var(--ovp-surface-solid);
  color: var(--ovp-text);
  font-family: var(--ovp-font-mono);
  font-size: var(--ovp-text-sm);
  line-height: 1.45;
}
.journal__line {
  display: grid;
  grid-template-columns: 9.5em 4.5em minmax(6em, 14em) 1fr;
  gap: var(--ovp-space-2);
}
.journal__time,
.journal__prio {
  white-space: nowrap;
}
.journal__unit {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.journal__text {
  min-width: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  tab-size: 4;
}
.journal__line--crit {
  color: var(--ovp-crit);
}
.journal__line--warn {
  color: var(--ovp-warn);
}
</style>
